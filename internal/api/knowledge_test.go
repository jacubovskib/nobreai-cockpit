package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/blocks"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/confluence"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/confluencetest"
	"github.com/nobretech/nobreai-cockpit/internal/store"
	"github.com/nobretech/nobreai-cockpit/internal/testpath"
)

const (
	kEmail = "pessoa@exemplo.com"
	kToken = "tok-NUNCA-NA-API-5e2b"
)

// kAPI é a API com o Second Brain ligado a um Confluence simulado.
type kAPI struct {
	*testAPI
	f         *confluencetest.Fake
	svc       *knowledge.Service
	sw        *knowledge.Sweeper
	credsPath string
	bodies    []string // corpo de toda resposta de req
	// logf é o log do cliente, do agendador e do Service: o do teste (só
	// aparece com -v ou na falha); o teste de vazamento troca por log.Printf.
	logf func(string, ...any)
}

func newKnowledgeAPI(t *testing.T) *kAPI {
	t.Helper()
	// Nunca a credencial real: o caminho padrão vem do XDG_CONFIG_HOME do teste.
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	st, err := store.Open(t.TempDir() + "/cockpit.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	hub := NewHub()
	t.Cleanup(hub.Close)
	f := confluencetest.New(t)
	f.Auth(kEmail, kToken)
	a := &kAPI{f: f, logf: t.Logf}
	logf := func(format string, args ...any) { a.logf(format, args...) }
	shared := &knowledge.SharedSource{CredsPath: knowledge.DefaultCredsPath(), NewSource: func(c knowledge.Creds) knowledge.Source {
		cl := confluence.New(c)
		cl.MinGap = 0
		cl.AllowLoopbackHTTP = true
		cl.Logf = logf
		return cl
	}}
	a.sw = &knowledge.Sweeper{St: st, Source: shared.Get, IfCurrent: shared.IfCurrent, Publish: hub.Publish, Logf: logf}
	a.svc = &knowledge.Service{St: st, Shared: shared, AllowLoopbackHTTP: true, Sweeper: a.sw, Logf: logf}
	h := New(st, Deps{Now: func() time.Time { return testNow }, Hub: hub, Knowledge: a.svc})
	a.testAPI, a.credsPath = &testAPI{st: st, h: h, hub: hub}, shared.CredsPath
	return a
}

// req faz a requisição e guarda o corpo da resposta para o teste de vazamento.
func (a *kAPI) req(t *testing.T, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	rec := a.do(t, method, path, body, 0)
	a.bodies = append(a.bodies, rec.Body.String())
	return rec
}

func (a *kAPI) login(t *testing.T) {
	t.Helper()
	rec := a.req(t, "POST", "/api/knowledge/login", map[string]string{"site": a.f.URL(), "email": kEmail, "token": kToken})
	if rec.Code != 200 {
		t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}
}

// runSweeper põe o laço do agendador no ar até o fim do teste (antes do
// st.Close: os Cleanup rodam do último para o primeiro).
func (a *kAPI) runSweeper(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.sw.Run(ctx)
	}()
	t.Cleanup(func() { cancel(); <-done })
}

