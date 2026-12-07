# Suporte a Windows nativo e WSL2 (`nobred` e `nobre`)

**Card:** NAC-161

## Por quê

Hoje o NobreAI Cockpit suporta Linux (`systemd --user` + `/proc`) e macOS (`launchd` + `sysctl`), ambos com binários Go puros (`CGO_ENABLED=0`) e SQLite em Go (`modernc.org/sqlite`). Desenvolvedores em máquinas Windows trabalham em dois perfis distintos — e frequentemente alternam entre eles:

1. **WSL2:** repositórios e agentes (`claude`, `agy`, `kiro-cli`) rodam no Linux do WSL2, enquanto o navegador e o Windows Terminal ficam no host Windows.
2. **Windows nativo:** repositórios em `C:\` / `D:\`, agentes rodando diretamente no PowerShell / Windows Terminal / Git Bash, sem depender de WSL2.

Como o núcleo do daemon (API HTTP loopback `127.0.0.1:7420`, store SQLite, SSE, sincronização de time, Second Brain, frontend embutido) não usa CGO nem Unix domain sockets, o port consiste em ajustar a experiência de primeira classe no WSL2 e isolar as dependências Unix restantes atrás de build tags `//go:build unix` / `//go:build windows` — exatamente como o macOS fez em `internal/proc/native_darwin.go` e `cmd/nobre/launchd.go`.

## Objetivos

