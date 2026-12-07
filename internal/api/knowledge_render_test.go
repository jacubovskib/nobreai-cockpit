package api

import (
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/agents"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/blocks"
	"github.com/nobretech/nobreai-cockpit/internal/store"
	"github.com/nobretech/nobreai-cockpit/internal/testpath"
)

// renderScene são três blocos globais: A Verificado, B de uma página Para
// revisar (mudou muito) e C arquivado.
type renderScene struct{ a, b, c int64 }

func newRenderScene(t *testing.T, a *kAPI) renderScene {
	t.Helper()
	eng := a.space(t, "ENG", nil)
	var s renderScene
	s.a = a.blockIDs(t, a.seed(t, eng.ID, "1", "Arquitetura", 1, "alfa verificado"))[0]
	a.seed(t, eng.ID, "2", "Antes", 1, "bravo antigo")
	s.b = a.blockIDs(t, a.seed(t, eng.ID, "2", "Depois", 2, "bravo novo"))[0]
	s.c = a.blockIDs(t, a.seed(t, eng.ID, "3", "Runbook", 1, "charlie arquivado"))[0]
	if err := a.st.ArchiveBlock(s.c, true); err != nil {
		t.Fatal(err)
	}
	return s
}

// lineOf é a linha que o agente lê do bloco Verificado id.
func (a *kAPI) lineOf(t *testing.T, id int64) string {
	t.Helper()
	vb, err := a.st.VerifiedBlocks([]int64{id})
	if err != nil || len(vb) != 1 {
		t.Fatalf("bloco %d não Verificado: %v %v", id, vb, err)
	}
	return blocks.Line(store.CiteOf(vb[id]))
}

func ref(id int64) string { return "{{bloco." + strconv.FormatInt(id, 10) + "}}" }

func TestPromptRenderBlockStates(t *testing.T) {
	a := newKnowledgeAPI(t)
	s := newRenderScene(t, a)
	body := ref(s.a) + "\n" + ref(s.b) + "\n" + ref(s.c) + "\n{{bloco.9999}}"
	if rec := a.req(t, "POST", "/api/prompts", map[string]any{"name": "Contexto", "slug": "ctx", "body": body}); rec.Code != 201 {
		t.Fatalf("criar: %d %s", rec.Code, rec.Body)
	}
	rec := a.req(t, "POST", "/api/prompts/ctx/render", map[string]any{})
	if rec.Code != 200 {
		t.Fatalf("render: %d %s", rec.Code, rec.Body)
	}
	b, c := strconv.FormatInt(s.b, 10), strconv.FormatInt(s.c, 10)
	want := a.lineOf(t, s.a) + "\n" +
		"(bloco " + b + " fora: em revisão no Second Brain)\n" +
		"(bloco " + c + " não está disponível)\n" +
		"(bloco 9999 não está disponível)"
	if got := decode[map[string]string](t, rec)["text"]; got != want {
		t.Fatalf("text =\n%s\nquero\n%s", got, want)
	}

	// Com card, as variáveis do card e as dos blocos se juntam (rascunho do
	// editor e Continuar passam pelo mesmo renderCardBody).
	card := a.card(t)
	rec = a.req(t, "POST", "/api/prompts/render", map[string]any{"card": card.Key, "body": "{{card.id}}: " + ref(s.a)})
	if got := decode[map[string]string](t, rec)["text"]; rec.Code != 200 || got != card.Key+": "+a.lineOf(t, s.a) {
		t.Fatalf("com card: %d %q", rec.Code, got)
	}
	// O texto é o atual do bloco: o arquivamento vale no próximo render.
	if err := a.st.ArchiveBlock(s.a, true); err != nil {
		t.Fatal(err)
	}
	rec = a.req(t, "POST", "/api/prompts/render", map[string]any{"body": ref(s.a)})
	if got := decode[map[string]string](t, rec)["text"]; got != "(bloco "+strconv.FormatInt(s.a, 10)+" não está disponível)" {
		t.Fatalf("arquivado depois: %q", got)
	}
}

type knowledgeRenderJSON struct {
	Text     string  `json:"text"`
	Tokens   int     `json:"tokens"`
	Excluded []int64 `json:"excluded"`
}

