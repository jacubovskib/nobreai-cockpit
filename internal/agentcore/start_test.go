package agentcore

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/gitinfo"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/blocks"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

// repoGit diz que todo diretório é o repositório /w/repo (lê worktrees).
type repoGit struct{ fakeGit }

func (repoGit) Locate(string) gitinfo.Location {
	return gitinfo.Location{Root: "/w/repo", Main: "/w/repo"}
}
func (repoGit) Worktrees(string) ([]gitinfo.Worktree, error) { return nil, nil }

// guideDriver cita o guia do nobre instalado no agente (Guide).
type guideDriver struct{ fakeDriver }

func (d *guideDriver) GuideName() string { return "o guia nobre" }

// unregisteredText é o aviso do início de uma sessão num repositório que não
// está no board.
func unregisteredText(t *testing.T, d Driver, fd *fakeDriver) string {
	t.Helper()
	e := newEnv(t, d)
	e.c.Deps().Git = repoGit{fakeGit{branch: "main"}}
	e.handle(t, fd, Event{Kind: Started, Cwd: "/w/repo"})
	ctx := lastReply(t, fd).Context
	if len(ctx) != 1 || !strings.HasPrefix(ctx[0], UnregisteredPhrase+" (/w/repo).") {
		t.Fatalf("contexto = %q", ctx)
	}
	return ctx[0]
}

func TestUnregisteredCitesDriverGuide(t *testing.T) {
	g := &guideDriver{}
	if got := unregisteredText(t, g, &g.fakeDriver); !strings.Contains(got, "nobre card add (veja o guia nobre); se o cadastro") {
		t.Fatalf("com Guide = %q", got)
	}
	f := &fakeDriver{}
	got := unregisteredText(t, f, f)
	if !strings.Contains(got, "nobre card add; se o cadastro") || strings.Contains(got, "(veja") {
		t.Fatalf("sem Guide = %q", got)
	}
}

