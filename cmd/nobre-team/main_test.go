package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	for i := 0; i < 100; i++ {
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
		if err != nil || fi.Mode().Perm() != want {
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
	if fi, _ := os.Stat(novo); fi.Mode().Perm() != 0o700 {
		t.Fatalf("dir novo = %v", fi.Mode())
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
	h := buildHandler(st, "https://time.exemplo.com")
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
