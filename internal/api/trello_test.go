package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/platform"
	"github.com/nobretech/nobreai-cockpit/internal/secrets"
	"github.com/nobretech/nobreai-cockpit/internal/store"
	"github.com/nobretech/nobreai-cockpit/internal/testpath"
	"github.com/nobretech/nobreai-cockpit/internal/trello"
	"github.com/nobretech/nobreai-cockpit/internal/trello/trellotest"
)

type trelloAPI struct {
	*testAPI
	sec  *countingSecrets
	srv  *trellotest.Server
	proj domain.Project
	acc  domain.PlatformAccount
}

// fixtureTrello: quadro b1 com quatro listas (uma pendente, uma fechada),
// um membro e quatro cartões, um deles com nome vazio.
func fixtureTrello() trellotest.Fixture {
	return trellotest.Fixture{
		Boards: []trello.Board{{ID: "b1", Name: "Quadro Teste"}, {ID: "b2", Name: "Outro"}},
		Lists: map[string][]trello.List{
			"b1": {{ID: "l1", Name: "A fazer"}, {ID: "l2", Name: "Fazendo"}, {ID: "l3", Name: "Ideias 💡 soltas"}, {ID: "l4", Name: "Feito", Closed: true}},
			"b2": {{ID: "m1", Name: "Backlog"}},
		},
		Members: map[string][]trello.Member{"b1": {{ID: "u1", Username: "ana", FullName: "Ana Souza"}}, "b2": {}},
		Cards: map[string][]trello.Card{"b1": {
			{ID: "c1", Name: "Cartão um", ListID: "l1", ShortLink: "s1", MemberIDs: []string{"u1"}},
			{ID: "c2", Name: "Cartão dois", ListID: "l2", ShortLink: "s2", Desc: "Objetivo: ir\n",
				Labels: []trello.Label{{Name: "Tipo: bug"}, {Name: "Prioridade: alta"}}},
			{ID: "c3", Name: "Cartão solto", ListID: "l3", ShortLink: "s3"},
			{ID: "c4", Name: "   ", ListID: "l1", ShortLink: "s4"},
		}},
	}
}

func newTrelloAPI(t *testing.T, fix trellotest.Fixture) *trelloAPI {
	t.Helper()
	keyring.MockInit()
	t.Cleanup(keyring.MockInit)
	st, err := store.Open(filepath.Join(t.TempDir(), "cockpit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	hub := NewHub()
	t.Cleanup(hub.Close)
	srv := trellotest.New(t, fix)
	sec := &countingSecrets{Store: secrets.New(filepath.Join(t.TempDir(), "secrets")), puts: map[string]int{}}
	h := New(st, Deps{Now: func() time.Time { return testNow }, Hub: hub, Secrets: sec, TrelloBase: srv.URL})
	a := &trelloAPI{testAPI: &testAPI{st: st, h: h, hub: hub}, sec: sec, srv: srv}
	a.proj = a.project(t)
	a.acc = a.newAccount(t, "trello", "conta-trello", trellotest.Token, trellotest.Key)
	return a
}

// newAccount cria a conta e guarda o segredo direto no chaveiro falso.
func (a *trelloAPI) newAccount(t *testing.T, provider, name, token, key string) domain.PlatformAccount {
	t.Helper()
	acc, err := a.st.CreatePlatformAccount(domain.PlatformAccount{Provider: provider, Name: name, Login: "x", Hint: "hint", Storage: string(secrets.KindKeychain)})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(platform.Cred{Token: token, Key: key})
	if _, err := a.sec.Put(platformKey(acc.ID), string(raw)); err != nil {
		t.Fatal(err)
	}
	return acc
}

func (a *trelloAPI) assign(t *testing.T, acc domain.PlatformAccount, projects ...int64) {
	t.Helper()
	if err := a.st.SetPlatformLinks(acc.ID, nil, projects); err != nil {
		t.Fatal(err)
	}
}

func (a *trelloAPI) path(suffix string) string {
	return fmt.Sprintf("/api/projects/%d/trello%s", a.proj.ID, suffix)
}

// connect atribui a conta ao projeto e liga o quadro b1.
func (a *trelloAPI) connect(t *testing.T, board string) *httptest.ResponseRecorder {
	t.Helper()
	a.assign(t, a.acc, a.proj.ID)
	return a.do(t, "PUT", a.path(""), map[string]any{"account_id": a.acc.ID, "board_id": board}, 0)
}

type trelloState struct {
	Connected bool                  `json:"connected"`
	Board     *domain.TrelloBoard   `json:"board"`
	Lists     []domain.TrelloList   `json:"lists"`
	Members   []domain.TrelloMember `json:"members"`
	Linked    int                   `json:"linked"`
}

func mustState(t *testing.T, rec *httptest.ResponseRecorder) trelloState {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d %s", rec.Code, rec.Body)
	}
	return decode[trelloState](t, rec)
}

func listByID(s trelloState, id string) domain.TrelloList {
	for _, l := range s.Lists {
		if l.ListID == id {
			return l
		}
	}
	return domain.TrelloList{}
}

func TestTrelloBoardsListaQuadrosDaConta(t *testing.T) {
	a := newTrelloAPI(t, fixtureTrello())
	rec := a.do(t, "GET", fmt.Sprintf("/api/platform-accounts/%d/trello/boards", a.acc.ID), nil, 0)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d %s", rec.Code, rec.Body)
	}
	got := decode[[]map[string]string](t, rec)
	if len(got) != 2 || got[0]["id"] != "b1" || got[0]["name"] != "Quadro Teste" {
		t.Fatalf("quadros = %v", got)
	}
	gh := a.newAccount(t, "github", "gh", "ghp_x", "")
	rec = a.do(t, "GET", fmt.Sprintf("/api/platform-accounts/%d/trello/boards", gh.ID), nil, 0)
	if rec.Code != http.StatusBadRequest || errorOf(t, rec) != msgNotTrello {
		t.Fatalf("conta do GitHub = %d %s", rec.Code, rec.Body)
	}
	rec = a.do(t, "GET", "/api/platform-accounts/9999/trello/boards", nil, 0)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("conta inexistente = %d %s", rec.Code, rec.Body)
	}
}

