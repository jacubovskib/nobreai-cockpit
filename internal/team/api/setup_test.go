package api

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/team/auth"
	"github.com/nobretech/nobreai-cockpit/internal/team/store"
)

// envSetup é um servidor sem nenhum membro, com relógio ajustável e o token de
// boot já gerado.
func envSetup(t *testing.T) (*env, string, *time.Time) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "team.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	agora := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	now := func() time.Time { return agora }
	a := auth.NewAuth(st, now, false)
	tok, err := a.StartSetup()
	if err != nil || tok == "" {
		t.Fatalf("StartSetup = %q, %v", tok, err)
	}
	e := &env{t: t, st: st, a: a, h: New(st, a, Deps{Now: now, PublicURL: "https://time.example.com"})}
	return e, tok, &agora
}

func corpoSetup(tok string) map[string]string {
	return map[string]string{"token": tok, "name": "Ana", "email": "ana@x.com", "password": "senha-bem-longa-1"}
}

func TestSetupStatusAberto(t *testing.T) {
	e, _, _ := envSetup(t)
	rr := e.do("GET", "/api/setup/status", nil, nil, false)
	if rr.Code != 200 || !strings.Contains(rr.Body.String(), `"open":true`) {
		t.Fatalf("status = %d %s", rr.Code, rr.Body)
	}
}

func TestSetupStatusFechadoDa404(t *testing.T) {
	e := novoEnv(t)
	if rr := e.do("GET", "/api/setup/status", nil, nil, false); rr.Code != 404 {
		t.Fatalf("status = %d %s", rr.Code, rr.Body)
	}
}

func TestSetupPostCriaAdminEAbreSessao(t *testing.T) {
	e, tok, _ := envSetup(t)
	rr := e.do("POST", "/api/setup", corpoSetup(tok), nil, true)
	if rr.Code != 200 {
		t.Fatalf("setup = %d %s", rr.Code, rr.Body)
	}
	var ck *http.Cookie
	for _, c := range rr.Result().Cookies() {
		if c.Name == "nobre_team_session" {
			ck = c
		}
	}
	if ck == nil {
		t.Fatal("sem cookie de sessão")
	}
	me := e.do("GET", "/api/me", nil, ck, false)
	if me.Code != 200 || !strings.Contains(me.Body.String(), "ana@x.com") || !strings.Contains(me.Body.String(), `"admin"`) {
		t.Fatalf("me = %d %s", me.Code, me.Body)
	}
	if rr := e.do("GET", "/api/setup/status", nil, nil, false); rr.Code != 404 {
		t.Fatalf("status depois = %d", rr.Code)
	}
}

func TestSetupPostFechadoDa404(t *testing.T) {
	e := novoEnv(t)
	rr := e.do("POST", "/api/setup", corpoSetup("qualquer"), nil, true)
	if rr.Code != 404 {
		t.Fatalf("setup = %d %s", rr.Code, rr.Body)
	}
}

func TestSetupPostTokenInvalido400(t *testing.T) {
	e, tok, _ := envSetup(t)
	a := e.do("POST", "/api/setup", corpoSetup("errado"), nil, true)
	b := e.do("POST", "/api/setup", corpoSetup(strings.Repeat("0", 64)), nil, true)
	if a.Code != 400 || b.Code != 400 || a.Body.String() != b.Body.String() {
		t.Fatalf("a = %d %s; b = %d %s", a.Code, a.Body, b.Code, b.Body)
	}
	// senha fraca com o token certo: 400 com a mensagem da senha.
	c := corpoSetup(tok)
	c["password"] = "curta"
	if rr := e.do("POST", "/api/setup", c, nil, true); rr.Code != 400 || !strings.Contains(rr.Body.String(), "ao menos 10 caracteres") {
		t.Fatalf("fraca = %d %s", rr.Code, rr.Body)
	}
}

func TestSetupPostExpirado410(t *testing.T) {
	e, tok, agora := envSetup(t)
	*agora = agora.Add(31 * time.Minute)
	rr := e.do("POST", "/api/setup", corpoSetup(tok), nil, true)
	if rr.Code != 410 || !strings.Contains(rr.Body.String(), "reinicie o serviço") {
		t.Fatalf("setup = %d %s", rr.Code, rr.Body)
	}
}

func TestSetupPost429(t *testing.T) {
	e, _, _ := envSetup(t)
	var cod int
	for i := 0; i < 20; i++ {
		cod = e.do("POST", "/api/setup", corpoSetup("errado"), nil, true).Code
		if cod == 429 {
			return
		}
	}
	t.Fatalf("nunca chegou a 429 (último %d)", cod)
}

// Erro de preenchimento com o token certo responde 400 e não queima o token:
// o operador corrige e o mesmo token cria o admin.
func TestSetupPostCorrigeEReenvia(t *testing.T) {
	e, tok, _ := envSetup(t)
	for campo, valor := range map[string]string{"name": "  ", "email": "sem-arroba", "password": "curta"} {
		c := corpoSetup(tok)
		c[campo] = valor
		if rr := e.do("POST", "/api/setup", c, nil, true); rr.Code != 400 {
			t.Fatalf("%s inválido = %d %s", campo, rr.Code, rr.Body)
		}
	}
	if rr := e.do("POST", "/api/setup", corpoSetup(tok), nil, true); rr.Code != 200 {
		t.Fatalf("reenvio = %d %s", rr.Code, rr.Body)
	}
}
