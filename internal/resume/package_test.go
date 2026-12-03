package resume

import (
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

func fixture() (domain.Card, domain.Content) {
	c := domain.Card{Key: "NAC-42", Title: "Login OAuth2", Goal: "Entrar com Google", DoneWhen: "teste e2e passa",
		WhereStopped: "Implementar o callback", HowToTest: "go test ./auth", Branch: "feat/oauth2"}
	ct := domain.Content{
		Decisions: []domain.Decision{{What: "usar PKCE", Why: "sem segredo no cliente"}},
		Files:     []domain.EssentialFile{{Path: "auth/cb.go", Lines: "10-40", Why: "callback"}, {Path: "auth/x.go", Why: "helpers"}},
		Todos:     []domain.Todo{{Text: "callback", Done: false}, {Text: "config", Done: true}},
	}
	return c, ct
}

func TestBuildPackageOrderAndOmissions(t *testing.T) {
	c, ct := fixture()
	s := []domain.Session{{Cwd: "/w/app", StartedAt: time.Now()}}
	out := Build(c, ct, s, nil, "")
	for _, want := range []string{"# NAC-42 · Login OAuth2", "app · feat/oauth2 · 1 sessões",
		"- usar PKCE — porquê: sem segredo no cliente", "- auth/cb.go:10-40: callback", "- auth/x.go: helpers",
		"- [ ] callback", "- [x] config", "sem mudanças registradas"} {
		if !strings.Contains(out, want) {
			t.Errorf("faltou %q em:\n%s", want, out)
		}
	}
	if strings.Index(out, "## Onde parei") > strings.Index(out, "## Decisões") || !strings.Contains(out, "## Onde parei") {
		t.Fatalf("ordem:\n%s", out)
	}
	if strings.Contains(out, "## Perguntas em aberto") {
		t.Fatalf("seção vazia presente:\n%s", out)
	}
	order := []string{"## Onde parei", "## Objetivo", "## Falta", "## Feito", "## Decisões", "## Arquivos essenciais", "## Como testar", "## Desde a última sessão"}
	last := -1
	for _, h := range order {
		i := strings.Index(out, h)
		if i <= last {
			t.Fatalf("%s fora de ordem:\n%s", h, out)
		}
		last = i
	}
}

// Pergunta para produto tem seção própria, depois das perguntas ao usuário.
func TestBuildProductQuestionsSection(t *testing.T) {
	c, ct := fixture()
	ct.Questions = []domain.Question{
		{ID: 1, Text: "rodo a migração?"},
		{ID: 2, Text: "qual cor?", AddressedTo: "product"},
		{ID: 3, Text: "feita?", AddressedTo: "product", Answer: "sim"},
	}
	out := Build(c, ct, nil, nil, "")
	want := "## Perguntas em aberto\n- [1] rodo a migração?\n\n## Perguntas para produto\n- [2] qual cor?\n\n" + NotaProduto + "\n"
	if !strings.Contains(out, want) || strings.Contains(out, "feita?") {
		t.Fatalf("faltou %q em:\n%s", want, out)
	}
	ct.Questions = ct.Questions[1:2]
	if out := Build(c, ct, nil, nil, ""); strings.Contains(out, "## Perguntas em aberto") || !strings.Contains(out, "- [2] qual cor?") {
		t.Fatalf("só produto:\n%s", out)
	}
}

func TestBuildEmptyWhereStopped(t *testing.T) {
	out := Build(domain.Card{Key: "NAC-1", Title: "T"}, domain.Content{}, nil, []store.Total{}, "2 files changed")
	if !strings.Contains(out, "## Onde parei\n(não registrado)") || !strings.Contains(out, "2 files changed") {
		t.Fatal(out)
	}
	if strings.Contains(out, "## Objetivo") || strings.Contains(out, "## Falta") {
		t.Fatal(out)
	}
}

func TestVars(t *testing.T) {
	c, ct := fixture()
	r := domain.ReadinessResult{Items: []domain.ReadinessItem{{Label: "Objetivo", OK: true}, {Label: "Onde parei", OK: false}, {Label: "Como testar", OK: false}}}
	v := Vars(c, ct, "PKG", r)
	want := map[string]string{"card.id": "NAC-42", "card.titulo": "Login OAuth2", "card.onde_parei": "Implementar o callback",
		"card.pacote": "PKG", "card.arquivos": "auth/cb.go, auth/x.go", "card.como_testar": "go test ./auth",
		"git.branch": "feat/oauth2", "handoff.faltando": "Onde parei; Como testar"}
	for k, w := range want {
		if v[k] != w {
			t.Errorf("%s = %q, want %q", k, v[k], w)
		}
	}
}

func TestBuildCostFormatPtBR(t *testing.T) {
	c := domain.Card{Key: "NAC-1", Title: "T"}
	out := Build(c, domain.Content{}, nil, []store.Total{{CostUSD: 4.8}, {CostUSD: 0.02}}, "")
	if !strings.Contains(out, "0 sessões · US$ 4,82\n") {
		t.Fatal(out)
	}
	out = Build(c, domain.Content{}, nil, []store.Total{{CostUSD: 1, Unpriced: true}}, "")
	if strings.Contains(out, "US$") {
		t.Fatal(out)
	}
}

func TestPackageQuestionsShowIDs(t *testing.T) {
	c, ct := fixture()
	ct.Questions = []domain.Question{{ID: 3, Text: "x"}, {ID: 4, Text: "y", Answer: "z"}}
	out := Build(c, ct, nil, nil, "")
	if !strings.Contains(out, "- [3] x") || strings.Contains(out, "- [4]") {
		t.Fatalf("perguntas:\n%s", out)
	}
}

func TestBuildInUsesProjectDisplayName(t *testing.T) {
	out := BuildIn(domain.Card{Key: "NAC-1", Title: "T"}, "loja › web", domain.Content{}, nil, nil, "")
	if !strings.Contains(out, "loja › web · 0 sessões") {
		t.Fatalf("cabeçalho sem o nome do app:\n%s", out)
	}
}

func TestBuildInPlan(t *testing.T) {
	c, ct := fixture()
	if out := BuildIn(c, "", ct, nil, nil, ""); strings.Contains(out, "## Plano") {
		t.Fatalf("sem plano não há seção:\n%s", out)
	}
	ct.Plan = &domain.Plan{Path: "docs/p.md", Tasks: []domain.PlanTask{
		{N: 1, Title: "Base", Status: domain.TaskDone},
		{N: 2, Title: "Núcleo", Status: domain.TaskDoing},
		{N: 3, Title: "Web", Status: domain.TaskTodo},
	}}
	out := BuildIn(c, "", ct, nil, nil, "")
	want := "## Plano\ndocs/p.md · 1 de 3 concluídas\n- 2. Núcleo — em andamento\n- 3. Web — a fazer\n"
	if !strings.Contains(out, want) {
		t.Fatalf("faltou a seção:\n%s", out)
	}
	if strings.Index(out, "## Feito") > strings.Index(out, "## Plano") || strings.Index(out, "## Plano") > strings.Index(out, "## Decisões") {
		t.Fatalf("ordem:\n%s", out)
	}
}

func epicFixture() (epic, story domain.Card) {
	epic = domain.Card{ID: 60, Key: "NAC-60", Title: "Checkout novo", Type: domain.TypeEpico, Goal: "Pagar sem sair do app\nsegunda linha"}
	story = domain.Card{ID: 61, Key: "NAC-61", Title: "Pagar com Pix", Type: domain.TypeHistoria, Priority: domain.PrioAlta}
	return
}

func TestBuildWithEpicParent(t *testing.T) {
	epic, story := epicFixture()
	out := BuildWith(story, "", domain.Content{}, nil, nil, "", Family{Epic: &epic})
	lines := strings.Split(out, "\n")
	if lines[0] != "# NAC-61 · Pagar com Pix" || lines[1] != "Épico: NAC-60 · Checkout novo — Pagar sem sair do app" {
		t.Fatalf("cabeçalho:\n%s", out)
	}
	if !strings.HasPrefix(lines[2], "História · prioridade Alta · 0 sessões") {
		t.Fatalf("meta: %q", lines[2])
	}
	// média não aparece; épico sem objetivo não ganha " — ".
	story.Priority = domain.PrioMedia
	epic.Goal = ""
	out = BuildWith(story, "", domain.Content{}, nil, nil, "", Family{Epic: &epic})
	if !strings.Contains(out, "\nÉpico: NAC-60 · Checkout novo\n") || strings.Contains(out, "prioridade") {
		t.Fatalf("sem objetivo/prioridade média:\n%s", out)
	}
}

func TestBuildWithEpicChildren(t *testing.T) {
	epic, _ := epicFixture()
	var kids []domain.Card
	for i := 0; i < 12; i++ {
		kids = append(kids, domain.Card{Key: "NAC-" + string(rune('A'+i)), Title: "Filha", Type: domain.TypeHistoria, Column: domain.EmAndamento})
	}
	kids[0] = domain.Card{Key: "NAC-61", Title: "Pagar com Pix", Type: domain.TypeHistoria, Column: domain.EmAndamento}
	out := BuildWith(epic, "", domain.Content{}, nil, nil, "", Family{Children: kids})
	if !strings.Contains(out, "## Filhas\n- NAC-61 · História · Pagar com Pix · Em andamento\n") {
		t.Fatalf("filhas:\n%s", out)
	}
	if n := strings.Count(out, "\n- NAC-"); n != 10 || !strings.Contains(out, "\n… e mais 2\n") {
		t.Fatalf("%d filhas listadas:\n%s", n, out)
	}
}

func TestBuildInUnchangedForTarefa(t *testing.T) {
	c, ct := fixture()
	c.Type, c.Priority = domain.TypeTarefa, domain.PrioMedia
	s := []domain.Session{{Cwd: "/w/app", StartedAt: time.Now()}}
	// Saída do BuildIn antes dos tipos: quem não usa tipos não sente diferença.
	const want = "# NAC-42 · Login OAuth2\nloja › web · feat/oauth2 · 1 sessões\n\n## Onde parei\nImplementar o callback\n\n## Objetivo\nEntrar com Google\nPronto quando: teste e2e passa\n\n## Falta\n- [ ] callback\n\n## Feito\n- [x] config\n\n## Decisões\n- usar PKCE — porquê: sem segredo no cliente\n\n## Arquivos essenciais\n- auth/cb.go:10-40: callback\n- auth/x.go: helpers\n\n## Como testar\ngo test ./auth\n\n## Desde a última sessão\nsem mudanças registradas\n"
	if got := BuildIn(c, "loja › web", ct, s, nil, ""); got != want {
		t.Fatalf("saída mudou:\n%q", got)
	}
}