func TestConectarExigeContaAtribuidaAoProjeto(t *testing.T) {
	a := newTrelloAPI(t, fixtureTrello())
	rec := a.do(t, "PUT", a.path(""), map[string]any{"account_id": a.acc.ID, "board_id": "b1"}, 0)
	if rec.Code != http.StatusBadRequest || errorOf(t, rec) != msgAccountNotAssigned {
		t.Fatalf("sem atribuição = %d %s", rec.Code, rec.Body)
	}
	if n := len(a.srv.Calls()); n != 0 {
		t.Fatalf("o Trello foi chamado %d vezes sem atribuição", n)
	}
	// Atribuída à empresa do projeto também vale.
	co, err := a.st.CreateCompany(domain.Company{Name: "Acme"})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetProjectCompany(a.proj.ID, &co.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetPlatformLinks(a.acc.ID, []int64{co.ID}, nil); err != nil {
		t.Fatal(err)
	}
	if rec := a.do(t, "PUT", a.path(""), map[string]any{"account_id": a.acc.ID, "board_id": "b1"}, 0); rec.Code != http.StatusOK {
		t.Fatalf("empresa atribuída = %d %s", rec.Code, rec.Body)
	}
}

func TestConectarRejeitaContaDoGitHub(t *testing.T) {
	a := newTrelloAPI(t, fixtureTrello())
	gh := a.newAccount(t, "github", "gh", "ghp_x", "")
	a.assign(t, gh, a.proj.ID)
	rec := a.do(t, "PUT", a.path(""), map[string]any{"account_id": gh.ID, "board_id": "b1"}, 0)
	if rec.Code != http.StatusBadRequest || errorOf(t, rec) != msgNotTrello {
		t.Fatalf("GitHub = %d %s", rec.Code, rec.Body)
	}
}

func TestConectarPropoeMapaDeListasEMembros(t *testing.T) {
	a := newTrelloAPI(t, fixtureTrello())
	if _, err := a.st.CreateCard(domain.Card{Title: "x", ProjectID: a.proj.ID, Column: domain.Backlog, Assignee: "Ana Souza"}); err != nil {
		t.Fatal(err)
	}
	s := mustState(t, a.connect(t, "b1"))
	if !s.Connected || s.Board == nil || s.Board.BoardID != "b1" || s.Board.BoardName != "Quadro Teste" || s.Board.SendEnabled || !s.Board.DryRun {
		t.Fatalf("estado = %+v", s)
	}
	if l := listByID(s, "l1"); l.Column == nil || *l.Column != domain.Backlog || !l.Primary {
		t.Fatalf("l1 = %+v", l)
	}
	if l := listByID(s, "l2"); l.Column == nil || *l.Column != domain.EmAndamento {
		t.Fatalf("l2 = %+v", l)
	}
	if l := listByID(s, "l3"); l.Column != nil {
		t.Fatalf("l3 deveria ficar pendente: %+v", l)
	}
	if len(s.Members) != 1 || s.Members[0].Assignee != "Ana Souza" {
		t.Fatalf("membros = %+v", s.Members)
	}
	// GET devolve o mesmo.
	g := mustState(t, a.do(t, "GET", a.path(""), nil, 0))
	if !g.Connected || len(g.Lists) != 4 || g.Linked != 0 {
		t.Fatalf("GET = %+v", g)
	}
}

func TestGetSemVinculoNaoConectado(t *testing.T) {
	a := newTrelloAPI(t, fixtureTrello())
	rec := a.do(t, "GET", a.path(""), nil, 0)
	var raw map[string]any
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &raw) != nil || raw["connected"] != false {
		t.Fatalf("GET sem vínculo = %d %s", rec.Code, rec.Body)
	}
}

