package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/team/api"
	"github.com/nobretech/nobreai-cockpit/internal/team/auth"
	"github.com/nobretech/nobreai-cockpit/internal/team/store"
)

func portaLivre(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

func TestRun_ServesAndShutsDown(t *testing.T) {
	addr := portaLivre(t)
	db := filepath.Join(t.TempDir(), "team.db")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"serve", "--addr", addr, "--db", db, "--public-url", "https://time.exemplo.com"}, &bytes.Buffer{})
	}()
	var resp *http.Response
	var err error
	for i := 0; i < 300; i++ { // até 15 s: com -race o bcrypt custo 12 do início demora
		resp, err = http.Get("http://" + addr + "/api/settings")
		if err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, quero 401", resp.StatusCode)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("run não terminou")
	}
}

func TestInviteCommand(t *testing.T) {
	db := filepath.Join(t.TempDir(), "team.db")
	var out bytes.Buffer
	err := run(context.Background(), []string{"invite", "--db", db, "--public-url", "https://time.exemplo.com/", "--email", "Ana@X.com", "--role", "admin"}, &out)
	if err != nil {
		t.Fatal(err)
	}
	link := strings.TrimSpace(out.String())
	const pref = "https://time.exemplo.com/convite/"
	if !strings.HasPrefix(link, pref) {
		t.Fatalf("link = %q", link)
	}
	st, err := store.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a := auth.NewAuth(st, nil, true)
	email, role, err := a.InviteInfo(strings.TrimPrefix(link, pref))
	if err != nil || email != "ana@x.com" || role != "admin" {
		t.Fatalf("convite: %q %q %v", email, role, err)
	}
	// Sem autor: created_by NULL e nenhum membro criado.
	var nulos, membros int
	st.DB.QueryRow(`SELECT COUNT(*) FROM invites WHERE created_by IS NULL`).Scan(&nulos)
	st.DB.QueryRow(`SELECT COUNT(*) FROM members`).Scan(&membros)
	if nulos != 1 || membros != 0 {
		t.Fatalf("created_by NULL = %d, membros = %d", nulos, membros)
	}
	out.Reset()
	if err := run(context.Background(), []string{"invite", "--db", db, "--public-url", "https://t.x", "--email", "b@x.com"}, &out); err != nil {
		t.Fatal(err)
	}
}

func TestPublicURLRequired(t *testing.T) {
	db := filepath.Join(t.TempDir(), "team.db")
	for _, cmd := range [][]string{{"serve"}, {"invite", "--email", "a@x.com"}} {
		err := run(context.Background(), append(cmd, "--db", db), &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), "informe --public-url") {
			t.Fatalf("%v: err = %v", cmd, err)
		}
	}
}

func TestUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"nada"}} {
		if err := run(context.Background(), args, &bytes.Buffer{}); err == nil {
			t.Fatalf("%v: esperava erro", args)
		}
	}
}

// unixPerm: o Windows não tem bits de permissão (o Go os simula).
const unixPerm = runtime.GOOS != "windows"

func TestOpenDBPermissions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dados")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	st, err := openDB(filepath.Join(dir, "team.db"))
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	for p, want := range map[string]os.FileMode{dir: 0o700, filepath.Join(dir, "team.db"): 0o600} {
		fi, err := os.Stat(p)
		if err != nil || unixPerm && fi.Mode().Perm() != want {
			t.Fatalf("%s: %v %v, quero %o", p, fi, err, want)
		}
	}
	// Diretório novo também nasce 0700.
	novo := filepath.Join(t.TempDir(), "a", "b")
	st, err = openDB(filepath.Join(novo, "team.db"))
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	if fi, err := os.Stat(novo); err != nil || unixPerm && fi.Mode().Perm() != 0o700 {
		t.Fatalf("dir novo = %v %v", fi, err)
	}
}

