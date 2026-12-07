# Suporte a Windows nativo e WSL2 — Plano de implementação (NAC-161)

**Goal:** fazer o NobreAI Cockpit (`nobred` e `nobre`) rodar com primeira classe no **WSL2** (ajustes cirúrgicos no binário Linux) e **nativamente no Windows** (`windows/amd64` e `windows/arm64`), cobrindo detecção de processos, PATH, hooks, ConPTY, serviço de usuário via Task Scheduler, instalador `install.ps1` e CI em `windows-latest`.

**Architecture:** o núcleo do daemon já é Go puro (`CGO_ENABLED=0`, `modernc.org/sqlite`). A entrega se divide em **4 fatias incrementais**: (0) WSL2 pronto imediatamente usando o binário Linux atual; (1) isolamento de `syscall`/`x/sys/unix` em `*_unix.go` / `*_windows.go` até `GOOS=windows go build ./...` e testes Go verdes no Windows; (2) terminais nativos via Windows ConPTY + Job Objects e adaptação do `nobre run`; (3) serviço de usuário (Task Scheduler + `nobre daemon`), `install.ps1`, empacotamento `.zip` e CI `windows-latest`.

**Tech Stack:** Go 1.26.5 (`CGO_ENABLED=0`), `golang.org/x/sys/windows`, `golang.org/x/sys/windows/registry`, Windows ConPTY + Job Objects, PowerShell 5.1+/7 (`install.ps1` e smoke test), GitHub Actions (`windows-latest`).

**Spec:** `docs/superpowers/specs/2026-12-07-suporte-windows-wsl2-design.md`

## Global Constraints

- Textos de saída, comentários e docs em pt-BR, frases curtas.
- Nenhuma regressão em Linux e macOS (`go test ./...` e workflows existentes seguem verdes).
- `CGO_ENABLED=0` obrigatório em todos os alvos (`darwin/*`, `linux/*`, `windows/*`).
- Nenhum passo de instalação ou serviço exige permissão de Administrador (UAC).
- Testes unitários de componentes Windows devem rodar no `windows-latest` e, sempre que possível, ter lógica pura testável em Linux/macOS também (ex.: parsing de PATH `;`, quoting de hooks, detecção WSL2 com injeção de env/proc).
- Em `cmd/nobred/main.go`, `nobred` continua ouvindo apenas em loopback (`127.0.0.1:7420` ou `NOBRE_ADDR`).

## Review Focus

1. **WSL2 sem WSLg e sem systemd:** `nobre setup` não falha por falta de `DISPLAY`; sem systemd, explica exatamente como ativar `[boot]\nsystemd=true` no `/etc/wsl.conf`.
2. **WSL2 `nobre ui` e "Continuar":** abrem respectivamente o navegador do Windows e uma aba do Windows Terminal (`wt.exe`) apontando para a distro WSL correta.
3. **Cross-compile limpo:** `CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./cmd/nobre ./cmd/nobred ./cmd/nobre-team` (e `arm64`) passa sem erros.
4. **Caminhos com espaço e `.exe`:** hooks de Claude, `agy` e Kiro em `C:\Users\Nome Sobrenome\AppData\Local\nobreai-cockpit\bin\nobre.exe` instalam, passam na checagem de saúde (`Detect`/`Health`) e são removidos sem deixar sobras.
5. **ConPTY + Job Object:** encerrar terminal (`Kill`/`Close`) mata a árvore inteira de subprocessos no Windows sem deixar processos órfãos.
6. **Troca de `.exe` em uso:** `install.ps1` rodando sobre instalação ativa para o `nobred.exe` (salvando snapshot dos terminais), substitui os `.exe`, reinicia a tarefa agendada e valida `/api/health`.
7. **Uso misto WSL2 + Windows:** documentação clara sobre porta `127.0.0.1:7420` e uso de `NOBRE_ADDR` separado caso ambos rodem juntos.

---

## Fatia 0 — WSL2 de primeira classe (Linux dentro do Windows)

### Task 1: Detecção de WSL2, `nobre setup`, `nobre ui` e `launch` com `wt.exe`

