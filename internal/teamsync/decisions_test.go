package teamsync

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/orchestrator"
	"github.com/nobretech/nobreai-cockpit/internal/store"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

// Do fluxo local em espera até a decisão de volta, com servidor do time real:
// o gate sobe no retrato, o membro decide no servidor, a decisão desce, o
// nobred aplica e confirma, e a confirmada não desce mais.
func TestSyncer_DecisaoDeGateIdaEVolta(t *testing.T) {
	e := newSyncEnv(t)
	e.login()
	c := e.card("Convites")
	plan, err := orchestrator.Build(orchestrator.Input{Options: orchestrator.Options{Scope: "back"}})
	must(t, err)
	_, err = e.local.SavePreview("preview", e.proj.ID, c.ID, plan)
	must(t, err)
	flow, err := e.local.StartFlow(e.proj.ID, c.ID, "start", store.Flow{Card: c.Key, Plan: plan, State: orchestrator.Ready, Budget: 100, Base: "abc"})
	must(t, err)
	for i, step := range plan.Steps {
		if len(step.Gates) > 0 {
			flow.Index = i
			break
		}
	}
	step := flow.Current()
	flow.State, flow.Pending, flow.Digest = orchestrator.Waiting, step.Gates, strings.Repeat("a", 64)
	flow.History = append(flow.History, orchestrator.Record{Step: step.ID, Kind: "pass", Detail: "Contrato definido."})
	flow, err = e.local.SaveFlow(flow)
	must(t, err)

	var got []syncproto.GateDecision
	outcome := ""
	e.sy.SetGateDecider(func(_ context.Context, d syncproto.GateDecision) string {
		got = append(got, d)
		return outcome
	})
	e.tick()
	gates, err := e.st.PendingGates()
	must(t, err)
	if len(gates) != 1 || gates[0].RunID != flow.ID || gates[0].Step != step.ID || gates[0].Digest != flow.Digest || len(got) != 0 {
		t.Fatalf("gate no servidor = %+v, decisões = %v", gates, got)
	}

	role := gateRoles[step.Gates[0]]
	_, err = e.st.SetApprovalRoles(e.member.ID, []string{role}, e.member.ID, time.Now())
	must(t, err)
	must(t, e.st.DecideGate(gates[0].ID, e.member, role, "approve", flow.Digest, "", time.Now()))

	// Sem conclusão local ("" = tentar depois), a decisão não é confirmada e desce de novo.
	e.clock.Add(time.Minute)
	e.tick()
	e.clock.Add(time.Minute)
	e.tick()
	if len(got) != 2 || got[0].ID != got[1].ID {
		t.Fatalf("reentrega = %+v", got)
	}
	d := got[0]
	if d.LocalID != c.ID || d.RunID != flow.ID || d.Step != step.ID || d.Digest != flow.Digest || d.Role != role || d.Action != "approve" || d.MemberName != e.member.Name {
		t.Fatalf("decisão = %+v", d)
	}
	// Aplicada: confirma e para de descer.
	outcome = "applied"
	e.clock.Add(time.Minute)
	e.tick()
	e.clock.Add(time.Minute)
	e.tick()
	if len(got) != 3 {
		t.Fatalf("decisão confirmada desceu de novo: %d entregas", len(got))
	}
	gates, err = e.st.PendingGates()
	must(t, err)
	if len(gates) != 1 || len(gates[0].Decisions) != 1 || !gates[0].Decisions[0].Delivered || gates[0].Decisions[0].Outcome != "applied" {
		t.Fatalf("confirmação no servidor = %+v", gates)
	}

	// Sem quem aplique, o nobred nem busca.
	e.sy.SetGateDecider(nil)
	before := e.hit("GET /api/sync/v1/decisions")
	e.clock.Add(time.Minute)
	e.tick()
	if e.hit("GET /api/sync/v1/decisions") != before {
		t.Fatal("buscou decisões sem ter quem aplique")
	}
}
