package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"github.com/nobretech/nobreai-cockpit/internal/agents"
	"github.com/nobretech/nobreai-cockpit/internal/pty"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

// fakeClaudeAuth responde `auth status --json` (logada só na pasta com o arquivo
// LOGADA, ou na padrão sem a variável) e `auth login` (cria LOGADA e imprime a
// pasta).
const fakeClaudeAuth = `#!/bin/sh
if [ "$1 $2" = "auth status" ]; then
  if [ -z "$CLAUDE_CONFIG_DIR" ] || [ -f "$CLAUDE_CONFIG_DIR/LOGADA" ]; then
    echo '{"loggedIn":true,"email":"eu@x.com","orgName":"Org","subscriptionType":"max","orgId":"segredo","authMethod":"claude.ai"}'
  else
    echo '{"loggedIn":false,"authMethod":"none"}'; exit 1
  fi
  exit 0
fi
if [ "$1 $2" = "auth login" ]; then
  touch "$CLAUDE_CONFIG_DIR/LOGADA"; echo "LOGIN [$CLAUDE_CONFIG_DIR] $3"; exit 0
fi
echo "C=[${CLAUDE_CONFIG_DIR-unset}]"
`

type acctEnv struct {
	*termEnv
	home, mapPath string
	installed     []string
}

func newAcctEnv(t *testing.T) *acctEnv {
	t.Helper()
	statusMu.Lock()
	statusCache = map[string]statusEntry{}
	statusMu.Unlock()
	bin := writeScript(t, fakeClaudeAuth)
	home := t.TempDir()
	e := &acctEnv{home: home, mapPath: filepath.Join(t.TempDir(), "contas.map")}
	st, err := store.Open(t.TempDir() + "/cockpit.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	hub := NewHub()
	t.Cleanup(hub.Close)
	dir := t.TempDir() // antes do Cleanup do mgr (ver termEnv.dir)
	mgr := pty.NewManager(pty.Options{})
	t.Cleanup(mgr.Close)
	srv := httptest.NewServer(New(st, Deps{Hub: hub, Terminals: mgr, Home: home, AccountMap: e.mapPath,
		Agents:         agents.New(&binAdapter{bin: bin}),
		NobreBinary:    func() string { return "/opt/nobre" },
		InstallAccount: func(dir string) error { e.installed = append(e.installed, dir); return nil },
	}))
	t.Cleanup(srv.Close)
	e.termEnv = &termEnv{srv: srv, mgr: mgr, hub: hub, st: st, dir: dir}
	return e
}

func (e *acctEnv) do(t *testing.T, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, rd)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out := map[string]any{}
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func (e *acctEnv) termOut(t *testing.T, id string) string {
	t.Helper()
	tm := mustTerm(t, e.termEnv, id)
	select {
	case <-tm.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("terminal não terminou")
	}
	snap, _, cancel := tm.Subscribe()
	cancel()
	return plain(string(snap))
}

func TestPostAccountPrimeiraExigeNomeDaPadrao(t *testing.T) {
	e := newAcctEnv(t)
	if code, out := e.do(t, "POST", "/api/accounts", map[string]any{"name": "empresa"}); code != http.StatusBadRequest {
		t.Fatalf("code %d %v", code, out)
	}
	if _, err := os.Stat(e.mapPath); err == nil {
		t.Fatal("mapa gravado sem cadastro")
	}
}

func TestPostAccountCriaPastaInstalaEAbreLogin(t *testing.T) {
	e := newAcctEnv(t)
	code, out := e.do(t, "POST", "/api/accounts", map[string]any{"name": "empresa", "default_name": "pessoal"})
	if code != http.StatusCreated {
		t.Fatalf("code %d %v", code, out)
	}
	dir := filepath.Join(e.home, ".nobre", "contas", "empresa")
	if fi, err := os.Stat(dir); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o700) {
		t.Fatalf("pasta: %v %v", fi, err)
	}
	if len(e.installed) != 1 || e.installed[0] != dir {
		t.Fatalf("install %v", e.installed)
	}
	id, _ := out["login_terminal_id"].(string)
	if id == "" {
		t.Fatalf("sem terminal de login: %v", out)
	}
	if got := e.termOut(t, id); !strings.Contains(got, "LOGIN ["+dir+"] --claudeai") {
		t.Fatalf("login: %q", got)
	}
	// Depois do login, a lista mostra logada e só os quatro campos.
	_, list := e.do(t, "GET", "/api/accounts?fresh=1", nil)
	accs := list["accounts"].([]any)
	if len(accs) != 2 {
		t.Fatalf("contas %v", accs)
	}
	emp := accs[1].(map[string]any)
	st := emp["status"].(map[string]any)
	if emp["name"] != "empresa" || st["logged_in"] != true || st["email"] != "eu@x.com" {
		t.Fatalf("empresa %v", emp)
	}
	if _, ok := st["orgId"]; ok || len(st) != 4 {
		t.Fatalf("campos demais: %v", st)
	}
	if def := accs[0].(map[string]any); def["name"] != "pessoal" || def["default"] != true {
		t.Fatalf("padrão %v", def)
	}
	if b, _ := os.ReadFile(e.mapPath); !strings.HasPrefix(string(b), "# Gerado pelo NobreAI Cockpit") {
		t.Fatalf("mapa: %q", b)
	}
}