func TestConectarOutroQuadroLimpaMapas(t *testing.T) {
	a := newTrelloAPI(t, fixtureTrello())
	mustState(t, a.connect(t, "b1"))
	if rec := a.do(t, "POST", a.path("/import"), nil, 0); rec.Code != http.StatusOK {
		t.Fatalf("import = %d %s", rec.Code, rec.Body)
	}
	s := mustState(t, a.do(t, "PUT", a.path(""), map[string]any{"account_id": a.acc.ID, "board_id": "b2"}, 0))
	if s.Board.BoardID != "b2" || len(s.Lists) != 1 || s.Lists[0].ListID != "m1" || len(s.Members) != 0 || s.Linked != 0 {
		t.Fatalf("estado do outro quadro = %+v", s)
	}
	cards, err := a.st.ListCards(store.CardFilter{ProjectID: a.proj.ID})
	if err != nil || len(cards) != 3 {
		t.Fatalf("cards importados deveriam continuar: %d %v", len(cards), err)
	}
}

func TestConectarQuadroSemListasEQuadroDesconhecido(t *testing.T) {
	fix := fixtureTrello()
	fix.Boards = append(fix.Boards, trello.Board{ID: "b3", Name: "Vazio"})
	a := newTrelloAPI(t, fix)
	rec := a.connect(t, "b3")
	if rec.Code != http.StatusBadRequest || errorOf(t, rec) != msgBoardEmpty {
		t.Fatalf("sem listas = %d %s", rec.Code, rec.Body)
	}
	rec = a.do(t, "PUT", a.path(""), map[string]any{"account_id": a.acc.ID, "board_id": ""}, 0)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("sem quadro = %d %s", rec.Code, rec.Body)
	}
}

