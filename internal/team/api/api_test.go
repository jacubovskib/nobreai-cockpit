package api

import (
	"bytes"
	"encoding/json"
	"golang.org/x/crypto/bcrypt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/team/auth"
	"github.com/nobretech/nobreai-cockpit/internal/team/store"
)

type env struct {
	t       *testing.T
	st      *store.Store
	a       *auth.Auth
	h       http.Handler
	admin   store.Member
	membro  store.Member
	adminC  *http.Cookie
	membroC *http.Cookie
	proj    store.Project
}

// TestMain baixa o custo do bcrypt para a suíte rodar em segundos.
func TestMain(m *testing.M) {
	auth.SetCostForTest(bcrypt.MinCost)
	os.Exit(m.Run())
}

func novoEnv(t *testing.T) *env { return novoEnvDeps(t, nil) }

// novoEnvDeps é novoEnv com a chance de ajustar os Deps antes do New.
func novoEnvDeps(t *testing.T, ajusta func(*Deps)) *env {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "team.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	now := func() time.Time { return time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC) }
	a := auth.NewAuth(st, now, false)
	hash, err := auth.HashPassword("senha-segura-1")
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, st: st, a: a}
	if e.admin, err = st.CreateMember("admin@x.com", "Ana", "admin", hash, now()); err != nil {
		t.Fatal(err)
	}
	if e.membro, err = st.CreateMember("m@x.com", "Beto", "membro", hash, now()); err != nil {
		t.Fatal(err)
	}
	if e.proj, err = st.CreateProject("Loja", "github.com/org/loja", now()); err != nil {
		t.Fatal(err)
	}
	static := fstest.MapFS{
		"team.html":     {Data: []byte("<html>time-spa</html>")},
		"assets/app.js": {Data: []byte("console.log(1)")},
	}
	deps := Deps{Now: now, PublicURL: "https://time.example.com", Static: static}
	if ajusta != nil {
		ajusta(&deps)
	}
	e.h = New(st, a, deps)
	e.adminC = e.login("admin@x.com")
	e.membroC = e.login("m@x.com")
	return e
}

func (e *env) login(email string) *http.Cookie {
	rr := e.do("POST", "/api/login", map[string]string{"email": email, "password": "senha-segura-1"}, nil, true)
	if rr.Code != 200 {
		e.t.Fatalf("login %s: %d %s", email, rr.Code, rr.Body)
	}
	for _, c := range rr.Result().Cookies() {
		if c.Name == auth.CookieName {
			return c
		}
	}
	e.t.Fatal("sem cookie de sessão")
	return nil
}

func (e *env) do(method, path string, body any, c *http.Cookie, csrf bool) *httptest.ResponseRecorder {
	var rd *bytes.Reader
	switch b := body.(type) {
	case nil:
		rd = bytes.NewReader(nil)
	case string:
		rd = bytes.NewReader([]byte(b))
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			panic(err)
		}
		rd = bytes.NewReader(raw)
	}
	r := httptest.NewRequest(method, path, rd)
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if csrf {
		r.Header.Set("X-Nobre-Team", "1")
	}
	if c != nil {
		r.AddCookie(c)
	}
	rr := httptest.NewRecorder()
	e.h.ServeHTTP(rr, r)
	return rr
}

// adm e mem fazem requisições autenticadas com o cabeçalho anti-CSRF.
func (e *env) adm(m, p string, b any) *httptest.ResponseRecorder {
	return e.do(m, p, b, e.adminC, true)
}
func (e *env) mem(m, p string, b any) *httptest.ResponseRecorder {
	return e.do(m, p, b, e.membroC, true)
}

func jsonOf[T any](t *testing.T, rr *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rr.Body.Bytes(), &v); err != nil {
		t.Fatalf("json inválido: %v: %s", err, rr.Body)
	}
	return v
}

func wantErr(t *testing.T, rr *httptest.ResponseRecorder, code int, msg string) {
	t.Helper()
	if rr.Code != code {
		t.Fatalf("status = %d, quer %d: %s", rr.Code, code, rr.Body)
	}
	if msg != "" {
		got := jsonOf[map[string]string](t, rr)["error"]
		if got != msg {
			t.Fatalf("erro = %q, quer %q", got, msg)
		}
	}
}

func (e *env) novoCard(title string) store.Card {
	rr := e.mem("POST", "/api/cards", map[string]any{"project_id": e.proj.ID, "title": title, "goal": "g"})
	if rr.Code != 201 {
		e.t.Fatalf("criar card: %d %s", rr.Code, rr.Body)
	}
	return jsonOf[store.Card](e.t, rr)
}

func TestCSRFHeaderRequired(t *testing.T) {
	e := novoEnv(t)
	body := map[string]any{"project_id": e.proj.ID, "title": "t"}
	wantErr(t, e.do("POST", "/api/cards", body, e.membroC, false), 403, "")
	if rr := e.do("POST", "/api/cards", body, e.membroC, true); rr.Code != 201 {
		t.Fatalf("com cabeçalho: %d %s", rr.Code, rr.Body)
	}
}

func TestAuthRequired(t *testing.T) {
	e := novoEnv(t)
	wantErr(t, e.do("GET", "/api/cards", nil, nil, false), 401, "")
	wantErr(t, e.do("GET", "/api/me", nil, nil, false), 401, "")
	wantErr(t, e.do("POST", "/api/cards", map[string]any{}, nil, true), 401, "")
}

func TestLoginErrors(t *testing.T) {
	e := novoEnv(t)
	wantErr(t, e.do("POST", "/api/login", map[string]string{"email": "m@x.com", "password": "errada"}, nil, true), 401, "e-mail ou senha incorretos")
	var last *httptest.ResponseRecorder
	for i := 0; i < 8; i++ {
		last = e.do("POST", "/api/login", map[string]string{"email": "m@x.com", "password": "errada"}, nil, true)
	}
	wantErr(t, last, 429, "muitas tentativas; tente de novo em alguns minutos")
	rr := e.do("POST", "/api/logout", nil, e.adminC, true)
	if rr.Code != 204 {
		t.Fatalf("logout: %d", rr.Code)
	}
	wantErr(t, e.do("GET", "/api/me", nil, e.adminC, false), 401, "")
}

func TestAdminOnly(t *testing.T) {
	e := novoEnv(t)
	wantErr(t, e.mem("POST", "/api/invites", map[string]string{"email": "n@x.com", "role": "membro"}), 403, "")
	wantErr(t, e.mem("DELETE", "/api/members/x", nil), 403, "")
	wantErr(t, e.mem("POST", "/api/projects", map[string]string{"name": "a", "repo_url": "github.com/a/b"}), 403, "")
	wantErr(t, e.mem("PATCH", "/api/projects/1", map[string]string{"name": "a", "repo_url": "github.com/a/b"}), 403, "")
	wantErr(t, e.mem("PUT", "/api/settings", map[string]string{"name": "T", "key_prefix": "ABC"}), 403, "só administradores podem configurar o time")
}

