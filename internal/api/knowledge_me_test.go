package api

import (
	"fmt"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/blocks"
	"github.com/nobretech/nobreai-cockpit/internal/store"
	"github.com/nobretech/nobreai-cockpit/internal/testpath"
)

// meBlocksJSON é a resposta de GET /api/me/blocks.
type meBlocksJSON struct {
	Blocks []struct {
		ID       int64  `json:"id"`
		Line     string `json:"line"`
		ListLine string `json:"list_line"`
	} `json:"blocks"`
	Text string `json:"text"`
}

func (a *kAPI) meBlocks(t *testing.T, query string, pid int) *httptest.ResponseRecorder {
	t.Helper()
	rec := a.do(t, "GET", "/api/me/blocks?"+query, nil, pid)
	a.bodies = append(a.bodies, rec.Body.String())
	return rec
}

// blockIDs são os ids dos blocos atuais da página, em ordem.
func (a *kAPI) blockIDs(t *testing.T, docID int64) []int64 {
	t.Helper()
	_, cur, _, err := a.st.GetDocument(docID)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]int64, len(cur))
	for i, b := range cur {
		ids[i] = b.ID
	}
	return ids
}

// meScene monta a curadoria dos testes de /api/me/blocks: um item global
// (ENG), um do projeto P (OPS) e um do projeto Q, com "pagamento" em todos.
// A página global e a de P têm 6 blocos cada (passam de 8 juntas, mesmo com
// no máximo 5 por página); a de revisão é global, mas Para revisar.
type meScene struct {
	p, q                       domain.Project
	global, mine, other, revis int64 // ids das páginas
}

func newMeScene(t *testing.T, a *kAPI) meScene {
	t.Helper()
	var s meScene
	s.p = a.project(t)
	var err error
	if s.q, err = a.st.CreateProject("web", testpath.Abs("/w/web")); err != nil {
		t.Fatal(err)
	}
	eng := a.space(t, "ENG", nil)
	ops := a.space(t, "OPS", &s.p.ID)
	qq := a.space(t, "QQQ", &s.q.ID)
	six := func(who string) []string {
		var out []string
		for i := range 6 {
			out = append(out, fmt.Sprintf("pagamento %s parte %d", who, i))
		}
		return out
	}
	s.global = a.seed(t, eng.ID, "1", "Arquitetura", 1, six("global")...)
	s.mine = a.seed(t, ops.ID, "2", "Runbook", 1, six("projeto")...)
	s.other = a.seed(t, qq.ID, "3", "Outro", 1, "pagamento exclusivoq")
	a.seed(t, eng.ID, "4", "Antes", 1, "pagamento revisarx antigo")
	s.revis = a.seed(t, eng.ID, "4", "Depois", 2, "pagamento revisarx novo") // mudou muito: Para revisar
	return s
}