func TestConectarQuadroLigadoAOutroProjeto(t *testing.T) {
	a := newTrelloAPI(t, fixtureTrello())
	mustState(t, a.connect(t, "b1"))
	p2, err := a.st.CreateProject("outro", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.assign(t, a.acc, a.proj.ID, p2.ID)
	rec := a.do(t, "PUT", fmt.Sprintf("/api/projects/%d/trello", p2.ID), map[string]any{"account_id": a.acc.ID, "board_id": "b1"}, 0)
	if rec.Code != http.StatusConflict {
		t.Fatalf("quadro já ligado = %d %s", rec.Code, rec.Body)
	}
}

func (a *trelloAPI) mapBody(s trelloState, mut func(lists []map[string]any)) map[string]any {
	lists := []map[string]any{}
	for _, l := range s.Lists {
		var col any
		if l.Column != nil {
			col = string(*l.Column)
		}
		lists = append(lists, map[string]any{"list_id": l.ListID, "column": col, "primary": l.Primary})
	}
	if mut != nil {
		mut(lists)
	}
	members := []map[string]any{}
	for _, m := range s.Members {
		members = append(members, map[string]any{"member_id": m.MemberID, "assignee": m.Assignee})
	}
	return map[string]any{"lists": lists, "members": members, "conflict": map[string]any{"default": "cockpit", "column": "", "text": "trello", "people": ""}}
}

func TestMapaSalvaEDevolveEstado(t *testing.T) {
	a := newTrelloAPI(t, fixtureTrello())
	s := mustState(t, a.connect(t, "b1"))
	body := a.mapBody(s, func(l []map[string]any) {
		for _, x := range l {
			if x["list_id"] == "l3" {
				x["column"] = "pausado"
				x["primary"] = true
			}
		}
	})
	body["members"] = []map[string]any{{"member_id": "u1", "assignee": "Beto"}}
	got := mustState(t, a.do(t, "PUT", a.path("/map"), body, 0))
	if l := listByID(got, "l3"); l.Column == nil || *l.Column != domain.Pausado || !l.Primary {
		t.Fatalf("l3 = %+v", l)
	}
	if got.Members[0].Assignee != "Beto" || got.Board.ConflictText != domain.ConflictTrello || got.Board.ConflictColumn != "" {
		t.Fatalf("estado = %+v", got)
	}
}

func TestMapaRejeitaDuasPrincipais(t *testing.T) {
	a := newTrelloAPI(t, fixtureTrello())
	s := mustState(t, a.connect(t, "b1"))
	body := a.mapBody(s, func(l []map[string]any) {
		for _, x := range l {
			if x["list_id"] == "l2" || x["list_id"] == "l1" {
				x["column"] = "backlog"
				x["primary"] = true
			}
		}
	})
	rec := a.do(t, "PUT", a.path("/map"), body, 0)
	if rec.Code != http.StatusBadRequest || !strings.Contains(errorOf(t, rec), "duas listas principais") {
		t.Fatalf("duas principais = %d %s", rec.Code, rec.Body)
	}
}

func TestMapaRejeitaIdsForaDoQuadroEExigeVinculo(t *testing.T) {
	a := newTrelloAPI(t, fixtureTrello())
	body := map[string]any{"lists": []any{}, "members": []any{}, "conflict": map[string]any{"default": "cockpit"}}
	if rec := a.do(t, "PUT", a.path("/map"), body, 0); rec.Code != http.StatusBadRequest || errorOf(t, rec) != msgNoLink {
		t.Fatalf("sem vínculo = %d %s", rec.Code, rec.Body)
	}
	s := mustState(t, a.connect(t, "b1"))
	bad := a.mapBody(s, func(l []map[string]any) { l[0]["list_id"] = "estranha" })
	if rec := a.do(t, "PUT", a.path("/map"), bad, 0); rec.Code != http.StatusBadRequest {
		t.Fatalf("lista estranha = %d %s", rec.Code, rec.Body)
	}
	bad = a.mapBody(s, nil)
	bad["members"] = []map[string]any{{"member_id": "uX", "assignee": "Z"}}
	if rec := a.do(t, "PUT", a.path("/map"), bad, 0); rec.Code != http.StatusBadRequest {
		t.Fatalf("membro estranho = %d %s", rec.Code, rec.Body)
	}
	bad = a.mapBody(s, func(l []map[string]any) { l[0]["column"] = "inexistente" })
	if rec := a.do(t, "PUT", a.path("/map"), bad, 0); rec.Code != http.StatusBadRequest {
		t.Fatalf("coluna inválida = %d %s", rec.Code, rec.Body)
	}
}

func (a *trelloAPI) cardCount(t *testing.T) int {
	t.Helper()
	cards, err := a.st.ListCards(store.CardFilter{ProjectID: a.proj.ID})
	if err != nil {
		t.Fatal(err)
	}
	return len(cards)
}

func TestPreviewNaoCriaCards(t *testing.T) {
	a := newTrelloAPI(t, fixtureTrello())
	mustState(t, a.connect(t, "b1"))
	rec := a.do(t, "POST", a.path("/preview"), nil, 0)
	if rec.Code != http.StatusOK {
		t.Fatalf("preview = %d %s", rec.Code, rec.Body)
	}
	plan := decode[trello.Plan](t, rec)
	if len(plan.Cards) != 3 || len(plan.Skipped) != 1 || plan.Skipped[0].TrelloCardID != "c3" || plan.ByColumn[domain.Backlog] != 2 {
		t.Fatalf("plano = %+v", plan)
	}
	if a.cardCount(t) != 0 {
		t.Fatal("o preview criou cards")
	}
	b, err := a.st.GetTrelloBoard(a.proj.ID)
	if err != nil || b.ImportedAt != nil {
		t.Fatalf("preview marcou imported_at: %v %v", b.ImportedAt, err)
	}
}

func TestImportarCriaCardsNasColunasMapeadas(t *testing.T) {
	a := newTrelloAPI(t, fixtureTrello())
	mustState(t, a.connect(t, "b1"))
	rec := a.do(t, "POST", a.path("/import"), nil, 0)
	if rec.Code != http.StatusOK {
		t.Fatalf("import = %d %s", rec.Code, rec.Body)
	}
	res := decode[map[string]int](t, rec)
	if res["created"] != 3 || res["skipped"] != 1 {
		t.Fatalf("resultado = %v", res)
	}
	cards, _ := a.st.ListCards(store.CardFilter{ProjectID: a.proj.ID})
	by := map[string]domain.Card{}
	for _, c := range cards {
		by[c.Title] = c
	}
	um, dois := by["Cartão um"], by["Cartão dois"]
	if um.Column != domain.Backlog || um.ProjectID != a.proj.ID || um.Type != domain.TypeTarefa || um.Priority != domain.PrioMedia {
		t.Fatalf("cartão um = %+v", um)
	}
	if dois.Column != domain.EmAndamento || dois.Type != domain.TypeBug || dois.Priority != domain.PrioAlta {
		t.Fatalf("cartão dois = %+v", dois)
	}
	for _, c := range cards {
		if c.Type == domain.TypeEpico {
			t.Fatalf("importou épico: %+v", c)
		}
	}
	b, _ := a.st.GetTrelloBoard(a.proj.ID)
	if b.ImportedAt == nil || b.SendEnabled || !b.DryRun {
		t.Fatalf("vínculo após importar = %+v", b)
	}
	if s := mustState(t, a.do(t, "GET", a.path(""), nil, 0)); s.Linked != 3 {
		t.Fatalf("linked = %d", s.Linked)
	}
}

func TestImportarDuasVezesNaoDuplica(t *testing.T) {
	a := newTrelloAPI(t, fixtureTrello())
	mustState(t, a.connect(t, "b1"))
	a.do(t, "POST", a.path("/import"), nil, 0)
	rec := a.do(t, "POST", a.path("/import"), nil, 0)
	res := decode[map[string]int](t, rec)
	if rec.Code != http.StatusOK || res["created"] != 0 || a.cardCount(t) != 3 {
		t.Fatalf("segunda importação = %d %v, cards=%d", rec.Code, res, a.cardCount(t))
	}
}

func TestImportarEmParaleloNaoDuplica(t *testing.T) {
	a := newTrelloAPI(t, fixtureTrello())
	mustState(t, a.connect(t, "b1"))
	var wg sync.WaitGroup
	total := 0
	var mu sync.Mutex
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := a.do(t, "POST", a.path("/import"), nil, 0)
			var res map[string]int
			_ = json.Unmarshal(rec.Body.Bytes(), &res)
			mu.Lock()
			total += res["created"]
			mu.Unlock()
			if rec.Code != http.StatusOK {
				t.Errorf("import = %d %s", rec.Code, rec.Body)
			}
		}()
	}
	wg.Wait()
	if total != 3 || a.cardCount(t) != 3 {
		t.Fatalf("created somado = %d, cards = %d", total, a.cardCount(t))
	}
}

