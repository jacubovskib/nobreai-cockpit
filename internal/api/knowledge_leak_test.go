package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
	"github.com/nobretech/nobreai-cockpit/internal/adapter/claude"
	"github.com/nobretech/nobreai-cockpit/internal/agents"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/blocks"
	"github.com/nobretech/nobreai-cockpit/internal/store"
	"github.com/nobretech/nobreai-cockpit/internal/testpath"
)

// leakWords são as palavras que não podem chegar a um agente: B (Para
// revisar, mudou muito), C (sumiu), D (recusada), F (achada fora da base) e o
// bloco "eco" arquivado de E. Palavra inteira: "eco" está dentro de
// "Second Brain", que o cabeçalho do pacote traz.
var leakWords = regexp.MustCompile(`\b(bravo|charlie|delta|foxtrot|eco)\b|Página [BCDF]\b`)

// leakScene é a curadoria das seis páginas da Tarefa 7, cada uma com "comum"
// e uma palavra própria, todas globais (o escopo não pode ser o que esconde):
//   - A: Verificada (ENG), "alfa";
//   - B: Para revisar, mudou muito (o título mudou na v2), "bravo";
//   - C: sumiu da origem, "charlie";
//   - D: recusada ("tirar"), "delta";
//   - E: Verificada (OPS), "echo", com o bloco "eco" arquivado;
//   - F: achada numa ida à fonte fora da base, Para revisar, "foxtrot".
type leakScene struct {
	all []int64 // todos os ids de bloco que existiram (os de D antes do tirar), mais um inexistente
}

func newLeakScene(t *testing.T, a *kAPI) leakScene {
	t.Helper()
	src, err := a.st.EnsureKnowledgeSource("https://exemplo.atlassian.net", testNow)
	if err != nil {
		t.Fatal(err)
	}
	eng := a.space(t, "ENG", nil)
	ops := a.space(t, "OPS", nil)
	apply := func(ext string, v int, title, space, origin string, want store.ApplyResult, interest *int64, texts ...string) int64 {
		t.Helper()
		bs := make([]blocks.Block, len(texts))
		for i, tx := range texts {
			bs[i] = blocks.Block{SectionPath: blocks.StartSection, Ordinal: i, Text: tx, Hash: blocks.Hash(tx)}
		}
		in := store.PageInput{SourceID: src, ExternalID: ext, Title: title, SpaceKey: space,
			URL: "https://exemplo.atlassian.net/wiki/spaces/" + space + "/pages/" + ext, Version: v, ModifiedAt: testNow,
			Blocks: bs, Origin: origin}
		if interest != nil {
			in.InterestIDs = []int64{*interest}
		}
		id, res, err := a.st.ApplyPage(in, testNow)
		if err != nil {
			t.Fatal(err)
		}
		if res != want {
			t.Fatalf("ApplyPage(%s v%d) = %s, quero %s", ext, v, res, want)
		}
		return id
	}
	apply("A", 1, "Página A", "ENG", "base", store.ApplyNovo, &eng.ID, "comum alfa um", "comum alfa dois")
	apply("B", 1, "Página B", "ENG", "base", store.ApplyNovo, &eng.ID, "comum bravo")
	apply("B", 2, "Página B nova", "ENG", "base", store.ApplyParaRevisar, &eng.ID, "comum bravo nova")
	cDoc := apply("C", 1, "Página C", "ENG", "base", store.ApplyNovo, &eng.ID, "comum charlie")
	dDoc := apply("D", 1, "Página D", "ENG", "base", store.ApplyNovo, &eng.ID, "comum delta")
	eDoc := apply("E", 1, "Página E", "OPS", "base", store.ApplyNovo, &ops.ID, "comum echo", "comum eco")
	apply("F", 1, "Página F", "ENG", "busca", store.ApplyParaRevisar, nil, "comum foxtrot")

	var s leakScene
	s.all = append(s.all, a.allBlockIDs(t)...) // inclui a versão pendente de B e os de D
	s.all = append(s.all, 999999)

	if err := a.st.MarkGone(cDoc, domain.GoneNaoExiste, testNow); err != nil {
		t.Fatal(err)
	}
	if err := a.st.ReviewDocument(dDoc, "tirar", nil, testNow); err != nil {
		t.Fatal(err)
	}
	e := a.blockIDs(t, eDoc)
	if len(e) != 2 {
		t.Fatalf("E = %v", e)
	}
	if err := a.st.ArchiveBlock(e[1], true); err != nil {
		t.Fatal(err)
	}
	return s
}