func TestSecureCookieComHTTPS(t *testing.T) {
	db := filepath.Join(t.TempDir(), "team.db")
	var out bytes.Buffer
	if err := run(context.Background(), []string{"invite", "--db", db, "--public-url", "https://time.exemplo.com", "--email", "a@x.com", "--role", "admin"}, &out); err != nil {
		t.Fatal(err)
	}
	tok := strings.TrimPrefix(strings.TrimSpace(out.String()), "https://time.exemplo.com/convite/")
	st, err := openDB(db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	h := buildHandler(st, "https://time.exemplo.com", "127.0.0.1:7430", 10*time.Minute)
	body, _ := json.Marshal(map[string]string{"name": "Ana", "password": "senha-bem-longa-1"})
	req := httptest.NewRequest("POST", "/api/invites/"+tok+"/accept", bytes.NewReader(body))
	req.Header.Set("X-Nobre-Team", "1")
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("accept: %d %s", rr.Code, rr.Body)
	}
	if c := rr.Header().Get("Set-Cookie"); !strings.Contains(c, "Secure") {
		t.Fatalf("Set-Cookie = %q, esperava Secure", c)
	}
}

func TestServePublicURLHTTPS(t *testing.T) {
	for u, ok := range map[string]bool{
		"https://time.exemplo.com": true,
		"http://localhost:7430":    true,
		"http://LOCALHOST":         true,
		"http://127.0.0.1:7430":    true,
		"http://[::1]:7430":        true,
		"http://time.exemplo.com":  false,
		"http://10.0.0.5:7430":     false,
		"http://0.0.0.0:7430":      false,
	} {
		err := checkServePublicURL(u)
		if (err == nil) != ok {
			t.Errorf("%s: err = %v", u, err)
		}
		if err != nil && err.Error() != "--public-url precisa ser https (ou localhost para testes)" {
			t.Errorf("%s: mensagem = %q", u, err)
		}
	}
	// serve recusa antes de abrir (e criar) o banco
	db := filepath.Join(t.TempDir(), "team.db")
	err := run(context.Background(), []string{"serve", "--addr", portaLivre(t), "--db", db, "--public-url", "http://time.exemplo.com"}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "precisa ser https") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(db); !os.IsNotExist(err) {
		t.Fatalf("banco criado mesmo recusando: %v", err)
	}
	err = run(context.Background(), []string{"serve", "--db", db, "--public-url", "https://t.x", "--trusted-proxy", "nada"}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "--trusted-proxy inválido") {
		t.Fatalf("trusted-proxy inválido: %v", err)
	}
}

func TestServeLoopbackHTTP(t *testing.T) {
	addr := portaLivre(t)
	db := filepath.Join(t.TempDir(), "team.db")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"serve", "--addr", addr, "--db", db, "--public-url", "http://" + addr, "--trusted-proxy", "127.0.0.1"}, &bytes.Buffer{})
	}()
	var err error
	for i := 0; i < 300; i++ { // até 15 s: com -race o bcrypt custo 12 do início demora
		var resp *http.Response
		resp, err = http.Get("http://" + addr + "/api/me")
		if err == nil {
			resp.Body.Close()
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("run: %v", err)
	}
}