func TestImportarListaSemDestinoFicaDeFora(t *testing.T) {
	a := newTrelloAPI(t, fixtureTrello())
	mustState(t, a.connect(t, "b1"))
	a.do(t, "POST", a.path("/import"), nil, 0)
	cards, _ := a.st.ListCards(store.CardFilter{ProjectID: a.proj.ID})
	for _, c := range cards {
		if c.Title == "Cartão solto" {
			t.Fatal("cartão da lista pendente entrou")
		}
	}
	// Mapeada depois, uma nova importação traz o cartão.
	s := mustState(t, a.do(t, "GET", a.path(""), nil, 0))
	body := a.mapBody(s, func(l []map[string]any) {
		for _, x := range l {
			if x["list_id"] == "l3" {
				x["column"] = "revisao"
			}
		}
	})
	mustState(t, a.do(t, "PUT", a.path("/map"), body, 0))
	res := decode[map[string]int](t, a.do(t, "POST", a.path("/import"), nil, 0))
	if res["created"] != 1 {
		t.Fatalf("segunda importação = %v", res)
	}
}

func TestImportarSemVinculoEContaDesatribuida(t *testing.T) {
	a := newTrelloAPI(t, fixtureTrello())
	if rec := a.do(t, "POST", a.path("/import"), nil, 0); rec.Code != http.StatusBadRequest || errorOf(t, rec) != msgNoLink {
		t.Fatalf("sem vínculo = %d %s", rec.Code, rec.Body)
	}
	if rec := a.do(t, "POST", a.path("/preview"), nil, 0); rec.Code != http.StatusBadRequest || errorOf(t, rec) != msgNoLink {
		t.Fatalf("preview sem vínculo = %d %s", rec.Code, rec.Body)
	}
	mustState(t, a.connect(t, "b1"))
	a.assign(t, a.acc) // tira a atribuição
	if rec := a.do(t, "POST", a.path("/import"), nil, 0); rec.Code != http.StatusBadRequest || errorOf(t, rec) != msgAccountNotAssigned {
		t.Fatalf("conta desatribuída = %d %s", rec.Code, rec.Body)
	}
}