func TestPostAccountCopiaSelecao(t *testing.T) {
	e := newAcctEnv(t)
	os.MkdirAll(filepath.Join(e.home, ".claude", "skills", "a"), 0o700)
	os.MkdirAll(filepath.Join(e.home, ".claude", "skills", "b"), 0o700)
	os.WriteFile(filepath.Join(e.home, ".claude", ".credentials.json"), []byte("x"), 0o600)
	code, out := e.do(t, "POST", "/api/accounts", map[string]any{"name": "empresa", "default_name": "pessoal",
		"copy_from": "pessoal", "selection": map[string]any{"skills": []string{"a"}}})
	if code != http.StatusCreated {
		t.Fatalf("code %d %v", code, out)
	}
	dir := filepath.Join(e.home, ".nobre", "contas", "empresa")
	if _, err := os.Stat(filepath.Join(dir, "skills", "a")); err != nil {
		t.Fatal("skill a não copiada")
	}
	for _, p := range []string{"skills/b", ".credentials.json"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err == nil {
			t.Fatalf("%s copiado", p)
		}
	}
	_, c := e.do(t, "GET", "/api/accounts/pessoal/copyable", nil)
	if sk := c["skills"].([]any); len(sk) != 2 {
		t.Fatalf("copyable %v", c)
	}
}

func TestProjetoLigadoNaContaGeraMapaEUsaNoTerminal(t *testing.T) {
	e := newAcctEnv(t)
	repo := t.TempDir()
	p, err := e.st.CreateProject("repo", repo)
	if err != nil {
		t.Fatal(err)
	}
	e.do(t, "POST", "/api/accounts", map[string]any{"name": "empresa", "default_name": "pessoal"})
	if code, out := e.do(t, "PUT", "/api/projects/"+idStr(p.ID)+"/account", map[string]any{"account": "empresa"}); code != http.StatusNoContent {
		t.Fatalf("code %d %v", code, out)
	}
	ents, _ := accounts.ReadMap(e.mapPath)
	dir := filepath.Join(e.home, ".nobre", "contas", "empresa")
	if en, ok := accounts.Lookup(ents, repo); !ok || en.ConfigDir != dir {
		t.Fatalf("mapa %v", ents)
	}
	if out := termOutput(t, e.termEnv, map[string]any{"dir": repo}); !strings.Contains(out, "C=["+dir+"]") {
		t.Fatalf("terminal: %q", out)
	}
	if code, _ := e.do(t, "DELETE", "/api/accounts/empresa", nil); code != http.StatusConflict {
		t.Fatalf("remover em uso: %d", code)
	}
	e.do(t, "PUT", "/api/projects/"+idStr(p.ID)+"/account", map[string]any{"account": ""})
	if code, out := e.do(t, "DELETE", "/api/accounts/empresa", nil); code != http.StatusOK || out["kept_dir"] != dir {
		t.Fatalf("remover: %d %v", code, out)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal("a pasta não pode ser apagada")
	}
}

