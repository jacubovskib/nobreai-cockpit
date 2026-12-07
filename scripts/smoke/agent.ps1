# Smoke test ponta a ponta no Windows contra um nobred.exe ativo (NOBRE_ADDR):
# sobe um agente falso chamado claude.exe, dispara hook SessionStart e comandos
# nobre start/note/status, confere que o nobre achou o PID Win32 do agente e
# que o reconciliador encerra a sessão quando o agente sai.
#
# Uso: pwsh -File scripts/smoke/agent.ps1 <diretorio-com-nobre-exe>
param(
  [Parameter(Mandatory = $true)]
  [string]$BinDir
)

$ErrorActionPreference = "Stop"

$Addr = if ($env:NOBRE_ADDR) { $env:NOBRE_ADDR } else { "127.0.0.1:7420" }
$env:NOBRE_ADDR = $Addr
$env:PATH = "$BinDir;$env:PATH"

$Root = (Resolve-Path (Join-Path $PSScriptRoot "..\..")).Path
$TempDir = Join-Path ([System.IO.Path]::GetTempPath()) ("nobre-smoke-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $TempDir -Force | Out-Null

$AgentProc = $null
function Say($msg) { Write-Host "`n== $msg" }
function Fail($msg) {
  Write-Error "FALHOU: $msg"
  exit 1
}

try {
  Say "daemon em http://$Addr"
  $health = Invoke-RestMethod -Uri "http://$Addr/api/health" -TimeoutSec 5
  if (-not $health.ok) { Fail "nobred não respondeu ok em $Addr" }

  Say "projeto de teste"
  $Repo = Join-Path $TempDir "repo"
  git init -q $Repo
  git -C $Repo -c user.name=smoke -c user.email=smoke@example.invalid commit -q --allow-empty -m init
  & (Join-Path $BinDir "nobre.exe") project add $Repo
  if ($LASTEXITCODE -ne 0) { Fail "nobre project add falhou" }

  Say "agente falso: claude.exe"
  $ClaudeBin = Join-Path $TempDir "claude.exe"
  Push-Location $Root
  go build -o $ClaudeBin ./scripts/smoke/fakeagent
  Pop-Location
  if ($LASTEXITCODE -ne 0) { Fail "go build fakeagent falhou" }

  $Sid = [System.Guid]::NewGuid().ToString()
  $psi = New-Object System.Diagnostics.ProcessStartInfo
  $psi.FileName = $ClaudeBin
  $psi.WorkingDirectory = $Repo
  $psi.UseShellExecute = $false
  $psi.RedirectStandardInput = $true
  $psi.RedirectStandardOutput = $true
  $psi.RedirectStandardError = $true
  $psi.ArgumentList.Add($Sid)
  $psi.ArgumentList.Add('nobre start "Smoke Windows" --goal "rodar no Windows" --done-when "smoke passa"')
  $psi.ArgumentList.Add('nobre note "smoke ok"')
  $psi.ArgumentList.Add('nobre status')

  $AgentProc = [System.Diagnostics.Process]::Start($psi)
  $agentPid = 0
  $ready = $false
  $deadline = (Get-Date).AddSeconds(30)
  $lineTask = $null
  while ((Get-Date) -lt $deadline) {
    # Só uma leitura pendente por vez no stream.
    if ($null -eq $lineTask) { $lineTask = $AgentProc.StandardOutput.ReadLineAsync() }
    if (-not $lineTask.Wait(500)) {
      if ($AgentProc.HasExited) { break }
      continue
    }
    $line = $lineTask.Result
    $lineTask = $null
    if ($null -eq $line) { break }
    Write-Host "  agente| $line"
    if ($line -match '^agent_pid=(\d+)$') { $agentPid = [int]$Matches[1] }
    if ($line -eq 'ready') { $ready = $true; break }
  }
  if (-not $ready -or $agentPid -le 0) {
    $stderr = $AgentProc.StandardError.ReadToEnd()
    Fail "agente não ficou pronto (pid=$agentPid, stderr=$stderr)"
  }

  Say "card com a sessão viva do agente (PID $agentPid)"
  $cards = Invoke-RestMethod -Uri "http://$Addr/api/cards" -TimeoutSec 5
  $card = $cards | Where-Object { $_.title -eq "Smoke Windows" } | Select-Object -First 1
  if (-not $card) { Fail "nobre start não criou o card" }
  $detail = Invoke-RestMethod -Uri "http://$Addr/api/cards/$($card.key)" -TimeoutSec 5
  if (-not $detail.live) { Fail "card sem sessão viva: o nobre não achou o PID do agente" }
  if ([int]$detail.live.pid -ne $agentPid) { Fail "sessão viva com PID $($detail.live.pid), agente é $agentPid" }
  if (-not $detail.live.id.EndsWith($Sid)) { Fail "sessão viva $($detail.live.id) não corresponde a $Sid" }
  if ($detail.where_stopped -ne "smoke ok") { Fail "nobre note não gravou: $($detail.where_stopped)" }
  Write-Host "  $($detail.key): sessão $($detail.live.id) viva, PID $($detail.live.pid)"

  Say "agente sai: o reconciliador encerra a sessão (até 90 s)"
  $AgentProc.StandardInput.Close()
  if (-not $AgentProc.WaitForExit(10000)) { $AgentProc.Kill() }

  $closed = $false
  for ($i = 0; $i -lt 90; $i++) {
    $detail = Invoke-RestMethod -Uri "http://$Addr/api/cards/$($card.key)" -TimeoutSec 5
    if ($null -eq $detail.live) { $closed = $true; break }
    Start-Sleep -Seconds 1
  }
  if (-not $closed) { Fail "a sessão continuou viva 90 s depois de o agente sair" }
  Write-Host "  sessão encerrada"
  Say "OK"
}
finally {
  if ($AgentProc -and -not $AgentProc.HasExited) {
    try { $AgentProc.Kill() } catch {}
  }
  Remove-Item -LiteralPath $TempDir -Recurse -Force -ErrorAction SilentlyContinue
}