func TestMemberReads(t *testing.T) {
	e := novoEnv(t)
	me := jsonOf[store.Member](t, e.mem("GET", "/api/me", nil))
	if me.Email != "m@x.com" {
		t.Fatalf("me = %+v", me)
	}
	if ms := jsonOf[[]store.Member](t, e.mem("GET", "/api/members", nil)); len(ms) != 2 {
		t.Fatalf("members = %d", len(ms))
	}
	if ps := jsonOf[[]store.Project](t, e.mem("GET", "/api/projects", nil)); len(ps) != 1 {
		t.Fatalf("projects = %d", len(ps))
	}
	s := jsonOf[map[string]any](t, e.mem("GET", "/api/settings", nil))
	if s["key_prefix"] != "PRD" {
		t.Fatalf("settings = %v", s)
	}
}

func TestCardsFlow(t *testing.T) {
	e := novoEnv(t)
	c := e.novoCard("Primeiro")
	if c.Key != "PRD-1" || c.Column != domain.Backlog {
		t.Fatalf("card = %+v", c)
	}
	rr := e.mem("PATCH", "/api/cards/PRD-1", map[string]any{"title": "Novo", "assignee_id": e.admin.ID})
	if rr.Code != 200 {
		t.Fatalf("patch: %d %s", rr.Code, rr.Body)
	}
	out := jsonOf[struct {
		Card    store.Card     `json:"card"`
		Changes []store.Change `json:"changes"`
	}](t, rr)
	if out.Card.Title.Value != "Novo" || *out.Card.AssigneeID != e.admin.ID || len(out.Changes) != 2 {
		t.Fatalf("patch out = %+v", out)
	}
	e.novoCard("Segundo")

	list := func(q string) []store.Card {
		return jsonOf[[]store.Card](t, e.mem("GET", "/api/cards"+q, nil))
	}
	if n := len(list("")); n != 2 {
		t.Fatalf("todos = %d", n)
	}
	if l := list("?assignee=" + itoa(e.admin.ID)); len(l) != 1 || l[0].Key != "PRD-1" {
		t.Fatalf("por responsável = %+v", l)
	}
	if n := len(list("?project=" + itoa(e.proj.ID) + "&column=backlog")); n != 2 {
		t.Fatalf("projeto+coluna = %d", n)
	}
	if n := len(list("?column=revisao")); n != 0 {
		t.Fatalf("coluna revisao = %d", n)
	}
	wantErr(t, e.mem("GET", "/api/cards?column=xx", nil), 400, "")

	// assignee_id: null limpa
	rr = e.mem("PATCH", "/api/cards/PRD-1", `{"assignee_id": null}`)
	if rr.Code != 200 || jsonOf[struct{ Card store.Card }](t, rr).Card.AssigneeID != nil {
		t.Fatalf("limpar responsável: %d %s", rr.Code, rr.Body)
	}
	// ausente não mexe
	e.mem("PATCH", "/api/cards/PRD-1", map[string]any{"assignee_id": e.admin.ID})
	e.mem("PATCH", "/api/cards/PRD-1", map[string]any{"goal": "outro"})
	if g := jsonOf[struct{ Card store.Card }](t, e.mem("GET", "/api/cards/PRD-1", nil)).Card; g.AssigneeID == nil {
		t.Fatal("assignee_id ausente não deve limpar")
	}

	if rr := e.mem("POST", "/api/cards/PRD-2/cancel", nil); rr.Code != 200 {
		t.Fatalf("cancel: %d %s", rr.Code, rr.Body)
	}
	wantErr(t, e.mem("POST", "/api/cards/PRD-2/cancel", nil), 409, "o card já foi cancelado")
	if n := len(list("")); n != 1 {
		t.Fatalf("após cancelar = %d", n)
	}
	if l := list("?canceled=1"); len(l) != 1 || l[0].Key != "PRD-2" {
		t.Fatalf("cancelados = %+v", l)
	}
	wantErr(t, e.mem("GET", "/api/cards/PRD-99", nil), 404, "")
}

func TestCardValidation(t *testing.T) {
	e := novoEnv(t)
	wantErr(t, e.mem("POST", "/api/cards", map[string]any{"project_id": e.proj.ID, "title": "  "}), 400, "")
	wantErr(t, e.mem("POST", "/api/cards", map[string]any{"project_id": e.proj.ID, "title": "t", "bogus": 1}), 400, "")
	wantErr(t, e.mem("POST", "/api/cards", map[string]any{"project_id": 999, "title": "t"}), 404, "")
	// Content-Type obrigatório
	r := httptest.NewRequest("POST", "/api/cards", strings.NewReader(`{"project_id":1,"title":"t"}`))
	r.Header.Set("X-Nobre-Team", "1")
	r.AddCookie(e.membroC)
	rr := httptest.NewRecorder()
	e.h.ServeHTTP(rr, r)
	wantErr(t, rr, 415, "")
	// corpo grande demais
	big := `{"project_id":1,"title":"` + strings.Repeat("a", 1<<20+10) + `"}`
	wantErr(t, e.mem("POST", "/api/cards", big), 413, "")
	e.novoCard("x")
	wantErr(t, e.mem("PATCH", "/api/cards/PRD-1", `{"title":""}`), 400, "")
	wantErr(t, e.mem("PATCH", "/api/cards/PRD-1", map[string]any{"assignee_id": 999}), 404, "")
}

func TestApproveReturn_Rules(t *testing.T) {
	e := novoEnv(t)
	e.novoCard("a")
	wantErr(t, e.mem("POST", "/api/cards/PRD-1/approve", nil), 409, "o card não está em Revisão")
	// Devolver card (não item) usa um card do dispositivo; o item vai para ReturnItem.
	dev, _ := e.cardComCusto(domain.EmAndamento, nil)
	wantErr(t, e.mem("POST", "/api/cards/"+dev+"/return", map[string]string{"question": "x"}), 409, "o card não está em Revisão")
	wantErr(t, e.mem("POST", "/api/cards/"+dev+"/return", map[string]string{"question": "  "}), 400, "explique por que está devolvendo")

	e.st.SetColumn(dev, domain.Revisao)
	rr := e.mem("POST", "/api/cards/"+dev+"/return", map[string]string{"question": "Falta o teste"})
	if rr.Code != 200 {
		t.Fatalf("return: %d %s", rr.Code, rr.Body)
	}
	out := jsonOf[struct {
		Card     store.Card     `json:"card"`
		Question store.Question `json:"question"`
	}](t, rr)
	if out.Card.Column != domain.Pausado || out.Question.AddressedTo != "dev" || out.Question.Origin != "web" {
		t.Fatalf("return out = %+v", out)
	}

	e.st.SetColumn("PRD-1", domain.Revisao)
	rr = e.mem("POST", "/api/cards/PRD-1/approve", nil)
	if rr.Code != 200 || jsonOf[store.Card](t, rr).Column != domain.Concluido {
		t.Fatalf("approve: %d %s", rr.Code, rr.Body)
	}
}