func TestErrosNaoVazamTokenNemChave(t *testing.T) {
	var logBuf bytes.Buffer
	var logMu sync.Mutex
	prev := log.Writer()
	log.SetOutput(lockedWriter{&logMu, &logBuf})
	t.Cleanup(func() { log.SetOutput(prev) })

	fix := fixtureTrello()
	a := newTrelloAPI(t, fix)
	mustState(t, a.connect(t, "b1"))

	// Reconstrói a API apontando para servidores que falham de formas diferentes.
	var bodies []string
	check := func(label string, rec *httptest.ResponseRecorder, want int) {
		t.Helper()
		bodies = append(bodies, rec.Body.String())
		if rec.Code != want {
			t.Errorf("%s: status = %d %s, queria %d", label, rec.Code, rec.Body, want)
		}
	}
	for _, c := range []struct {
		name string
		code int
		msg  string
	}{{"401", 401, trello.ErrUnauthorized.Error()}, {"429", 429, trello.ErrRateLimited.Error()}, {"500", 500, ""}} {
		fx := fixtureTrello()
		fx.Fail = map[string]int{"/1/boards/b1/lists": c.code, "/1/boards/b1/members": c.code, "/1/boards/b1/cards": c.code, "/1/members/me/boards": c.code}
		b := newTrelloAPI(t, fx)
		mustState(t, b.connectNoTrello(t))
		for _, r := range []struct{ m, p string }{{"POST", "/preview"}, {"POST", "/import"}} {
			rec := b.do(t, r.m, b.path(r.p), nil, 0)
			check(c.name+" "+r.p, rec, http.StatusBadGateway)
			if c.msg != "" && errorOf(t, rec) != c.msg {
				t.Errorf("%s: mensagem = %q", c.name, errorOf(t, rec))
			}
		}
		rec := b.do(t, "GET", fmt.Sprintf("/api/platform-accounts/%d/trello/boards", b.acc.ID), nil, 0)
		check(c.name+" boards", rec, http.StatusBadGateway)
		rec = b.do(t, "PUT", b.path(""), map[string]any{"account_id": b.acc.ID, "board_id": "b9"}, 0)
		check(c.name+" connect", rec, http.StatusBadGateway)
	}

	// Rede caída: o servidor fecha; o erro do net/http citaria a URL com o token.
	dead := newTrelloAPI(t, fixtureTrello())
	mustState(t, dead.connect(t, "b1"))
	closed := httptest.NewServer(http.NotFoundHandler())
	closedURL := closed.URL
	closed.Close()
	dead.h = New(dead.st, Deps{Now: func() time.Time { return testNow }, Hub: dead.hub, Secrets: dead.sec, TrelloBase: closedURL})
	rec := dead.do(t, "POST", dead.path("/preview"), nil, 0)
	check("rede", rec, http.StatusBadGateway)

	// Chaveiro sem o segredo.
	if err := a.sec.Delete(platformKey(a.acc.ID), secrets.KindKeychain); err != nil {
		t.Fatal(err)
	}
	rec = a.do(t, "POST", a.path("/preview"), nil, 0)
	check("sem segredo", rec, http.StatusBadGateway)
	rec = a.do(t, "GET", fmt.Sprintf("/api/platform-accounts/%d/trello/boards", a.acc.ID), nil, 0)
	check("sem segredo boards", rec, http.StatusBadGateway)

	logMu.Lock()
	logs := logBuf.String()
	logMu.Unlock()
	rows, err := a.st.RecentConfigLog(100)
	if err != nil {
		t.Fatal(err)
	}
	all := append([]string{logs}, bodies...)
	for _, r := range rows {
		all = append(all, string(r.Data))
	}
	for _, secret := range []string{trellotest.Token, trellotest.Key, "token=", "key="} {
		for i, s := range all {
			if strings.Contains(s, secret) {
				t.Errorf("segredo %q vazou (item %d): %s", secret, i, s)
			}
		}
	}
	for _, b := range bodies {
		var m map[string]string
		if json.Unmarshal([]byte(b), &m) != nil || m["error"] == "" {
			t.Errorf("corpo de erro fora do formato: %s", b)
		}
	}
}

// connectNoTrello liga o quadro direto no store, sem falar com o Trello (o
// servidor deste teste falha de propósito).
func (a *trelloAPI) connectNoTrello(t *testing.T) *httptest.ResponseRecorder {
	t.Helper()
	a.assign(t, a.acc, a.proj.ID)
	col := domain.Backlog
	err := a.st.ConnectTrelloBoard(domain.TrelloBoard{ProjectID: a.proj.ID, AccountID: a.acc.ID, BoardID: "b1", BoardName: "Q"},
		[]domain.TrelloList{{ProjectID: a.proj.ID, ListID: "l1", Name: "A fazer", Column: &col, Primary: true}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return a.do(t, "GET", a.path(""), nil, 0)
}

func TestTokenFaltandoNoChaveiroUsaMensagemFixa(t *testing.T) {
	a := newTrelloAPI(t, fixtureTrello())
	mustState(t, a.connect(t, "b1"))
	_ = a.sec.Delete(platformKey(a.acc.ID), secrets.KindKeychain)
	rec := a.do(t, "POST", a.path("/preview"), nil, 0)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d", rec.Code)
	}
	if errorOf(t, rec) != msgTokenMissing {
		t.Fatalf("mensagem = %q", errorOf(t, rec))
	}
}

func TestSemAreaSeguraResponde503(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	hub := NewHub()
	t.Cleanup(hub.Close)
	a := &testAPI{st: st, h: New(st, Deps{Now: func() time.Time { return testNow }, Hub: hub}), hub: hub}
	for _, r := range []struct{ m, p string }{
		{"GET", "/api/platform-accounts/1/trello/boards"}, {"GET", "/api/projects/1/trello"}, {"PUT", "/api/projects/1/trello"},
		{"PUT", "/api/projects/1/trello/map"}, {"POST", "/api/projects/1/trello/preview"},
		{"POST", "/api/projects/1/trello/import"}, {"DELETE", "/api/projects/1/trello"},
	} {
		if rec := a.do(t, r.m, r.p, nil, 0); rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s %s = %d", r.m, r.p, rec.Code)
		}
	}
}

func TestDesconectarMantemCards(t *testing.T) {
	a := newTrelloAPI(t, fixtureTrello())
	mustState(t, a.connect(t, "b1"))
	a.do(t, "POST", a.path("/import"), nil, 0)
	if rec := a.do(t, "DELETE", a.path(""), nil, 0); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body)
	}
	if a.cardCount(t) != 3 {
		t.Fatal("desconectar apagou cards")
	}
	rec := a.do(t, "GET", a.path(""), nil, 0)
	var raw map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &raw)
	if raw["connected"] != false {
		t.Fatalf("estado = %s", rec.Body)
	}
}

