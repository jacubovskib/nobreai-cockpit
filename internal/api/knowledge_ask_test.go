package api

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge"
	"github.com/nobretech/nobreai-cockpit/internal/testpath"
)

var askCite = regexp.MustCompile(`(?m)^\[(b\d+)\]`)

// askRunner é o agente falso das rotas: com hold, espera o fim do ctx (um
// agente parado); senão responde como o Claude, citando o primeiro bloco do
// prompt.
type askRunner struct {
	hold  atomic.Bool
	calls atomic.Int32
}

func (r *askRunner) Run(ctx context.Context, argv []string, dir string, env []string) ([]byte, []byte, int, error) {
	r.calls.Add(1)
	if r.hold.Load() {
		<-ctx.Done()
		return nil, nil, -1, ctx.Err()
	}
	prompt := argv[slices.Index(argv, "-p")+1]
	id := ""
	if m := askCite.FindStringSubmatch(prompt); m != nil {
		id = m[1]
	}
	return []byte(`{"is_error":false,"modelUsage":{"m":{"inputTokens":10,"outputTokens":5}},"structured_output":` +
		`{"situacao":"ok","resposta":"Resposta [1].","citacoes":[{"n":1,"bloco":"` + id + `"}]}}`), nil, 0, nil
}

// withAsker liga ao Service um Asker com o agente falso.
func (a *kAPI) withAsker(t *testing.T, run knowledge.Runner) *knowledge.Asker {
	t.Helper()
	kdir, err := knowledge.EnsureDir(knowledge.Dir(filepath.Join(t.TempDir(), "cockpit.db")))
	if err != nil {
		t.Fatal(err)
	}
	logf := func(format string, args ...any) { a.logf(format, args...) }
	as := &knowledge.Asker{St: a.st, Run: run, Dir: kdir,
		Env:    func() []string { return []string{"PATH=/usr/bin:/bin"} },
		Bins:   func() (string, string) { return testpath.Abs("/x/claude"), "" },
		Source: a.svc.Shared.Get, IfCurrent: a.svc.Shared.IfCurrent,
		Publish: a.hub.Publish, Logf: logf}
	a.svc.Asker = as
	t.Cleanup(as.Close) // antes do st.Close, registrado antes
	return as
}

// askBlock é um bloco como as rotas das perguntas devolvem.
type askBlock struct {
	ID           int64  `json:"id"`
	Line         string `json:"line"`
	Text         string `json:"text"`
	DocStatus    string `json:"doc_status"`
	ReviewReason string `json:"review_reason"`
	Version      int    `json:"version"`
	SectionPath  string `json:"section_path"`
}

type askDetail struct {
	Ask       domain.KnowledgeAsk `json:"ask"`
	Citations []struct {
		N     int       `json:"n"`
		Block *askBlock `json:"block"`
	} `json:"citations"`
	Blocks []askBlock `json:"blocks"`
}

func (a *kAPI) askDetail(t *testing.T, id int64) askDetail {
	t.Helper()
	rec := a.req(t, "GET", "/api/knowledge/asks/"+strconv.FormatInt(id, 10), nil)
	if rec.Code != 200 {
		t.Fatalf("GET asks/%d: %d %s", id, rec.Code, rec.Body)
	}
	return decode[askDetail](t, rec)
}

// waitAsk espera a pergunta sair de buscando.
func (a *kAPI) waitAsk(t *testing.T, id int64) domain.KnowledgeAsk {
	t.Helper()
	var got domain.KnowledgeAsk
	waitFor(t, "o fim da pergunta", func() bool {
		var err error
		if got, err = a.st.GetAsk(id); err != nil {
			t.Fatal(err)
		}
		return got.Status != "buscando"
	})
	return got
}

type askCreated struct {
	ID     int64      `json:"id"`
	Blocks []askBlock `json:"blocks"`
}