func TestQuestionsFlow(t *testing.T) {
	e := novoEnv(t)
	e.novoCard("a")
	wantErr(t, e.mem("POST", "/api/cards/PRD-1/questions", map[string]string{"text": "?", "addressed_to": "ninguém"}), 400, "")
	wantErr(t, e.mem("POST", "/api/cards/PRD-1/questions", map[string]string{"text": " ", "addressed_to": "dev"}), 400, "")
	rr := e.mem("POST", "/api/cards/PRD-1/questions", map[string]string{"text": "Como?", "addressed_to": "dev"})
	if rr.Code != 201 {
		t.Fatalf("perguntar: %d %s", rr.Code, rr.Body)
	}
	q := jsonOf[store.Question](t, rr)
	if q.AskedBySide != "product" || q.Origin != "web" {
		t.Fatalf("q = %+v", q)
	}
	path := "/api/questions/" + itoa(q.ID) + "/answer"
	rr = e.adm("POST", path, map[string]string{"answer": "Assim"})
	if rr.Code != 200 || jsonOf[store.Question](t, rr).Answer != "Assim" {
		t.Fatalf("responder: %d %s", rr.Code, rr.Body)
	}
	wantErr(t, e.adm("POST", path, map[string]string{"answer": "de novo"}), 409, "a pergunta já foi respondida")
	wantErr(t, e.adm("POST", "/api/questions/999/answer", map[string]string{"answer": "x"}), 404, "")
	wantErr(t, e.adm("POST", "/api/questions/abc/answer", map[string]string{"answer": "x"}), 404, "")
}

func TestCardDetail_RemovedMemberName(t *testing.T) {
	e := novoEnv(t)
	hash, err := auth.HashPassword("senha-segura-1")
	if err != nil {
		t.Fatal(err)
	}
	g, err := e.st.CreateMember("g@x.com", "Gil", "membro", hash, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	e.novoCard("a")
	e.mem("PATCH", "/api/cards/PRD-1", map[string]any{"assignee_id": g.ID})
	e.adm("DELETE", "/api/members/"+itoa(g.ID), nil)
	rr := e.mem("GET", "/api/cards/PRD-1", nil)
	out := jsonOf[struct {
		Card      store.Card              `json:"card"`
		Questions []store.Question        `json:"questions"`
		Changes   []store.Change          `json:"changes"`
		Members   map[string]store.Member `json:"members_by_id"`
	}](t, rr)
	if out.Members[itoa(g.ID)].Name != "Gil" || out.Members[itoa(e.membro.ID)].Name != "Beto" {
		t.Fatalf("members_by_id = %+v", out.Members)
	}
	if out.Questions == nil || out.Changes == nil || len(out.Changes) == 0 {
		t.Fatalf("out = %+v", out)
	}
}

func TestMarkdownRoutes(t *testing.T) {
	e := novoEnv(t)
	e.novoCard("Meu título")
	wantErr(t, e.mem("PUT", "/api/cards/PRD-1/criteria", []map[string]string{{"text": "d"}}), 200, "")
	rr := e.mem("GET", "/api/cards/PRD-1/markdown", nil)
	if rr.Code != 200 || !strings.HasPrefix(rr.Header().Get("Content-Type"), "text/markdown") {
		t.Fatalf("markdown: %d %s", rr.Code, rr.Header())
	}
	body := rr.Body.String()
	if !strings.Contains(body, "Meu título") || !strings.Contains(body, "Este conteúdo descreve") {
		t.Fatalf("markdown = %s", body)
	}
	rr = e.mem("POST", "/api/markdown/parse", map[string]string{"text": body})
	f := jsonOf[map[string]any](t, rr)
	if cs, _ := f["criteria"].([]any); f["title"] != "Meu título" || f["goal"] != "g" || len(cs) != 1 || cs[0] != "d" {
		t.Fatalf("parse = %v (%s)", f, rr.Body)
	}
}

func TestInviteFlow(t *testing.T) {
	e := novoEnv(t)
	rr := e.adm("POST", "/api/invites", map[string]string{"email": "novo@x.com", "role": "membro"})
	if rr.Code != 200 {
		t.Fatalf("convite: %d %s", rr.Code, rr.Body)
	}
	link := jsonOf[map[string]string](t, rr)["link"]
	const pre = "https://time.example.com/convite/"
	if !strings.HasPrefix(link, pre) {
		t.Fatalf("link = %q", link)
	}
	tok := strings.TrimPrefix(link, pre)
	var autor int64
	if err := e.st.DB.QueryRow(`SELECT created_by FROM invites WHERE email = 'novo@x.com'`).Scan(&autor); err != nil || autor != e.admin.ID {
		t.Fatalf("created_by = %d (%v), quero o admin %d", autor, err, e.admin.ID)
	}
	info := jsonOf[map[string]string](t, e.do("GET", "/api/invites/"+tok, nil, nil, false))
	if info["email"] != "novo@x.com" || info["role"] != "membro" {
		t.Fatalf("info = %v", info)
	}
	rr = e.do("POST", "/api/invites/"+tok+"/accept", map[string]string{"name": "Nova", "password": "outra-senha-9"}, nil, true)
	if rr.Code != 200 {
		t.Fatalf("accept: %d %s", rr.Code, rr.Body)
	}
	var ck *http.Cookie
	for _, c := range rr.Result().Cookies() {
		if c.Name == auth.CookieName {
			ck = c
		}
	}
	if ck == nil || jsonOf[store.Member](t, e.do("GET", "/api/me", nil, ck, false)).Name != "Nova" {
		t.Fatal("accept deve logar")
	}
	wantErr(t, e.do("GET", "/api/invites/"+tok, nil, nil, false), 404, "")
	wantErr(t, e.adm("POST", "/api/invites", map[string]string{"email": "y@x.com", "role": "chefe"}), 400, "")
}

func TestAdminResources(t *testing.T) {
	e := novoEnv(t)
	wantErr(t, e.adm("DELETE", "/api/members/"+itoa(e.admin.ID), nil), 409, "você não pode remover a si mesmo; peça a outro administrador")
	wantErr(t, e.adm("DELETE", "/api/members/999", nil), 404, "")
	if rr := e.adm("DELETE", "/api/members/"+itoa(e.membro.ID), nil); rr.Code != 204 {
		t.Fatalf("remover: %d %s", rr.Code, rr.Body)
	}

	rr := e.adm("POST", "/api/projects", map[string]string{"name": "API", "repo_url": "git@GitHub.com:Org/Api.git"})
	if rr.Code != 201 || jsonOf[store.Project](t, rr).RepoURL != "github.com/org/api" {
		t.Fatalf("projeto: %d %s", rr.Code, rr.Body)
	}
	wantErr(t, e.adm("POST", "/api/projects", map[string]string{"name": "Dup", "repo_url": "https://github.com/org/api"}), 409, "esse repositório já é um projeto do time")
	wantErr(t, e.adm("POST", "/api/projects", map[string]string{"name": "X", "repo_url": "lixo"}), 400, "URL de repositório inválida")
	rr = e.adm("PATCH", "/api/projects/"+itoa(e.proj.ID), map[string]string{"name": "Loja 2", "repo_url": "https://github.com/org/loja.git"})
	if rr.Code != 200 || jsonOf[store.Project](t, rr).Name != "Loja 2" {
		t.Fatalf("patch projeto: %d %s", rr.Code, rr.Body)
	}
	wantErr(t, e.adm("PATCH", "/api/projects/999", map[string]string{"name": "a", "repo_url": "github.com/a/b"}), 404, "")

	wantErr(t, e.adm("PUT", "/api/settings", map[string]string{"name": "T", "key_prefix": "ab"}), 400, "o prefixo deve ter de 2 a 6 letras maiúsculas")
	rr = e.adm("PUT", "/api/settings", map[string]string{"name": "Time X", "key_prefix": "ABC"})
	if rr.Code != 200 {
		t.Fatalf("settings: %d %s", rr.Code, rr.Body)
	}
	if s := jsonOf[map[string]any](t, e.adm("GET", "/api/settings", nil)); s["name"] != "Time X" || s["key_prefix"] != "ABC" {
		t.Fatalf("settings = %v", s)
	}
}

func TestSPAFallback(t *testing.T) {
	e := novoEnv(t)
	rr := e.do("GET", "/board/x", nil, nil, false)
	if rr.Code != 200 || !strings.Contains(rr.Body.String(), "time-spa") {
		t.Fatalf("spa: %d %s", rr.Code, rr.Body)
	}
	if rr := e.do("GET", "/assets/app.js", nil, nil, false); !strings.Contains(rr.Body.String(), "console.log") {
		t.Fatalf("asset: %s", rr.Body)
	}
	wantErr(t, e.do("GET", "/api/nada", nil, nil, false), 404, "")
}

func TestSPANoBuild(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for _, fsys := range []fstest.MapFS{nil, {"outro.txt": {Data: []byte("x")}}} {
		h := New(st, auth.NewAuth(st, nil, false), Deps{Static: fsys})
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest("GET", "/", nil))
		if rr.Code != 200 || !strings.Contains(rr.Body.String(), "Interface web do time não compilada") {
			t.Fatalf("sem build: %d %s", rr.Code, rr.Body)
		}
	}
	h := New(st, auth.NewAuth(st, nil, false), Deps{})
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("GET", "/", nil))
	if !strings.Contains(rr.Body.String(), "não compilada") {
		t.Fatal("Static nil")
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestSessionCookieFlags(t *testing.T) {
	e := novoEnv(t)
	now := func() time.Time { return time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC) }
	h := New(e.st, auth.NewAuth(e.st, now, true), Deps{Now: now, PublicURL: "https://time.example.com"})
	r := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"email":"m@x.com","password":"senha-segura-1"}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Nobre-Team", "1")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, r)
	if rr.Code != 200 {
		t.Fatalf("login: %d %s", rr.Code, rr.Body)
	}
	var c *http.Cookie
	for _, x := range rr.Result().Cookies() {
		if x.Name == "nobre_team_session" {
			c = x
		}
	}
	if c == nil {
		t.Fatal("login não devolveu cookie de sessão")
	}
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.MaxAge != 30*24*3600 {
		t.Fatalf("cookie fora do combinado: %+v", c)
	}
	// Sem https o cookie não é Secure.
	ck := e.login("m@x.com")
	if ck.Secure || !ck.HttpOnly {
		t.Fatalf("cookie http: %+v", ck)
	}
}

