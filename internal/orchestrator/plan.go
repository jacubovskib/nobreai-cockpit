// Package orchestrator monta prévias locais sem dependência de terminais ou rede.
package orchestrator

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/usage"
)

type Options struct {
	Scope    string `json:"scope"`
	Level    string `json:"level"`
	Budget   int64  `json:"budget_cents"`
	Scenario string `json:"scenario"`
}

type Input struct {
	Policy      string
	Unavailable map[string]string
	Options
	Project                           int64
	Card, Title, Goal, Criteria, Base string
	Team                              []domain.Persona
	Blocked                           map[string]string
	Exhausted                         map[string]bool
	AllowedAccounts                   map[int64]string
	Prices                            map[string]domain.Price
}

type Step struct {
	Kind         string                `json:"kind"`
	Candidates   []domain.PersonaRoute `json:"candidates"`
	BudgetCents  int64                 `json:"budget_cents,omitempty"`
	PersonaID    int64                 `json:"persona_id"`
	AccountID    int64                 `json:"account_id"`
	ID           string                `json:"id"`
	Title        string                `json:"title"`
	Depends      string                `json:"depends"`
	Name         string                `json:"name"`
	Provider     string                `json:"provider"`
	Model        string                `json:"model"`
	Alternatives []string              `json:"alternatives"`
	Issues       []string              `json:"issues"`
	Gates        []string              `json:"gates"`
	Estimate     *float64              `json:"estimate"`
}
type Plan struct {
	Checks     []Check           `json:"checks,omitempty"`
	Executable bool              `json:"executable"`
	Paths      map[string]string `json:"paths,omitempty"`
	OverBudget bool              `json:"over_budget"`
	Total      *float64          `json:"total"`
	Hash       string            `json:"hash"`
	Steps      []Step            `json:"steps"`
	Snapshot   json.RawMessage   `json:"-"`
}

func validOrder(steps []Step) bool {
	seen := map[string]bool{}
	for _, s := range steps {
		if s.ID == "" || seen[s.ID] || s.Depends != "" && !seen[s.Depends] {
			return false
		}
		seen[s.ID] = true
	}
	return true
}