func TestKnowledgeRenderExcludes(t *testing.T) {
	a := newKnowledgeAPI(t)
	s := newRenderScene(t, a)
	vb, err := a.st.VerifiedBlocks([]int64{s.a})
	if err != nil {
		t.Fatal(err)
	}
	rec := a.req(t, "POST", "/api/knowledge/render", map[string]any{"name": "Pagamentos", "block_ids": []int64{s.a, s.b}})
	if rec.Code != 200 {
		t.Fatalf("render: %d %s", rec.Code, rec.Body)
	}
	got := decode[knowledgeRenderJSON](t, rec)
	want := blocks.Pack("Pagamentos", []blocks.Cite{store.CiteOf(vb[s.a])})
	if got.Text != want || got.Tokens != blocks.Tokens(got.Text) || !reflect.DeepEqual(got.Excluded, []int64{s.b}) {
		t.Fatalf("render = %+v\nquero text %q", got, want)
	}
	// Ordem do pedido, ids repetidos uma vez só; o arquivado e o inexistente
	// também ficam de fora.
	got = decode[knowledgeRenderJSON](t, a.req(t, "POST", "/api/knowledge/render",
		map[string]any{"name": "P", "block_ids": []int64{s.c, s.a, 9999, s.a, s.c}}))
	if got.Text != blocks.Pack("P", []blocks.Cite{store.CiteOf(vb[s.a])}) || !reflect.DeepEqual(got.Excluded, []int64{s.c, 9999}) {
		t.Fatalf("repetidos = %+v", got)
	}
	// Nada de fora: a lista vem vazia, nunca null.
	rec = a.req(t, "POST", "/api/knowledge/render", map[string]any{"name": "P", "block_ids": []int64{s.a}})
	if !strings.Contains(rec.Body.String(), `"excluded":[]`) {
		t.Fatalf("excluded vazio: %s", rec.Body)
	}
	rec = a.req(t, "POST", "/api/knowledge/render", map[string]any{"name": "P"})
	if got := decode[knowledgeRenderJSON](t, rec); rec.Code != 200 || got.Text != blocks.Pack("P", nil) ||
		!strings.Contains(rec.Body.String(), `"excluded":[]`) {
		t.Fatalf("sem blocos: %d %s", rec.Code, rec.Body)
	}
	// O nome pode vir vazio: o tamanho continua respondendo enquanto a tela
	// o edita.
	rec = a.req(t, "POST", "/api/knowledge/render", map[string]any{"name": "  ", "block_ids": []int64{s.a}})
	if got := decode[knowledgeRenderJSON](t, rec); rec.Code != 200 || got.Text != blocks.Pack("", []blocks.Cite{store.CiteOf(vb[s.a])}) {
		t.Fatalf("sem nome: %d %s", rec.Code, rec.Body)
	}
}

// As duas rotas só usam o store: funcionam sem o Service (modo demo).
func TestKnowledgeRenderAndSaveWithoutService(t *testing.T) {
	a := &kAPI{testAPI: newTestAPI(t)}
	s := newRenderScene(t, a)
	if rec := a.req(t, "POST", "/api/knowledge/render", map[string]any{"name": "P", "block_ids": []int64{s.a}}); rec.Code != 200 {
		t.Fatalf("render: %d %s", rec.Code, rec.Body)
	}
	if rec := a.req(t, "POST", "/api/knowledge/prompts", map[string]any{"name": "P", "block_ids": []int64{s.a}}); rec.Code != 201 {
		t.Fatalf("prompts: %d %s", rec.Code, rec.Body)
	}
}

func (a *kAPI) saveAsPrompt(t *testing.T, in map[string]any) domain.Prompt {
	t.Helper()
	rec := a.req(t, "POST", "/api/knowledge/prompts", in)
	if rec.Code != 201 {
		t.Fatalf("salvar %v: %d %s", in, rec.Code, rec.Body)
	}
	return decode[domain.Prompt](t, rec)
}