func TestMutatingRoutesNeedCSRFHeader(t *testing.T) {
	e := novoEnv(t)
	rotas := []struct{ m, p string }{
		{"POST", "/api/login"}, {"POST", "/api/logout"}, {"POST", "/api/invites/abc/accept"},
		{"POST", "/api/cards"}, {"PATCH", "/api/cards/PRD-1"}, {"POST", "/api/cards/PRD-1/approve"},
		{"POST", "/api/cards/PRD-1/return"}, {"POST", "/api/cards/PRD-1/cancel"},
		{"POST", "/api/cards/PRD-1/questions"}, {"POST", "/api/questions/1/answer"},
		{"POST", "/api/markdown/parse"}, {"POST", "/api/invites"}, {"DELETE", "/api/members/1"},
		{"POST", "/api/projects"}, {"PATCH", "/api/projects/1"}, {"PUT", "/api/settings"},
		{"PUT", "/api/cards/PRD-1/criteria"},
	}
	for _, r := range rotas {
		wantErr(t, e.do(r.m, r.p, map[string]string{}, e.adminC, false), 403, "")
	}
}

func TestInviteAccept_WeakPassword(t *testing.T) {
	e := novoEnv(t)
	link := jsonOf[map[string]string](t, e.adm("POST", "/api/invites", map[string]string{"email": "n@x.com", "role": "membro"}))["link"]
	tok := link[strings.LastIndex(link, "/")+1:]
	wantErr(t, e.do("POST", "/api/invites/"+tok+"/accept", map[string]string{"name": "N", "password": "curta"}, nil, true),
		400, "a senha precisa de ao menos 10 caracteres")
	wantErr(t, e.do("POST", "/api/invites/"+tok+"/accept", map[string]string{"name": "N", "password": strings.Repeat("a", 73)}, nil, true),
		400, "a senha pode ter no máximo 72 bytes")
	if rr := e.do("POST", "/api/invites/"+tok+"/accept", map[string]string{"name": "N", "password": "senha-boa-123"}, nil, true); rr.Code != 200 {
		t.Fatalf("convite não deveria ter sido consumido: %d %s", rr.Code, rr.Body)
	}
}

func TestSecurityHeadersAndMisc(t *testing.T) {
	e := novoEnv(t)
	for _, p := range []string{"/api/me", "/board/x", "/api"} {
		h := e.do("GET", p, nil, nil, false).Header()
		if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("X-Frame-Options") != "DENY" ||
			h.Get("Content-Security-Policy") != "frame-ancestors 'none'" {
			t.Fatalf("%s: cabeçalhos de segurança ausentes: %v", p, h)
		}
	}
	wantErr(t, e.do("GET", "/api", nil, nil, false), 404, "rota não encontrada")
	wantErr(t, e.mem("GET", "/api/cards?project=abc%3Cb%3E", nil), 400, "filtro inválido")
	// logout limpa o cookie mesmo com sessão desconhecida
	rr := e.do("POST", "/api/logout", nil, &http.Cookie{Name: auth.CookieName, Value: "xyz"}, true)
	if rr.Code != 204 {
		t.Fatalf("logout: %d", rr.Code)
	}
}

func TestCanceledCardApproveReturn(t *testing.T) {
	e := novoEnv(t)
	c := e.novoCard("a")
	if err := e.st.SetColumn(c.Key, domain.Revisao); err != nil {
		t.Fatal(err)
	}
	if rr := e.mem("POST", "/api/cards/"+c.Key+"/cancel", nil); rr.Code != 200 {
		t.Fatalf("cancel: %d %s", rr.Code, rr.Body)
	}
	wantErr(t, e.mem("POST", "/api/cards/"+c.Key+"/approve", nil), 409, "o card foi cancelado")
	// Devolver card (não item): um card do dispositivo, cancelado pelo store
	// (a rota de cancelar recusa card sincronizado).
	dev, _ := e.cardComCusto(domain.Revisao, nil)
	if _, err := e.st.Cancel(dev, e.membro.ID, "web", time.Now()); err != nil {
		t.Fatal(err)
	}
	wantErr(t, e.mem("POST", "/api/cards/"+dev+"/return", map[string]string{"question": "por quê?"}), 409, "o card foi cancelado")
}