**Files:**
- Create: `internal/launch/wsl.go`, `internal/launch/wsl_test.go`
- Modify: `internal/launch/launch.go`, `internal/launch/launch_test.go`
- Modify: `cmd/nobre/main.go` (`openURL`)
- Modify: `cmd/nobre/setup.go` (`setupService`), `cmd/nobre/setup_test.go`
- Modify: `install.sh`, `Makefile` (`check`)

**Interfaces:**
- Produces: `launch.IsWSL() bool` (e `isWSL(getenv, procVersion)` injetável para testes) + `launch.WSLDistro() string`.
- Produces: em `launch.resolveBinaryOn`, no Linux em WSL2 quando `x-terminal-emulator` não existe, tenta `wt.exe`; em `TerminalArgvWith`, `base == "wt.exe"` grava script temporário (`writeScript`) e monta `[]string{bin, "-w", "0", "nt", "--", "wsl.exe", "-d", distro, "--", "/bin/sh", f}` (ou sem `-d` se `distro == ""`).
- Produces: `openURL` no WSL2 tenta `wslview`, depois `cmd.exe /c start "" <url>`, depois `powershell.exe -NoProfile -Command Start-Process <url>`, antes de cair para `xdg-open`.
- Produces: `setupService` no WSL2 só passa ao `systemctl --user import-environment` as variáveis de `sessionEnvVars` que existam no ambiente (pula se nenhuma estiver definida); se `systemctl --user` falhar, imprime instrução de `/etc/wsl.conf` (`[boot]\nsystemd=true` + `wsl --shutdown`).

**Verification:**
- [ ] Testes unitários para `isWSL`, `TerminalArgvWith` com `wt.exe`, `openURL` com mock e `setupService` em modo WSL2 (com e sem `DISPLAY`, com e sem `systemctl`).
- [ ] `go test ./internal/launch/... ./cmd/nobre/...` verde.
- [ ] Validação manual em ambiente WSL2 (ou teste automatizado de `install.sh` + `make check`).

---

## Fatia 1 — Compilação e núcleo 100% nativos no Windows

### Task 2: Diretórios padrão (`internal/paths`) e SQLite DSN no Windows

**Files:**
- Create: `internal/paths/paths.go`, `internal/paths/paths_test.go`
- Modify: `internal/store/store.go`, `internal/store/store_test.go`
- Modify: `internal/accounts/mapfile.go`, `internal/teamsync/config.go`, `internal/knowledge/creds.go`
- Modify: `internal/api/fs.go`, `internal/api/fs_test.go`

**Interfaces:**
- Produces: `paths.DataDir(file string) string` (`$XDG_DATA_HOME`, senão `%LOCALAPPDATA%\nobreai-cockpit` no Windows / `~/.local/share/nobreai-cockpit` no Unix) e `paths.ConfigDir(file string) string` (`$XDG_CONFIG_HOME`, senão `%APPDATA%\nobreai-cockpit` no Windows / `~/.config/nobreai-cockpit` no Unix).
- Produces: `store.sqliteDSN(path string) string` que monta URI `file:` válida tanto para `/home/...` quanto para `C:\Users\...` (`filepath.ToSlash` + escape adequado).
- Produces: `api/fs.go` com `within` case-insensitive no Windows e decisão aplicada para navegação de drives locais (sem permitir caminhos UNC `\\...`).

**Verification:**
- [ ] Testes unitários de `paths`, `sqliteDSN` e `fs.go` com caminhos Windows simulados + execução real em `windows-latest`.

### Task 3: Detecção de processos e liveness via Win32 (`internal/proc`)

**Files:**
- Create: `internal/proc/native_windows.go`, `internal/proc/native_windows_test.go`
- Modify: `internal/proc/native.go`, `internal/proc/ancestry.go`, `internal/proc/native_test.go`

**Interfaces:**
- Produces: `init()` em `native_windows.go` registrando `native = &nativeOps{names: winNames, parent: winParent, alive: winAlive}` usando `golang.org/x/sys/windows` (`OpenProcess` + `GetExitCodeProcess`, `CreateToolhelp32Snapshot` + `Process32First/Next`, `QueryFullProcessImageName`).
- Produces: normalização de nomes em `baseNames`/`HasName` removendo `.exe` (case-insensitive) no Windows para que `claude.exe`, `agy.exe` e `kiro-cli.exe` casem com `registry.ProcessNames()`.