func TestShellHookInstalaERemove(t *testing.T) {
	e := newAcctEnv(t)
	if _, out := e.do(t, "GET", "/api/shell-hook", nil); out["installed"] != false {
		t.Fatalf("antes %v", out)
	}
	if code, out := e.do(t, "POST", "/api/shell-hook", map[string]any{}); code != http.StatusOK || out["installed"] != true {
		t.Fatalf("instalar %d %v", code, out)
	}
	b, _ := os.ReadFile(filepath.Join(e.home, ".zshrc"))
	if !strings.Contains(string(b), "'/opt/nobre' shell-init zsh") {
		t.Fatalf("zshrc %q", b)
	}
	if _, out := e.do(t, "DELETE", "/api/shell-hook", nil); out["installed"] != false {
		t.Fatalf("remover %v", out)
	}
}

func idStr(n int64) string { b, _ := json.Marshal(n); return string(b) }

func TestProjetoApagadoLiberaAConta(t *testing.T) {
	e := newAcctEnv(t)
	p, _ := e.st.CreateProject("repo", t.TempDir())
	e.do(t, "POST", "/api/accounts", map[string]any{"name": "empresa", "default_name": "pessoal"})
	e.do(t, "PUT", "/api/projects/"+idStr(p.ID)+"/account", map[string]any{"account": "empresa"})
	if code, out := e.do(t, "DELETE", "/api/projects/"+idStr(p.ID), nil); code >= 300 {
		t.Fatalf("apagar projeto: %d %v", code, out)
	}
	if code, out := e.do(t, "DELETE", "/api/accounts/empresa", nil); code != http.StatusOK {
		t.Fatalf("remover conta: %d %v", code, out)
	}
}

func TestPostAccountRecusaHome(t *testing.T) {
	e := newAcctEnv(t)
	if code, _ := e.do(t, "POST", "/api/accounts", map[string]any{"name": "x", "default_name": "pessoal", "config_dir": "~"}); code != http.StatusBadRequest {
		t.Fatalf("home: %d", code)
	}
}

// Pasta escolhida que já existe mas é de outro usuário (ex.: criada com
// sudo): recusa antes de copiar, com o dono e a dica de chown, sem cadastrar.
func TestPostAccountRecusaPastaSemEscrita(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("chmod não tira a escrita de uma pasta no Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root escreve em qualquer pasta")
	}
	e := newAcctEnv(t)
	dir := filepath.Join(t.TempDir(), "contas", "bravonix")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	os.Chmod(dir, 0o555)
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	code, out := e.do(t, "POST", "/api/accounts", map[string]any{"name": "bravonix", "default_name": "pessoal",
		"config_dir": dir, "copy_from": "pessoal", "selection": map[string]any{"settings": true}})
	if code != http.StatusBadRequest {
		t.Fatalf("code %d %v", code, out)
	}
	msg, _ := out["error"].(string)
	if !strings.Contains(msg, "sem permissão de escrita") || !strings.Contains(msg, "chown") || !strings.Contains(msg, dir) {
		t.Fatalf("mensagem: %q", msg)
	}
	_, list := e.do(t, "GET", "/api/accounts", nil)
	if accs := list["accounts"].([]any); len(accs) != 1 {
		t.Fatalf("conta cadastrada mesmo com erro: %v", accs)
	}
}
