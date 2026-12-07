// Package launch inicia processos de agente fora do daemon (handoff pela UI).
package launch

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

// Launcher inicia um processo e o solta do daemon.
type Launcher interface {
	Start(argv []string) error
}

// Spec descreve o processo a iniciar.
type Spec struct {
	Argv []string
}

// Exec inicia o processo com exec.Command, em uma sessão própria (Setsid), e
// o solta: o daemon não espera pelo término nem herda seus sinais.
type Exec struct {
	// ShowEnv devolve a saída de `systemctl --user show-environment` (nil =
	// roda o systemctl de verdade). Injetável em testes.
	ShowEnv func() ([]byte, error)
}

// graphicalVars são as variáveis que o terminal precisa para abrir janela.
var graphicalVars = []string{"DISPLAY", "WAYLAND_DISPLAY", "XAUTHORITY", "DBUS_SESSION_BUS_ADDRESS"}

// withGraphicalEnv completa env com as variáveis gráficas que faltam, lidas
// de show-environment (o daemon do systemd pode ter subido antes do login
// gráfico). Falha ao consultar deixa env como está.
func withGraphicalEnv(env []string, show func() ([]byte, error)) []string {
	have := map[string]bool{}
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok && v != "" {
			have[k] = true
		}
	}
	missing := false
	for _, k := range graphicalVars {
		if !have[k] {
			missing = true
		}
	}
	if !missing {
		return env
	}
	if show == nil {
		show = func() ([]byte, error) { return exec.Command("systemctl", "--user", "show-environment").Output() }
	}
	out, err := show()
	if err != nil {
		return env
	}
	for _, line := range strings.Split(string(out), "\n") {
		k, v, ok := strings.Cut(line, "=")
		if !ok || v == "" || have[k] {
			continue
		}
		for _, g := range graphicalVars {
			if k == g {
				env = append(env, k+"="+v)
				have[k] = true
			}
		}
	}
	return env
}

var _ Launcher = Exec{}

// Start executa argv sem esperar. O término é recolhido em segundo plano
// para não deixar zumbi.
func (e Exec) Start(argv []string) error {
	if len(argv) == 0 {
		return fmt.Errorf("comando vazio")
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = os.Environ()
	if runtime.GOOS == "linux" { // o ambiente gráfico do systemd só existe no Linux
		cmd.Env = withGraphicalEnv(cmd.Env, e.ShowEnv)
	}
	detachLaunchCmd(cmd)
	if filepath.Base(argv[0]) == "osascript" {
		return startOsascript(cmd)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		if err := cmd.Wait(); err != nil {
			log.Printf("launch: %s terminou com erro: %v", argv[0], err)
		}
	}()
	return nil
}

// osascriptWait é quanto o Start espera o osascript responder: ele sai logo
// depois de abrir a janela, e com erro quando o macOS nega ao nobred o
// controle do Terminal (Automação). Enquanto o pedido de permissão está na
// tela ele não sai; passado o prazo, o Start conta como aberto.
var osascriptWait = 5 * time.Second

func startOsascript(cmd *exec.Cmd) error {
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("o Terminal não abriu (%v: %s). No macOS, permita que o nobred controle o Terminal em Ajustes do Sistema → Privacidade e Segurança → Automação",
				err, strings.TrimSpace(stderr.String()))
		}
		return nil
	case <-time.After(osascriptWait):
		go func() {
			if err := <-done; err != nil {
				log.Printf("launch: osascript terminou com erro: %v: %s", err, strings.TrimSpace(stderr.String()))
			}
		}()
		return nil
	}
}

// writeScript grava script num arquivo temporário (0600) que se apaga ao
// rodar, e devolve o caminho.
func writeScript(script string) (string, error) {
	f, err := os.CreateTemp("", "nobre-continuar-*.sh")
	if err != nil {
		return "", err
	}
	_, werr := f.WriteString("rm -f \"$0\"\n" + script + "\n")
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		os.Remove(f.Name())
		return "", werr
	}
	return f.Name(), nil
}

// writeScriptPS1 grava um script PowerShell temporário (.ps1) que se apaga ao
// rodar e devolve o caminho.
func writeScriptPS1(script string) (string, error) {
	f, err := os.CreateTemp("", "nobre-continuar-*.ps1")
	if err != nil {
		return "", err
	}
	// O BOM faz o Windows PowerShell 5.1 ler o script como UTF-8 (acentos do prompt).
	body := "\ufeffRemove-Item -LiteralPath $PSCommandPath -Force -ErrorAction SilentlyContinue\r\n" + script + "\r\n"
	_, werr := f.WriteString(body)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		os.Remove(f.Name())
		return "", werr
	}
	return f.Name(), nil
}