func TestAskRoutes(t *testing.T) {
	a := newKnowledgeAPI(t)
	run := &askRunner{}
	as := a.withAsker(t, run)
	eng := a.space(t, "ENG", nil)
	doc := a.seed(t, eng.ID, "1", "Guia", 1, "pagamento via pix", "pagamento por boleto")

	run.hold.Store(true)
	rec := a.req(t, "POST", "/api/knowledge/asks", map[string]any{"question": "Como é o pagamento?", "only_verified": false})
	if rec.Code != 202 {
		t.Fatalf("POST: %d %s", rec.Code, rec.Body)
	}
	created := decode[askCreated](t, rec)
	if created.ID == 0 || len(created.Blocks) != 2 {
		t.Fatalf("POST = %+v", created)
	}
	for _, b := range created.Blocks {
		if !strings.HasPrefix(b.Line, "- pagamento ") || !strings.Contains(b.Line, "[Confluence · Guia") ||
			b.DocStatus != "verificado" || b.ReviewReason != "" || b.Version != 1 || b.SectionPath == "" {
			t.Fatalf("bloco = %+v", b)
		}
	}
	waitFor(t, "o agente rodar", func() bool { return run.calls.Load() == 1 })

	rec = a.req(t, "POST", "/api/knowledge/asks", map[string]any{"question": "outra pergunta"})
	if rec.Code != 409 || decode[map[string]string](t, rec)["error"] != "já há uma pergunta em andamento" {
		t.Fatalf("segunda: %d %s", rec.Code, rec.Body)
	}
	for _, q := range []string{"ab", strings.Repeat("x", 501)} {
		if rec = a.req(t, "POST", "/api/knowledge/asks", map[string]any{"question": q}); rec.Code != 400 {
			t.Fatalf("pergunta %q: %d %s", q, rec.Code, rec.Body)
		}
	}
	if d := a.askDetail(t, created.ID); d.Ask.Status != "buscando" || len(d.Blocks) != 2 || len(d.Citations) != 0 {
		t.Fatalf("durante: %+v", d)
	}

	// DELETE durante a pergunta cancela (e não apaga).
	rec = a.req(t, "DELETE", "/api/knowledge/asks/"+strconv.FormatInt(created.ID, 10), nil)
	if rec.Code != 200 || decode[map[string]string](t, rec)["status"] != "cancelada" {
		t.Fatalf("DELETE durante: %d %s", rec.Code, rec.Body)
	}
	if got, err := a.st.GetAsk(created.ID); err != nil || got.Status != "cancelada" {
		t.Fatalf("depois do cancelamento: %+v %v", got, err)
	}

	// Até o fim: as citações vêm resolvidas no bloco.
	run.hold.Store(false)
	rec = a.req(t, "POST", "/api/knowledge/asks", map[string]any{"question": "pagamento"})
	if rec.Code != 202 {
		t.Fatalf("POST: %d %s", rec.Code, rec.Body)
	}
	id := decode[askCreated](t, rec).ID
	if got := a.waitAsk(t, id); got.Status != "pronta" {
		t.Fatalf("pergunta = %+v", got)
	}
	d := a.askDetail(t, id)
	if d.Ask.ID != id || d.Ask.Answer != "Resposta [1]." || len(d.Citations) != 1 || d.Citations[0].N != 1 ||
		d.Citations[0].Block == nil || !strings.HasPrefix(d.Citations[0].Block.Line, "- pagamento ") ||
		d.Citations[0].Block.ID != d.Ask.Citations[0].BlockID || len(d.Blocks) != 2 {
		t.Fatalf("GET depois do fim = %+v", d)
	}

	// A lista: a mais nova primeiro, com o limite.
	rec = a.req(t, "GET", "/api/knowledge/asks?limit=1", nil)
	if l := decode[[]domain.KnowledgeAsk](t, rec); rec.Code != 200 || len(l) != 1 || l[0].ID != id {
		t.Fatalf("lista: %d %s", rec.Code, rec.Body)
	}
	rec = a.req(t, "GET", "/api/knowledge/asks", nil)
	if l := decode[[]domain.KnowledgeAsk](t, rec); rec.Code != 200 || len(l) != 2 {
		t.Fatalf("lista sem limite: %d %s", rec.Code, rec.Body)
	}
	for _, bad := range []string{"0", "-1", "x"} {
		if rec = a.req(t, "GET", "/api/knowledge/asks?limit="+bad, nil); rec.Code != 400 {
			t.Fatalf("limit=%s: %d", bad, rec.Code)
		}
	}

	// O bloco que não existe mais vem null.
	if _, err := a.st.RemoveInterest(eng.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := a.st.GetDocument(doc); err == nil {
		t.Fatal("a página devia ter saído")
	}
	if d := a.askDetail(t, id); len(d.Citations) != 1 || d.Citations[0].Block != nil || len(d.Blocks) != 0 {
		t.Fatalf("bloco apagado: %+v", d)
	}

	// DELETE depois do fim apaga.
	rec = a.req(t, "DELETE", "/api/knowledge/asks/"+strconv.FormatInt(id, 10), nil)
	if rec.Code != 200 || decode[map[string]string](t, rec)["status"] != "apagada" {
		t.Fatalf("DELETE: %d %s", rec.Code, rec.Body)
	}
	if rec = a.req(t, "GET", "/api/knowledge/asks/"+strconv.FormatInt(id, 10), nil); rec.Code != 404 {
		t.Fatalf("GET da apagada: %d", rec.Code)
	}
	if rec = a.req(t, "DELETE", "/api/knowledge/asks/"+strconv.FormatInt(id, 10), nil); rec.Code != 404 {
		t.Fatalf("DELETE da apagada: %d", rec.Code)
	}

	// Sem agente: 422.
	as.Bins = func() (string, string) { return "", "" }
	rec = a.req(t, "POST", "/api/knowledge/asks", map[string]any{"question": "pagamento"})
	if rec.Code != 422 || decode[map[string]string](t, rec)["error"] != "precisa do Claude Code ou do Kiro" {
		t.Fatalf("sem agente: %d %s", rec.Code, rec.Body)
	}
}

// DELETE ?cancel=1 só cancela: durante a pergunta, cancela; depois do fim,
// 409 e a pergunta fica (a resposta que chegou junto do clique não se perde).
// Sem cancel, o DELETE depois do fim continua apagando.
func TestAskCancelOnly(t *testing.T) {
	a := newKnowledgeAPI(t)
	run := &askRunner{}
	a.withAsker(t, run)
	a.seed(t, a.space(t, "ENG", nil).ID, "1", "Guia", 1, "pagamento via pix")
	path := func(id int64) string { return "/api/knowledge/asks/" + strconv.FormatInt(id, 10) }

	run.hold.Store(true)
	rec := a.req(t, "POST", "/api/knowledge/asks", map[string]any{"question": "pagamento"})
	if rec.Code != 202 {
		t.Fatalf("POST: %d %s", rec.Code, rec.Body)
	}
	running := decode[askCreated](t, rec).ID
	waitFor(t, "o agente rodar", func() bool { return run.calls.Load() == 1 })
	rec = a.req(t, "DELETE", path(running)+"?cancel=1", nil)
	if rec.Code != 200 || decode[map[string]string](t, rec)["status"] != "cancelada" {
		t.Fatalf("cancel=1 durante: %d %s", rec.Code, rec.Body)
	}
	if got, err := a.st.GetAsk(running); err != nil || got.Status != "cancelada" {
		t.Fatalf("depois do cancelamento: %+v %v", got, err)
	}

	run.hold.Store(false)
	rec = a.req(t, "POST", "/api/knowledge/asks", map[string]any{"question": "pagamento"})
	if rec.Code != 202 {
		t.Fatalf("POST: %d %s", rec.Code, rec.Body)
	}
	done := decode[askCreated](t, rec).ID
	if got := a.waitAsk(t, done); got.Status != "pronta" {
		t.Fatalf("pergunta = %+v", got)
	}
	rec = a.req(t, "DELETE", path(done)+"?cancel=1", nil)
	if rec.Code != 409 || decode[map[string]string](t, rec)["error"] != "a pergunta já terminou" {
		t.Fatalf("cancel=1 depois do fim: %d %s", rec.Code, rec.Body)
	}
	if d := a.askDetail(t, done); d.Ask.Status != "pronta" || d.Ask.Answer != "Resposta [1]." {
		t.Fatalf("a pergunta devia ficar: %+v", d.Ask)
	}
	// A cancelada também já terminou: 409, sem apagar.
	if rec = a.req(t, "DELETE", path(running)+"?cancel=1", nil); rec.Code != 409 {
		t.Fatalf("cancel=1 da cancelada: %d %s", rec.Code, rec.Body)
	}
	if rec = a.req(t, "DELETE", path(9999)+"?cancel=1", nil); rec.Code != 404 {
		t.Fatalf("cancel=1 da que não existe: %d %s", rec.Code, rec.Body)
	}

	// Sem cancel, o DELETE depois do fim apaga.
	rec = a.req(t, "DELETE", path(done), nil)
	if rec.Code != 200 || decode[map[string]string](t, rec)["status"] != "apagada" {
		t.Fatalf("DELETE: %d %s", rec.Code, rec.Body)
	}
	if rec = a.req(t, "GET", path(done), nil); rec.Code != 404 {
		t.Fatalf("GET da apagada: %d", rec.Code)
	}
}

// project_id escolhe o escopo do projeto; sem ele, a web vê tudo
// (AllScopes). Projeto que não existe dá 404.
func TestAskRouteScope(t *testing.T) {
	a := newKnowledgeAPI(t)
	a.withAsker(t, &askRunner{})
	p := a.project(t)
	q, err := a.st.CreateProject("web", testpath.Abs("/w/web"))
	if err != nil {
		t.Fatal(err)
	}
	a.seed(t, a.space(t, "QQQ", &q.ID).ID, "3", "De Q", 1, "pagamento exclusivo de Q")

	rec := a.req(t, "POST", "/api/knowledge/asks", map[string]any{"question": "pagamento", "project_id": p.ID})
	created := decode[askCreated](t, rec)
	if rec.Code != 202 || len(created.Blocks) != 0 {
		t.Fatalf("com o projeto P: %d %s", rec.Code, rec.Body)
	}
	if got := a.waitAsk(t, created.ID); got.ProjectID == nil || *got.ProjectID != p.ID {
		t.Fatalf("pergunta = %+v", got)
	}
	rec = a.req(t, "POST", "/api/knowledge/asks", map[string]any{"question": "pagamento"})
	created = decode[askCreated](t, rec)
	if rec.Code != 202 || len(created.Blocks) != 1 {
		t.Fatalf("sem projeto: %d %s", rec.Code, rec.Body)
	}
	a.waitAsk(t, created.ID)
	if rec = a.req(t, "POST", "/api/knowledge/asks", map[string]any{"question": "pagamento", "project_id": 9999}); rec.Code != 404 {
		t.Fatalf("projeto inexistente: %d %s", rec.Code, rec.Body)
	}
}

// O GET /asks/{id} mostra o bloco Para revisar (a página precisa dele), mas
// ele continua fora do que vai a agentes: o render o exclui (R16).
func TestAskShowsReviewBlockButRenderExcludes(t *testing.T) {
	a := newKnowledgeAPI(t)
	a.withAsker(t, &askRunner{})
	eng := a.space(t, "ENG", nil)
	a.seed(t, eng.ID, "4", "Antes", 1, "pagamento revisarx antigo")
	a.seed(t, eng.ID, "4", "Depois", 2, "pagamento revisarx novo") // mudou muito: Para revisar

	rec := a.req(t, "POST", "/api/knowledge/asks", map[string]any{"question": "pagamento revisarx"})
	created := decode[askCreated](t, rec)
	if rec.Code != 202 || len(created.Blocks) != 1 || created.Blocks[0].DocStatus != "para_revisar" ||
		created.Blocks[0].ReviewReason != "mudou_muito" {
		t.Fatalf("POST: %d %s", rec.Code, rec.Body)
	}
	a.waitAsk(t, created.ID)
	d := a.askDetail(t, created.ID)
	if len(d.Blocks) != 1 || d.Blocks[0].DocStatus != "para_revisar" {
		t.Fatalf("GET = %+v", d)
	}
	rec = a.req(t, "POST", "/api/knowledge/render", map[string]any{"name": "x", "block_ids": []int64{d.Blocks[0].ID}})
	out := decode[struct {
		Text     string  `json:"text"`
		Excluded []int64 `json:"excluded"`
	}](t, rec)
	if rec.Code != 200 || strings.Contains(out.Text, "revisarx") || !slices.Equal(out.Excluded, []int64{d.Blocks[0].ID}) {
		t.Fatalf("render: %d %s", rec.Code, rec.Body)
	}
}

func TestAskRoutesWithoutAsker(t *testing.T) {
	a := newKnowledgeAPI(t) // Service sem Asker
	rec := a.req(t, "POST", "/api/knowledge/asks", map[string]any{"question": "pagamento"})
	if rec.Code != 503 {
		t.Fatalf("POST sem Asker: %d %s", rec.Code, rec.Body)
	}
	demo := newTestAPI(t) // sem o Service
	if rec := demo.do(t, "POST", "/api/knowledge/asks", map[string]any{"question": "pagamento"}, 0); rec.Code != 503 {
		t.Fatalf("POST sem Service: %d %s", rec.Code, rec.Body)
	}
	// Ler e apagar só usam o store.
	if rec := demo.do(t, "GET", "/api/knowledge/asks", nil, 0); rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("GET sem Service: %d %s", rec.Code, rec.Body)
	}
	ask, err := demo.st.CreateAsk(domain.KnowledgeAsk{Question: "velha", Agent: "claude", Status: "pronta", StartedAt: testNow})
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/knowledge/asks/" + strconv.FormatInt(ask.ID, 10)
	if rec := demo.do(t, "GET", path, nil, 0); rec.Code != 200 {
		t.Fatalf("GET id sem Service: %d %s", rec.Code, rec.Body)
	}
	if rec := demo.do(t, "DELETE", path, nil, 0); rec.Code != 200 {
		t.Fatalf("DELETE sem Service: %d %s", rec.Code, rec.Body)
	}
}