1. **WSL2 de primeira classe (entrega rápida):** `install.sh`, `nobre setup`, `nobre ui`, "Continuar" via Windows Terminal (`wt.exe`) e diagnóstico claro de `systemd=true` funcionam sem atrito no WSL2, com o navegador do Windows acessando `http://127.0.0.1:7420`.
2. **Compilação e núcleo 100% nativos no Windows (`windows/amd64` e `windows/arm64`):** `nobred.exe` e `nobre.exe` compilam com `CGO_ENABLED=0`, passam `go vet ./...` e `go test ./...` no `windows-latest`, detectam PIDs/ancestralidade via Win32, descobrem o `PATH` pelo Registro do Windows e integram hooks de agentes com caminhos Windows (incluindo `.exe`, `\` e espaços).
3. **Terminais nativos no Windows (ConPTY + `nobre run`):** terminais embutidos na interface web e `nobre run` funcionam no Windows 10 (1809+) e Windows 11 via ConPTY e Windows Job Objects.
4. **Serviço de usuário sem Admin (`nobre setup`):** `nobred.exe` roda em segundo plano na sessão interativa do usuário via Task Scheduler (sem janela de console e sem exigir elevação UAC), com logs em disco e parada graciosa antes de atualizações.
5. **Distribuição e CI:** `make dist` e `release.yml` publicam pacotes `.zip` para `windows/amd64` e `windows/arm64`; `install.ps1` instala e atualiza em um comando; `.github/workflows/windows.yml` valida tudo em `windows-latest`.

## Não objetivos

- Windows anteriores ao Windows 10 1809 (sem API nativa ConPTY).
- Rodar `nobred.exe` como Windows Service em Session 0 (não tem acesso à sessão gráfica do usuário e exige permissão de Administrador). O Windows Service fica reservado para uso futuro de servidor headless (`nobre-team`).
- Compartilhar um mesmo daemon entre agentes rodando no WSL2 e agentes rodando nativamente no Windows ao mesmo tempo (kernels, PIDs e caminhos são incompatíveis).
- Integração de RTK no Windows nativo nesta entrega (se o `rtk.exe` não existir, degrada normalmente como hoje).
- Amostragem completa de CPU/RSS de processos no Windows (`internal/resources/sampler.go`) na v1 — degrada graciosamente como no macOS e pode ser adicionada depois via Win32.

---

## Arquitetura dos modos de uso

### Modo A: WSL2 (Linux dentro do Windows)

No WSL2 o binário instalado é o **Linux (`linux/amd64` ou `linux/arm64`)**. O port forwarding automático do WSL2 já expõe `127.0.0.1:7420` para o navegador do Windows, e o `creack/pty` já funciona nativamente nos terminais embutidos da plataforma. Os ajustes necessários são cirúrgicos:

1. **Detecção de WSL2 (`internal/launch/wsl.go` ou `internal/platform`):**
   - Considera WSL2 quando `WSL_DISTRO_NAME != ""` ou `WSL_INTEROP != ""`, ou `/proc/version` contém `microsoft` (case-insensitive).
2. **`nobre setup` no WSL2 ([cmd/nobre/setup.go](file:///home/nobre/workspace/nobretech/nobreai-cockpit/cmd/nobre/setup.go)):**
   - Se `systemctl --user` falhar em WSL2, emite mensagem acionável explicando como ativar `[boot]\nsystemd=true` em `/etc/wsl.conf` e rodar `wsl --shutdown` no PowerShell.
   - A etapa `systemctl --user import-environment DISPLAY WAYLAND_DISPLAY ...` passa a ser **melhor esforço** no WSL2 (ou só importa variáveis presentes no ambiente): sem WSLg, a ausência de `DISPLAY` não deve marcar `!` nem falhar o `nobre setup`.
   - O aviso pós-setup lembra que a UI abre direto no navegador do Windows em `http://127.0.0.1:7420` e sugere `loginctl enable-linger` quando o usuário quiser manter o daemon vivo entre abas do WSL.
3. **`nobre ui` no WSL2 ([cmd/nobre/main.go](file:///home/nobre/workspace/nobretech/nobreai-cockpit/cmd/nobre/main.go)):**
   - Ordem de abertura no WSL2: `wslview <url>` (se instalado) → `cmd.exe /c start "" <url>` → `powershell.exe -NoProfile -Command Start-Process <url>` → fallback `xdg-open`.
4. **"Continuar" em terminal externo no WSL2 ([internal/launch/launch.go](file:///home/nobre/workspace/nobretech/nobreai-cockpit/internal/launch/launch.go)):**
   - Quando `x-terminal-emulator` não existir no WSL2, `resolveBinaryOn` tenta `wt.exe` (Windows Terminal via interop).
   - `TerminalArgvWith` gera um script temporário com `writeScript` (como no `osascript` do macOS) e dispara `wt.exe -w 0 nt -- wsl.exe -d <WSL_DISTRO_NAME> -- /bin/sh <script>`, abrindo uma nova aba no Windows Terminal dentro da distro correta.
5. **`install.sh` e `Makefile`:**
   - `make check` e `install.sh` exibem mensagem específica quando detectam WSL2 sem `systemd`, em vez de erro genérico do `systemctl`.

### Modo B: Windows nativo (`nobred.exe` + `nobre.exe`)

#### 1. Serviço de usuário e ciclo de vida (`cmd/nobre/windows_service.go`)

O `nobred.exe` precisa rodar na sessão interativa do usuário (igual ao `LaunchAgent` no macOS):

- **Mecanismo:** Tarefa Agendada do Windows (**Task Scheduler**) registrada no contexto do usuário atual (`\NobreAICockpit\nobred`), via PowerShell/XML (`schtasks /Create /XML ...` ou `Register-ScheduledTask`), sem exigir elevação UAC:
  - Gatilho: `LogonTrigger` para o usuário atual.
  - Ação: `nobred.exe` (binário console normal lançado sem janela pela Task Scheduler / `CREATE_NO_WINDOW`; logs gravados em `%LOCALAPPDATA%\nobreai-cockpit\logs\nobred.log` via flag `--log-file` no `nobred`, mantendo saída no terminal quando rodado manualmente como `--seed-demo`).
  - Configurações: `ExecutionTimeLimit=PT0S` (sem limite de tempo), `DisallowStartIfOnBatteries=false`, `StopIfGoingOnBatteries=false`, `RestartOnFailure` (3 tentativas, intervalo de 1 min), `MultipleInstances=IgnoreNew`.
- **Log em arquivo no `nobred`:** adicionar flag opcional `--log-file <caminho>` em `cmd/nobred/main.go` (usado pela tarefa agendada no Windows; com rotação simples ou truncamento seguro ao exceder limite).
- **Shutdown gracioso e troca de binário:**
  - No Windows, `os.Rename` / `Copy` sobre um `.exe` rodando falha com *sharing violation*.
  - Além de `SIGINT`/`SIGTERM`, o `nobred` expõe um mecanismo limpo de parada local (ex.: evento nomeado do Windows `Local\NobreAICockpitStop-<porta>` sinalizado por `nobre daemon stop`, ou rota loopback `POST /api/admin/shutdown` protegida por token local em arquivo `0600` na pasta de dados). Ao receber o sinal, o `nobred` executa o mesmo caminho de `ctx.Done()`: fecha HTTP, **salva o snapshot de terminais para restauração**, encerra ConPTYs e fecha o SQLite.
  - Subcomandos administrativos no CLI: `nobre daemon status|start|stop|restart` (funcionando em Linux, macOS e Windows), usados por `install.ps1` e pelo usuário no Windows (onde não há `Makefile`).

#### 2. Terminais embutidos (`internal/pty`) e `nobre run` (`cmd/nobre/run.go`)

- **`internal/pty`:** separar o gerenciamento do pseudoterminal atrás de uma interface interna `ptyProc`:
  - `backend_unix.go` (`//go:build unix`): código atual com `creack/pty`, `pollable`, `unix.IoctlSetWinsize` e `syscall.Kill(-pid, SIGTERM/SIGKILL)`.
  - `backend_windows.go` (`//go:build windows`):
    - Cria pipes de entrada/saída e chama `CreatePseudoConsole` (`kernel32.dll` via `golang.org/x/sys/windows` ou wrapper ConPTY validado em Go puro).
    - Inicia o processo com `STARTUPINFOEX` (`PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE`) anexado a um **Windows Job Object** com `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`.
    - `Resize(cols, rows)` chama `ResizePseudoConsole`.
    - `Kill()` envia Ctrl+C/fechamento ao console ou fecha o Job Object após `killGrace`, encerrando o agente e todos os filhos.
    - `Write()` com deadline via goroutine/timeout (pipes anônimos do Windows não têm `SetWriteDeadline` nativo).
- **`cmd/nobre/run.go`:** isolar `defaultRunDeps()` em `run_unix.go` e `run_windows.go`:
  - No Windows: habilitar `ENABLE_VIRTUAL_TERMINAL_PROCESSING` no stdout e `ENABLE_VIRTUAL_TERMINAL_INPUT` no stdin (além de `term.MakeRaw`).
  - Redimensionamento (`winch`): ticker leve (ex.: 200 ms) comparando `term.GetSize` (ou leitura de `WINDOW_BUFFER_SIZE_EVENT`) que envia sinal sintético no canal quando `cols`/`rows` mudam.
  - Fallback sem daemon (`exec`): no lugar de `syscall.Exec`, roda `exec.Command` com `Stdin/Stdout/Stderr = os.Stdin/Stdout/Stderr` e repassa o exit code.

#### 3. Processos, recursos e subprocessos

- **`internal/proc/native_windows.go` (`//go:build windows`):** pluga em `native = &nativeOps{names, parent, alive}` exatamente como `native_darwin.go`:
  - `alive(pid)`: `windows.OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))` + `GetExitCodeProcess` (`exitCode == 259 /* STILL_ACTIVE */`).
  - `parent(pid)`: snapshot `CreateToolhelp32Snapshot(TH32CS_SNAPPROCESS, 0)` lendo `ProcessEntry32.ParentProcessID`.
  - `names(pid)`: `QueryFullProcessImageName` + `ProcessEntry32.ExeFile`. Normalização em `baseNames`/`HasName`: remover sufixo `.exe` (case-insensitive) ao comparar com `ProcessNames()` (`claude`, `agy`, `kiro-cli`), sem quebrar Linux/macOS.
- **`internal/resources/disk_unix.go` e `disk_windows.go`:** extrair a medição por arquivo de [internal/resources/disk.go](file:///home/nobre/workspace/nobretech/nobreai-cockpit/internal/resources/disk.go). No Windows usa `info.Size()` (evitando `*syscall.Stat_t`) e `filepath.Separator` + comparação case-insensitive em `excluded()`.
- **`internal/knowledge/runner_unix.go` e `runner_windows.go`:** no Windows, anexa o processo filho a um Job Object com `KILL_ON_JOB_CLOSE` (e fecha o handle no `Cancel` e após `Wait`), garantindo que subárvores inteiras morram no cancelamento.
- **`internal/api/accounts_unix.go` / `accounts_windows.go`:** isola `*syscall.Stat_t` do `checkWritable` e ajusta a mensagem de erro para não sugerir `sudo chown` no Windows.
- **`cmd/nobre/statusline_unix.go` / `statusline_windows.go`:** isola `signal.Ignore(syscall.SIGPIPE)` e `SysProcAttr{Setsid: true}` → no Windows usa `CreationFlags: CREATE_NEW_PROCESS_GROUP | CREATE_NO_WINDOW | DETACHED_PROCESS`.

#### 4. PATH do usuário e abertura de terminais (`internal/launch`)

- **`internal/launch/userpath_unix.go` e `userpath_windows.go`:**
  - `PathWithDir`, `mergePATH` e `LookPathIn` passam a usar `string(os.PathListSeparator)` (`:` no Unix, `;` no Windows).
  - No Windows, `UserPATH.probe()` não chama `bash -lic`: lê `HKCU\Environment\Path` e `HKLM\SYSTEM\CurrentControlSet\Control\Session Manager\Environment\Path` via `golang.org/x/sys/windows/registry`, expande variáveis de ambiente (`ExpandEnvironmentStrings`) e mescla sem duplicatas (case-insensitive).
  - `LookPathIn` no Windows respeita `PATHEXT` (`.COM;.EXE;.BAT;.CMD`) e não exige bit Unix `0o111`.
- **`internal/launch/launch_unix.go` e `launch_windows.go`:**
  - `Exec.Start`: no Windows usa `CreationFlags: CREATE_NEW_PROCESS_GROUP | DETACHED_PROCESS` (sem `Setsid`).
  - `ResolveBinary` e `TerminalArgvWith`: no Windows, quando a configuração ainda tiver o padrão `x-terminal-emulator`, resolve em ordem `wt.exe` (Windows Terminal) → `pwsh.exe` → `powershell.exe` → `cmd.exe`.
  - Script de continuação: gera `.ps1` temporário (`writeScriptPS1`) que remove a si mesmo, faz `Set-Location`, define `$env:...` e executa `& <agent> ...`, pausando com `Read-Host` se `$LASTEXITCODE -ne 0`.

#### 5. Caminhos, SQLite, seletor de pastas e hooks

- **Diretórios padrão (`internal/paths`):**
  - Dados (`cockpit.db`, `cockpit-demo.db`, `knowledge/`, `logs/`): `$XDG_DATA_HOME/nobreai-cockpit` se definido; no Windows `%LOCALAPPDATA%\nobreai-cockpit` (fallback `os.UserCacheDir`); no Unix `~/.local/share/nobreai-cockpit`.
  - Configuração (`team.json`, `confluence.json`, `contas.map`): `$XDG_CONFIG_HOME/nobreai-cockpit` se definido; no Windows `%APPDATA%\nobreai-cockpit` (`os.UserConfigDir`); no Unix `~/.config/nobreai-cockpit`.
- **SQLite DSN ([internal/store/store.go](file:///home/nobre/workspace/nobretech/nobreai-cockpit/internal/store/store.go)):** converter caminho para URI compatível com `modernc.org/sqlite` no Windows (`file:/C:/Users/...` via `filepath.ToSlash` + escape de `?`/`#`), mantendo compatibilidade total no Linux/macOS.
- **Seletor de pastas ([internal/api/fs.go](file:///home/nobre/workspace/nobretech/nobreai-cockpit/internal/api/fs.go)):**
  - Normalizar comparação em `within()` com `strings.EqualFold` no Windows (NTFS é case-insensitive).
  - *Nota de escopo:* no Windows é comum manter repositórios fora de `C:\Users\<user>` (ex.: `C:\dev`, `D:\workspace`). O seletor de pastas deve permitir navegar raízes/drives do Windows (ou `nobre project add` aceitar qualquer pasta local, como já faz fora do `/api/fs/dirs`, enquanto `/api/fs/dirs` pode listar drives existentes no Windows quando `path=""` ou aceitar volumes locais).
- **Descoberta de executáveis e hooks (`claude`, `agy`, `kiro`):**
  - Helper central para nome de binário (`nobre` → `nobre.exe`, `nobred` → `nobred.exe` no Windows) e checagem de arquivo executável (`isExecutable`: no Windows checa `!IsDir()` + extensão em `PATHEXT` quando aplicável, sem `Perm()&0o111`).
  - `binaryExists`: reconhecer separadores `\` e `/` (`strings.ContainsAny(b, `/\`)` ou `filepath.IsAbs(b)`).
  - `isOurs` ([internal/adapter/claude/install.go](file:///home/nobre/workspace/nobretech/nobreai-cockpit/internal/adapter/claude/install.go#L38)): reconhecer `nobre`, `nobre.exe`, `.../nobre`, `...\nobre.exe` e caminhos entre aspas (`"C:\Users\...\nobre.exe"`).
  - `quoteBin` / `unquoteBin` nos 3 adaptadores: no Windows, usar aspas duplas `"..."` quando houver espaços ou caracteres especiais (compatível tanto com `cmd.exe` quanto com Git Bash / PowerShell), evitando aspas simples `'...'` que quebram no `cmd.exe`.
  - **Status line do Claude Code no Windows:** o Claude Code no Windows executa hooks/status line via Git Bash (pré-requisito oficial do Claude Code no Windows). Validar o formato de `wrapCommand` com `quoteBin` compatível (barras `/` ou caminho escapado) e, se o ambiente não tiver `bash`, degradar com aviso claro ou `--sem-statusline`.

### Modo C: Uso misto (WSL2 + Windows nativo na mesma máquina)

- **Regra explícita:** cada ambiente (WSL2 vs Windows nativo) tem árvore de processos, caminhos e arquivos de config de agente próprios. Um daemon no WSL2 acompanha agentes do WSL2; um daemon no Windows acompanha agentes do Windows.
- **Conflito da porta `127.0.0.1:7420`:** o *localhost forwarding* do WSL2 faz com que ambos disputem `127.0.0.1:7420`.
  - Recomendação padrão documentada: rodar o Cockpit **onde os agentes vivem** (só WSL2 **ou** só Windows nativo).
  - Quem precisa dos dois ao mesmo tempo define `NOBRE_ADDR=127.0.0.1:7421` em um dos lados (e pode consolidar a visão entre ambos usando `nobre-team`).

---

## Distribuição, instalador e CI

1. **`Makefile` (`dist`) e `.github/workflows/release.yml`:**
   - Adicionar `windows/amd64` e `windows/arm64` aos alvos de release.
   - Pacotes Unix continuam `.tar.gz`; pacotes Windows são `.zip` (`nobreai-cockpit_<versão>_windows_<arch>.zip` com `nobre.exe`, `nobred.exe`, `nobre-team.exe`), todos listados no `checksums.txt`.
   - `nobred.exe` compilado como binário console normal (lançado sem janela pela Task Scheduler / `CREATE_NO_WINDOW` com `--log-file`).
2. **`install.ps1` (na raiz do repo, par do `install.sh`):**
   - Uso: `irm https://raw.githubusercontent.com/jacubovskib/nobreai-cockpit/main/install.ps1 | iex` (suportando `NOBRE_VERSION`, `NOBRE_BINDIR`, `NOBRE_RELEASE_DIR`, `NOBRE_ADDR`, `NOBRE_SETUP_ARGS`, `NOBRE_SKIP_SETUP`).
   - Detecta arquitetura (`amd64`/`arm64`), baixa `.zip` + `checksums.txt`, valida SHA-256 (`Get-FileHash`), para `nobred.exe` antes de sobrescrever binários em `%LOCALAPPDATA%\nobreai-cockpit\bin`, garante o diretório no `Path` de usuário (Registro, idempotente), roda `nobre.exe setup` e verifica `GET /api/health`.
3. **`.github/workflows/windows.yml`:**
   - Roda em `windows-latest` espelhando `.github/workflows/macos.yml`:
     - `go vet ./...` e `go test ./...`
     - build de `nobre.exe`, `nobred.exe`, `nobre-team.exe`
     - `nobre.exe setup`, verificação da Scheduled Task e `GET /api/health`
     - smoke test de hook + detecção de PID + reconciliador (`scripts/smoke/agent.ps1`)
     - `nobre.exe daemon restart` troca o PID; reexecutar `nobre.exe setup` não reinicia
     - `install.ps1` com pacotes locais (`NOBRE_RELEASE_DIR`), atualização para outra versão, idempotência e `nobre.exe setup --remover`

---

## Decisões arquiteturais fechadas

- **Task Scheduler de usuário** (não Windows Service) para o `nobred.exe` — sem UAC e com sessão interativa.
- **ConPTY + Job Objects** para terminais embutidos no Windows — padrão nativo moderno, sem dependências externas como WinPTY.
- **WSL2 tratado como cidadão de primeira classe** em uma fatia dedicada inicial, entregando valor imediato para quem usa WSL2 antes mesmo do ConPTY ficar pronto.
- **Seletor de pastas no Windows (`internal/api/fs.go`):** liberar navegação em múltiplos drives locais (`C:\`, `D:\`...) mantendo o bloqueio de caminhos de rede UNC (`\\...`).
- **Subsistema do `nobred.exe`:** compilar como binário console normal e lançar sem janela via Task Scheduler / `CREATE_NO_WINDOW` + `--log-file` (preservando logs no terminal ao rodar manualmente, como `--seed-demo`).
- **Status line do Claude Code no Windows nativo:** gravar `nobre.exe statusline --resumo` quando não houver comando anterior; quando houver comando anterior, embrulhar apenas se Git Bash estiver disponível (senão avisar e sugerir `--sem-statusline`).
