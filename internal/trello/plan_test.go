package trello

import (
	"reflect"
	"strings"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

func col(c domain.Column) *domain.Column { return &c }

func listasPadrao() []domain.TrelloList {
	return []domain.TrelloList{
		{ListID: "l1", Name: "A fazer", Column: col(domain.Backlog)},
		{ListID: "l2", Name: "Fazendo", Column: col(domain.EmAndamento)},
	}
}

func TestBuildPlanMapeiaCamposBasicos(t *testing.T) {
	p := BuildPlan(PlanInput{
		Lists: listasPadrao(),
		Cards: []Card{{
			ID: "c1", Name: "  Fazer login  ", ListID: "l2", ShortLink: "abc",
			Desc: "**Objetivo**\nEntrar\n\n**Pronto quando**\nLogin ok\n\n— NAC-5",
			Due:  "2026-12-10T23:30:00-03:00",
		}},
	})
	if len(p.Cards) != 1 || len(p.Skipped) != 0 {
		t.Fatalf("plano inesperado: %+v", p)
	}
	c := p.Cards[0]
	if c.TrelloCardID != "c1" || c.ListID != "l2" || c.ShortLink != "abc" || c.Title != "Fazer login" {
		t.Errorf("campos: %+v", c)
	}
	if c.Goal != "Entrar" || c.DoneWhen != "Login ok" {
		t.Errorf("descrição: %q / %q", c.Goal, c.DoneWhen)
	}
	if c.DueAt != "2026-12-11" { // 23:30 -03:00 é 02:30 UTC do dia seguinte
		t.Errorf("DueAt = %q", c.DueAt)
	}
	if c.Column != domain.EmAndamento {
		t.Errorf("coluna = %q", c.Column)
	}
	if p.ByColumn[domain.EmAndamento] != 1 {
		t.Errorf("ByColumn = %v", p.ByColumn)
	}
}

func TestBuildPlanPulaListaSemDestinoFechadaEDesconhecida(t *testing.T) {
	listas := append(listasPadrao(),
		domain.TrelloList{ListID: "l3", Name: "Ideias soltas"},
		domain.TrelloList{ListID: "l4", Name: "Velha", Column: col(domain.Backlog), Closed: true},
	)
	p := BuildPlan(PlanInput{Lists: listas, Cards: []Card{
		{ID: "a", Name: "A", ListID: "l3"},
		{ID: "b", Name: "B", ListID: "l4"},
		{ID: "c", Name: "C", ListID: "zzz"},
		{ID: "d", Name: "D", ListID: "l1"},
	}})
	if len(p.Cards) != 1 || p.Cards[0].TrelloCardID != "d" {
		t.Fatalf("cards: %+v", p.Cards)
	}
	want := []Skip{
		{"a", "A", "lista sem destino"},
		{"b", "B", "lista fechada"},
		{"c", "C", "lista desconhecida"},
	}
	if !reflect.DeepEqual(p.Skipped, want) {
		t.Errorf("skipped = %+v", p.Skipped)
	}
}

func TestBuildPlanPulaJaLigado(t *testing.T) {
	p := BuildPlan(PlanInput{
		Lists:  listasPadrao(),
		Linked: map[string]int64{"c1": 7},
		Cards:  []Card{{ID: "c1", Name: "X", ListID: "l1"}, {ID: "c2", Name: "Y", ListID: "l1"}},
	})
	if len(p.Cards) != 1 || p.Cards[0].TrelloCardID != "c2" {
		t.Fatalf("cards: %+v", p.Cards)
	}
	if len(p.Skipped) != 1 || p.Skipped[0] != (Skip{"c1", "X", "já ligado"}) {
		t.Errorf("skipped: %+v", p.Skipped)
	}
}

func TestBuildPlanEtiquetasTipoPrioridadeELivres(t *testing.T) {
	p := BuildPlan(PlanInput{
		Lists: listasPadrao(),
		Cards: []Card{
			{ID: "c1", Name: "A", ListID: "l1", Labels: []Label{
				{Name: "Tipo: Bug"}, {Name: "Prioridade: Alta"}, {Name: "Épico: Pagamentos"},
				{Name: "front"}, {Name: "front"}, {Name: "", Color: "green"}, {Name: "", Color: "green"},
			}},
			{ID: "c2", Name: "B", ListID: "l1", Labels: []Label{
				{Name: "Tipo: Épico"}, {Name: "Prioridade: Urgentíssima"},
			}},
		},
	})
	a := p.Cards[0]
	if a.Type != domain.TypeBug || a.Priority != domain.PrioAlta {
		t.Errorf("tipo/prioridade: %q %q", a.Type, a.Priority)
	}
	if !reflect.DeepEqual(a.Labels, []string{"front", "green"}) {
		t.Errorf("labels = %v", a.Labels)
	}
	if len(a.Warnings) != 0 {
		t.Errorf("avisos inesperados: %v", a.Warnings)
	}
	b := p.Cards[1]
	if b.Type != "" || b.Priority != "" {
		t.Errorf("deveria ignorar: %q %q", b.Type, b.Priority)
	}
	if len(b.Warnings) != 2 {
		t.Fatalf("avisos = %v", b.Warnings)
	}
	if !strings.Contains(b.Warnings[0], "Épico") || !strings.Contains(b.Warnings[1], "Urgentíssima") {
		t.Errorf("avisos = %v", b.Warnings)
	}
	if len(b.Labels) != 0 {
		t.Errorf("labels = %v", b.Labels)
	}
}

func TestBuildPlanTituloVazioEEnorme(t *testing.T) {
	p := BuildPlan(PlanInput{Lists: listasPadrao(), Cards: []Card{
		{ID: "a", Name: "   ", ListID: "l1"},
		{ID: "b", Name: strings.Repeat("ç", 300), ListID: "l1"},
	}})
	if p.Cards[0].Title != "(sem título)" {
		t.Errorf("título = %q", p.Cards[0].Title)
	}
	if n := len([]rune(p.Cards[1].Title)); n != 200 {
		t.Errorf("runas = %d", n)
	}
}

func TestBuildPlanDataInvalidaGeraAviso(t *testing.T) {
	p := BuildPlan(PlanInput{Lists: listasPadrao(), Cards: []Card{
		{ID: "a", Name: "A", ListID: "l1", Due: "ontem"},
		{ID: "b", Name: "B", ListID: "l1"},
	}})
	if p.Cards[0].DueAt != "" || len(p.Cards[0].Warnings) != 1 {
		t.Errorf("inválida: %+v", p.Cards[0])
	}
	if p.Cards[1].DueAt != "" || len(p.Cards[1].Warnings) != 0 {
		t.Errorf("vazia não deve avisar: %+v", p.Cards[1])
	}
}

func TestBuildPlanResponsavelPeloPrimeiroMembroMapeado(t *testing.T) {
	p := BuildPlan(PlanInput{
		Lists: listasPadrao(),
		Members: []domain.TrelloMember{
			{MemberID: "m1"}, {MemberID: "m2", Assignee: "ana"}, {MemberID: "m3", Assignee: "bia"},
		},
		Cards: []Card{
			{ID: "a", Name: "A", ListID: "l1", MemberIDs: []string{"m1", "m3", "m2"}},
			{ID: "b", Name: "B", ListID: "l1", MemberIDs: []string{"m1", "x"}},
		},
	})
	if p.Cards[0].Assignee != "bia" {
		t.Errorf("assignee = %q", p.Cards[0].Assignee)
	}
	if p.Cards[1].Assignee != "" {
		t.Errorf("assignee = %q", p.Cards[1].Assignee)
	}
}

func TestBuildPlanQuadroVazio(t *testing.T) {
	p := BuildPlan(PlanInput{})
	if len(p.Cards) != 0 || len(p.Skipped) != 0 || p.ByColumn == nil || len(p.ByColumn) != 0 {
		t.Errorf("plano: %+v", p)
	}
}

func TestBuildPlanSaneiaEtiquetasLivres(t *testing.T) {
	longa := strings.Repeat("é", 60)
	p := BuildPlan(PlanInput{
		Lists: listasPadrao(),
		Cards: []Card{{ID: "c1", Name: "A", ListID: "l1", Labels: []Label{
			{Name: "Front end"}, {Name: longa}, {Name: ",,,"}, {Name: "a,b"},
		}}},
	})
	a := p.Cards[0]
	want := []string{"Front-end", strings.Repeat("é", 50), "ab"}
	if !reflect.DeepEqual(a.Labels, want) {
		t.Fatalf("labels = %v", a.Labels)
	}
	juntos := strings.Join(a.Warnings, "|")
	for _, trecho := range []string{"etiqueta ajustada: Front end", "etiqueta ajustada: " + longa, "etiqueta ignorada, ficou vazia: ,,,", "etiqueta ajustada: a,b"} {
		if !strings.Contains(juntos, trecho) {
			t.Errorf("faltou aviso %q em %v", trecho, a.Warnings)
		}
	}
	if len(a.Warnings) != 4 {
		t.Errorf("avisos = %v", a.Warnings)
	}
}