func TestMeBlocksScopeAndVerified(t *testing.T) {
	a := newKnowledgeAPI(t)
	s := newMeScene(t, a)
	a.memSession(t, "claude:p", 4242, s.p.ID)

	got := decode[meBlocksJSON](t, a.meBlocks(t, "q=pagamento", 4242))
	if len(got.Blocks) != 8 || got.Text != "" {
		t.Fatalf("no máximo 8 e sem text: %+v", got)
	}
	seen := map[string]bool{}
	for _, b := range got.Blocks {
		bs, err := a.st.VerifiedBlocks([]int64{b.ID})
		if err != nil || len(bs) != 1 {
			t.Fatalf("bloco %d não Verificado: %v %v", b.ID, bs, err)
		}
		kb := bs[b.ID]
		seen[kb.DocTitle] = true
		if strings.Contains(kb.Text, "exclusivoq") || strings.Contains(kb.Text, "revisarx") {
			t.Fatalf("fora da regra: %+v", kb)
		}
		if b.Line != blocks.Line(store.CiteOf(kb)) {
			t.Fatalf("line = %q", b.Line)
		}
		want := "#" + strconv.FormatInt(kb.ID, 10) + " " + kb.DocTitle + " › " + kb.SectionPath + ": " + kb.Text + " (" + kb.URL + ")"
		if b.ListLine != want {
			t.Fatalf("list_line = %q, quer %q", b.ListLine, want)
		}
	}
	if !seen["Arquitetura"] || !seen["Runbook"] || len(seen) != 2 {
		t.Fatalf("páginas = %v", seen)
	}
	for _, q := range []string{"exclusivoq", "revisarx"} {
		if got := decode[meBlocksJSON](t, a.meBlocks(t, "q="+q, 4242)); len(got.Blocks) != 0 {
			t.Fatalf("q=%s: %+v", q, got)
		}
	}
	// Só sintaxe do FTS5 ou nada: lista vazia, nunca erro de SQL.
	for _, q := range []string{"", "*", "NEAR(", "%22", "NOT+-x:"} {
		rec := a.meBlocks(t, "q="+q, 4242)
		if rec.Code != 200 || len(decode[meBlocksJSON](t, rec).Blocks) != 0 {
			t.Fatalf("q=%q: %d %s", q, rec.Code, rec.Body)
		}
	}

	// Sessão sem projeto: só os globais.
	if err := a.st.StartSession(domain.Session{ID: "claude:solta", Agent: "claude", PID: 5050, Cwd: testpath.Abs("/tmp"), StartedAt: testNow}); err != nil {
		t.Fatal(err)
	}
	solta := decode[meBlocksJSON](t, a.meBlocks(t, "q=pagamento", 5050)).Blocks
	if len(solta) != 5 { // só a página global, com no máximo 5 por página
		t.Fatalf("sem projeto: %+v", solta)
	}
	for _, b := range solta {
		if !strings.Contains(b.ListLine, " Arquitetura › ") {
			t.Fatalf("sem projeto viu %q", b.ListLine)
		}
	}
	// O projeto da sessão é o do card: a sessão em P com card de Q vê Q, não P.
	c, err := a.st.CreateCard(domain.Card{Title: "do Q", ProjectID: s.q.ID})
	if err != nil {
		t.Fatal(err)
	}
	a.memSession(t, "claude:card", 6060, s.p.ID)
	if err := a.st.AttachSession("claude:card", c.Key, false); err != nil {
		t.Fatal(err)
	}
	if got := decode[meBlocksJSON](t, a.meBlocks(t, "q=exclusivoq", 6060)); len(got.Blocks) != 1 {
		t.Fatalf("card de Q: %+v", got)
	}
	for _, b := range decode[meBlocksJSON](t, a.meBlocks(t, "q=pagamento", 6060)).Blocks {
		if strings.Contains(b.ListLine, " Runbook › ") {
			t.Fatalf("card de Q viu P: %q", b.ListLine)
		}
	}
}

// O snippet corta em 120 caracteres com um "…" só, e a âncora da seção vai
// no link.
func TestMeBlocksListLineSnippet(t *testing.T) {
	a := newKnowledgeAPI(t)
	p := a.project(t)
	eng := a.space(t, "ENG", nil)
	long := "pagamento " + strings.Repeat("longo ", 40)
	doc := a.seed(t, eng.ID, "1", "Arquitetura", 1, long)
	if _, err := a.st.DB.Exec(`UPDATE knowledge_blocks SET section_anchor = 'limites' WHERE document_id = ?`, doc); err != nil {
		t.Fatal(err)
	}
	a.memSession(t, "claude:p", 4242, p.ID)
	got := decode[meBlocksJSON](t, a.meBlocks(t, "q=pagamento", 4242))
	if len(got.Blocks) != 1 {
		t.Fatalf("%+v", got)
	}
	l := got.Blocks[0].ListLine
	if strings.Count(l, "…") != 1 || strings.Contains(l, "……") || !strings.Contains(l, "… (https://exemplo.atlassian.net/wiki/spaces/ENG/pages/1#limites)") {
		t.Fatalf("list_line = %q", l)
	}
	if strings.Contains(l, "\n") {
		t.Fatalf("list_line com quebra: %q", l)
	}
}

