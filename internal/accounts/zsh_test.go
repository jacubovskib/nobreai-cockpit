package accounts

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// runZsh roda o gancho num zsh limpo e devolve a saída de script (cada
// "show" imprime o CLAUDE_CONFIG_DIR atual ou "unset").
func runZsh(t *testing.T, mapBody, script string) string {
	t.Helper()
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh ausente")
	}
	dir := t.TempDir()
	mapPath := filepath.Join(dir, "contas.map")
	if err := os.WriteFile(mapPath, []byte(mapBody), 0o600); err != nil {
		t.Fatal(err)
	}
	initPath := filepath.Join(dir, "init.zsh")
	if err := os.WriteFile(initPath, []byte(ZshInit(mapPath)), 0o600); err != nil {
		t.Fatal(err)
	}
	full := "show() { print -r -- \"${CLAUDE_CONFIG_DIR-unset}\" }\nsource " + shQuote(initPath) + "\n" + script
	cmd := exec.Command(zsh, "-f", "-c", full)
	cmd.Env = append(os.Environ(), "CLAUDE_CONFIG_DIR=")
	cmd.Env = filterEnv(cmd.Env)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("zsh: %v\n%s", err, out)
	}
	return strings.TrimSpace(string(out))
}

// filterEnv tira CLAUDE_CONFIG_DIR do ambiente herdado.
func filterEnv(env []string) []string {
	out := env[:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, EnvVar+"=") {
			out = append(out, kv)
		}
	}
	return out
}

func mkdirs(t *testing.T, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func TestShellInitEntraESai(t *testing.T) {
	w := t.TempDir()
	mkdirs(t, w+"/empresa/app", w+"/fora")
	got := runZsh(t, w+"/empresa/\t/c/empresa\n", "cd "+w+"/empresa/app; show; cd "+w+"/fora; show")
	if got != "/c/empresa\nunset" {
		t.Fatalf("got %q", got)
	}
}

func TestShellInitPrefixoParecido(t *testing.T) {
	w := t.TempDir()
	mkdirs(t, w+"/cliente", w+"/cliente-x")
	if got := runZsh(t, w+"/cliente\t/c/empresa\n", "cd "+w+"/cliente-x; show"); got != "unset" {
		t.Fatalf("got %q", got)
	}
}

func TestShellInitMaisFundoVence(t *testing.T) {
	w := t.TempDir()
	mkdirs(t, w+"/meu/app", w+"/outro")
	body := "# comentário\n" + w + "\t/c/empresa\n" + w + "/meu\t\n"
	got := runZsh(t, body, "cd "+w+"/outro; show; cd "+w+"/meu/app; show")
	if got != "/c/empresa\nunset" {
		t.Fatalf("got %q", got)
	}
}

func TestShellInitNaoMexeNoValorDoUsuario(t *testing.T) {
	w := t.TempDir()
	mkdirs(t, w+"/fora", w+"/pessoal")
	got := runZsh(t, w+"/pessoal\t\n", "export CLAUDE_CONFIG_DIR=/meu; cd "+w+"/fora; show; cd "+w+"/pessoal; show")
	if got != "/meu\n/meu" {
		t.Fatalf("got %q", got)
	}
}

func TestShellInitAoAbrirOShell(t *testing.T) {
	// No macOS o temp passa por um symlink (/var) e o zsh abre no caminho real.
	w, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mkdirs(t, w+"/empresa")
	// cd antes do source: o gancho roda uma vez ao carregar.
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh ausente")
	}
	mapPath := filepath.Join(t.TempDir(), "contas.map")
	os.WriteFile(mapPath, []byte(w+"/empresa\t~/contas/empresa\n"), 0o600)
	cmd := exec.Command(zsh, "-f", "-c", "eval \"$1\"; print -r -- $CLAUDE_CONFIG_DIR", "zsh", ZshInit(mapPath))
	cmd.Dir = w + "/empresa"
	cmd.Env = filterEnv(os.Environ())
	out, err := cmd.CombinedOutput()
	home, _ := os.UserHomeDir()
	if err != nil || strings.TrimSpace(string(out)) != home+"/contas/empresa" {
		t.Fatalf("got %q (%v)", out, err)
	}
}

func TestInstallZshrcIdempotenteERemoveSoOBloco(t *testing.T) {
	dir := t.TempDir()
	z := filepath.Join(dir, ".zshrc")
	os.WriteFile(z, []byte("export A=1"), 0o640)
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	if err := InstallZshrc(z, "/bin/nobre", now); err != nil {
		t.Fatal(err)
	}
	if err := InstallZshrc(z, "/bin/nobre", now); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(z)
	if strings.Count(string(b), zshrcBegin) != 1 || !strings.Contains(string(b), `eval "$('/bin/nobre' shell-init zsh)"`) {
		t.Fatalf("zshrc: %q", b)
	}
	if ok, _ := ZshrcStatus(z); !ok {
		t.Fatal("status")
	}
	if fi, _ := os.Stat(z); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o640 {
		t.Fatalf("perm %v", fi.Mode().Perm())
	}
	if _, err := os.Stat(z + ".nobre-20261204-100000.bak"); err != nil {
		t.Fatal("sem backup")
	}
	os.WriteFile(z, append(b, []byte("export B=2\n")...), 0o640)
	if err := RemoveZshrc(z, now); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(z)
	if string(b) != "export A=1\nexport B=2\n" {
		t.Fatalf("depois de remover: %q", b)
	}
}

func TestInstallZshrcSemArquivo(t *testing.T) {
	z := filepath.Join(t.TempDir(), ".zshrc")
	if err := InstallZshrc(z, "/bin/nobre", time.Now()); err != nil {
		t.Fatal(err)
	}
	if ok, _ := ZshrcStatus(z); !ok {
		t.Fatal("não instalou")
	}
}