// quotePS protege s para o PowerShell com aspas simples (duplicando '').
func quotePS(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// scriptPS1 monta o script PowerShell que atualiza o PATH, entra em dir,
// define as variáveis e roda o agente, pausando se sair com código diferente de 0.
func scriptPS1(path, dir string, env map[string]string, agentArgv []string) string {
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var lines []string
	if path != "" {
		lines = append(lines, "$env:PATH = "+quotePS(path))
	}
	lines = append(lines, "Set-Location -LiteralPath "+quotePS(dir))
	// "env -u NOME" (accounts.UnsetPrefix) não existe no Windows: a variável
	// sai pelo próprio PowerShell.
	for len(agentArgv) >= 3 && agentArgv[0] == "env" && agentArgv[1] == "-u" {
		lines = append(lines, "Remove-Item -LiteralPath "+quotePS("Env:"+agentArgv[2])+" -ErrorAction SilentlyContinue")
		agentArgv = agentArgv[3:]
	}
	for _, k := range keys {
		lines = append(lines, "$env:"+k+" = "+quotePS(env[k]))
	}
	if len(agentArgv) > 0 {
		parts := make([]string, 0, len(agentArgv))
		for _, a := range agentArgv {
			parts = append(parts, quotePS(a))
		}
		lines = append(lines, "& "+strings.Join(parts, " "))
	}
	lines = append(lines, `if ($LASTEXITCODE -ne 0) { Write-Host "NobreAI Cockpit: o agente saiu com código $LASTEXITCODE (Enter fecha)"; Read-Host | Out-Null }`)
	return strings.Join(lines, "\r\n")
}

// quote protege s para o shell com aspas simples.
func quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Resolver resolve o comando do terminal para o caminho real do binário.
type Resolver func(name string) (string, error)

// ResolveBinary acha name no PATH e segue os symlinks (x-terminal-emulator →
// /usr/bin/terminator, por exemplo). No macOS, sem x-terminal-emulator (o
// terminal padrão da Configuração), resolve o osascript (Terminal.app); no
// WSL2, resolve o wt.exe (Windows Terminal via interop).
func ResolveBinary(name string) (string, error) {
	return resolveBinaryEnv(runtime.GOOS, IsWSL(), name)
}

func resolveBinaryOn(goos, name string) (string, error) {
	return resolveBinaryEnv(goos, false, name)
}

func resolveBinaryEnv(goos string, wsl bool, name string) (string, error) {
	p, err := exec.LookPath(name)
	if err != nil && name == "x-terminal-emulator" {
		switch {
		case goos == "darwin":
			p, err = exec.LookPath("osascript")
		case goos == "linux" && wsl:
			p, err = exec.LookPath("wt.exe")
		case goos == "windows":
			for _, cand := range []string{"wt.exe", "pwsh.exe", "powershell.exe", "cmd.exe"} {
				if p, err = exec.LookPath(cand); err == nil {
					break
				}
			}
		}
	}
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(p); err == nil {
		p = real
	}
	return p, nil
}

// PathWithDir põe dir no começo de path (lista separada por ":" no Unix ou ";"
// no Windows), se ainda não estiver nela.
func PathWithDir(path, dir string) string {
	return pathWithDirOn(runtime.GOOS, path, dir)
}

func pathWithDirOn(goos, path, dir string) string {
	if dir == "" {
		return path
	}
	if path == "" {
		return dir
	}
	sep := ":"
	if goos == "windows" {
		sep = ";"
	}
	for _, d := range strings.Split(path, sep) {
		if goos == "windows" {
			if strings.EqualFold(strings.TrimRight(d, `\/`), strings.TrimRight(dir, `\/`)) {
				return path
			}
		} else if d == dir {
			return path
		}
	}
	return dir + sep + path
}

// Script monta o comando de shell que roda o agente: exporta path (se não
// vazio; a janela reaproveitada do terminator tem o PATH da instância já
// aberta), entra em dir, define as variáveis e roda o agente (sem exec, para
// a janela avisar quando ele sai com erro, ou quando o cd falha, e esperar
// Enter antes de fechar).
func Script(path, dir string, env map[string]string, agentArgv []string) string {
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	if path != "" {
		parts = append(parts, "export PATH="+quote(path)+";")
	}
	parts = append(parts, "cd "+quote(dir)+" &&")
	for _, k := range keys {
		parts = append(parts, k+"="+quote(env[k]))
	}
	for _, a := range agentArgv {
		parts = append(parts, quote(a))
	}
	return strings.Join(parts, " ") + `; s=$?; if [ $s -ne 0 ]; then printf '%s\n' "NobreAI Cockpit: o agente saiu com código $s (Enter fecha)"; read -r _; fi`
}

// TerminalArgv monta o argv que abre o agente num terminal (ResolveBinary).
func TerminalArgv(terminalCmd []string, path, dir string, env map[string]string, agentArgv []string) []string {
	return TerminalArgvWith(ResolveBinary, terminalCmd, path, dir, env, agentArgv)
}

// appleScriptString devolve s como literal de string do AppleScript.
func appleScriptString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// TerminalArgvWith resolve terminalCmd[0] e, pelo nome do binário, usa o
// formato de execução de comando do terminal: terminator aceita -e com uma
// string (rodada por $SHELL -c, também na partida a frio); gnome-terminal usa
// "-- sh -c" (o wrapper da Debian usa -e); xfce4-terminal usa "-x sh -c";
// konsole, xterm, alacritty e kitty usam "-e sh -c"; osascript (macOS) abre o
// Terminal.app com "do script". Desconhecido: terminalCmd + o script como último argumento.
// PATH, diretório e variáveis vão dentro do script porque o terminator e o
// gnome-terminal reaproveitam uma instância aberta via DBus e descartam o
// cwd e o env de quem chamou.
func TerminalArgvWith(resolve Resolver, terminalCmd []string, path, dir string, env map[string]string, agentArgv []string) []string {
	return terminalArgvOn(runtime.GOOS, resolve, terminalCmd, path, dir, env, agentArgv)
}

func terminalArgvOn(goos string, resolve Resolver, terminalCmd []string, path, dir string, env map[string]string, agentArgv []string) []string {
	script := Script(path, dir, env, agentArgv)
	if len(terminalCmd) > 0 {
		if bin, err := resolve(terminalCmd[0]); err == nil {
			base := baseNameAny(bin)
			low := strings.ToLower(base)
			switch {
			case base == "terminator":
				// O terminator roda a string com $SHELL -c; o sh -c explícito
				// é seguro com shells de login POSIX (bash/zsh/dash). Shells
				// fish/csh não são suportados no piloto.
				return []string{bin, "-e", "/bin/sh -c " + quote(script)}
			case base == "gnome-terminal.wrapper":
				// Shim Perl da Debian, estilo xterm: descarta "--".
				return []string{bin, "-e", "/bin/sh", "-c", script}
			case base == "xfce4-terminal":
				// O -e do xfce4-terminal recebe UMA string; -x recebe argv.
				return []string{bin, "-x", "/bin/sh", "-c", script}
			case strings.HasPrefix(base, "gnome-terminal"):
				return []string{bin, "--", "/bin/sh", "-c", script}
			case base == "konsole", base == "xterm", base == "alacritty", base == "kitty":
				return []string{bin, "-e", "/bin/sh", "-c", script}
			case low == "wt.exe" && goos == "windows":
				ps := scriptPS1(path, dir, env, agentArgv)
				shell := "powershell.exe"
				if _, err := resolve("pwsh.exe"); err == nil {
					shell = "pwsh.exe"
				}
				if f, err := writeScriptPS1(ps); err == nil {
					return []string{bin, "-w", "0", "nt", "--", shell, "-NoLogo", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", f}
				}
				return []string{bin, "-w", "0", "nt", "--", shell, "-NoLogo", "-NoProfile", "-Command", ps}
			case low == "pwsh.exe", low == "powershell.exe":
				ps := scriptPS1(path, dir, env, agentArgv)
				if f, err := writeScriptPS1(ps); err == nil {
					return []string{bin, "-NoLogo", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", f}
				}
				return []string{bin, "-NoLogo", "-NoProfile", "-Command", ps}
			case low == "cmd.exe":
				ps := scriptPS1(path, dir, env, agentArgv)
				if f, err := writeScriptPS1(ps); err == nil {
					return []string{bin, "/c", "powershell.exe", "-NoLogo", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", f}
				}
				return []string{bin, "/c", "powershell.exe", "-NoLogo", "-NoProfile", "-Command", ps}
			case low == "wt.exe":
				// WSL2 via interop: abre nova aba no Windows Terminal rodando
				// /bin/sh dentro da distro atual. O script vai num arquivo
				// temporário para evitar problemas de escape do wt.exe/wsl.exe.
				args := []string{bin, "-w", "0", "nt", "--", "wsl.exe"}
				if distro := WSLDistro(); distro != "" {
					args = append(args, "-d", distro)
				}
				if f, err := writeScript(script); err == nil {
					return append(args, "--", "/bin/sh", f)
				}
				return append(args, "--", "/bin/sh", "-c", script)
			case base == "osascript":
				// macOS: o "do script" do Terminal.app DIGITA o texto no shell
				// interativo da janela nova (zsh, bash ou fish). O script vai
				// num arquivo e só um comando curto é digitado: o pacote de
				// retomada tem quebras de linha, tabs e vários KB. Na primeira
				// vez o macOS pede para o nobred controlar o Terminal.
				cmd := "/bin/sh -c " + quote(script)
				if f, err := writeScript(script); err == nil {
					cmd = "exec /bin/sh " + quote(f)
				}
				return []string{bin,
					"-e", `tell application "Terminal"`,
					"-e", "do script " + appleScriptString(cmd),
					"-e", "activate",
					"-e", "end tell"}
			}
		}
	}
	return append(append([]string{}, terminalCmd...), script)
}

func baseNameAny(p string) string {
	p = strings.TrimRight(p, `/\`)
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		return p[i+1:]
	}
	return p
}