func TestMapaExigeTodasAsListasEMembros(t *testing.T) {
	a := newTrelloAPI(t, fixtureTrello())
	s := mustState(t, a.connect(t, "b1"))
	// l1 é principal em backlog no banco; o corpo sem l1 não pode passar.
	body := a.mapBody(s, func(l []map[string]any) {})
	body["lists"] = []map[string]any{{"list_id": "l3", "column": "backlog", "primary": true}}
	rec := a.do(t, "PUT", a.path("/map"), body, 0)
	if rec.Code != http.StatusBadRequest || errorOf(t, rec) != msgMapaDesatualizado {
		t.Fatalf("lista faltando = %d %s", rec.Code, rec.Body)
	}
	// A lista fechada (l4) também é obrigatória.
	body = a.mapBody(s, nil)
	var sem []map[string]any
	for _, l := range body["lists"].([]map[string]any) {
		if l["list_id"] != "l4" {
			sem = append(sem, l)
		}
	}
	body["lists"] = sem
	if rec := a.do(t, "PUT", a.path("/map"), body, 0); rec.Code != http.StatusBadRequest {
		t.Fatalf("lista fechada faltando = %d %s", rec.Code, rec.Body)
	}
	body = a.mapBody(s, nil)
	body["members"] = []map[string]any{}
	if rec := a.do(t, "PUT", a.path("/map"), body, 0); rec.Code != http.StatusBadRequest || errorOf(t, rec) != msgMapaDesatualizado {
		t.Fatalf("membro faltando = %d %s", rec.Code, rec.Body)
	}
	// Nada mudou no banco.
	g := mustState(t, a.do(t, "GET", a.path(""), nil, 0))
	if l := listByID(g, "l1"); !l.Primary {
		t.Fatalf("l1 perdeu a principal: %+v", l)
	}
}

func TestApagarContaEmUsoPorQuadroDa409(t *testing.T) {
	a := newTrelloAPI(t, fixtureTrello())
	mustState(t, a.connect(t, "b1"))
	rec := a.do(t, "DELETE", fmt.Sprintf("/api/platform-accounts/%d", a.acc.ID), nil, 0)
	if rec.Code != http.StatusConflict || !strings.Contains(errorOf(t, rec), a.proj.Name) || !strings.Contains(errorOf(t, rec), "desconecte") {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body)
	}
	if _, err := a.sec.Get(platformKey(a.acc.ID), secrets.KindKeychain); err != nil {
		t.Fatalf("o token foi apagado: %v", err)
	}
	if g := mustState(t, a.do(t, "GET", a.path(""), nil, 0)); !g.Connected {
		t.Fatal("o quadro foi desligado")
	}
	// Desconectado, a conta pode sair.
	a.do(t, "DELETE", a.path(""), nil, 0)
	if rec := a.do(t, "DELETE", fmt.Sprintf("/api/platform-accounts/%d", a.acc.ID), nil, 0); rec.Code != http.StatusNoContent {
		t.Fatalf("delete após desconectar = %d %s", rec.Code, rec.Body)
	}
}

func TestConectarMesmoQuadroNaoLimpaEOutroLimpa(t *testing.T) {
	a := newTrelloAPI(t, fixtureTrello())
	mustState(t, a.connect(t, "b1"))
	a.do(t, "POST", a.path("/import"), nil, 0)
	s := mustState(t, a.do(t, "PUT", a.path(""), map[string]any{"account_id": a.acc.ID, "board_id": "b1"}, 0))
	if s.Board.BoardID != "b1" || s.Linked != 3 || s.Board.ImportedAt == nil {
		t.Fatalf("mesmo quadro limpou: %+v", s)
	}
	res := decode[map[string]int](t, a.do(t, "POST", a.path("/import"), nil, 0))
	if res["created"] != 0 || a.cardCount(t) != 3 {
		t.Fatalf("reimportação duplicou: %v, cards=%d", res, a.cardCount(t))
	}
	s = mustState(t, a.do(t, "PUT", a.path(""), map[string]any{"account_id": a.acc.ID, "board_id": "b2"}, 0))
	if s.Board.BoardID != "b2" || s.Linked != 0 {
		t.Fatalf("outro quadro não limpou: %+v", s)
	}
}