// waitFor espera cond ficar verdadeira (até 10 s).
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("esperando %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// fullDone diz se uma varredura completa terminou ok e nenhuma está rodando.
func (a *kAPI) fullDone(t *testing.T) func() bool {
	return func() bool {
		l, err := a.st.ListSweeps(50)
		if err != nil {
			t.Fatal(err)
		}
		full := false
		for _, sw := range l {
			if sw.Status == "rodando" {
				return false
			}
			full = full || sw.Scope == "" && sw.Status == "ok"
		}
		return full
	}
}

func (a *kAPI) docs(t *testing.T) []domain.KnowledgeDocument {
	t.Helper()
	ds, err := a.st.ListDocuments(store.DocFilter{AllScopes: true})
	if err != nil {
		t.Fatal(err)
	}
	return ds
}

// seed grava uma página do item sem passar pelo Confluence.
func (a *kAPI) seed(t *testing.T, interestID int64, ext, title string, version int, texts ...string) int64 {
	t.Helper()
	src, err := a.st.EnsureKnowledgeSource("https://exemplo.atlassian.net", testNow)
	if err != nil {
		t.Fatal(err)
	}
	bs := make([]blocks.Block, len(texts))
	for i, tx := range texts {
		bs[i] = blocks.Block{SectionPath: blocks.StartSection, Ordinal: i, Text: tx, Hash: blocks.Hash(tx)}
	}
	id, _, err := a.st.ApplyPage(store.PageInput{SourceID: src, ExternalID: ext, Title: title, SpaceKey: "ENG",
		URL: "https://exemplo.atlassian.net/wiki/spaces/ENG/pages/" + ext, Version: version, ModifiedAt: testNow,
		Blocks: bs, InterestIDs: []int64{interestID}, Origin: "base"}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (a *kAPI) space(t *testing.T, key string, project *int64) domain.KnowledgeInterest {
	t.Helper()
	src, err := a.st.EnsureKnowledgeSource("https://exemplo.atlassian.net", testNow)
	if err != nil {
		t.Fatal(err)
	}
	in, err := a.st.AddInterest(domain.KnowledgeInterest{SourceID: src, Kind: "espaco", Value: key, ProjectID: project}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	return in
}

// syncBuf é o destino do log, lido no fim enquanto o agendador ainda escreve.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// dumpText junta todo valor de texto de todas as tabelas do banco.
func dumpText(t *testing.T, db *sql.DB) string {
	t.Helper()
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var n string
		rows.Scan(&n)
		tables = append(tables, n)
	}
	rows.Close()
	var out strings.Builder
	for _, tb := range tables {
		rs, err := db.Query(`SELECT * FROM "` + tb + `"`)
		if err != nil {
			continue // tabelas internas do FTS que não se leem direto
		}
		cols, _ := rs.Columns()
		for rs.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rs.Scan(ptrs...); err != nil {
				t.Fatal(err)
			}
			for _, v := range vals {
				switch x := v.(type) {
				case string:
					out.WriteString(x + "\n")
				case []byte:
					out.Write(x)
					out.WriteByte('\n')
				}
			}
		}
		rs.Close()
	}
	return out.String()
}

// Review Focus 4: o token só existe no confluence.json.
func TestLoginStoresFileNotDB(t *testing.T) {
	logs := &syncBuf{}
	log.SetOutput(logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	a := newKnowledgeAPI(t)
	a.logf = log.Printf // o log de verdade, que o teste lê
	for i := 1; i <= 3; i++ {
		a.f.AddPage(confluencetest.FakePage{ID: strconv.Itoa(i), Title: "Página " + strconv.Itoa(i), SpaceKey: "ENG"})
	}
	// Antes do login certo: um token errado e um site inválido.
	if rec := a.req(t, "POST", "/api/knowledge/login", map[string]string{"site": a.f.URL(), "email": kEmail, "token": kToken + "x"}); rec.Code != 401 {
		t.Fatalf("token errado: %d %s", rec.Code, rec.Body)
	}
	if rec := a.req(t, "POST", "/api/knowledge/login", map[string]string{"site": "ftp://" + kToken, "email": kEmail, "token": kToken}); rec.Code != 400 {
		t.Fatalf("site inválido: %d %s", rec.Code, rec.Body)
	}
	// A conta dá 500, e o corpo do erro do simulado repete o Authorization.
	a.f.FailNext(500, 0)
	if rec := a.req(t, "POST", "/api/knowledge/login", map[string]string{"site": a.f.URL(), "email": kEmail, "token": kToken}); rec.Code != 502 {
		t.Fatalf("conta com 500: %d %s", rec.Code, rec.Body)
	}
	a.login(t)

	info, err := os.Stat(a.credsPath)
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatalf("confluence.json: %v %v", info, err)
	}
	if dir, err := os.Stat(filepath.Dir(a.credsPath)); err != nil || (runtime.GOOS != "windows" && dir.Mode().Perm() != 0o700) {
		t.Fatalf("pasta: %v %v", dir, err)
	}

	if rec := a.req(t, "POST", "/api/knowledge/interests", map[string]string{"kind": "espaco", "value": "ENG"}); rec.Code != 201 {
		t.Fatalf("item: %d %s", rec.Code, rec.Body)
	}
	a.runSweeper(t)
	waitFor(t, "as páginas", func() bool { return len(a.docs(t)) == 3 })
	// O laço roda o pedido do item e depois a primeira completa; só depois
	// dela fica parado (o intervalo é de uma hora).
	waitFor(t, "a primeira completa", a.fullDone(t))

	// Caminhos com erro, que poderiam levar o cabeçalho: o corpo do erro do
	// simulado repete o Authorization.
	a.f.FailNext(500, 0)
	if rec := a.req(t, "GET", "/api/knowledge/spaces", nil); rec.Code != 502 {
		t.Fatalf("spaces com 500: %d %s", rec.Code, rec.Body)
	}
	a.f.FailNext(400, 0)
	if rec := a.req(t, "GET", "/api/knowledge/pages?title=P%C3%A1gina", nil); rec.Code != 502 {
		t.Fatalf("pages com 400: %d %s", rec.Code, rec.Body)
	}
	a.f.FailNext(500, 0)
	if rec := a.req(t, "POST", "/api/knowledge/interests", map[string]string{"link": a.f.URL() + "/wiki/x/AQAAAA"}); rec.Code != 400 {
		t.Fatalf("link curto com 500: %d %s", rec.Code, rec.Body)
	}
	a.f.FailNext(500, 0)
	if rec := a.req(t, "POST", "/api/knowledge/sweeps", nil); rec.Code != 200 {
		t.Fatalf("sweeps: %d %s", rec.Code, rec.Body)
	}
	waitFor(t, "a varredura com falha", func() bool {
		l, _ := a.st.ListSweeps(1)
		return len(l) == 1 && l[0].Status != "rodando" && l[0].Status != "ok"
	})

	docs := a.docs(t)
	for _, p := range []string{
		"/api/knowledge/status", "/api/knowledge/interests", "/api/knowledge/spaces", "/api/knowledge/pages?title=P%C3%A1gina",
		"/api/knowledge/sweeps", "/api/knowledge/documents", "/api/knowledge/documents/" + strconv.FormatInt(docs[0].ID, 10),
		"/api/knowledge/blocks?q=p%C3%A1gina", "/api/config-log",
	} {
		if rec := a.req(t, "GET", p, nil); rec.Code != 200 {
			t.Fatalf("GET %s: %d %s", p, rec.Code, rec.Body)
		}
	}
	basic := base64.StdEncoding.EncodeToString([]byte(kEmail + ":" + kToken))
	check := func(where, text string) {
		t.Helper()
		for _, secret := range []string{kToken, basic} {
			if strings.Contains(text, secret) {
				t.Errorf("o token apareceu em %s: %.300s", where, text)
			}
		}
	}
	// O banco cheio, antes de apagar a curadoria no fim.
	check("banco antes de apagar", dumpText(t, a.st.DB))

	// As escritas da curadoria: revisar, arquivar, tirar o item e apagar tudo.
	_, cur, _, err := a.st.GetDocument(docs[0].ID)
	if err != nil || len(cur) == 0 {
		t.Fatalf("blocos: %v %v", cur, err)
	}
	ins, _ := a.st.ListInterests()
	for _, w := range []struct {
		method, path string
		body         any
	}{
		{"PATCH", "/api/knowledge/blocks/" + strconv.FormatInt(cur[0].ID, 10), map[string]bool{"archived": true}},
		{"POST", "/api/knowledge/documents/" + strconv.FormatInt(docs[1].ID, 10) + "/review", map[string]string{"action": "tirar"}},
		{"DELETE", "/api/knowledge/interests/" + strconv.FormatInt(ins[0].ID, 10) + "?dry_run=1", nil},
		{"DELETE", "/api/knowledge/interests/" + strconv.FormatInt(ins[0].ID, 10), nil},
		{"DELETE", "/api/knowledge?confirm=" + strings.TrimPrefix(a.f.URL(), "http://"), nil},
	} {
		if rec := a.req(t, w.method, w.path, w.body); rec.Code != 200 {
			t.Fatalf("%s %s: %d %s", w.method, w.path, rec.Code, rec.Body)
		}
	}
	if rec := a.req(t, "POST", "/api/knowledge/logout", nil); rec.Code != 200 {
		t.Fatalf("logout: %d %s", rec.Code, rec.Body)
	}

	for i, b := range a.bodies {
		check(fmt.Sprintf("resposta %d", i), b)
	}
	check("banco", dumpText(t, a.st.DB))
	check("log", logs.String())
	if !strings.Contains(logs.String(), "conhecimento") {
		t.Fatalf("o log capturado não tem nada do conhecimento: %q", logs.String())
	}
	// Prova de que o teste olhou onde devia: o simulado devolveu o cabeçalho
	// no corpo do erro, e as linhas do histórico de configuração existem.
	kinds := map[string]bool{}
	for _, e := range a.logKinds(t) {
		kinds[e.Kind] = true
	}
	for _, k := range []string{domain.LogKnowledgeLogin, domain.LogKnowledgeInterestAdd, domain.LogKnowledgeInterestRemove,
		domain.LogKnowledgeWipe, domain.LogKnowledgeLogout} {
		if !kinds[k] {
			t.Errorf("config_log sem %s: %v", k, kinds)
		}
	}
}

func TestLoginRejectedNoFile(t *testing.T) {
	a := newKnowledgeAPI(t)
	rec := a.req(t, "POST", "/api/knowledge/login", map[string]string{"site": a.f.URL(), "email": kEmail, "token": "senha-errada"})
	if rec.Code != 401 || decode[map[string]string](t, rec)["error"] != "o Confluence recusou o e-mail ou o token" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(a.credsPath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("o login recusado gravou o arquivo: %v", err)
	}
	if c, _ := a.st.GetKnowledgeConnection(); c.State != "sem_credencial" {
		t.Fatalf("conexão = %+v", c)
	}
	// Sem conexão com o Confluence: 502.
	a.f.Close()
	if rec := a.req(t, "POST", "/api/knowledge/login", map[string]string{"site": a.f.URL(), "email": kEmail, "token": kToken}); rec.Code != 502 {
		t.Fatalf("sem conexão: %d %s", rec.Code, rec.Body)
	}
	// Corpo que não é JSON: a mensagem não repete o corpo.
	req := httptest.NewRequest("POST", "/api/knowledge/login", strings.NewReader(`{"token":"`+kToken))
	req.Host, req.RemoteAddr = "127.0.0.1:7420", "127.0.0.1:50000"
	req.Header.Set("Content-Type", "application/json")
	bad := httptest.NewRecorder()
	a.h.ServeHTTP(bad, req)
	if bad.Code != 400 || strings.Contains(bad.Body.String(), kToken) {
		t.Fatalf("JSON quebrado: %d %s", bad.Code, bad.Body)
	}
}

func TestAddInterestStartsSweep(t *testing.T) {
	a := newKnowledgeAPI(t)
	a.login(t)
	a.f.AddPage(confluencetest.FakePage{ID: "10", Title: "Arquitetura", SpaceKey: "ENG"})
	a.f.AddPage(confluencetest.FakePage{ID: "11", Title: "Deploy", SpaceKey: "ENG"})
	a.f.AddPage(confluencetest.FakePage{ID: "20", Title: "Plantão", SpaceKey: "OPS"})
	p := a.project(t)
	// A de tudo que o login pediu roda e termina sem itens; depois o laço
	// espera o intervalo (uma hora).
	a.runSweeper(t)
	waitFor(t, "a completa do login", a.fullDone(t))

	events, stop := a.hub.Subscribe()
	defer stop()
	var mu sync.Mutex
	var seen []string
	go func() {
		for k := range events {
			mu.Lock()
			seen = append(seen, k)
			mu.Unlock()
		}
	}()
	rec := a.req(t, "POST", "/api/knowledge/interests", map[string]any{"kind": "espaco", "value": "ENG", "project_id": p.ID})
	if rec.Code != 201 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	in := decode[domain.KnowledgeInterest](t, rec)
	if in.Kind != "espaco" || in.Value != "ENG" || in.ProjectID == nil || *in.ProjectID != p.ID {
		t.Fatalf("item = %+v", in)
	}
	if rec := a.req(t, "POST", "/api/knowledge/interests", map[string]any{"kind": "espaco", "value": "ENG", "project_id": p.ID}); rec.Code != 409 {
		t.Fatalf("repetido: %d %s", rec.Code, rec.Body)
	}
	// O item pediu a varredura dele, e o laço a rodou na hora.
	waitFor(t, "as páginas do ENG", func() bool { return len(a.docs(t)) == 2 })
	waitFor(t, "o fim da varredura do item", func() bool {
		l, _ := a.st.ListSweeps(1)
		return len(l) == 1 && l[0].Scope == strconv.FormatInt(in.ID, 10) && l[0].Status == "ok"
	})
	// knowledge do POST, e de novo no fim da varredura.
	waitFor(t, "o knowledge do fim da varredura", func() bool {
		mu.Lock()
		defer mu.Unlock()
		n := 0
		for _, k := range seen {
			if k == "knowledge" {
				n++
			}
		}
		return n >= 2
	})
	for _, d := range a.docs(t) {
		if d.SpaceKey != "ENG" || d.Status != domain.DocVerificado {
			t.Fatalf("documento = %+v", d)
		}
	}
	// Na lista do projeto e na de tudo; fora do outro projeto.
	if ds := decode[[]domain.KnowledgeDocument](t, a.req(t, "GET", "/api/knowledge/documents?project="+strconv.FormatInt(p.ID, 10), nil)); len(ds) != 2 {
		t.Fatalf("no projeto: %d", len(ds))
	}
	other, _ := a.st.CreateProject("web", testpath.Abs("/w/web"))
	if ds := decode[[]domain.KnowledgeDocument](t, a.req(t, "GET", "/api/knowledge/documents?project="+strconv.FormatInt(other.ID, 10), nil)); len(ds) != 0 {
		t.Fatalf("em outro projeto: %d", len(ds))
	}
	if ds := decode[[]domain.KnowledgeDocument](t, a.req(t, "GET", "/api/knowledge/documents?q=deploy", nil)); len(ds) != 1 || ds[0].Title != "Deploy" {
		t.Fatalf("busca: %+v", ds)
	}
	if rec := a.req(t, "GET", "/api/knowledge/documents?status=outro", nil); rec.Code != 400 {
		t.Fatalf("status desconhecido: %d", rec.Code)
	}
	st := decode[knowledge.Status](t, a.req(t, "GET", "/api/knowledge/status", nil))
	if st.Connection.State != "ok" || st.Pages != 2 || st.LastSweep == nil || st.Installed == nil {
		t.Fatalf("status = %+v", st)
	}
}

func TestAddLinkOtherSite400(t *testing.T) {
	a := newKnowledgeAPI(t)
	a.login(t)
	rec := a.req(t, "POST", "/api/knowledge/interests", map[string]string{"link": "https://outro.atlassian.net/wiki/spaces/ENG/pages/123/X"})
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "o link precisa ser uma página de 127.0.0.1") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	// O Windows não tem esses bits de permissão (knowledge.LoadCreds não os confere).
	if runtime.GOOS != "windows" {
		// confluence.json aberto para o grupo: 412 com o comando que corrige.
		if err := os.Chmod(a.credsPath, 0o644); err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{"/api/knowledge/spaces", "/api/knowledge/status"} {
			if rec := a.req(t, "GET", p, nil); rec.Code != 412 || !strings.Contains(rec.Body.String(), "rode chmod 600 "+a.credsPath) {
				t.Fatalf("%s com o arquivo aberto: %d %s", p, rec.Code, rec.Body)
			}
		}
		if err := os.Chmod(a.credsPath, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Sem login: 412.
	if rec := a.req(t, "POST", "/api/knowledge/logout", nil); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	if rec := a.req(t, "POST", "/api/knowledge/interests", map[string]string{"kind": "espaco", "value": "ENG"}); rec.Code != 412 {
		t.Fatalf("sem login: %d %s", rec.Code, rec.Body)
	}
	if rec := a.req(t, "GET", "/api/knowledge/spaces", nil); rec.Code != 412 {
		t.Fatalf("spaces sem login: %d %s", rec.Code, rec.Body)
	}
	if rec := a.req(t, "GET", "/api/knowledge/pages?title=x", nil); rec.Code != 412 {
		t.Fatalf("pages sem login: %d %s", rec.Code, rec.Body)
	}
}

func TestAddLinkShortUnresolved(t *testing.T) {
	a := newKnowledgeAPI(t)
	a.login(t)
	a.f.AddPage(confluencetest.FakePage{ID: "77", Title: "Runbook", SpaceKey: "OPS"})
	// Um link curto que o Confluence não abre (a página não existe).
	rec := a.req(t, "POST", "/api/knowledge/interests", map[string]string{"link": a.f.ShortLink("999")})
	if rec.Code != 400 || decode[map[string]string](t, rec)["error"] != "não consegui abrir o link curto; cole o link longo da página" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	rec = a.req(t, "POST", "/api/knowledge/interests", map[string]string{"link": a.f.ShortLink("77")})
	if rec.Code != 201 {
		t.Fatalf("link curto bom: %d %s", rec.Code, rec.Body)
	}
	if in := decode[domain.KnowledgeInterest](t, rec); in.Kind != "pagina" || in.Value != "77" || in.Origin != "link" {
		t.Fatalf("item = %+v", in)
	}
}

func TestRemoveInterestDryRun(t *testing.T) {
	a := newKnowledgeAPI(t)
	eng := a.space(t, "ENG", nil)
	ops := a.space(t, "OPS", nil)
	a.seed(t, eng.ID, "1", "Um", 1, "texto um")
	a.seed(t, eng.ID, "2", "Dois", 1, "texto dois")
	shared := a.seed(t, eng.ID, "3", "Três", 1, "texto três")
	if err := a.st.LinkInterest(shared, ops.ID); err != nil {
		t.Fatal(err)
	}
	path := "/api/knowledge/interests/" + strconv.FormatInt(eng.ID, 10)
	rec := a.req(t, "DELETE", path+"?dry_run=1", nil)
	if rec.Code != 200 || decode[map[string]int](t, rec)["pages"] != 2 {
		t.Fatalf("dry_run: %d %s", rec.Code, rec.Body)
	}
	if n := len(a.docs(t)); n != 3 {
		t.Fatalf("o dry_run apagou: %d", n)
	}
	if _, err := a.st.GetInterest(eng.ID); err != nil {
		t.Fatalf("o dry_run tirou o item: %v", err)
	}
	if es := a.logKinds(t); len(es) != 0 {
		t.Fatalf("o dry_run entrou no histórico: %+v", es)
	}
	rec = a.req(t, "DELETE", path, nil)
	if rec.Code != 200 || decode[map[string]int](t, rec)["pages"] != 2 {
		t.Fatalf("tirar: %d %s", rec.Code, rec.Body)
	}
	if ds := a.docs(t); len(ds) != 1 || ds[0].ID != shared {
		t.Fatalf("ficaram %+v", ds)
	}
	if es := a.logKinds(t); len(es) != 1 || es[0].Kind != domain.LogKnowledgeInterestRemove {
		t.Fatalf("histórico = %+v", es)
	}
	if rec := a.req(t, "DELETE", path, nil); rec.Code != 404 {
		t.Fatalf("de novo: %d", rec.Code)
	}
	if rec := a.req(t, "DELETE", "/api/knowledge/interests/abc", nil); rec.Code != 400 {
		t.Fatalf("id inválido: %d", rec.Code)
	}
}

func TestReviewRoute(t *testing.T) {
	a := newKnowledgeAPI(t)
	eng := a.space(t, "ENG", nil)
	id := a.seed(t, eng.ID, "1", "Antes", 1, "texto antigo")
	a.seed(t, eng.ID, "1", "Depois", 2, "texto novo") // título mudado: mudou muito
	path := "/api/knowledge/documents/" + strconv.FormatInt(id, 10)

	type docResp struct {
		Document domain.KnowledgeDocument `json:"document"`
		Blocks   []domain.KnowledgeBlock  `json:"blocks"`
		Pending  []domain.KnowledgeBlock  `json:"pending"`
	}
	d := decode[docResp](t, a.req(t, "GET", path, nil))
	if d.Document.Status != domain.DocParaRevisar || len(d.Blocks) != 1 || len(d.Pending) != 1 || d.Pending[0].Text != "texto novo" {
		t.Fatalf("documento = %+v", d)
	}
	if rec := a.req(t, "POST", path+"/review", map[string]any{"action": "aprovar"}); rec.Code != 400 {
		t.Fatalf("ação fora do estado: %d %s", rec.Code, rec.Body)
	}
	if rec := a.req(t, "POST", path+"/review", map[string]any{"action": "aceitar", "expect_version": 1}); rec.Code != 409 {
		t.Fatalf("versão velha: %d %s", rec.Code, rec.Body)
	}
	events, stop := a.hub.Subscribe()
	defer stop()
	if rec := a.req(t, "POST", path+"/review", map[string]any{"action": "aceitar", "expect_version": 2}); rec.Code != 200 {
		t.Fatalf("aceitar: %d %s", rec.Code, rec.Body)
	}
	select {
	case k := <-events:
		if k != "knowledge" {
			t.Fatalf("publicou %q", k)
		}
	case <-time.After(time.Second):
		t.Fatal("aceitar não publicou knowledge")
	}
	d = decode[docResp](t, a.req(t, "GET", path, nil))
	if d.Document.Status != domain.DocVerificado || d.Blocks[0].Text != "texto novo" || len(d.Pending) != 0 {
		t.Fatalf("depois de aceitar: %+v", d)
	}
	if rec := a.req(t, "POST", path+"/review", map[string]any{"action": "tirar"}); rec.Code != 200 {
		t.Fatalf("tirar: %d %s", rec.Code, rec.Body)
	}
	if rec := a.req(t, "POST", "/api/knowledge/documents/999/review", map[string]any{"action": "tirar"}); rec.Code != 404 {
		t.Fatalf("inexistente: %d", rec.Code)
	}
	if rec := a.req(t, "GET", "/api/knowledge/documents/999", nil); rec.Code != 404 {
		t.Fatalf("GET inexistente: %d", rec.Code)
	}
}

func TestArchiveRoute(t *testing.T) {
	a := newKnowledgeAPI(t)
	eng := a.space(t, "ENG", nil)
	id := a.seed(t, eng.ID, "1", "Página", 1, "primeiro bloco", "segundo bloco")
	_, cur, _, err := a.st.GetDocument(id)
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/knowledge/blocks/" + strconv.FormatInt(cur[0].ID, 10)
	if rec := a.req(t, "PATCH", path, map[string]any{}); rec.Code != 400 {
		t.Fatalf("sem archived: %d %s", rec.Code, rec.Body)
	}
	if rec := a.req(t, "PATCH", path, map[string]any{"archived": true}); rec.Code != 200 {
		t.Fatalf("arquivar: %d %s", rec.Code, rec.Body)
	}
	if _, cur, _, _ = a.st.GetDocument(id); !cur[0].Archived || cur[1].Archived {
		t.Fatalf("blocos = %+v", cur)
	}
	if rec := a.req(t, "PATCH", path, map[string]any{"archived": false}); rec.Code != 200 {
		t.Fatalf("desarquivar: %d", rec.Code)
	}
	if _, cur, _, _ = a.st.GetDocument(id); cur[0].Archived {
		t.Fatal("continuou arquivado")
	}
	if rec := a.req(t, "PATCH", "/api/knowledge/blocks/9999", map[string]any{"archived": true}); rec.Code != 404 {
		t.Fatalf("inexistente: %d", rec.Code)
	}
}

func TestBlocksRouteOnlyVerified(t *testing.T) {
	a := newKnowledgeAPI(t)
	p := a.project(t)
	eng := a.space(t, "ENG", nil)
	mine := a.space(t, "OPS", &p.ID)
	a.seed(t, eng.ID, "1", "Arquitetura", 1, "limites do serviço de pagamento", "outro assunto")
	a.seed(t, mine.ID, "2", "Runbook", 1, "pagamento fora do ar: reinicie")
	big := a.seed(t, eng.ID, "3", "Antes", 1, "pagamento antigo")
	a.seed(t, eng.ID, "3", "Depois", 2, "pagamento novo") // para revisar
	_ = big

	if rec := a.req(t, "GET", "/api/knowledge/blocks?status=para_revisar&q=pagamento", nil); rec.Code != 400 {
		t.Fatalf("para_revisar: %d %s", rec.Code, rec.Body)
	}
	type item struct {
		domain.KnowledgeBlock
		Line string `json:"line"`
	}
	all := decode[[]item](t, a.req(t, "GET", "/api/knowledge/blocks?status=verificado&q=pagamento", nil))
	if len(all) != 2 {
		t.Fatalf("todos os projetos: %+v", all)
	}
	for _, b := range all {
		if b.DocStatus != domain.DocVerificado || b.Line != blocks.Line(store.CiteOf(b.KnowledgeBlock)) ||
			!strings.HasPrefix(b.Line, "- ") || !strings.Contains(b.Line, "[Confluence · ") {
			t.Fatalf("bloco = %+v", b)
		}
	}
	other, _ := a.st.CreateProject("web", testpath.Abs("/w/web"))
	if l := decode[[]item](t, a.req(t, "GET", "/api/knowledge/blocks?q=pagamento&project="+strconv.FormatInt(other.ID, 10), nil)); len(l) != 1 || l[0].DocTitle != "Arquitetura" {
		t.Fatalf("outro projeto (só os globais): %+v", l)
	}
	if l := decode[[]item](t, a.req(t, "GET", "/api/knowledge/blocks?q=pagamento&project="+strconv.FormatInt(p.ID, 10), nil)); len(l) != 2 {
		t.Fatalf("no projeto: %+v", l)
	}
	if l := decode[[]item](t, a.req(t, "GET", "/api/knowledge/blocks?q=", nil)); len(l) != 0 {
		t.Fatalf("sem termo: %+v", l)
	}
	if rec := a.req(t, "GET", "/api/knowledge/blocks?q=x&project=9999", nil); rec.Code != 404 {
		t.Fatalf("projeto inexistente: %d", rec.Code)
	}
}

func TestWipeNeedsSite(t *testing.T) {
	for _, confirm := range []string{"exemplo.atlassian.net", "https://exemplo.atlassian.net", "EXEMPLO.atlassian.net/"} {
		t.Run(confirm, func(t *testing.T) {
			a := newKnowledgeAPI(t)
			eng := a.space(t, "ENG", nil)
			a.seed(t, eng.ID, "1", "Página", 1, "texto")
			if err := a.st.PutKnowledgeConnection(domain.KnowledgeConnection{Site: "https://exemplo.atlassian.net", State: "ok"}); err != nil {
				t.Fatal(err)
			}
			for _, bad := range []string{"", "outro.atlassian.net", "exemplo"} {
				if rec := a.req(t, "DELETE", "/api/knowledge?confirm="+bad, nil); rec.Code != 400 {
					t.Fatalf("confirm %q: %d %s", bad, rec.Code, rec.Body)
				}
			}
			if n := len(a.docs(t)); n != 1 {
				t.Fatalf("confirm errado apagou: %d", n)
			}
			if rec := a.req(t, "DELETE", "/api/knowledge?confirm="+confirm, nil); rec.Code != 200 {
				t.Fatalf("apagar: %d %s", rec.Code, rec.Body)
			}
			if n := len(a.docs(t)); n != 0 {
				t.Fatalf("sobrou %d", n)
			}
			if ins, _ := a.st.ListInterests(); len(ins) != 0 {
				t.Fatalf("sobraram itens: %+v", ins)
			}
			if es := a.logKinds(t); len(es) != 1 || es[0].Kind != domain.LogKnowledgeWipe {
				t.Fatalf("histórico = %+v", es)
			}
		})
	}
	// Sem site na conexão (a varredura sem login o apaga), vale o da fonte guardada.
	a := newKnowledgeAPI(t)
	a.space(t, "ENG", nil)
	if rec := a.req(t, "DELETE", "/api/knowledge?confirm=exemplo.atlassian.net", nil); rec.Code != 200 {
		t.Fatalf("sem conexão gravada: %d %s", rec.Code, rec.Body)
	}
}

func TestKnowledge503WithoutService(t *testing.T) {
	a := newTestAPI(t) // modo demo: sem Deps.Knowledge
	for _, r := range []struct{ method, path string }{
		{"GET", "/api/knowledge/status"},
		{"POST", "/api/knowledge/login"},
		{"POST", "/api/knowledge/logout"},
		{"POST", "/api/knowledge/interests"},
		{"GET", "/api/knowledge/spaces"},
		{"GET", "/api/knowledge/pages?title=x"},
		{"POST", "/api/knowledge/sweeps"},
	} {
		rec := a.do(t, r.method, r.path, map[string]string{}, 0)
		if rec.Code != 503 || decode[map[string]string](t, rec)["error"] != "o Second Brain não está disponível neste daemon" {
			t.Errorf("%s %s: %d %s", r.method, r.path, rec.Code, rec.Body)
		}
	}
	// Tirar um item só usa o store: funciona sem o Service.
	if rec := a.do(t, "DELETE", "/api/knowledge/interests/1", map[string]string{}, 0); rec.Code != 404 {
		t.Errorf("DELETE interests sem o Service: %d %s", rec.Code, rec.Body)
	}
	// O que só lê ou muda a curadoria guardada funciona sem o Service.
	for _, p := range []string{"/api/knowledge/interests", "/api/knowledge/sweeps", "/api/knowledge/documents", "/api/knowledge/blocks?q=x"} {
		if rec := a.do(t, "GET", p, nil, 0); rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != "[]" {
			t.Errorf("GET %s: %d %s", p, rec.Code, rec.Body)
		}
	}
}