// R16: BlocksByID lê blocos sem a regra Verificado. Só a rota da web que
// mostra a pergunta pode chamá-lo; nenhum caminho que serve agentes.
func TestBlocksByIDOnlyForWeb(t *testing.T) {
	root := filepath.Join("..", "..")
	var callers []string
	for _, dir := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if strings.Contains(string(b), ".BlocksByID(") {
				callers = append(callers, filepath.ToSlash(strings.TrimPrefix(path, root+string(filepath.Separator))))
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(callers, []string{"internal/api/knowledge.go"}) {
		t.Fatalf("quem chama BlocksByID: %q", callers)
	}
	src, err := os.ReadFile("knowledge.go")
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(src), ".BlocksByID("); n != 1 {
		t.Fatalf("BlocksByID chamado %d vezes em knowledge.go; só a rota GET /api/knowledge/asks/{id}", n)
	}
}

// A pergunta feita com o Cockpit encerrando dá 503, não 500.
func TestAskRouteClosing(t *testing.T) {
	a := newKnowledgeAPI(t)
	as := a.withAsker(t, &askRunner{})
	as.Close()
	rec := a.req(t, "POST", "/api/knowledge/asks", map[string]any{"question": "pagamento"})
	if rec.Code != 503 || decode[map[string]string](t, rec)["error"] != "o Cockpit está encerrando" {
		t.Fatalf("encerrando: %d %s", rec.Code, rec.Body)
	}
}