func Build(in Input) (Plan, error) {
	var p Plan
	if in.Level == "" {
		in.Level = "N2"
	}
	if !slices.Contains([]string{"N1", "N2", "N3"}, in.Level) || !slices.Contains([]string{"both", "back", "front"}, in.Scope) || in.Budget < 0 || !slices.Contains([]string{"", "quota", "agy", "qa"}, in.Scenario) {
		return p, errors.New("confira escopo, autonomia, cenário e orçamento")
	}
	roles := map[string]domain.Persona{}
	in.Team = slices.Clone(in.Team)
	in.Team = slices.DeleteFunc(in.Team, func(v domain.Persona) bool { return !v.Active })
	slices.SortFunc(in.Team, func(a, b domain.Persona) int { return cmp.Compare(a.ID, b.ID) })
	for i, v := range in.Team {
		if _, ok := roles[v.Role]; ok {
			return p, fmt.Errorf("seleção duplicada para %s", v.Role)
		}
		for _, src := range v.Sources {
			if !filepath.IsLocal(src) {
				return p, fmt.Errorf("fonte externa em %s", v.Name)
			}
		}
		in.Team[i].Sources = slices.Sorted(slices.Values(v.Sources))
		roles[v.Role] = v
	}
	add := func(id, title, role, area string, gates ...string) {
		v := roles[role]
		s := Step{BudgetCents: v.BudgetCents, PersonaID: v.ID, ID: id, Title: title, Name: v.Name, Gates: gates}
		if n := len(p.Steps); n > 0 {
			s.Depends = p.Steps[n-1].ID
		}
		routes := v.Routes[area]
		if len(routes) == 0 {
			routes = v.Routes["main"]
		}
		if v.Name == "" {
			s.Issues = append(s.Issues, "Ative uma persona para "+role)
		} else if len(routes) == 0 {
			s.Issues = append(s.Issues, "Configure uma rota para "+v.Name)
		}
		for i, r := range routes {
			price, known := in.Prices[r.Model]
			reason := in.Blocked[r.Provider]
			switch {
			case reason != "":
			case in.Unavailable[r.Key()] != "":
				reason = in.Unavailable[r.Key()]
			case r.AccountID < 0 || r.AccountID != 0 && in.Policy == "" && in.AllowedAccounts[r.AccountID] != r.Provider:
				reason = "conta não autorizada para o projeto"
			case r.AccountID == 0 && in.Exhausted[r.Provider]:
				reason = "cota da conta padrão esgotada"
			case len(r.Capabilities) > 0:
				reason = "capacidades adicionais ainda não validadas"
			case i > 0 && domain.RouteKind(r.Provider) == "api" && !r.AllowPaidFallback:
				reason = "alternativa de API sem autorização"
			case i > 0 && domain.RouteKind(r.Provider) == "api" && in.Budget <= 0:
				reason = "alternativa de API exige teto de execução"
			case domain.RouteKind(r.Provider) == "":
				reason = "provedor desconhecido"
			case in.Scenario == "agy" && r.Provider == "agy":
				reason = "indisponível na simulação"
			case in.Scenario == "quota" && role == "engineer" && i == 0:
				reason = "cota esgotada na simulação"
			case (in.Budget > 0 || v.BudgetCents > 0) && !known:
				reason = "preço desconhecido com teto obrigatório"
			}
			if reason != "" {
				s.Issues = append(s.Issues, r.Provider+" · "+reason)
				continue
			}
			s.Candidates = append(s.Candidates, r)
			if s.Provider != "" {
				s.Alternatives = append(s.Alternatives, r.Provider)
				continue
			}
			s.Kind = domain.RouteKind(r.Provider)
			s.Provider = r.Provider
			s.AccountID = r.AccountID
			s.Model = r.Model
			if known {
				cost, _ := usage.Cost(domain.UsageRow{Input: 1000, Output: 500}, &price)
				s.Estimate = &cost
			}
		}
		p.Steps = append(p.Steps, s)
	}
	var a, b []string
	if in.Level == "N1" {
		a = []string{"Negócio", "Produto"}
		b = []string{"Tecnologia"}
	} else if in.Level == "N2" {
		b = []string{"Produto", "Tecnologia"}
	}
	add("lead", "Escopo e critérios", "lead", "main", a...)
	add("arch", "Contrato técnico", "arch", "main", b...)
	if in.Scope != "front" {
		add("back", "Backend", "engineer", "back")
	}
	if in.Scope != "back" {
		add("front", "Frontend", "engineer", "front")
	}
	add("review", "Revisão", "engineer", "review")
	add("qa", "Testes", "qa", "main")
	if in.Scenario == "qa" {
		area := "front"
		if in.Scope == "back" {
			area = "back"
		}
		add("fix", "Correção solicitada por QA", "engineer", area)
		add("review2", "Nova revisão", "engineer", "review")
		add("qa2", "Repetição dos testes", "qa", "main")
	}
	add("summary", "Entrega", "lead", "main", "Produto", "Tecnologia")
	if !validOrder(p.Steps) {
		return Plan{}, errors.New("dependências inválidas")
	}
	var sum float64
	complete := true
	for _, step := range p.Steps {
		if step.Estimate == nil {
			complete = false
			continue
		}
		sum += *step.Estimate
	}
	if complete {
		p.Total = &sum
	}
	p.OverBudget = in.Budget > 0 && sum > float64(in.Budget)/100+1e-10
	raw, e := json.Marshal(struct {
		Version string
		Input   Input
		Steps   []Step
	}{"1-USD", in, p.Steps})
	if e != nil {
		return Plan{}, e
	}
	p.Snapshot = raw
	p.Hash = fmt.Sprintf("%x", sha256.Sum256(raw))
	return p, nil
}

// Matches compara a prévia reconstruída com a versão confirmada pelo usuário.
func (p Plan) Matches(hash string) bool { return hash != "" && p.Hash == hash }