func TestResetPasswordCommand(t *testing.T) {
	db := filepath.Join(t.TempDir(), "team.db")
	var out bytes.Buffer
	if err := run(context.Background(), []string{"invite", "--db", db, "--public-url", "https://t.x", "--email", "ana@x.com", "--role", "admin"}, &out); err != nil {
		t.Fatal(err)
	}
	st, err := openDB(db)
	if err != nil {
		t.Fatal(err)
	}
	a := auth.NewAuth(st, nil, true)
	if _, err := a.AcceptInvite(strings.TrimPrefix(strings.TrimSpace(out.String()), "https://t.x/convite/"), "Ana", "senha-da-ana-1", "192.0.2.1"); err != nil {
		t.Fatal(err)
	}
	st.Close()

	err = run(context.Background(), []string{"reset-password", "--db", db, "--public-url", "https://t.x", "--email", "ninguem@x.com"}, &bytes.Buffer{})
	if err == nil || err.Error() != "não há membro ativo com esse e-mail" {
		t.Fatalf("e-mail desconhecido: %v", err)
	}
	if err := run(context.Background(), []string{"reset-password", "--db", db, "--public-url", "https://t.x"}, &bytes.Buffer{}); err == nil {
		t.Fatal("sem --email deveria falhar")
	}
	out.Reset()
	if err := run(context.Background(), []string{"reset-password", "--db", db, "--public-url", "https://t.x/", "--email", "ANA@x.com"}, &out); err != nil {
		t.Fatal(err)
	}
	link := strings.TrimSpace(out.String())
	const pref = "https://t.x/redefinir/"
	if !strings.HasPrefix(link, pref) {
		t.Fatalf("link = %q", link)
	}
	tok := strings.TrimPrefix(link, pref)
	st, err = store.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var claro int
	st.DB.QueryRow(`SELECT COUNT(*) FROM password_resets WHERE token_hash = ?`, tok).Scan(&claro)
	if claro != 0 {
		t.Fatal("token guardado em claro")
	}
	a = auth.NewAuth(st, nil, true)
	m, err := a.ResetInfo(tok)
	if err != nil || m.Email != "ana@x.com" {
		t.Fatalf("info: %+v %v", m, err)
	}
	if _, _, err := a.ResetPassword(tok, "senha-nova-da-ana", "192.0.2.1"); err != nil {
		t.Fatal(err)
	}
}