func TestPatchProjectPartial(t *testing.T) {
	e := novoEnv(t)
	rr := e.adm("PATCH", "/api/projects/"+itoa(e.proj.ID), map[string]string{"name": "Só nome"})
	p := jsonOf[store.Project](t, rr)
	if rr.Code != 200 || p.Name != "Só nome" || p.RepoURL != "github.com/org/loja" {
		t.Fatalf("patch parcial: %d %s", rr.Code, rr.Body)
	}
	rr = e.adm("PATCH", "/api/projects/"+itoa(e.proj.ID), map[string]string{"repo_url": "https://github.com/org/nova.git"})
	p = jsonOf[store.Project](t, rr)
	if p.Name != "Só nome" || p.RepoURL != "github.com/org/nova" {
		t.Fatalf("patch repo: %s", rr.Body)
	}
}

func TestTextLimits(t *testing.T) {
	e := novoEnv(t)
	longo := func(n int) string { return strings.Repeat("é", n) }
	card := func(title, goal string) map[string]any {
		return map[string]any{"project_id": e.proj.ID, "title": title, "goal": goal}
	}
	wantErr(t, e.mem("POST", "/api/cards", card(longo(201), "g")), 400, "título: no máximo 200 caracteres")
	wantErr(t, e.mem("POST", "/api/cards", card("a\nb", "g")), 400, "o título deve ter uma linha só")
	wantErr(t, e.mem("POST", "/api/cards", card("t", longo(4001))), 400, "objetivo: no máximo 4000 caracteres")
	if rr := e.mem("POST", "/api/cards", card(longo(200), longo(4000))); rr.Code != 201 {
		t.Fatalf("no limite: %d %s", rr.Code, rr.Body)
	}
	e.novoCard("x")
	wantErr(t, e.mem("PATCH", "/api/cards/PRD-2", map[string]any{"done_when": longo(4001)}), 400, "critério de pronto: no máximo 4000 caracteres")
	wantErr(t, e.mem("POST", "/api/cards/PRD-2/questions", map[string]any{"text": longo(2001), "addressed_to": "dev"}), 400, "pergunta: no máximo 2000 caracteres")
	wantErr(t, e.mem("POST", "/api/cards/PRD-2/return", map[string]any{"reason": longo(2001)}), 400, "pergunta: no máximo 2000 caracteres")
	wantErr(t, e.mem("POST", "/api/questions/1/answer", map[string]any{"answer": longo(2001)}), 400, "resposta: no máximo 2000 caracteres")
	wantErr(t, e.adm("POST", "/api/projects", map[string]string{"name": longo(121), "repo_url": "github.com/a/b"}), 400, "nome do projeto: no máximo 120 caracteres")
	wantErr(t, e.adm("POST", "/api/projects", map[string]string{"name": "n", "repo_url": "github.com/a/" + longo(501)}), 400, "URL do repositório: no máximo 500 caracteres")
}

// loginDe faz POST /api/login com RemoteAddr e X-Forwarded-For escolhidos.
func loginDe(h http.Handler, remote, xff, email, pw string) *httptest.ResponseRecorder {
	return postDe(h, remote, xff, "/api/login", map[string]string{"email": email, "password": pw})
}

// postDe faz um POST JSON com cabeçalho anti-CSRF, RemoteAddr e X-Forwarded-For escolhidos.
func postDe(h http.Handler, remote, xff, path string, body any) *httptest.ResponseRecorder {
	raw, _ := json.Marshal(body)
	r := httptest.NewRequest("POST", path, bytes.NewReader(raw))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Nobre-Team", "1")
	r.RemoteAddr = remote
	if xff != "" {
		r.Header.Set("X-Forwarded-For", xff)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, r)
	return rr
}

// encheTeto gasta as 30 tentativas do e-mail vindas de 6 IPs de atacante.
func encheTeto(t *testing.T, h http.Handler, email string) {
	t.Helper()
	for i := 0; i < 30; i++ {
		wantErr(t, loginDe(h, "203.0.113."+strconv.Itoa(100+i/5)+":1", "", email, "errada"), 401, "")
	}
}

// O convite aceito de um IP vira par conhecido: com o teto do e-mail cheio, o
// novo membro entra desse IP; de IP nunca visto, 429.
func TestInviteAccept_GravaParConhecido(t *testing.T) {
	e := novoEnv(t)
	rr := e.adm("POST", "/api/invites", map[string]string{"email": "novo@x.com", "role": "membro"})
	if rr.Code != 200 {
		t.Fatalf("convite: %d %s", rr.Code, rr.Body)
	}
	tok := strings.TrimPrefix(jsonOf[map[string]string](t, rr)["link"], "https://time.example.com/convite/")
	encheTeto(t, e.h, "novo@x.com")
	if rr := postDe(e.h, "198.51.100.40:1", "", "/api/invites/"+tok+"/accept",
		map[string]string{"name": "Nova", "password": "outra-senha-9"}); rr.Code != 200 {
		t.Fatalf("accept: %d %s", rr.Code, rr.Body)
	}
	if rr := loginDe(e.h, "198.51.100.40:2", "", "novo@x.com", "outra-senha-9"); rr.Code != 200 {
		t.Fatalf("IP do aceite: %d %s", rr.Code, rr.Body)
	}
	wantErr(t, loginDe(e.h, "198.51.100.41:1", "", "novo@x.com", "outra-senha-9"), 429, "")
}

// O reset usado atrás de proxy confiável guarda o IP do cliente (X-Forwarded-For).
func TestResetPassword_GravaParConhecidoAtrasDoProxy(t *testing.T) {
	e := novoEnv(t)
	trusted, err := ParseTrustedProxies("10.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	h := New(e.st, e.a, Deps{Now: func() time.Time { return time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC) },
		PublicURL: "https://time.example.com", TrustedProxies: trusted})
	tok, err := e.a.CreatePasswordReset("m@x.com")
	if err != nil {
		t.Fatal(err)
	}
	if rr := postDe(h, "10.0.0.1:5000", "198.51.100.50", "/api/resets/"+tok, map[string]string{"password": "senha-nova-beto"}); rr.Code != 200 {
		t.Fatalf("reset: %d %s", rr.Code, rr.Body)
	}
	encheTeto(t, h, "m@x.com")
	if rr := loginDe(h, "10.0.0.1:5000", "198.51.100.50", "m@x.com", "senha-nova-beto"); rr.Code != 200 {
		t.Fatalf("IP do reset: %d %s", rr.Code, rr.Body)
	}
	wantErr(t, loginDe(h, "10.0.0.1:5000", "198.51.100.51", "m@x.com", "senha-nova-beto"), 429, "")
}

func (e *env) falhas() int {
	var n int
	if err := e.st.DB.QueryRow(`SELECT COUNT(*) FROM login_failures`).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func TestLogin_EmailGiganteNaoGrava(t *testing.T) {
	e := novoEnv(t)
	email := strings.Repeat("a", 1000000) + "@x.com"
	wantErr(t, e.do("POST", "/api/login", map[string]string{"email": email, "password": "x"}, nil, true), 401, "e-mail ou senha incorretos")
	wantErr(t, e.do("POST", "/api/login", map[string]string{"email": "sem arroba", "password": "x"}, nil, true), 401, "e-mail ou senha incorretos")
	if n := e.falhas(); n != 0 {
		t.Fatalf("e-mail implausível gravou %d linhas", n)
	}
}

func TestLogin_Ocupado503(t *testing.T) {
	e := novoEnv(t)
	now := func() time.Time { return time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC) }
	a := auth.NewAuth(e.st, now, false)
	a.MaxConcurrent, a.BusyTimeout = 1, 20*time.Millisecond
	entrou, solta := make(chan struct{}), make(chan struct{})
	a.SetCompareForTest(func(hash, pw []byte) error { close(entrou); <-solta; return bcrypt.ErrMismatchedHashAndPassword })
	h := New(e.st, a, Deps{Now: now, PublicURL: "https://time.example.com"})
	done := make(chan int, 1)
	go func() { done <- loginDe(h, "192.0.2.1:1", "", "m@x.com", "errada").Code }()
	<-entrou
	wantErr(t, loginDe(h, "192.0.2.2:1", "", "m@x.com", "senha-segura-1"), 503, "servidor ocupado, tente de novo")
	close(solta)
	if code := <-done; code != 401 {
		t.Fatalf("primeiro login: %d", code)
	}
}