func TestSaveAsPromptSlugSuffix(t *testing.T) {
	a := newKnowledgeAPI(t)
	s := newRenderScene(t, a)
	p := a.project(t)
	first := a.saveAsPrompt(t, map[string]any{"name": "X", "block_ids": []int64{s.a, s.b}, "project_id": p.ID})
	second := a.saveAsPrompt(t, map[string]any{"name": "X", "block_ids": []int64{s.a}})
	if first.Slug != "x" || second.Slug != "x-2" {
		t.Fatalf("slugs = %q, %q", first.Slug, second.Slug)
	}
	wantBody := blocks.Pack("X", nil) + ref(s.a) + "\n"
	if first.Body != wantBody || first.Name != "X" || first.Tag != "Conhecimento" ||
		!reflect.DeepEqual(first.Agents, agents.Known) || first.ProjectID == nil || *first.ProjectID != p.ID {
		t.Fatalf("prompt = %+v\nquero corpo %q", first, wantBody)
	}
	if second.ProjectID != nil {
		t.Fatalf("sem projeto = %+v", second)
	}
	if got, err := a.st.GetPrompt("x-2"); err != nil || got.Body != wantBody {
		t.Fatalf("gravado = %+v, %v", got, err)
	}
	// O prompt salvo renderiza no pacote: o cabeçalho e a linha do bloco.
	rec := a.req(t, "POST", "/api/prompts/x/render", map[string]any{})
	if got := decode[map[string]string](t, rec)["text"]; got != blocks.Pack("X", nil)+a.lineOf(t, s.a)+"\n" {
		t.Fatalf("render do salvo = %q", got)
	}
	if third := a.saveAsPrompt(t, map[string]any{"name": "X", "block_ids": []int64{s.a}}); third.Slug != "x-3" {
		t.Fatalf("terceiro = %q", third.Slug)
	}

	// O slug segue o slugify da web (Prompts.tsx).
	for name, want := range map[string]string{
		"Café da Manhã — Pagamentos!": "cafe-da-manha-pagamentos",
		"!!!":                         "prompt",
		"nenhum":                      "nenhum-2",
		"Uma descrição bem comprida de um pacote de blocos": "uma-descricao-bem-comprida-de-um-pacote",
		"  Ação   Rápida  ":                                 "acao-rapida",
	} {
		if got := a.saveAsPrompt(t, map[string]any{"name": name, "block_ids": []int64{s.a}}); got.Slug != want {
			t.Fatalf("slug de %q = %q, quero %q", name, got.Slug, want)
		}
	}

	// O nome nunca injeta variável no prompt salvo: as chaves saem do
	// cabeçalho, e o render não dá 422.
	inj := a.saveAsPrompt(t, map[string]any{"name": "Plano {{card.x}}", "block_ids": []int64{s.a}})
	if inj.Name != "Plano {{card.x}}" || inj.Body != blocks.Pack("Plano card.x", nil)+ref(s.a)+"\n" {
		t.Fatalf("nome com chaves = %+v", inj)
	}
	rec = a.req(t, "POST", "/api/prompts/"+inj.Slug+"/render", map[string]any{})
	if got := decode[map[string]string](t, rec)["text"]; rec.Code != 200 || got != blocks.Pack("Plano card.x", nil)+a.lineOf(t, s.a)+"\n" {
		t.Fatalf("render do nome com chaves: %d %s", rec.Code, rec.Body)
	}

	for _, tc := range []struct {
		in   map[string]any
		code int
	}{
		{map[string]any{"name": " ", "block_ids": []int64{s.a}}, 400},
		{map[string]any{"name": "Y", "block_ids": []int64{s.b, s.c, 9999}}, 400}, // nenhum Verificado
		{map[string]any{"name": "Y"}, 400},
		{map[string]any{"name": "Y", "block_ids": []int64{s.a}, "project_id": 999}, 404},
	} {
		if rec := a.req(t, "POST", "/api/knowledge/prompts", tc.in); rec.Code != tc.code {
			t.Fatalf("%v: %d %s", tc.in, rec.Code, rec.Body)
		}
	}
	if _, err := a.st.GetPrompt("y"); err == nil {
		t.Fatal("um pedido recusado gravou o prompt")
	}
}

