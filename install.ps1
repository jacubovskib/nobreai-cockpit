# Instala ou atualiza o NobreAI Cockpit compilado no Windows (nobre.exe e nobred.exe).
# Uso: irm https://raw.githubusercontent.com/jacubovskib/nobreai-cockpit/main/install.ps1 | iex
#
# Variáveis de ambiente (todas opcionais):
#   NOBRE_VERSION      versão a instalar (ex.: v0.1.0); padrão: última release
#   NOBRE_BINDIR       onde instalar; padrão: %LOCALAPPDATA%\nobreai-cockpit\bin
#   NOBRE_REPO         repositório GitHub; padrão: jacubovskib/nobreai-cockpit
#   NOBRE_RELEASE_DIR  diretório local com os pacotes .zip e checksums.txt (exige NOBRE_VERSION)
#   NOBRE_ADDR         endereço do nobred; padrão: 127.0.0.1:7420
#   NOBRE_SETUP_ARGS   opções extras do nobre setup, separadas por espaço
#   NOBRE_HEALTH_TRIES tentativas de 0,5 s no health; padrão: 20
#   NOBRE_SKIP_SETUP=1 pula o nobre setup, o reinício e a espera

$ErrorActionPreference = "Stop"

function Main {
  $Repo = if ($env:NOBRE_REPO) { $env:NOBRE_REPO } else { "jacubovskib/nobreai-cockpit" }
  $LocalAppData = if ($env:LOCALAPPDATA) { $env:LOCALAPPDATA } else { Join-Path $HOME "AppData\Local" }
  $BinDir = if ($env:NOBRE_BINDIR) { $env:NOBRE_BINDIR } else { Join-Path $LocalAppData "nobreai-cockpit\bin" }
  $Addr = if ($env:NOBRE_ADDR) { $env:NOBRE_ADDR } else { "127.0.0.1:7420" }
  $ReleaseDir = $env:NOBRE_RELEASE_DIR
  $Ver = $env:NOBRE_VERSION
  $Tries = if ($env:NOBRE_HEALTH_TRIES) { [int]$env:NOBRE_HEALTH_TRIES } else { 20 }

  # 1. Arquitetura.
  # Pelas variáveis de ambiente: no Windows PowerShell 5.1,
  # RuntimeInformation::OSArchitecture pode vir nulo.
  $archRaw = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
  switch ($archRaw) {
    "amd64" { $Arch = "amd64" }
    "arm64" { $Arch = "arm64" }
    default { throw "Arquitetura $archRaw sem pacote pronto. Pacotes Windows: windows/amd64, windows/arm64." }
  }

  # 2. Versão.
  if (-not $Ver) {
    if ($ReleaseDir) { throw "NOBRE_RELEASE_DIR exige NOBRE_VERSION." }
    try {
      $resp = Invoke-WebRequest -Uri "https://github.com/$Repo/releases/latest" -MaximumRedirection 5 -UseBasicParsing -TimeoutSec 15
      # Windows PowerShell 5.1 expõe ResponseUri; o PowerShell 7, RequestMessage.
      $uri = $resp.BaseResponse.ResponseUri
      if (-not $uri) { $uri = $resp.BaseResponse.RequestMessage.RequestUri }
      $finalUrl = $uri.AbsoluteUri
      if ($finalUrl -match '/tag/([^/]+)$') {
        $Ver = $Matches[1]
      }
    } catch {
      throw "Não achei a última versão em github.com/$Repo/releases (sem rede ou sem release publicada?): $_"
    }
    if (-not $Ver) {
      throw "Não achei a última versão em github.com/$Repo/releases."
    }
  }

  $Pkg = "nobreai-cockpit_${Ver}_windows_${Arch}.zip"
  Write-Host "Instalando o NobreAI Cockpit $Ver (windows/$Arch) em $BinDir."

  # 3. Pacote e checksums num diretório temporário.
  $Tmp = Join-Path ([System.IO.Path]::GetTempPath()) ("nobre-install-" + [System.Guid]::NewGuid().ToString("N"))
  New-Item -ItemType Directory -Path $Tmp -Force | Out-Null

  try {
    function Get-Asset([string]$Name) {
      $dst = Join-Path $Tmp $Name
      if ($ReleaseDir) {
        $src = Join-Path $ReleaseDir $Name
        if (-not (Test-Path -LiteralPath $src -PathType Leaf)) {
          throw "Não encontrei $src."
        }
        Copy-Item -LiteralPath $src -Destination $dst -Force
      } else {
        $url = "https://github.com/$Repo/releases/download/$Ver/$Name"
        Invoke-WebRequest -Uri $url -OutFile $dst -UseBasicParsing -TimeoutSec 60
      }
    }

    function Test-Health {
      try {
        $r = Invoke-RestMethod -Uri "http://$Addr/api/health" -TimeoutSec 2
        if ($r.ok) { return @{ OK = $true; Version = [string]$r.version } }
      } catch {}
      return @{ OK = $false; Version = "" }
    }

    function Wait-Health {
      for ($i = 0; $i -lt $Tries; $i++) {
        $h = Test-Health
        if ($h.OK) { return $h }
        Start-Sleep -Milliseconds 500
      }
      return @{ OK = $false; Version = "" }
    }

    Get-Asset $Pkg
    Get-Asset "checksums.txt"

    # 4. Confere o SHA-256.
    $want = ""
    foreach ($line in Get-Content -LiteralPath (Join-Path $Tmp "checksums.txt")) {
      if ($line -match '^([0-9a-fA-F]{64})\s+\*?(.+)$' -and $Matches[2].Trim() -eq $Pkg) {
        $want = $Matches[1].ToLowerInvariant()
        break
      }
    }
    $got = (Get-FileHash -LiteralPath (Join-Path $Tmp $Pkg) -Algorithm SHA256).Hash.ToLowerInvariant()
    if (-not $want -or $want -ne $got) {
      throw "O pacote baixado não confere com o checksums.txt; nada foi instalado."
    }

    # 5. Extrai e confere o conteúdo.
    $ExtractDir = Join-Path $Tmp "x"
    Expand-Archive -LiteralPath (Join-Path $Tmp $Pkg) -DestinationPath $ExtractDir -Force
    if (-not (Test-Path -LiteralPath (Join-Path $ExtractDir "nobre.exe")) -or
        -not (Test-Path -LiteralPath (Join-Path $ExtractDir "nobred.exe"))) {
      throw "O pacote $Pkg não traz nobre.exe e nobred.exe; nada foi instalado."
    }

    # 6. Se o nobred.exe estiver rodando, para de forma graciosa antes de trocar os .exe
    # (no Windows não dá para sobrescrever um executável em uso).
    $prevHealth = Test-Health
    $eraAtualizacao = $prevHealth.OK
    $existingNobre = Join-Path $BinDir "nobre.exe"
    if ($eraAtualizacao -and (Test-Path -LiteralPath $existingNobre)) {
      Write-Host "Parando nobred.exe para atualizar os binários..."
      & $existingNobre daemon stop | Out-Null
    }

    New-Item -ItemType Directory -Path $BinDir -Force | Out-Null
    Copy-Item -LiteralPath (Join-Path $ExtractDir "nobre.exe") -Destination (Join-Path $BinDir "nobre.exe") -Force
    Copy-Item -LiteralPath (Join-Path $ExtractDir "nobred.exe") -Destination (Join-Path $BinDir "nobred.exe") -Force
    Write-Host "Instalados nobre.exe e nobred.exe em $BinDir."

    # 7. Garante BinDir no PATH de usuário (Registro) sem duplicar.
    $userPath = [Environment]::GetEnvironmentVariable("Path", "User")
    $entries = @()
    if ($userPath) { $entries = $userPath -split ';' | Where-Object { $_ -ne '' } }
    $normBin = $BinDir.TrimEnd('\', '/')
    $already = $false
    foreach ($e in $entries) {
      if ($e.TrimEnd('\', '/').Equals($normBin, [System.StringComparison]::OrdinalIgnoreCase)) {
        $already = $true
        break
      }
    }
    if (-not $already) {
      $newUserPath = if ($entries.Count -gt 0) { "$BinDir;" + ($entries -join ';') } else { $BinDir }
      [Environment]::SetEnvironmentVariable("Path", $newUserPath, "User")
      Write-Host "Acrescentei $BinDir ao Path do usuário (vale para terminais novos)."
    }
    if (-not (($env:Path -split ';') | Where-Object { $_.TrimEnd('\', '/').Equals($normBin, [System.StringComparison]::OrdinalIgnoreCase) })) {
      $env:Path = "$BinDir;$env:Path"
    }

    # 8. Setup do serviço e hooks.
    if ($env:NOBRE_SKIP_SETUP -ne "1") {
      $setupArgs = @("setup")
      if ($env:NOBRE_SETUP_ARGS) {
        $setupArgs += ($env:NOBRE_SETUP_ARGS -split '\s+' | Where-Object { $_ -ne '' })
      }
      $nobreExe = Join-Path $BinDir "nobre.exe"
      "" | & $nobreExe @setupArgs
      if ($LASTEXITCODE -ne 0) {
        throw "O nobre setup terminou com pendências (veja acima). Corrija e rode o script de novo."
      }

      $h = Wait-Health
      if ($h.OK -and $h.Version -and $h.Version -ne $Ver) {
        & $nobreExe daemon restart
        if ($LASTEXITCODE -ne 0) {
          throw "Não consegui reiniciar o serviço nobred."
        }
        $h = Wait-Health
      }
      if (-not $h.OK) {
        $logPath = Join-Path $LocalAppData "nobreai-cockpit\logs\nobred.log"
        throw "A API não respondeu em http://$Addr. Veja o log: Get-Content -Tail 50 `"$logPath`""
      }
    }

    # 9. Resumo.
    Write-Host ""
    & (Join-Path $BinDir "nobre.exe") version
    Write-Host "Interface: http://$Addr (ou rode nobre ui)"
    Write-Host "Gerenciar daemon: nobre daemon status | start | stop | restart"
    Write-Host "Próximo passo: dentro do repositório, rode nobre project add."
  }
  finally {
    Remove-Item -LiteralPath $Tmp -Recurse -Force -ErrorAction SilentlyContinue
  }
}

Main
