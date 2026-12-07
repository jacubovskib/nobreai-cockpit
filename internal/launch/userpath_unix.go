//go:build unix

package launch

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// probe roda o shell e devolve o PATH dele. why explica a falha ("" quando o
// shell não é consultável, o que não é erro).
func (u *UserPATH) probe() (path string, ok bool, why string) {
	switch filepath.Base(u.Shell) {
	case "bash", "zsh":
	default:
		return "", false, ""
	}
	timeout := u.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, u.Shell, "-lic", `printf '\n`+pathMarker+`%s\n' "$PATH"`)
	var out bytes.Buffer
	cmd.Stdout = &out
	// Parte do PATH de reserva, não do PATH do daemon (já mesclado pelo
	// OnChange): senão um diretório que saiu do rc nunca sairia do PATH.
	cmd.Env = append(withoutPATH(os.Environ()), "PATH="+u.Fallback)
	cmd.Stdin = nil  // /dev/null
	cmd.Stderr = nil // /dev/null: um filho do rc com o stderr herdado não segura pipe
	if home, err := os.UserHomeDir(); err == nil {
		cmd.Dir = home
	}
	// Sessão própria: o grupo inteiro morre no fim, inclusive filhos que o rc
	// deixou em segundo plano segurando o stdout.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 300 * time.Millisecond
	err := cmd.Run()
	if cmd.Process != nil {
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	// ErrWaitDelay: o shell saiu bem, mas um filho dele segurava o stdout; o
	// que ele escreveu antes de sair vale.
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return "", false, err.Error()
	}
	var last string
	for _, line := range strings.Split(out.String(), "\n") {
		if v, ok := strings.CutPrefix(line, pathMarker); ok {
			last = v
		}
	}
	last = strings.TrimSpace(last)
	if !strings.Contains(last, "/") {
		return "", false, "a saída do shell não trouxe o PATH"
	}
	return last, true, ""
}

// LookPathIn acha name nos diretórios absolutos de path (sem olhar o PATH do
// processo). Devolve o caminho sem seguir symlinks, ou "".
func LookPathIn(name, path string) string {
	for _, d := range strings.Split(path, ":") {
		if !filepath.IsAbs(d) {
			continue
		}
		p := filepath.Join(d, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode().Perm()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// LoginShell devolve o shell de login do usuário: $SHELL (o systemd do
// usuário o define) ou, sem ele, o campo do /etc/passwd. "" = não achou.
func LoginShell() string {
	if sh := os.Getenv("SHELL"); sh != "" {
		return sh
	}
	b, err := os.ReadFile("/etc/passwd")
	if err != nil {
		return ""
	}
	uid := strconv.Itoa(os.Getuid())
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Split(line, ":")
		if len(f) == 7 && f[2] == uid {
			return f[6]
		}
	}
	return ""
}