// Continuar e o render com card mandam o texto ao agente do card: um bloco de
// outro projeto é "não está disponível"; o global entra. Sem card (a prévia
// do usuário), os dois entram.
func TestPromptRenderBlockVarCardScope(t *testing.T) {
	a := newKnowledgeAPI(t)
	card := a.card(t) // projeto api
	other, err := a.st.CreateProject("outro", testpath.Abs("/w/outro"))
	if err != nil {
		t.Fatal(err)
	}
	g := a.blockIDs(t, a.seed(t, a.space(t, "ENG", nil).ID, "1", "Global", 1, "bloco global"))[0]
	o := a.blockIDs(t, a.seed(t, a.space(t, "OPS", &other.ID).ID, "2", "Do outro", 1, "bloco do outro projeto"))[0]
	body := ref(g) + "\n" + ref(o)
	if rec := a.req(t, "POST", "/api/prompts", map[string]any{"name": "Escopo", "slug": "escopo", "body": body}); rec.Code != 201 {
		t.Fatalf("criar: %d %s", rec.Code, rec.Body)
	}
	scoped := a.lineOf(t, g) + "\n(bloco " + strconv.FormatInt(o, 10) + " não está disponível)"

	rec := a.req(t, "POST", "/api/cards/"+card.Key+"/continue/preview", map[string]any{"prompt_slug": "escopo"})
	if got := decode[map[string]string](t, rec)["text"]; rec.Code != 200 || got != scoped {
		t.Fatalf("Continuar: %d %q\nquero %q", rec.Code, got, scoped)
	}
	rec = a.req(t, "POST", "/api/prompts/escopo/render", map[string]any{"card": card.Key})
	if got := decode[map[string]string](t, rec)["text"]; got != scoped {
		t.Fatalf("render com card = %q", got)
	}
	rec = a.req(t, "POST", "/api/prompts/escopo/render", map[string]any{})
	if got := decode[map[string]string](t, rec)["text"]; got != a.lineOf(t, g)+"\n"+a.lineOf(t, o) {
		t.Fatalf("prévia sem card = %q", got)
	}
}

// Página recusada (Curadoria "tirar"): o bloco é "não está disponível".
func TestPromptRenderBlockVarRefused(t *testing.T) {
	a := newKnowledgeAPI(t)
	doc := a.seed(t, a.space(t, "ENG", nil).ID, "1", "Recusada", 1, "delta recusado")
	id := a.blockIDs(t, doc)[0]
	if rec := a.req(t, "POST", "/api/knowledge/documents/"+strconv.FormatInt(doc, 10)+"/review", map[string]any{"action": "tirar"}); rec.Code != 200 {
		t.Fatalf("tirar: %d %s", rec.Code, rec.Body)
	}
	rec := a.req(t, "POST", "/api/prompts/render", map[string]any{"body": ref(id)})
	if got := decode[map[string]string](t, rec)["text"]; got != "(bloco "+strconv.FormatInt(id, 10)+" não está disponível)" {
		t.Fatalf("recusada = %q", got)
	}
	got := decode[knowledgeRenderJSON](t, a.req(t, "POST", "/api/knowledge/render", map[string]any{"name": "P", "block_ids": []int64{id}}))
	if strings.Contains(got.Text, "delta") || !reflect.DeepEqual(got.Excluded, []int64{id}) {
		t.Fatalf("render do pacote = %+v", got)
	}
}