// knowledgePage grava uma página do espaço num item novo (global com project
// nil) e devolve o id dela. Uma segunda versão com outro título deixa a
// página Para revisar.
func (e *env) knowledgePage(t *testing.T, ext, space string, project *int64, version int, texts ...string) int64 {
	t.Helper()
	src, err := e.st.EnsureKnowledgeSource("https://exemplo.atlassian.net", t0)
	if err != nil {
		t.Fatal(err)
	}
	value := space
	if value == "" {
		value = "SEMCHAVE" // o item precisa de valor; a página fica sem chave de espaço
	}
	in, err := e.st.AddInterest(domain.KnowledgeInterest{SourceID: src, Kind: "espaco", Value: value, ProjectID: project}, t0)
	if err != nil {
		t.Fatal(err)
	}
	bs := make([]blocks.Block, len(texts))
	for i, tx := range texts {
		bs[i] = blocks.Block{SectionPath: blocks.StartSection, Ordinal: i, Text: tx, Hash: blocks.Hash(tx)}
	}
	id, _, err := e.st.ApplyPage(store.PageInput{SourceID: src, ExternalID: ext, Title: fmt.Sprintf("Página %s v%d", ext, version),
		SpaceKey: space, URL: "https://exemplo.atlassian.net/wiki/spaces/" + space + "/pages/" + ext, Version: version,
		ModifiedAt: t0, Blocks: bs, InterestIDs: []int64{in.ID}, Origin: "base"}, t0)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// startText é o contexto do início de uma sessão em /w/api (projeto "api"),
// depois de seed gravar a curadoria.
func startText(t *testing.T, seed func(e *env, p domain.Project)) string {
	t.Helper()
	e, d := newFull(t)
	p := e.project(t)
	if seed != nil {
		seed(e, p)
	}
	e.handle(t, &d.fakeDriver, Event{Kind: Started, Source: "startup"})
	ctx := lastReply(t, &d.fakeDriver).Context
	if len(ctx) != 1 {
		t.Fatalf("contexto = %q", ctx)
	}
	return ctx[0]
}

const wantKnowledgeLine2 = "NobreAI Cockpit: há 2 páginas do Confluence na curadoria deste projeto (espaços ENG, OPS). Antes de afirmar regra de negócio, arquitetura ou processo do cliente, consulte: nobre blocos <termos>."

func TestStartKnowledgeLine(t *testing.T) {
	before := startText(t, nil)
	head := Instructions(domain.Settings{AgentCreatesCards: true})
	if !strings.HasPrefix(before, head+"\n\n") {
		t.Fatalf("começo inesperado: %q", before)
	}
	got := startText(t, func(e *env, p domain.Project) {
		e.knowledgePage(t, "1", "ENG", nil, 1, "regra global")
		e.knowledgePage(t, "2", "OPS", &p.ID, 1, "regra do projeto")
	})
	if want := head + "\n\n" + wantKnowledgeLine2 + before[len(head):]; got != want {
		t.Fatalf("contexto =\n%q\nquer\n%q", got, want)
	}
	if i, j := strings.Index(got, wantKnowledgeLine2), strings.Index(got, "Memórias deste projeto"); i < 0 || j < 0 || i > j {
		t.Fatalf("a linha não vem antes das memórias: %q", got)
	}

	// Sem página Verificada no escopo (só de outro projeto, ou Para revisar),
	// o texto é idêntico ao de antes.
	same := startText(t, func(e *env, p domain.Project) {
		q, err := e.st.CreateProject("web", "/w/web")
		if err != nil {
			t.Fatal(err)
		}
		e.knowledgePage(t, "3", "QQQ", &q.ID, 1, "regra de outro projeto")
		e.knowledgePage(t, "4", "ENG", nil, 1, "antes")
		e.knowledgePage(t, "4", "OPS", nil, 2, "depois") // mudou muito: Para revisar
	})
	if same != before {
		t.Fatalf("sem páginas no escopo mudou:\n%q\nquer\n%q", same, before)
	}

	// Uma página e um espaço: singular nos dois.
	one := startText(t, func(e *env, p domain.Project) { e.knowledgePage(t, "1", "ENG", nil, 1, "regra") })
	if !strings.Contains(one, "NobreAI Cockpit: há 1 página do Confluence na curadoria deste projeto (espaço ENG). Antes de afirmar") ||
		strings.Contains(one, "1 páginas") || strings.Contains(one, "espaços") {
		t.Fatalf("uma página: %q", one)
	}
	// Duas páginas no mesmo espaço: a chave sai uma vez, no singular.
	twoOne := startText(t, func(e *env, p domain.Project) {
		e.knowledgePage(t, "1", "ENG", nil, 1, "regra")
		e.knowledgePage(t, "2", "ENG", &p.ID, 1, "outra regra")
	})
	if !strings.Contains(twoOne, "há 2 páginas do Confluence na curadoria deste projeto (espaço ENG). Antes de afirmar") {
		t.Fatalf("duas páginas, um espaço: %q", twoOne)
	}
	// Páginas sem chave de espaço: sem o parêntese e sem espaço antes do ponto.
	none := startText(t, func(e *env, p domain.Project) {
		e.knowledgePage(t, "1", "", nil, 1, "regra")
		e.knowledgePage(t, "2", "", &p.ID, 1, "outra regra")
	})
	if !strings.Contains(none, "\n\nNobreAI Cockpit: há 2 páginas do Confluence na curadoria deste projeto. Antes de afirmar") ||
		strings.Contains(none, "espaço") || strings.Contains(none, "projeto .") {
		t.Fatalf("sem chave de espaço: %q", none)
	}

	// Driver sem memórias: a linha entra do mesmo jeito.
	e, d := newFake(t)
	e.project(t)
	e.knowledgePage(t, "1", "ENG", nil, 1, "regra")
	e.handle(t, d, Event{Kind: Started, Source: "startup"})
	if ctx := lastReply(t, d).Context; len(ctx) != 1 || !strings.Contains(ctx[0], "\n\nNobreAI Cockpit: há 1 página do Confluence") {
		t.Fatalf("sem memórias: %q", ctx)
	}

	// Sem captura completa (sessão fora do projeto, retomando um card dele),
	// a linha não entra.
	e, full := newFull(t)
	p := e.project(t)
	e.knowledgePage(t, "1", "ENG", nil, 1, "regra")
	c, err := e.st.CreateCard(domain.Card{ProjectID: p.ID, Title: "Migrar OAuth2"})
	if err != nil {
		t.Fatal(err)
	}
	e.handle(t, &full.fakeDriver, Event{Kind: Started, Source: "startup", Cwd: "/w/outro", Env: map[string]string{"NOBRE_RESUME": c.Key}})
	ctx := lastReply(t, &full.fakeDriver).Context
	if len(ctx) != 1 || !strings.Contains(ctx[0], "foi ligada ao card "+c.Key) || strings.Contains(ctx[0], "Confluence") {
		t.Fatalf("sem captura: %q", ctx)
	}
}

// roomDriver devolve memórias que ocupam exatamente o espaço oferecido.
type roomDriver struct{ fakeDriver }

func (d *roomDriver) MemoriesBlock(_ domain.Session, _ domain.Settings, room int) string {
	return strings.Repeat("m", room)
}

func TestStartKnowledgeLineRespectsRoom(t *testing.T) {
	d := &roomDriver{}
	e := newEnv(t, d)
	p := e.project(t)
	e.knowledgePage(t, "1", "ENG", nil, 1, "regra global")
	e.knowledgePage(t, "2", "OPS", &p.ID, 1, "regra do projeto")
	e.handle(t, &d.fakeDriver, Event{Kind: Started, Source: "startup"})
	ctx := lastReply(t, &d.fakeDriver).Context
	if len(ctx) != 1 || !strings.Contains(ctx[0], wantKnowledgeLine2+"\n\nmmm") {
		t.Fatalf("contexto = %q", ctx)
	}
	if n := utf8.RuneCountInString(ctx[0]); n > maxContextRunes {
		t.Fatalf("contexto com %d caracteres, teto %d", n, maxContextRunes)
	}
}

func TestStartKnowledgeLineNoBlockText(t *testing.T) {
	got := startText(t, func(e *env, p domain.Project) {
		e.knowledgePage(t, "1", "ENG", nil, 1, "alfazulu regra global", "bravozulu segunda")
		e.knowledgePage(t, "2", "OPS", &p.ID, 1, "charliezulu regra do projeto")
	})
	if !strings.Contains(got, wantKnowledgeLine2) {
		t.Fatalf("sem a linha: %q", got)
	}
	for _, w := range []string{"alfazulu", "bravozulu", "charliezulu", "Página 1", "exemplo.atlassian.net"} {
		if strings.Contains(got, w) {
			t.Fatalf("o contexto traz %q: %q", w, got)
		}
	}
}

// Muitos espaços: a linha mostra os 5 primeiros, em ordem, e "e mais N".
func TestStartKnowledgeLineCapsSpaces(t *testing.T) {
	got := startText(t, func(e *env, p domain.Project) {
		for i, key := range []string{"GGG", "AAA", "FFF", "BBB", "EEE", "CCC", "DDD"} {
			e.knowledgePage(t, fmt.Sprint(i+1), key, nil, 1, "regra "+key)
		}
	})
	want := "há 7 páginas do Confluence na curadoria deste projeto (espaços AAA, BBB, CCC, DDD, EEE e mais 2). Antes de afirmar"
	if !strings.Contains(got, want) || strings.Contains(got, "FFF") {
		t.Fatalf("contexto = %q\nquer %q", got, want)
	}
	// Com 5 exatos, todos aparecem e não há "e mais".
	five := startText(t, func(e *env, p domain.Project) {
		for i, key := range []string{"AAA", "BBB", "CCC", "DDD", "EEE"} {
			e.knowledgePage(t, fmt.Sprint(i+1), key, nil, 1, "regra "+key)
		}
	})
	if !strings.Contains(five, "(espaços AAA, BBB, CCC, DDD, EEE). Antes") {
		t.Fatalf("cinco espaços: %q", five)
	}
}