// allBlockIDs são os ids de todo bloco guardado, atual ou pendente.
func (a *kAPI) allBlockIDs(t *testing.T) []int64 {
	t.Helper()
	rows, err := a.st.DB.Query(`SELECT id FROM knowledge_blocks ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		out = append(out, id)
	}
	return out
}

// promptCatcher é o agente falso da pergunta que guarda o argv inteiro de
// cada execução (o prompt vai no -p).
type promptCatcher struct {
	askRunner
	mu   sync.Mutex
	argv [][]string
}

func (r *promptCatcher) Run(ctx context.Context, argv []string, dir string, env []string) ([]byte, []byte, int, error) {
	r.mu.Lock()
	r.argv = append(r.argv, slices.Clone(argv))
	r.mu.Unlock()
	return r.askRunner.Run(ctx, argv, dir, env)
}

// checkLeak falha se o texto tem uma palavra de fora de Verificado; com
// want, também exige "alfa" e "echo" (o caminho entregou de fato os
// Verificados, e não passou só por estar vazio).
func checkLeak(t *testing.T, where, text string, want bool) {
	t.Helper()
	if m := leakWords.FindString(text); m != "" {
		t.Errorf("%s: %q chegou ao agente:\n%s", where, m, text)
	}
	if want && (!strings.Contains(text, "alfa um") || !strings.Contains(text, "alfa dois") || !strings.Contains(text, "comum echo")) {
		t.Errorf("%s: faltam os blocos Verificados de A e E:\n%s", where, text)
	}
}

// Spec, "Para quem implementa": em nenhum caminho de saída para agente
// aparece bloco de página Para revisar, sumida, recusada, achada fora da
// base, nem bloco arquivado. Se este teste falhar, a correção vai no store
// (a regra única), não aqui.
//
// Leituras só da web, que podem mostrar Para revisar ao usuário (e nunca a
// um agente): GET /api/knowledge/documents, /documents/{id}, /asks e
// /asks/{id}. TestKnowledgeWebOnlyReadsOutOfMe garante que nenhuma delas
// está debaixo de /api/me.
func TestNothingUnverifiedReachesAgents(t *testing.T) {
	a := newKnowledgeAPI(t)
	s := newLeakScene(t, a)
	card := a.card(t) // projeto "api", em /w/api
	refs := make([]string, len(s.all))
	for i, id := range s.all {
		refs[i] = ref(id)
	}
	body := strings.Join(refs, "\n")
	a.bodies = nil

	// 1. O render do pacote (Ver o que o agente lê, Copiar, barra do terminal).
	rec := a.req(t, "POST", "/api/knowledge/render", map[string]any{"name": "Tudo", "block_ids": s.all})
	if rec.Code != 200 {
		t.Fatalf("render: %d %s", rec.Code, rec.Body)
	}
	checkLeak(t, "POST /api/knowledge/render", decode[knowledgeRenderJSON](t, rec).Text, true)

	// 2. Um prompt com {{bloco.<cada id>}}: o render da prévia, o com card, o
	// do rascunho do editor e o Continuar.
	if rec := a.req(t, "POST", "/api/prompts", map[string]any{"name": "Todos", "slug": "todos", "body": body}); rec.Code != 201 {
		t.Fatalf("criar prompt: %d %s", rec.Code, rec.Body)
	}
	for _, c := range []struct {
		where, path string
		in          map[string]any
	}{
		{"render do prompt", "/api/prompts/todos/render", map[string]any{}},
		{"render do prompt com card", "/api/prompts/todos/render", map[string]any{"card": card.Key}},
		{"render do rascunho", "/api/prompts/render", map[string]any{"body": body}},
		{"render do rascunho com card", "/api/prompts/render", map[string]any{"card": card.Key, "body": body}},
		{"Continuar", "/api/cards/" + card.Key + "/continue/preview", map[string]any{"prompt_slug": "todos"}},
	} {
		rec := a.req(t, "POST", c.path, c.in)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", c.where, rec.Code, rec.Body)
		}
		checkLeak(t, c.where, decode[map[string]string](t, rec)["text"], true)
	}

	// 3. nobre blocos: a busca, cada id e a página de cada id, numa sessão
	// do projeto do card.
	a.memSession(t, "claude:p", 4242, card.ProjectID)
	rec = a.meBlocks(t, "q=comum", 4242)
	if rec.Code != 200 {
		t.Fatalf("me/blocks q: %d %s", rec.Code, rec.Body)
	}
	checkLeak(t, "GET /api/me/blocks?q=comum", rec.Body.String(), true)
	for _, id := range s.all {
		for _, key := range []string{"id", "page"} {
			q := key + "=" + strconv.FormatInt(id, 10)
			rec := a.meBlocks(t, q, 4242)
			if rec.Code != 200 && rec.Code != 404 {
				t.Fatalf("me/blocks %s: %d %s", q, rec.Code, rec.Body)
			}
			checkLeak(t, "GET /api/me/blocks?"+q, rec.Body.String(), false)
		}
	}

	// 4. A paleta (Ctrl+K e Inserir bloco no editor de Prompts).
	rec = a.req(t, "GET", "/api/knowledge/blocks?status=verificado&q=comum", nil)
	if rec.Code != 200 {
		t.Fatalf("paleta: %d %s", rec.Code, rec.Body)
	}
	checkLeak(t, "GET /api/knowledge/blocks", rec.Body.String(), true)

	// 5. Salvar em Prompts com todos os ids, e o render do salvo.
	rec = a.req(t, "POST", "/api/knowledge/prompts", map[string]any{"name": "Pacote", "block_ids": s.all})
	if rec.Code != 201 {
		t.Fatalf("salvar: %d %s", rec.Code, rec.Body)
	}
	saved := decode[domain.Prompt](t, rec)
	for _, id := range s.all {
		in := strings.Contains(saved.Body, ref(id))
		vb, _ := a.st.VerifiedBlocks([]int64{id})
		if _, ok := vb[id]; in != ok {
			t.Errorf("salvo: bloco %d no corpo = %v, Verificado = %v\n%s", id, in, ok, saved.Body)
		}
	}
	rec = a.req(t, "POST", "/api/prompts/"+saved.Slug+"/render", map[string]any{})
	checkLeak(t, "render do prompt salvo", decode[map[string]string](t, rec)["text"], true)

	// 6. O início da sessão: só a contagem e as chaves, nenhum texto.
	checkStartContext(t, a)

	// 7. A pergunta com only_verified: o prompt que o agente recebe.
	run := &promptCatcher{}
	a.withAsker(t, run)
	rec = a.req(t, "POST", "/api/knowledge/asks", map[string]any{"question": "o que é comum?", "only_verified": true})
	if rec.Code != 202 {
		t.Fatalf("pergunta: %d %s", rec.Code, rec.Body)
	}
	created := decode[askCreated](t, rec)
	if got := a.waitAsk(t, created.ID); got.Status != "pronta" {
		t.Fatalf("pergunta = %+v", got)
	}
	run.mu.Lock()
	argvs := run.argv
	run.mu.Unlock()
	if len(argvs) != 1 {
		t.Fatalf("execuções do agente = %d", len(argvs))
	}
	argv := argvs[0]
	prompt := argv[slices.Index(argv, "-p")+1]
	checkLeak(t, "prompt da pergunta", prompt, true)
	checkLeak(t, "argv da pergunta", strings.Join(argv, "\n"), false)

	// Nenhuma rota /api/me devolve a pergunta: o 404 é do roteador.
	for _, p := range []string{"/api/me/asks", "/api/me/asks/" + strconv.FormatInt(created.ID, 10), "/api/me/knowledge/asks/" + strconv.FormatInt(created.ID, 10)} {
		if rec := a.do(t, "GET", p, nil, 4242); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d %s", p, rec.Code, rec.Body)
		}
	}

	// Varredura final: tudo o que as rotas de agente devolveram.
	for i, b := range a.bodies {
		checkLeak(t, "resposta "+strconv.Itoa(i), b, false)
	}
}

// checkStartContext manda o SessionStart do Claude Code pelo adaptador de
// verdade (no mesmo banco) e confere a linha da curadoria: as páginas A e E,
// os espaços, e nenhuma palavra de bloco, nem as Verificadas.
func checkStartContext(t *testing.T, a *kAPI) {
	t.Helper()
	ad := claude.New(a.st, adapter.Deps{Now: func() time.Time { return testNow }, Publish: a.hub.Publish})
	t.Cleanup(ad.Wait)
	h := New(a.st, Deps{Now: func() time.Time { return testNow }, Hub: a.hub, Agents: agents.New(ad)})
	hooks := &testAPI{st: a.st, h: h, hub: a.hub}
	payload := json.RawMessage(`{"session_id":"vaz","transcript_path":"/nao/existe.jsonl","cwd":"` + testpath.Esc(testpath.Abs("/w/api")) + `","hook_event_name":"SessionStart","source":"startup"}`)
	rec := hooks.do(t, "POST", "/api/hooks/claude", adapter.HookCall{Event: "SessionStart", Payload: payload, AgentPID: 5151}, 0)
	if rec.Code != http.StatusOK {
		t.Fatalf("SessionStart: %d %s", rec.Code, rec.Body)
	}
	out := decode[adapter.HookReply](t, rec).Stdout
	if !strings.Contains(out, "há 2 páginas do Confluence na curadoria deste projeto (espaços ENG, OPS)") {
		t.Errorf("início sem a linha da curadoria:\n%s", out)
	}
	checkLeak(t, "início da sessão", out, false)
	for _, w := range []string{"alfa", "echo", "comum"} {
		if strings.Contains(out, w) {
			t.Errorf("início da sessão trouxe texto de bloco (%q):\n%s", w, out)
		}
	}
}

// meRoute é uma rota registrada no código: "GET /api/me/blocks" e o handler.
var meRoute = regexp.MustCompile(`mux\.HandleFunc\("([A-Z]+) (/api/[^"]*)",\s*(.+)\)\s*$`)

// As leituras do Second Brain que mostram Para revisar ao usuário (a página,
// a lista e a pergunta com os blocos dela) ficam só em /api/knowledge, a
// web. Debaixo de /api/me (as rotas do agente, pela sessão) só há
// GET /api/me/blocks, que passa pela regra dos Verificados.
func TestKnowledgeWebOnlyReadsOutOfMe(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	webOnly := []string{"s.knowledgeDocuments", "s.knowledgeDocument", "s.knowledgeAsks", "s.knowledgeGetAsk"}
	found := map[string]string{}
	var me []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(b), "\n") {
			m := meRoute.FindStringSubmatch(strings.TrimSpace(line))
			if m == nil {
				continue
			}
			route, handler := m[1]+" "+m[2], m[3]
			for _, w := range webOnly {
				if strings.Contains(handler, w+")") || handler == w {
					found[w] = route
				}
			}
			if strings.HasPrefix(m[2], "/api/me/") {
				me = append(me, route+" → "+handler)
				low := strings.ToLower(handler + m[2])
				if strings.Contains(low, "knowledge") {
					t.Errorf("rota de agente com leitura do Second Brain: %s → %s", route, handler)
				}
				// POST /api/me/block é o "card bloqueado", não bloco do Confluence.
				if strings.Contains(low, "block") && route != "GET /api/me/blocks" && route != "POST /api/me/block" {
					t.Errorf("rota de agente com blocos fora de GET /api/me/blocks: %s → %s", route, handler)
				}
			}
		}
	}
	for _, w := range webOnly {
		route, ok := found[w]
		if !ok {
			t.Errorf("%s não está registrado (o teste perdeu o handler)", w)
			continue
		}
		if !strings.HasPrefix(strings.SplitN(route, " ", 2)[1], "/api/knowledge/") {
			t.Errorf("%s registrado fora de /api/knowledge: %s", w, route)
		}
	}
	if !slices.Contains(me, "GET /api/me/blocks → s.withSession(s.meBlocks)") {
		t.Errorf("GET /api/me/blocks não achado entre as rotas de agente: %v", me)
	}
}