// Um {{card.id}} no texto, no título ou na seção do bloco entra como está:
// o valor de uma variável nunca é lido de novo como modelo.
func TestPromptRenderBlockVarLiteral(t *testing.T) {
	a := newKnowledgeAPI(t)
	card := a.card(t)
	it := a.space(t, "ENG", nil)
	src, err := a.st.EnsureKnowledgeSource("https://exemplo.atlassian.net", testNow)
	if err != nil {
		t.Fatal(err)
	}
	tx := "use {{card.id}} no commit"
	doc, _, err := a.st.ApplyPage(store.PageInput{SourceID: src, ExternalID: "9", Title: "Guia {{card.id}}", SpaceKey: "ENG",
		URL: "https://exemplo.atlassian.net/wiki/spaces/ENG/pages/9", Version: 1, ModifiedAt: testNow,
		Blocks:      []blocks.Block{{SectionPath: "Seção {{card.id}}", SectionN: 1, Ordinal: 0, Text: tx, Hash: blocks.Hash(tx)}},
		InterestIDs: []int64{it.ID}, Origin: "base"}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	id := a.blockIDs(t, doc)[0]
	rec := a.req(t, "POST", "/api/prompts/render", map[string]any{"card": card.Key, "body": "{{card.id}} " + ref(id)})
	got := decode[map[string]string](t, rec)["text"]
	want := card.Key + " " + a.lineOf(t, id)
	if rec.Code != 200 || got != want || strings.Count(got, "{{card.id}}") != 3 {
		t.Fatalf("literal: %d %q\nquero %q", rec.Code, got, want)
	}
}

// O nome do pacote vai ao cabeçalho numa linha só, no render e no prompt salvo.
func TestKnowledgeRenderNameOneLine(t *testing.T) {
	a := newKnowledgeAPI(t)
	s := newRenderScene(t, a)
	name := "Plano\n\nde  pagamentos\r\n"
	got := decode[knowledgeRenderJSON](t, a.req(t, "POST", "/api/knowledge/render", map[string]any{"name": name, "block_ids": []int64{s.a}}))
	header := strings.SplitN(got.Text, "\n", 2)[0]
	if header+"\n" != blocks.Pack("Plano de pagamentos", nil) {
		t.Fatalf("render: cabeçalho = %q", header)
	}
	p := a.saveAsPrompt(t, map[string]any{"name": name, "block_ids": []int64{s.a}})
	if p.Body != blocks.Pack("Plano de pagamentos", nil)+ref(s.a)+"\n" || p.Name != "Plano de pagamentos" {
		t.Fatalf("salvo = %+v", p)
	}
}

// O render sem card pedido de uma sessão de agente (nobre prompt use) usa o
// escopo do projeto efetivo da sessão: um bloco do projeto P não entra na
// sessão do projeto Q, nem na sessão sem projeto (só os globais). A prévia da
// web, sem sessão, continua vendo tudo.
func TestPromptRenderSessionScope(t *testing.T) {
	a := newKnowledgeAPI(t)
	s := newMeScene(t, a)
	a.memSession(t, "claude:q", 4343, s.q.ID)
	fromP := a.blockIDs(t, s.mine)[0]
	global := a.blockIDs(t, s.global)[0]
	body := ref(fromP) + "\n" + ref(global)
	if rec := a.req(t, "POST", "/api/prompts", map[string]any{"name": "Contexto", "slug": "ctx", "body": body}); rec.Code != 201 {
		t.Fatalf("criar: %d %s", rec.Code, rec.Body)
	}
	want := "(bloco " + strconv.FormatInt(fromP, 10) + " não está disponível)\n" + a.lineOf(t, global)
	for _, path := range []string{"/api/prompts/ctx/render", "/api/prompts/render"} {
		in := map[string]any{}
		if path == "/api/prompts/render" {
			in["body"] = body
		}
		rec := a.do(t, "POST", path, in, 4343)
		if got := decode[map[string]string](t, rec)["text"]; rec.Code != 200 || got != want {
			t.Fatalf("%s da sessão em Q: %d\n%s\nquero\n%s", path, rec.Code, got, want)
		}
	}
	// Sessão sem projeto (e sem card): só os globais, como no nobre blocos.
	if err := a.st.StartSession(domain.Session{ID: "claude:solta", Agent: "claude", PID: 5050, Cwd: testpath.Abs("/tmp"), StartedAt: testNow}); err != nil {
		t.Fatal(err)
	}
	rec := a.do(t, "POST", "/api/prompts/ctx/render", map[string]any{}, 5050)
	if got := decode[map[string]string](t, rec)["text"]; rec.Code != 200 || got != want {
		t.Fatalf("sessão sem projeto: %d\n%s\nquero\n%s", rec.Code, got, want)
	}
	rec = a.req(t, "POST", "/api/prompts/ctx/render", map[string]any{})
	if got := decode[map[string]string](t, rec)["text"]; got != a.lineOf(t, fromP)+"\n"+a.lineOf(t, global) {
		t.Fatalf("prévia da web: %q", got)
	}
}