func TestLogin_BloqueioPorIPEProxy(t *testing.T) {
	e := novoEnv(t)
	for i := 0; i < 5; i++ {
		wantErr(t, loginDe(e.h, "203.0.113.1:1000", "", "m@x.com", "errada"), 401, "")
	}
	wantErr(t, loginDe(e.h, "203.0.113.1:1000", "", "m@x.com", "senha-segura-1"), 429, "")
	if rr := loginDe(e.h, "203.0.113.2:1000", "", "m@x.com", "senha-segura-1"); rr.Code != 200 {
		t.Fatalf("senha certa de outro IP: %d %s", rr.Code, rr.Body)
	}
	// sem proxy confiável o X-Forwarded-For é ignorado: trocar o cabeçalho não fura o limite
	wantErr(t, loginDe(e.h, "203.0.113.1:1000", "198.51.100.9", "m@x.com", "senha-segura-1"), 429, "")

	// atrás de proxy confiável, o IP é o do X-Forwarded-For
	trusted, err := ParseTrustedProxies("10.0.0.1, 10.1.0.0/16")
	if err != nil {
		t.Fatal(err)
	}
	h := New(e.st, e.a, Deps{Now: func() time.Time { return time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC) },
		PublicURL: "https://time.example.com", TrustedProxies: trusted})
	for i := 0; i < 5; i++ {
		wantErr(t, loginDe(h, "10.0.0.1:5000", "198.51.100.7", "admin@x.com", "errada"), 401, "")
	}
	wantErr(t, loginDe(h, "10.0.0.1:5000", "198.51.100.7", "admin@x.com", "senha-segura-1"), 429, "")
	// entrada da esquerda forjada pelo cliente não muda o IP contado
	wantErr(t, loginDe(h, "10.0.0.1:5000", "1.2.3.4, 198.51.100.7, 10.1.2.3", "admin@x.com", "senha-segura-1"), 429, "")
	if rr := loginDe(h, "10.0.0.1:5000", "198.51.100.8", "admin@x.com", "senha-segura-1"); rr.Code != 200 {
		t.Fatalf("outro cliente atrás do proxy: %d %s", rr.Code, rr.Body)
	}
}

func TestLogin_TetoPorEmailAPI(t *testing.T) {
	e := novoEnv(t)
	for i := 0; i < 30; i++ {
		wantErr(t, loginDe(e.h, "203.0.113."+strconv.Itoa(i/5)+":1", "", "m@x.com", "errada"), 401, "")
	}
	wantErr(t, loginDe(e.h, "192.0.2.200:1", "", "m@x.com", "senha-segura-1"), 429, "muitas tentativas; tente de novo em alguns minutos")
}

func TestClientIP(t *testing.T) {
	trusted, err := ParseTrustedProxies("127.0.0.1,10.0.0.0/8,::1")
	if err != nil {
		t.Fatal(err)
	}
	casos := []struct{ remote, xff, quer string }{
		{"203.0.113.5:80", "", "203.0.113.5"},
		{"203.0.113.5:80", "1.1.1.1", "203.0.113.5"},               // não confiável: ignora o cabeçalho
		{"127.0.0.1:80", "198.51.100.1", "198.51.100.1"},           // proxy local
		{"127.0.0.1:80", "6.6.6.6, 198.51.100.1", "198.51.100.1"},  // esquerda forjada
		{"127.0.0.1:80", "198.51.100.1, 10.2.3.4", "198.51.100.1"}, // pula proxies confiáveis
		{"127.0.0.1:80", "10.2.3.4", "127.0.0.1"},                  // só proxies: fica o RemoteAddr
		{"127.0.0.1:80", "", "127.0.0.1"},
		{"127.0.0.1:80", "lixo, 198.51.100.1", "198.51.100.1"},
		{"127.0.0.1:80", "198.51.100.1, lixo", "127.0.0.1"},
		{"[::1]:80", "::ffff:198.51.100.3", "198.51.100.3"},
		{"[::ffff:203.0.113.9]:80", "", "203.0.113.9"},
	}
	for _, c := range casos {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := ClientIP(r, trusted); got != c.quer {
			t.Errorf("%s / %q: %q, quero %q", c.remote, c.xff, got, c.quer)
		}
	}
	// dois cabeçalhos X-Forwarded-For contam como uma lista só
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "127.0.0.1:1"
	r.Header.Add("X-Forwarded-For", "6.6.6.6")
	r.Header.Add("X-Forwarded-For", "198.51.100.4")
	if got := ClientIP(r, trusted); got != "198.51.100.4" {
		t.Fatalf("dois cabeçalhos: %q", got)
	}
	if _, err := ParseTrustedProxies("10.0.0.1, nada"); err == nil {
		t.Fatal("lista inválida aceita")
	}
	if p, err := ParseTrustedProxies(" "); err != nil || len(p) != 0 {
		t.Fatalf("vazio: %v %v", p, err)
	}
}

type detalhe struct {
	Card    store.Card     `json:"card"`
	Changes []store.Change `json:"changes"`
}

func TestRemoveMember_HistoricoDoResponsavel(t *testing.T) {
	e := novoEnv(t)
	c := e.novoCard("a")
	e.mem("PATCH", "/api/cards/"+c.Key, map[string]any{"assignee_id": e.membro.ID})
	if rr := e.adm("DELETE", "/api/members/"+itoa(e.membro.ID), nil); rr.Code != 204 {
		t.Fatalf("remover: %d %s", rr.Code, rr.Body)
	}
	d := jsonOf[detalhe](t, e.adm("GET", "/api/cards/"+c.Key, nil))
	last := d.Changes[len(d.Changes)-1]
	if d.Card.AssigneeID != nil || last.Field != "assignee_id" || last.Old != itoa(e.membro.ID) || last.New != "" ||
		last.MemberID != e.admin.ID || last.Origin != "web" {
		t.Fatalf("detalhe = %+v", d)
	}
}

// Com outro admin no time, o admin ainda não remove a si mesmo: a conta continua.
func TestRemoveMember_AdminNaoRemoveASiMesmo(t *testing.T) {
	e := novoEnv(t)
	hash, _ := auth.HashPassword("senha-segura-1")
	if _, err := e.st.CreateMember("adm2@x.com", "Caio", "admin", hash, time.Now()); err != nil {
		t.Fatal(err)
	}
	wantErr(t, e.adm("DELETE", "/api/members/"+itoa(e.admin.ID), nil), 409, "você não pode remover a si mesmo; peça a outro administrador")
	if rr := e.adm("GET", "/api/me", nil); rr.Code != 200 {
		t.Fatalf("admin deve continuar logado: %d %s", rr.Code, rr.Body)
	}
}