func TestOpenDBApertaArquivosExistentes(t *testing.T) {
	if !unixPerm {
		t.Skip("o Windows não tem bits de permissão para apertar")
	}
	dir := t.TempDir()
	db := filepath.Join(dir, "team.db")
	st, err := openDB(db)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	for _, p := range []string{db, db + "-wal", db + "-shm"} {
		// -wal/-shm com conteúdo: o SQLite só corrige sozinho o modo de arquivo vazio
		if p != db {
			if err := os.WriteFile(p, make([]byte, 64), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Chmod(p, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	st, err = openDB(db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	// confere com o banco aberto: ao fechar o SQLite pode apagar -wal/-shm
	for _, p := range []string{db, db + "-wal", db + "-shm"} {
		fi, err := os.Stat(p)
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("%s: %v %v, quero 0600", p, fi, err)
		}
	}
}

// invite e reset-password aplicam a mesma regra de --public-url do serve,
// antes de abrir (e criar) o banco.
func TestInviteResetPublicURLHTTPS(t *testing.T) {
	for _, cmd := range [][]string{
		{"invite", "--email", "a@x.com", "--role", "admin"},
		{"reset-password", "--email", "a@x.com"},
	} {
		db := filepath.Join(t.TempDir(), "team.db")
		err := run(context.Background(), append(cmd, "--db", db, "--public-url", "http://time.exemplo.com"), &bytes.Buffer{})
		if err == nil || err.Error() != "--public-url precisa ser https (ou localhost para testes)" {
			t.Fatalf("%s: err = %v", cmd[0], err)
		}
		if _, err := os.Stat(db); !os.IsNotExist(err) {
			t.Fatalf("%s: banco criado mesmo recusando: %v", cmd[0], err)
		}
	}
	db := filepath.Join(t.TempDir(), "team.db")
	var out bytes.Buffer
	if err := run(context.Background(), []string{"invite", "--db", db, "--public-url", "http://localhost:7430", "--email", "a@x.com"}, &out); err != nil {
		t.Fatalf("localhost: %v", err)
	}
	if !strings.HasPrefix(out.String(), "http://localhost:7430/convite/") {
		t.Fatalf("link = %q", out.String())
	}
}

func TestAvisoHTTPExposto(t *testing.T) {
	for _, c := range []struct {
		addr, pub string
		avisa     bool
	}{
		{"0.0.0.0:7430", "http://localhost", true},
		{":7430", "http://localhost:7430", true},
		{"[::]:7430", "http://127.0.0.1", true},
		{"10.0.0.5:7430", "http://localhost", true},
		{"127.0.0.1:7430", "http://localhost", false},
		{"localhost:7430", "http://localhost", false},
		{"[::1]:7430", "http://[::1]:7430", false},
		{"0.0.0.0:7430", "https://time.exemplo.com", false},
	} {
		got := avisoHTTPExposto(c.addr, c.pub)
		if (got != "") != c.avisa {
			t.Errorf("%s %s: aviso = %q", c.addr, c.pub, got)
		}
	}
}

func TestAvisoSemTrustedProxy(t *testing.T) {
	proxies := func(s string) []netip.Prefix {
		p, err := api.ParseTrustedProxies(s)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	const pub = "https://time.exemplo.com"
	for _, c := range []struct {
		addr, pub string
		trusted   []netip.Prefix
		exemplo   string // "" = não avisa
	}{
		{"127.0.0.1:7430", pub, nil, "--trusted-proxy 127.0.0.1"},
		{"localhost:7430", pub, nil, "--trusted-proxy 127.0.0.1"},
		{"[::1]:7430", pub, nil, "--trusted-proxy ::1"},
		{"127.0.0.2:7430", pub, nil, "--trusted-proxy 127.0.0.2"},
		// --trusted-proxy que não cobre o loopback da escuta
		{"[::1]:7430", pub, proxies("127.0.0.1"), "--trusted-proxy ::1"},
		{"127.0.0.1:7430", pub, proxies("10.0.0.1"), "--trusted-proxy 127.0.0.1"},
		{"127.0.0.1:7430", pub, proxies("::1"), "--trusted-proxy 127.0.0.1"},
		{"localhost:7430", pub, proxies("10.0.0.0/8"), "--trusted-proxy 127.0.0.1"},
		// cobre
		{"127.0.0.1:7430", pub, proxies("127.0.0.1"), ""},
		{"127.0.0.2:7430", pub, proxies("127.0.0.0/8"), ""},
		{"[::1]:7430", pub, proxies("::1"), ""},
		{"[::1]:7430", pub, proxies("10.0.0.1,::1"), ""},
		{"localhost:7430", pub, proxies("127.0.0.1"), ""},
		// fora do caso
		{"127.0.0.1:7430", "http://localhost:7430", nil, ""},
		{"0.0.0.0:7430", pub, nil, ""},
		{":7430", pub, nil, ""},
		{"10.0.0.5:7430", pub, nil, ""},
	} {
		got := avisoSemTrustedProxy(c.addr, c.pub, c.trusted)
		if c.exemplo == "" {
			if got != "" {
				t.Errorf("%s %s %v: não devia avisar, veio %q", c.addr, c.pub, c.trusted, got)
			}
			continue
		}
		if !strings.Contains(got, "("+"ex.: "+c.exemplo+")") {
			t.Errorf("%s %s %v: aviso = %q, quer o exemplo %q", c.addr, c.pub, c.trusted, got, c.exemplo)
		}
	}
}

func TestServe_StaleAfter(t *testing.T) {
	addr := portaLivre(t)
	db := filepath.Join(t.TempDir(), "team.db")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"serve", "--addr", addr, "--db", db, "--public-url", "http://" + addr, "--stale-after", "25m"}, &bytes.Buffer{})
	}()
	// com a flag aceita o servidor sobe e encerra sem erro.
	var err error
	for i := 0; i < 300; i++ {
		var resp *http.Response
		resp, err = http.Get("http://" + addr + "/api/me")
		if err == nil {
			resp.Body.Close()
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("run: %v", err)
	}
}

func TestBuildHandler_StaleAfterPadrao(t *testing.T) {
	db := filepath.Join(t.TempDir(), "team.db")
	var out bytes.Buffer
	if err := run(context.Background(), []string{"invite", "--db", db, "--public-url", "https://t.x", "--email", "a@x.com", "--role", "admin"}, &out); err != nil {
		t.Fatal(err)
	}
	tok := strings.TrimPrefix(strings.TrimSpace(out.String()), "https://t.x/convite/")
	st, err := openDB(db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	h := buildHandler(st, "https://t.x", "127.0.0.1:7430", 10*time.Minute)
	body, _ := json.Marshal(map[string]string{"name": "Ana", "password": "senha-bem-longa-1"})
	req := httptest.NewRequest("POST", "/api/invites/"+tok+"/accept", bytes.NewReader(body))
	req.Header.Set("X-Nobre-Team", "1")
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("accept: %d %s", rr.Code, rr.Body)
	}
	req = httptest.NewRequest("GET", "/api/settings", nil)
	req.AddCookie(rr.Result().Cookies()[0])
	rr2 := httptest.NewRecorder()
	h.ServeHTTP(rr2, req)
	if !strings.Contains(rr2.Body.String(), `"stale_after_min":10`) {
		t.Fatalf("settings = %s", rr2.Body)
	}
}

func TestBuildHandlerImprimeTokenDeBoot(t *testing.T) {
	capturaLog := func() (*bytes.Buffer, func()) {
		var buf bytes.Buffer
		log.SetOutput(&buf)
		return &buf, func() { log.SetOutput(os.Stderr) }
	}
	db := filepath.Join(t.TempDir(), "team.db")
	st, err := openDB(db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	buf, restaura := capturaLog()
	buildHandler(st, "", "127.0.0.1:7430", 10*time.Minute)
	restaura()
	saida := buf.String()
	if !strings.Contains(saida, "http://127.0.0.1:7430/setup") || !strings.Contains(saida, "vale 30 min") {
		t.Fatalf("log sem a URL do setup: %q", saida)
	}
	i := strings.Index(saida, "com o token ")
	if i < 0 {
		t.Fatalf("log sem token: %q", saida)
	}
	tok := strings.Fields(saida[i+len("com o token "):])[0]
	if len(tok) != 64 || strings.Count(saida, tok) != 1 {
		t.Fatalf("token %q deveria aparecer uma vez: %q", tok, saida)
	}

	buf, restaura = capturaLog()
	buildHandler(st, "https://time.exemplo.com/", "127.0.0.1:7430", 10*time.Minute)
	restaura()
	if !strings.Contains(buf.String(), "https://time.exemplo.com/setup com o token") {
		t.Fatalf("log com public-url: %q", buf.String())
	}

	if _, err := st.CreateFirstAdmin("a@x.com", "Ana", "hash", "127.0.0.1", time.Now()); err != nil {
		t.Fatal(err)
	}
	buf, restaura = capturaLog()
	buildHandler(st, "", "127.0.0.1:7430", 10*time.Minute)
	restaura()
	if strings.Contains(buf.String(), "token") || strings.Contains(buf.String(), "/setup") {
		t.Fatalf("com admin o log não deveria ter token: %q", buf.String())
	}
}

func TestUrlDeEscuta(t *testing.T) {
	for addr, want := range map[string]string{
		":7430":                  "http://localhost:7430",
		"0.0.0.0:7430":           "http://localhost:7430",
		"[::]:7430":              "http://localhost:7430",
		"[0:0:0:0:0:0:0:0]:7430": "http://localhost:7430",
		"[::ffff:0.0.0.0]:7430":  "http://localhost:7430",
		"time.interno:7430":      "http://time.interno:7430",
		"127.0.0.1:7430":         "http://127.0.0.1:7430",
		"[::1]:7430":             "http://[::1]:7430",
		"sem-porta":              "http://sem-porta",
		"":                       "http://",
	} {
		if got := urlDeEscuta(addr); got != want {
			t.Errorf("urlDeEscuta(%q) = %q, quer %q", addr, got, want)
		}
	}
}