func TestPlatformAccountAllowedHerdaDoPai(t *testing.T) {
	a := newTrelloAPI(t, fixtureTrello())
	allowed := func(proj int64) bool {
		t.Helper()
		ok, err := a.st.PlatformAccountAllowed(a.acc.ID, proj)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	pai, err := a.st.CreateProject("grupo", "")
	if err != nil {
		t.Fatal(err)
	}
	filho, _, err := a.st.CreateChild("filho", t.TempDir(), pai.ID)
	if err != nil {
		t.Fatal(err)
	}
	irmao, _, err := a.st.CreateChild("irmao", t.TempDir(), pai.ID)
	if err != nil {
		t.Fatal(err)
	}
	if allowed(filho.ID) || allowed(pai.ID) {
		t.Fatal("sem atribuição não deveria valer")
	}
	// Atribuída ao projeto-pai: o filho e o irmão herdam; o pai também vale.
	a.assign(t, a.acc, pai.ID)
	if !allowed(pai.ID) || !allowed(filho.ID) || !allowed(irmao.ID) {
		t.Fatal("atribuição ao pai deveria valer para os filhos")
	}
	// Atribuída só ao filho: o irmão e o pai não herdam.
	a.assign(t, a.acc, filho.ID)
	if !allowed(filho.ID) || allowed(irmao.ID) || allowed(pai.ID) {
		t.Fatal("atribuição ao filho não vale para o irmão nem para o pai")
	}
	// Empresa do pai: os filhos herdam.
	co, err := a.st.CreateCompany(domain.Company{Name: "Acme"})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetProjectCompany(pai.ID, &co.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetPlatformLinks(a.acc.ID, []int64{co.ID}, nil); err != nil {
		t.Fatal(err)
	}
	if !allowed(pai.ID) || !allowed(filho.ID) || !allowed(irmao.ID) {
		t.Fatal("empresa do pai deveria valer para os filhos")
	}
	if allowed(a.proj.ID) {
		t.Fatal("projeto de outra família não deveria valer")
	}
	// Empresa do próprio projeto.
	if err := a.st.SetProjectCompany(a.proj.ID, &co.ID); err != nil {
		t.Fatal(err)
	}
	if !allowed(a.proj.ID) {
		t.Fatal("empresa do projeto deveria valer")
	}
	if ok, _ := a.st.PlatformAccountAllowed(a.acc.ID+99, a.proj.ID); ok {
		t.Fatal("outra conta não deveria valer")
	}
}

// Grupo sem pasta não recebe cards comuns: conectar, pré-visualizar e importar
// respondem 400; grupo com pasta funciona.
func TestTrelloGrupoSemPastaNaoRecebeCards(t *testing.T) {
	a := newTrelloAPI(t, fixtureTrello())
	g, err := a.st.CreateGroup("loja")
	if err != nil {
		t.Fatal(err)
	}
	a.assign(t, a.acc, a.proj.ID, g.ID)
	gpath := fmt.Sprintf("/api/projects/%d/trello", g.ID)
	rec := a.do(t, "PUT", gpath, map[string]any{"account_id": a.acc.ID, "board_id": "b1"}, 0)
	if rec.Code != http.StatusBadRequest || errorOf(t, rec) != msgGroupNoCards {
		t.Fatalf("conectar = %d %s", rec.Code, rec.Body)
	}
	// Vínculo antigo (feito antes da regra): pré-visualizar e importar também recusam.
	if err := a.st.ConnectTrelloBoard(domain.TrelloBoard{ProjectID: g.ID, AccountID: a.acc.ID, BoardID: "b1", BoardName: "Quadro Teste"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	for _, suf := range []string{"/preview", "/import"} {
		rec := a.do(t, "POST", gpath+suf, nil, 0)
		if rec.Code != http.StatusBadRequest || errorOf(t, rec) != msgGroupNoCards {
			t.Fatalf("%s = %d %s", suf, rec.Code, rec.Body)
		}
	}
}

func TestTrelloGrupoComPastaConecta(t *testing.T) {
	a := newTrelloAPI(t, fixtureTrello())
	g, err := a.st.CreateGroup("loja")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.DB.Exec(`UPDATE projects SET path = ? WHERE id = ?`, testpath.Abs("/w/loja"), g.ID); err != nil {
		t.Fatal(err)
	}
	a.assign(t, a.acc, g.ID)
	rec := a.do(t, "PUT", fmt.Sprintf("/api/projects/%d/trello", g.ID), map[string]any{"account_id": a.acc.ID, "board_id": "b1"}, 0)
	if rec.Code != http.StatusOK {
		t.Fatalf("conectar = %d %s", rec.Code, rec.Body)
	}
}

func TestMapaIncompletoDizQueOQuadroMudou(t *testing.T) {
	a := newTrelloAPI(t, fixtureTrello())
	s := mustState(t, a.connect(t, "b1"))
	body := a.mapBody(s, nil)
	body["lists"] = body["lists"].([]map[string]any)[1:]
	rec := a.do(t, "PUT", a.path("/map"), body, 0)
	if rec.Code != http.StatusBadRequest || errorOf(t, rec) != msgMapaDesatualizado {
		t.Fatalf("mapa incompleto = %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(msgMapaDesatualizado, "quadro mudou") || !strings.Contains(msgMapaDesatualizado, "recarregue") {
		t.Errorf("mensagem = %q", msgMapaDesatualizado)
	}
}