func TestRemoveMember_AnulaConvitesDele(t *testing.T) {
	e := novoEnv(t)
	hash, _ := auth.HashPassword("senha-segura-1")
	if _, err := e.st.CreateMember("adm2@x.com", "Caio", "admin", hash, time.Now()); err != nil {
		t.Fatal(err)
	}
	c2 := e.login("adm2@x.com")
	rr := e.do("POST", "/api/invites", map[string]string{"email": "novo@x.com", "role": "admin"}, c2, true)
	if rr.Code != 200 {
		t.Fatalf("convite: %d %s", rr.Code, rr.Body)
	}
	link := jsonOf[map[string]string](t, rr)["link"]
	tok := link[strings.LastIndex(link, "/")+1:]
	caio, _ := e.st.MemberByEmail("adm2@x.com")
	if rr := e.adm("DELETE", "/api/members/"+itoa(caio.ID), nil); rr.Code != 204 {
		t.Fatalf("remover: %d %s", rr.Code, rr.Body)
	}
	wantErr(t, e.do("GET", "/api/invites/"+tok, nil, nil, false), 410, "convite expirado")
	wantErr(t, e.do("POST", "/api/invites/"+tok+"/accept", map[string]string{"name": "Novo", "password": "senha-do-novo-1"}, nil, true),
		410, "convite expirado")
}

func TestConviteReativaRemovido(t *testing.T) {
	e := novoEnv(t)
	c := e.novoCard("a") // criado por Beto
	e.adm("DELETE", "/api/members/"+itoa(e.membro.ID), nil)
	rr := e.adm("POST", "/api/invites", map[string]string{"email": "m@x.com", "role": "membro"})
	if rr.Code != 200 {
		t.Fatalf("convite p/ removido: %d %s", rr.Code, rr.Body)
	}
	link := jsonOf[map[string]string](t, rr)["link"]
	tok := link[strings.LastIndex(link, "/")+1:]
	rr = e.do("POST", "/api/invites/"+tok+"/accept", map[string]string{"name": "Beto Silva", "password": "senha-nova-beto"}, nil, true)
	if rr.Code != 200 {
		t.Fatalf("accept: %d %s", rr.Code, rr.Body)
	}
	m := jsonOf[store.Member](t, rr)
	if m.ID != e.membro.ID || m.Name != "Beto Silva" || m.RemovedAt != nil {
		t.Fatalf("reativado = %+v", m)
	}
	if got := jsonOf[detalhe](t, e.adm("GET", "/api/cards/"+c.Key, nil)); got.Card.CreatedBy != e.membro.ID {
		t.Fatalf("card = %+v", got.Card)
	}
	wantErr(t, e.adm("POST", "/api/invites", map[string]string{"email": "m@x.com", "role": "membro"}), 400,
		"e-mail ou papel inválido, ou e-mail de um membro ativo")
}

func TestResetPasswordFlow(t *testing.T) {
	e := novoEnv(t)
	tok, err := e.a.CreatePasswordReset("m@x.com")
	if err != nil {
		t.Fatal(err)
	}
	info := jsonOf[map[string]string](t, e.do("GET", "/api/resets/"+tok, nil, nil, false))
	if info["email"] != "m@x.com" || info["name"] != "Beto" {
		t.Fatalf("info = %v", info)
	}
	wantErr(t, e.do("POST", "/api/resets/"+tok, map[string]string{"password": "curta"}, nil, false), 403, "")
	wantErr(t, e.do("POST", "/api/resets/"+tok, map[string]string{"password": "curta"}, nil, true), 400, "a senha precisa de ao menos 10 caracteres")
	rr := e.do("POST", "/api/resets/"+tok, map[string]string{"password": "senha-nova-beto"}, nil, true)
	if rr.Code != 200 {
		t.Fatalf("reset: %d %s", rr.Code, rr.Body)
	}
	var ck *http.Cookie
	for _, c := range rr.Result().Cookies() {
		if c.Name == auth.CookieName {
			ck = c
		}
	}
	if ck == nil || jsonOf[store.Member](t, e.do("GET", "/api/me", nil, ck, false)).ID != e.membro.ID {
		t.Fatal("reset deve logar")
	}
	wantErr(t, e.mem("GET", "/api/me", nil), 401, "") // sessão antiga caiu
	wantErr(t, e.do("GET", "/api/resets/"+tok, nil, nil, false), 404, "link inválido ou já usado")
	wantErr(t, e.do("POST", "/api/resets/"+tok, map[string]string{"password": "outra-senha-123"}, nil, true), 404, "link inválido ou já usado")
	wantErr(t, e.do("GET", "/api/resets/nada", nil, nil, false), 404, "link inválido ou já usado")
	if rr := loginDe(e.h, "192.0.2.1:1", "", "m@x.com", "senha-nova-beto"); rr.Code != 200 {
		t.Fatalf("login com a senha nova: %d", rr.Code)
	}
}

func TestResetPassword_Vencido(t *testing.T) {
	e := novoEnv(t)
	agora := time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)
	a := auth.NewAuth(e.st, func() time.Time { return agora }, false)
	h := New(e.st, a, Deps{Now: func() time.Time { return agora }, PublicURL: "https://time.example.com"})
	tok, err := a.CreatePasswordReset("m@x.com")
	if err != nil {
		t.Fatal(err)
	}
	agora = agora.Add(24 * time.Hour)
	r := httptest.NewRequest("GET", "/api/resets/"+tok, nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, r)
	wantErr(t, rr, 410, "link expirado")
}

func TestGetCard_ContaPerguntas(t *testing.T) {
	e := novoEnv(t)
	c := e.novoCard("a")
	e.mem("POST", "/api/cards/"+c.Key+"/questions", map[string]any{"text": "p1", "addressed_to": "dev"})
	e.st.AddQuestion(c.ID, e.membro.ID, "p2", "sync", "dev", "product", time.Now())
	q3, _ := e.st.AddQuestion(c.ID, e.membro.ID, "p3", "sync", "dev", "product", time.Now())
	e.mem("POST", "/api/questions/"+itoa(q3.ID)+"/answer", map[string]any{"answer": "ok"})
	d := jsonOf[detalhe](t, e.mem("GET", "/api/cards/"+c.Key, nil))
	if d.Card.OpenQuestions != 2 || d.Card.OpenQuestionsForProduct != 1 {
		t.Fatalf("contagens = %d/%d", d.Card.OpenQuestions, d.Card.OpenQuestionsForProduct)
	}
	l := jsonOf[[]store.Card](t, e.mem("GET", "/api/cards", nil))
	if l[0].OpenQuestions != d.Card.OpenQuestions || l[0].OpenQuestionsForProduct != d.Card.OpenQuestionsForProduct {
		t.Fatalf("listagem difere: %+v", l[0])
	}
}

func TestReferrerPolicy(t *testing.T) {
	e := novoEnv(t)
	for _, p := range []string{"/redefinir/abc", "/convite/abc", "/api/me"} {
		if got := e.do("GET", p, nil, nil, false).Header().Get("Referrer-Policy"); got != "no-referrer" {
			t.Fatalf("%s: Referrer-Policy = %q", p, got)
		}
	}
}

