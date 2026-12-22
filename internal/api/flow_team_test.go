package api

import (
	"context"
	"strings"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	o "github.com/nobretech/nobreai-cockpit/internal/orchestrator"
	"github.com/nobretech/nobreai-cockpit/internal/store"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

func TestDecisaoDoTimeNoFluxo(t *testing.T) {
	plan, e := o.Build(o.Input{Options: o.Options{Scope: "back", Level: "N2"}})
	if e != nil {
		t.Fatal(e)
	}
	gate := -1
	for i, step := range plan.Steps {
		if len(step.Gates) == 2 {
			gate = i
			break
		}
	}
	if gate < 0 {
		t.Fatal("plano sem etapa com duas aprovações")
	}
	digest := strings.Repeat("a", 64)
	waiting := func() o.Flow {
		return o.Flow{ID: 3, Card: "NAC-1", Plan: plan, Index: gate, State: o.Waiting, Digest: digest, Pending: []string{"Produto", "Tecnologia"}}
	}
	d := syncproto.GateDecision{ID: 11, LocalID: 1, RunID: 3, Step: plan.Steps[gate].ID, Digest: digest, Role: "produto", Action: "approve", MemberID: 5, MemberName: "Bia"}

	f := waiting()
	if out, changed := decideFromTeam(&f, d); out != decisionApplied || !changed || len(f.Pending) != 1 || f.Pending[0] != "Tecnologia" || f.State != o.Waiting {
		t.Fatalf("primeira aprovação: %s %v %+v", out, changed, f.Pending)
	}
	last := f.History[len(f.History)-1]
	if last.Kind != "approve" || last.Role != "Produto" || last.Actor != "Bia (time #5)" || last.Source != "time:11" {
		t.Fatalf("registro = %+v", last)
	}
	// A mesma decisão entregue de novo não muda nada e conta como aplicada.
	if out, changed := decideFromTeam(&f, d); out != decisionApplied || changed || len(f.Pending) != 1 {
		t.Fatalf("reentrega: %s %v", out, changed)
	}
	// Outra decisão para um papel que já aprovou é vencida.
	again := d
	again.ID = 12
	if out, changed := decideFromTeam(&f, again); out != decisionStale || changed {
		t.Fatalf("papel repetido: %s %v", out, changed)
	}
	// A segunda aprovação avança a execução.
	tech := d
	tech.ID, tech.Role, tech.MemberName = 13, "tecnologia", "Ana"
	if out, changed := decideFromTeam(&f, tech); out != decisionApplied || !changed || f.State != o.Ready || f.Index != gate+1 {
		t.Fatalf("segunda aprovação: %s %v estado %s índice %d", out, changed, f.State, f.Index)
	}

	// Pedir ajuste devolve a etapa e guarda a justificativa.
	f = waiting()
	adjust := d
	adjust.ID, adjust.Action, adjust.Comment = 14, "adjust", "Falta o caso de convite repetido."
	if out, changed := decideFromTeam(&f, adjust); out != decisionApplied || !changed || f.State != o.Ready || len(f.Pending) != 0 {
		t.Fatalf("ajuste: %s %v %+v", out, changed, f)
	}

	// O que não casa com a espera atual é vencido e não toca no fluxo.
	for nome, muda := range map[string]func(*syncproto.GateDecision, *o.Flow){
		"hash antigo":       func(x *syncproto.GateDecision, _ *o.Flow) { x.Digest = strings.Repeat("b", 64) },
		"outra etapa":       func(x *syncproto.GateDecision, _ *o.Flow) { x.Step = "outra" },
		"papel estranho":    func(x *syncproto.GateDecision, _ *o.Flow) { x.Role = "financeiro" },
		"papel dispensado":  func(x *syncproto.GateDecision, _ *o.Flow) { x.Role = "negocio" },
		"ação estranha":     func(x *syncproto.GateDecision, _ *o.Flow) { x.Action = "recusar" },
		"ajuste sem motivo": func(x *syncproto.GateDecision, _ *o.Flow) { x.Action = "adjust" },
		"pergunta":          func(_ *syncproto.GateDecision, f *o.Flow) { f.Question = true },
		"execução andou":    func(_ *syncproto.GateDecision, f *o.Flow) { f.State = o.Running },
		"pausada":           func(_ *syncproto.GateDecision, f *o.Flow) { f.State = o.Paused },
	} {
		f, x := waiting(), d
		x.ID = 20
		muda(&x, &f)
		before := len(f.History)
		if out, changed := decideFromTeam(&f, x); out != decisionStale || changed || len(f.History) != before || len(f.Pending) != 2 {
			t.Fatalf("%s: %s %v", nome, out, changed)
		}
	}
}

func TestDecisaoDoTimeSemExecucaoLocal(t *testing.T) {
	a := newTestAPI(t)
	s := &server{st: a.st, hub: a.hub}
	d := syncproto.GateDecision{ID: 1, LocalID: 999, RunID: 1, Step: "arch", Digest: strings.Repeat("a", 64), Role: "produto", Action: "approve"}
	if out := s.applyTeamDecision(context.Background(), d); out != decisionStale {
		t.Fatalf("card inexistente: %q", out)
	}
	p, e := a.st.CreateProject("app", t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	c, e := a.st.CreateCard(domain.Card{Title: "Convites", ProjectID: p.ID})
	if e != nil {
		t.Fatal(e)
	}
	d.LocalID = c.ID
	if out := s.applyTeamDecision(context.Background(), d); out != decisionStale {
		t.Fatalf("execução inexistente: %q", out)
	}
	// Execução de outro card com o mesmo número não recebe a decisão.
	other, e := a.st.CreateCard(domain.Card{Title: "Outro", ProjectID: p.ID})
	if e != nil {
		t.Fatal(e)
	}
	plan, e := o.Build(o.Input{Options: o.Options{Scope: "back"}})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = a.st.SavePreview("preview", p.ID, other.ID, plan); e != nil {
		t.Fatal(e)
	}
	f, e := a.st.StartFlow(p.ID, other.ID, "start", store.Flow{Card: other.Key, Plan: plan, State: o.Ready, Budget: 100, Base: "abc"})
	if e != nil {
		t.Fatal(e)
	}
	d.RunID = f.ID
	if out := s.applyTeamDecision(context.Background(), d); out != decisionStale {
		t.Fatalf("execução de outro card: %q", out)
	}
	if got, _ := a.st.Flow(f.ID); got.Version != f.Version {
		t.Fatal("a execução de outro card foi alterada")
	}
}