func TestMeBlocksIDNotVerified404(t *testing.T) {
	a := newKnowledgeAPI(t)
	s := newMeScene(t, a)
	a.memSession(t, "claude:p", 4242, s.p.ID)
	g := a.blockIDs(t, s.global)
	mine := a.blockIDs(t, s.mine)

	for _, id := range []int64{g[0], mine[1]} {
		got := decode[meBlocksJSON](t, a.meBlocks(t, "id="+strconv.FormatInt(id, 10), 4242))
		bs, _ := a.st.VerifiedBlocks([]int64{id})
		want := blocks.Pack("bloco "+strconv.FormatInt(id, 10), []blocks.Cite{store.CiteOf(bs[id])})
		if len(got.Blocks) != 1 || got.Blocks[0].ID != id || got.Text != want {
			t.Fatalf("id=%d: %+v\nquer text %q", id, got, want)
		}
	}
	if err := a.st.ArchiveBlock(g[2], true); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{a.blockIDs(t, s.revis)[0], a.blockIDs(t, s.other)[0], g[2], 999999} {
		n := strconv.FormatInt(id, 10)
		for _, q := range []string{"id=", "page="} {
			rec := a.meBlocks(t, q+n, 4242)
			if rec.Code != 404 || decode[map[string]string](t, rec)["error"] != "bloco "+n+" não está disponível" {
				t.Fatalf("%s%s: %d %s", q, n, rec.Code, rec.Body)
			}
		}
	}
	for _, q := range []string{"id=abc", "id=0", "page=-1", "id=1&page=1", "q=x&id=1"} {
		if rec := a.meBlocks(t, q, 4242); rec.Code != 400 {
			t.Fatalf("%s: %d %s", q, rec.Code, rec.Body)
		}
	}
}

func TestMeBlocksPage(t *testing.T) {
	a := newKnowledgeAPI(t)
	s := newMeScene(t, a)
	a.memSession(t, "claude:p", 4242, s.p.ID)
	ids := a.blockIDs(t, s.mine)
	if err := a.st.ArchiveBlock(ids[0], true); err != nil {
		t.Fatal(err)
	}
	n := strconv.FormatInt(ids[3], 10)
	got := decode[meBlocksJSON](t, a.meBlocks(t, "page="+n, 4242))
	bs, err := a.st.DocumentVerifiedBlocks(ids[3], []int64{s.p.ID})
	if err != nil || len(bs) != 5 {
		t.Fatalf("esperado: %v %v", bs, err)
	}
	cites := make([]blocks.Cite, len(bs))
	for i, b := range bs {
		cites[i] = store.CiteOf(b)
	}
	if want := blocks.Pack("página do bloco "+n, cites); got.Text != want {
		t.Fatalf("text = %q\nquer %q", got.Text, want)
	}
	if len(got.Blocks) != 5 {
		t.Fatalf("blocos = %+v", got.Blocks)
	}
	for i, b := range got.Blocks {
		if b.ID != ids[i+1] {
			t.Fatalf("ordem: %+v", got.Blocks)
		}
	}
	// A página de outro projeto não sai, nem pelo id de um bloco dela.
	if rec := a.meBlocks(t, "page="+strconv.FormatInt(a.blockIDs(t, s.other)[0], 10), 4242); rec.Code != 404 {
		t.Fatalf("página de Q: %d %s", rec.Code, rec.Body)
	}
}

func TestMeBlocksNoSession(t *testing.T) {
	a := newKnowledgeAPI(t)
	rec := a.meBlocks(t, "q=pagamento", 9999)
	if rec.Code != 404 || decode[map[string]string](t, rec)["error"] != msgNoSession {
		t.Fatalf("sem sessão: %d %s", rec.Code, rec.Body)
	}
	// Só lê o store: funciona no modo demo, sem o Service.
	d := newTestAPI(t)
	p := d.project(t)
	d.memSession(t, "claude:p", 4242, p.ID)
	if rec := d.do(t, "GET", "/api/me/blocks?q=x", nil, 4242); rec.Code != 200 || len(decode[meBlocksJSON](t, rec).Blocks) != 0 {
		t.Fatalf("modo demo: %d %s", rec.Code, rec.Body)
	}
}
