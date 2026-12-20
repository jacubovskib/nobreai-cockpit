package orchestrator

import (
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

func TestInvites(t *testing.T) {
	in := Input{Title: "Convites", Options: Options{Scope: "both"}, Base: "abc"}
	for i, role := range []string{"lead", "arch", "engineer", "qa"} {
		in.Team = append(in.Team, domain.Persona{ID: int64(i + 1), Revision: 1, Active: true, PersonaProfile: domain.PersonaProfile{Name: []string{"Maia", "Theo", "James", "Nina"}[i], Role: role, Routes: map[string][]domain.PersonaRoute{"main": {{Provider: "codex"}, {Provider: "agy"}}}}})
	}
	p, e := Build(in)
	if e != nil || len(p.Steps) != 7 || len(p.Steps[1].Gates) != 2 {
		t.Fatal(p, e)
	}
	q, _ := Build(in)
	if p.Hash != q.Hash {
		t.Fatal("hash instável")
	}
	in.Team[0].Revision++
	q, _ = Build(in)
	if p.Hash == q.Hash {
		t.Fatal("revisão ignorada")
	}
	in.Scope = "back"
	in.Scenario = "quota"
	q, _ = Build(in)
	if len(q.Steps) != 6 || q.Steps[2].Provider != "agy" {
		t.Fatal(q)
	}
	in.Budget = 100
	q, _ = Build(in)
	if q.Steps[0].Provider != "" {
		t.Fatal("preço ausente")
	}
	q.Steps[0].Depends = q.Steps[1].ID
	if validOrder(q.Steps) {
		t.Fatal("ciclo")
	}
	in.Team[0].Sources = []string{"../fora"}
	if _, e = Build(in); e == nil {
		t.Fatal("fonte externa")
	}
}

func TestBudgetAndAlternatives(t *testing.T) {
	in := Input{Options: Options{Scope: "front", Scenario: "qa", Level: "N3", Budget: 1}, Prices: map[string]domain.Price{"demo": {Model: "demo", InputPerM: 2}}, Exhausted: map[string]bool{"codex": true}}
	for i, role := range []string{"lead", "arch", "engineer", "qa"} {
		in.Team = append(in.Team, domain.Persona{ID: int64(i + 1), Revision: 1, Active: true, PersonaProfile: domain.PersonaProfile{Name: role, Role: role, Routes: map[string][]domain.PersonaRoute{"main": {{Provider: "codex"}, {Provider: "claude", AccountID: 3}, {Provider: "agy", Model: "demo"}}}}})
	}
	p, e := Build(in)
	if e != nil || !p.OverBudget || p.Total == nil || len(p.Steps) != 9 || len(p.Steps[0].Gates) != 0 || len(p.Steps[8].Gates) != 2 || p.Steps[0].Provider != "agy" {
		t.Fatal(p, e)
	}
}

func TestUnavailableAntigravity(t *testing.T) {
	in := Input{Options: Options{Scope: "front", Scenario: "agy"}, Team: []domain.Persona{{ID: 1, Revision: 1, Active: true, PersonaProfile: domain.PersonaProfile{Name: "James", Role: "engineer", Routes: map[string][]domain.PersonaRoute{"front": {{Provider: "agy"}, {Provider: "claude"}}}}}}}
	p, e := Build(in)
	if e != nil || p.Steps[2].Provider != "claude" || len(p.Steps[2].Issues) != 1 {
		t.Fatal(p, e)
	}
}

func TestPaidFallback(t *testing.T) {
	routes := []domain.PersonaRoute{{Provider: "codex", Model: "demo"}, {Provider: "openai", Model: "demo"}}
	in := Input{Options: Options{Scope: "back", Budget: 50}, Prices: map[string]domain.Price{"demo": {Model: "demo", InputPerM: 1, OutputPerM: 1}}, Exhausted: map[string]bool{"codex": true}, Team: []domain.Persona{{ID: 1, Active: true, PersonaProfile: domain.PersonaProfile{Name: "Maia", Role: "lead", Routes: map[string][]domain.PersonaRoute{"main": routes}}}}}
	check := func(want string) {
		t.Helper()
		p, e := Build(in)
		if e != nil || p.Steps[0].Provider != want {
			t.Fatal(p.Steps[0], e)
		}
	}
	check("")
	routes[1].AllowPaidFallback = true
	check("openai")
	in.Budget = 0
	check("")
	in.Budget = 50
	in.Exhausted = nil
	check("codex")
	routes[1].AllowPaidFallback = false
	p, _ := Build(in)
	if len(p.Steps[0].Candidates) != 1 {
		t.Fatal("alternativa sem consentimento")
	}
}