**Verification:**
- [ ] `GOOS=windows go build ./internal/proc/...` verde.
- [ ] `TestRealAgentChain` em [internal/client/agentpid_test.go](file:///home/nobre/workspace/nobretech/nobreai-cockpit/internal/client/agentpid_test.go) adaptado para rodar também no Windows.

### Task 4: Isolamento de `syscall` em disco, knowledge runner, contas, statusline e `nobre-team`

**Files:**
- Modify: `internal/resources/disk.go` → Create: `internal/resources/disk_unix.go`, `internal/resources/disk_windows.go`
- Modify: `internal/knowledge/runner.go` → Create: `internal/knowledge/runner_unix.go`, `internal/knowledge/runner_windows.go` (Job Object com `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`)
- Modify: `internal/api/accounts.go` → Create: `internal/api/accounts_unix.go`, `internal/api/accounts_windows.go`
- Modify: `cmd/nobre/statusline.go` → Create: `cmd/nobre/statusline_unix.go`, `cmd/nobre/statusline_windows.go`
- Modify: `cmd/nobre-team/main.go` → Create: `cmd/nobre-team/owner_unix.go`, `cmd/nobre-team/owner_windows.go` (isolando `*syscall.Stat_t` da linha 361)

**Verification:**
- [ ] `GOOS=windows go build ./internal/resources/... ./internal/knowledge/... ./internal/api/... ./cmd/nobre-team/...` verde.
- [ ] Testes de cancelamento do `ExecRunner` encerrando subprocessos filhos no Windows.

### Task 5: `UserPATH` via Registro e `launch` para Windows Terminal / PowerShell

**Files:**
- Modify: `internal/launch/userpath.go` → Create: `internal/launch/userpath_unix.go`, `internal/launch/userpath_windows.go`
- Modify: `internal/launch/launch.go` → Create: `internal/launch/launch_unix.go`, `internal/launch/launch_windows.go`
- Update: `internal/launch/userpath_test.go`, `internal/launch/launch_test.go`

**Interfaces:**
- Produces: `PathWithDir`, `mergePATH` e `LookPathIn` usando `os.PathListSeparator` (`;` no Windows) e `PATHEXT` no Windows (sem depender de `Perm()&0o111`).
- Produces: `UserPATH.probe()` no Windows lendo `HKCU\Environment\Path` e `HKLM\SYSTEM\CurrentControlSet\Control\Session Manager\Environment\Path` com expansão de variáveis (`ExpandEnvironmentStrings`).
- Produces: `Exec.Start` no Windows com `CREATE_NEW_PROCESS_GROUP | DETACHED_PROCESS`; `TerminalArgvWith` suportando `wt.exe`, `pwsh.exe`, `powershell.exe`, `cmd.exe` via `.ps1` temporário auto-deletável.

**Verification:**
- [ ] `GOOS=windows go build ./internal/launch/...` verde.
- [ ] Testes unitários cobrindo `mergePATH`, `LookPathIn` com `.exe`/`.cmd` e `TerminalArgvWith` para `wt.exe` e `pwsh.exe`.

### Task 6: Adaptadores (`claude`, `agy`, `kiro`) — `.exe`, separadores e quoting de hooks

**Files:**
- Create: `internal/adapter/binutil.go`, `internal/adapter/binutil_test.go` (helpers compartilhados: `ExeName`, `IsExecutableFile`, `BinaryExists`, `QuoteCommandBin`, `UnquoteCommandBin`)
- Modify: `internal/adapter/claude/detect.go`, `internal/adapter/claude/install.go`, `internal/adapter/claude/statusline.go`, `internal/adapter/claude/uninstall.go`
- Modify: `internal/adapter/agy/detect.go`, `internal/adapter/agy/install.go`
- Modify: `internal/adapter/kiro/detect.go`, `internal/adapter/kiro/install.go`

**Interfaces:**
- Produces: busca de `nobre(.exe)`, `claude(.exe)`, `agy(.exe)`, `kiro-cli(.exe)` sem checar bit `0o111` no Windows.
- Produces: `isOurs` e `BinaryExists` aceitando `\` e `/`, `.exe` e aspas duplas em caminhos com espaços.
- Produces: `QuoteCommandBin` usando aspas duplas no Windows (compatível com `cmd.exe`, PowerShell e Git Bash) e aspas simples no Unix.
- Produces: `statusline` no Windows usando `--resumo` por padrão sem original, e verificando disponibilidade de shell POSIX ao embrulhar comando existente.

**Verification:**
- [ ] Testes de round-trip (`Install` → `Detect` → `Health` → `Uninstall`) nos 3 adaptadores com caminhos estilo `C:\Users\Joao Silva\AppData\Local\nobreai-cockpit\bin\nobre.exe`.

---

## Fatia 2 — Terminais nativos no Windows (ConPTY + `nobre run`)

### Task 7: Backend ConPTY + Job Object em `internal/pty`

**Files:**
- Modify: `internal/pty/manager.go` (extrai chamadas de SO para a interface `ptyProc`)
- Create: `internal/pty/backend_unix.go` (`//go:build unix`)
- Create: `internal/pty/backend_windows.go` (`//go:build windows` — ConPTY + Job Object)
- Create: `internal/pty/manager_windows_test.go` (`//go:build windows`)
- Modify: `internal/pty/manager_test.go`, `internal/pty/input_test.go` (build tag `//go:build unix` nos testes com `/bin/sh` + testes equivalentes em Windows usando `cmd.exe`/`powershell.exe`)

**Interfaces:**
- Produces: `startPTY(spec StartSpec) (ptyProc, error)` com métodos `Read`, `Write` (com suporte a timeout), `Resize(cols, rows)`, `Kill(grace)`, `Wait() (exitCode int)`, `Close()`, `PID() int`.
- Produces: encerramento garantido de árvore de processos via `AssignProcessToJobObject` + `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`.

**Verification:**
- [ ] `GOOS=windows go build ./cmd/nobred` verde (primeiro build completo do `nobred.exe`!).
- [ ] `go test ./internal/pty/...` passando em Linux, macOS e `windows-latest` (incluindo start, output, input/submit, resize, kill de subprocessos filhos e `Manager.Close()`).

### Task 8: `nobre run` no Windows (`cmd/nobre/run.go`)

**Files:**
- Modify: `cmd/nobre/run.go`
- Create: `cmd/nobre/run_unix.go` (`//go:build unix`)
- Create: `cmd/nobre/run_windows.go` (`//go:build windows`)
- Modify: `cmd/nobre/run_test.go` (isolar testes de sinais POSIX)

**Interfaces:**
- Produces: `defaultRunDeps()` no Windows com:
  - VT processing habilitado no console (`ENABLE_VIRTUAL_TERMINAL_PROCESSING` / `ENABLE_VIRTUAL_TERMINAL_INPUT`) + `term.MakeRaw`/`Restore`.
  - `winch` via polling leve de `term.GetSize` (200 ms) enquanto conectado.
  - `signals` ouvindo `os.Interrupt`.
  - `exec` via `exec.Command` herdando `os.Stdin`/`os.Stdout`/`os.Stderr` (sem `syscall.Exec`).

**Verification:**
- [ ] `GOOS=windows go build ./cmd/nobre` verde (ambos `nobre.exe` e `nobred.exe` compilam!).
- [ ] Teste em `windows-latest` de `nobre run` conectado ao `nobred.exe` e em modo fallback sem daemon.

---

## Fatia 3 — Serviço Windows, `nobre setup`, `install.ps1` e CI

### Task 9: `--log-file`, shutdown gracioso local e `nobre daemon`

**Files:**
- Modify: `cmd/nobred/main.go` (flag `--log-file`, shutdown gracioso via evento Windows / endpoint local protegido)
- Create: `cmd/nobred/shutdown_unix.go`, `cmd/nobred/shutdown_windows.go`
- Create: `cmd/nobre/daemon.go`, `cmd/nobre/daemon_test.go` (`nobre daemon status|start|stop|restart` em Linux, macOS e Windows)
- Modify: `cmd/nobre/main.go` (registrar `daemon` no `usage` e `switch`; `openURL` no Windows)

**Interfaces:**
- Produces: `nobred --log-file <caminho>` grava logs em arquivo (criando pasta pai).
- Produces: `nobre daemon stop` sinaliza parada limpa do `nobred` (salvando snapshot de terminais e liberando o `.exe` no Windows) e aguarda o processo sair com timeout.

**Verification:**
- [ ] Teste automatizado subindo `nobred`, chamando `nobre daemon stop`, confirmando exit 0 e liberação do arquivo binário no Windows.

### Task 10: Serviço de usuário Windows (Task Scheduler) no `nobre setup`

**Files:**
- Create: `cmd/nobre/windows_service.go`, `cmd/nobre/windows_service_test.go`
- Modify: `cmd/nobre/setup.go` (`defaultSetupDeps` achando `nobred.exe`, `setupService`/`removeService` despachando `GOOS == "windows"`, `unitPATH` usando `os.PathListSeparator`)

**Interfaces:**
- Produces: `setupWindowsService` gravando XML de tarefa `\NobreAICockpit\nobred` (gatilho `LogonTrigger` do usuário atual, `RestartOnFailure`, `ExecutionTimeLimit=PT0S`, `DisallowStartIfOnBatteries=false`, `--log-file %LOCALAPPDATA%\nobreai-cockpit\logs\nobred.log`), registrando com `schtasks /Create /TN ... /XML ... /F` e iniciando com `schtasks /Run` se ainda não estiver rodando.
- Produces: `removeWindowsService` parando o daemon de forma limpa (`nobre daemon stop` + `schtasks /End`) e removendo a tarefa com `schtasks /Delete /TN ... /F`.
- Produces: idempotência igual ao `launchd.go` (reexecutar `nobre setup` sem mudança de definição não reinicia o daemon).

**Verification:**
- [ ] Testes unitários do XML gerado, dry-run, idempotência e remoção.
- [ ] Teste real no CI `windows-latest`: `nobre setup`, `nobre daemon status`, `nobre daemon restart` (muda PID), reexecução de `nobre setup` (mantém PID) e `nobre setup --remover`.

### Task 11: `install.ps1`, empacotamento `.zip` e CI `windows.yml`

**Files:**
- Create: `install.ps1`
- Create: `scripts/smoke/agent.ps1`
- Create: `.github/workflows/windows.yml`
- Modify: `Makefile` (`DIST_TARGETS` + empacotamento `.zip` para `windows/amd64` e `windows/arm64` no `dist`)
- Modify: `.github/workflows/release.yml` (anexar `dist/*.zip` junto com `dist/*.tar.gz` e `dist/checksums.txt`)
- Modify: `README.md`, `docs/manual.md` (seção Windows nativo, WSL2 e aviso sobre uso misto / `NOBRE_ADDR`)

**Interfaces:**
- Produces: `dist/nobreai-cockpit_<versão>_windows_amd64.zip` e `dist/nobreai-cockpit_<versão>_windows_arm64.zip` com `nobre.exe`, `nobred.exe` e `nobre-team.exe` na raiz do `.zip`, com hashes no `checksums.txt`.
- Produces: `install.ps1` instalando em `%LOCALAPPDATA%\nobreai-cockpit\bin`, validando SHA-256, parando `nobred.exe` antes de atualizar, adicionando ao `Path` do usuário, rodando `nobre.exe setup` e conferindo `/api/health`.
- Produces: `.github/workflows/windows.yml` espelhando `.github/workflows/macos.yml` em `windows-latest`.

**Verification:**
- [ ] `make dist VERSION=v0.0.0-ci` gera os 6 pacotes (`darwin/*`, `linux/*`, `windows/*`) + `checksums.txt`.
- [ ] Workflow `.github/workflows/windows.yml` 100% verde no GitHub Actions (`windows-latest`), incluindo `install.ps1` com `NOBRE_RELEASE_DIR`, atualização de versão e `--remover`.