func TestNameLimitsAPI(t *testing.T) {
	e := novoEnv(t)
	longo := strings.Repeat("é", 121)
	wantErr(t, e.adm("PUT", "/api/settings", map[string]string{"name": longo, "key_prefix": "ABC"}), 400, "nome do time: no máximo 120 caracteres")
	rr := e.adm("POST", "/api/invites", map[string]string{"email": "n@x.com", "role": "membro"})
	link := jsonOf[map[string]string](t, rr)["link"]
	tok := link[strings.LastIndex(link, "/")+1:]
	wantErr(t, e.do("POST", "/api/invites/"+tok+"/accept", map[string]string{"name": longo, "password": "senha-boa-123"}, nil, true),
		400, "nome: no máximo 120 caracteres")
	wantErr(t, e.do("POST", "/api/invites/"+tok+"/accept", map[string]string{"name": "a\nb", "password": "senha-boa-123"}, nil, true),
		400, "o nome deve ter uma linha só")
}

func TestSettings_RecusaPrefixoNAC(t *testing.T) {
	e := novoEnv(t)
	for _, p := range []string{"NAC", "nac", "Nac"} {
		wantErr(t, e.adm("PUT", "/api/settings", map[string]string{"name": "T", "key_prefix": p}), 400,
			"NAC é a chave local do Cockpit; escolha outro prefixo")
	}
	if rr := e.adm("PUT", "/api/settings", map[string]string{"name": "T", "key_prefix": "PRD"}); rr.Code != 200 {
		t.Fatalf("PRD = %d %s", rr.Code, rr.Body)
	}
}

func TestSettings_ConfigDoTime(t *testing.T) {
	e := novoEnv(t)
	g := jsonOf[map[string]any](t, e.adm("GET", "/api/settings", nil))
	if g["po_member_id"] != nil || g["timezone"] != "America/Sao_Paulo" || g["sprint_days"] != float64(14) || g["forecast_mode"] != "nenhuma" {
		t.Fatalf("padrão = %v", g)
	}
	rr := e.adm("PUT", "/api/settings", map[string]any{"name": "T", "key_prefix": "ABC",
		"po_member_id": e.membro.ID, "timezone": "America/Manaus", "sprint_days": 10})
	if rr.Code != 200 {
		t.Fatalf("put: %d %s", rr.Code, rr.Body)
	}
	g = jsonOf[map[string]any](t, e.adm("GET", "/api/settings", nil))
	if g["po_member_id"] != float64(e.membro.ID) || g["timezone"] != "America/Manaus" || g["sprint_days"] != float64(10) {
		t.Fatalf("config = %v", g)
	}
	// ausente não mexe
	e.adm("PUT", "/api/settings", map[string]any{"name": "T2", "key_prefix": "ABC"})
	g = jsonOf[map[string]any](t, e.adm("GET", "/api/settings", nil))
	if g["po_member_id"] != float64(e.membro.ID) || g["timezone"] != "America/Manaus" || g["sprint_days"] != float64(10) || g["name"] != "T2" {
		t.Fatalf("ausente mexeu: %v", g)
	}
	// null limpa o PO
	if rr := e.adm("PUT", "/api/settings", map[string]any{"name": "T2", "key_prefix": "ABC", "po_member_id": nil}); rr.Code != 200 {
		t.Fatalf("null: %d %s", rr.Code, rr.Body)
	}
	g = jsonOf[map[string]any](t, e.adm("GET", "/api/settings", nil))
	if g["po_member_id"] != nil || g["timezone"] != "America/Manaus" {
		t.Fatalf("após null = %v", g)
	}
}

func TestSettings_ConfigInvalida(t *testing.T) {
	e := novoEnv(t)
	put := func(extra map[string]any) *httptest.ResponseRecorder {
		b := map[string]any{"name": "Novo nome", "key_prefix": "ABC"}
		for k, v := range extra {
			b[k] = v
		}
		return e.adm("PUT", "/api/settings", b)
	}
	wantErr(t, put(map[string]any{"timezone": "Marte/Olympus"}), 400, "fuso inválido")
	wantErr(t, put(map[string]any{"sprint_days": 0}), 400, "a duração do sprint deve ser de 1 a 60 dias")
	wantErr(t, put(map[string]any{"sprint_days": 61}), 400, "a duração do sprint deve ser de 1 a 60 dias")
	wantErr(t, put(map[string]any{"po_member_id": 9999}), 400, "esse membro foi removido e não pode ser PO")
	hash, _ := auth.HashPassword("senha-segura-1")
	m, err := e.st.CreateMember("c@x.com", "Cris", "membro", hash, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.RemoveMember(m.ID, e.admin.ID, "web", time.Now()); err != nil {
		t.Fatal(err)
	}
	wantErr(t, put(map[string]any{"po_member_id": m.ID}), 400, "esse membro foi removido e não pode ser PO")
	// recusa não grava nada
	if g := jsonOf[map[string]any](t, e.adm("GET", "/api/settings", nil)); g["name"] == "Novo nome" {
		t.Fatalf("gravou pela metade: %v", g)
	}
}

func TestSettings_SemPODepoisDeRemover(t *testing.T) {
	e := novoEnv(t)
	if rr := e.adm("PUT", "/api/settings", map[string]any{"name": "T", "key_prefix": "ABC", "po_member_id": e.membro.ID}); rr.Code != 200 {
		t.Fatalf("put: %d %s", rr.Code, rr.Body)
	}
	if rr := e.adm("DELETE", "/api/members/"+itoa(e.membro.ID), nil); rr.Code/100 != 2 {
		t.Fatalf("remover: %d %s", rr.Code, rr.Body)
	}
	if rr := e.adm("PUT", "/api/settings", map[string]any{"name": "Time novo", "key_prefix": "ABC"}); rr.Code != 200 {
		t.Fatalf("salvar sem PO: %d %s", rr.Code, rr.Body)
	}
	g := jsonOf[map[string]any](t, e.adm("GET", "/api/settings", nil))
	if g["po_member_id"] != nil || g["name"] != "Time novo" {
		t.Fatalf("config = %v", g)
	}
	// PO removido gravado antes da correção: salvar sem po_member_id não trava.
	hash, _ := auth.HashPassword("senha-segura-1")
	m, _ := e.st.CreateMember("c@x.com", "Cris", "membro", hash, time.Now())
	e.st.DB.Exec(`UPDATE settings SET po_member_id = ? WHERE id = 1`, m.ID)
	e.st.DB.Exec(`UPDATE members SET removed_at = '2026-01-01T00:00:00.000000000Z' WHERE id = ?`, m.ID)
	if rr := e.adm("PUT", "/api/settings", map[string]any{"name": "Time 3", "key_prefix": "ABC"}); rr.Code != 200 {
		t.Fatalf("salvar com PO antigo: %d %s", rr.Code, rr.Body)
	}
}

func TestSettings_ForecastModeRecusado(t *testing.T) {
	e := novoEnv(t)
	wantErr(t, e.adm("PUT", "/api/settings", map[string]any{"name": "T", "key_prefix": "ABC", "forecast_mode": "pontos"}), 400, "JSON inválido")
}
