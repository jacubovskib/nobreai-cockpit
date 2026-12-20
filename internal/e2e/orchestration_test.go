package e2e

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/orchestrator"
	"github.com/nobretech/nobreai-cockpit/internal/orchestrator/runner"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

type simulated struct{}

func (simulated) Name() string { return "codex" }
func (simulated) Kind() string { return "cli" }
func (simulated) Capabilities() runner.Capabilities {
	return runner.Capabilities{Isolated: true, Structured: true, Bounded: true}
}
func (simulated) Run(_ context.Context, q runner.StepRequest) (<-chan runner.ExecEvent, error) {
	ch := make(chan runner.ExecEvent, 3)
	ch <- runner.ExecEvent{Kind: "usage", Sequence: 1, Origin: "fixture", MicroUSD: 10}
	ch <- runner.ExecEvent{Kind: "artifact", Sequence: 2, Summary: "Convite validado", Revision: q.Revision}
	ch <- runner.ExecEvent{Kind: "done", Sequence: 3}
	close(ch)
	return ch, nil
}

func TestOrchestrationInvites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db")
	s, e := store.Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	p, e := s.CreateProject("app", t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	c, e := s.CreateCard(domain.Card{Title: "Convites", ProjectID: p.ID})
	if e != nil {
		t.Fatal(e)
	}
	for _, role := range []string{"lead", "arch", "engineer", "qa"} {
		v, e := s.ChangePersona(role, store.PersonaChange{Project: p.ID, Action: "create", Profile: domain.PersonaProfile{Name: role, Role: role, Routes: map[string][]domain.PersonaRoute{"main": {{Provider: "codex"}}}}})
		if e != nil {
			t.Fatal(e)
		}
		if _, e = s.ChangePersona(role+"-on", store.PersonaChange{Project: p.ID, ID: v.ID, Revision: 1, Action: "activate", Role: role}); e != nil {
			t.Fatal(e)
		}
	}
	preview := func() orchestrator.Plan {
		team, e := s.Personas(p.ID)
		if e != nil {
			t.Fatal(e)
		}
		plan, e := orchestrator.Build(orchestrator.Input{Project: p.ID, Card: c.Key, Title: c.Title, Base: "abc", Team: team, Options: orchestrator.Options{Scope: "both"}})
		if e != nil {
			t.Fatal(e)
		}
		if _, e = s.SavePreview(plan.Hash, p.ID, c.ID, plan); e != nil {
			t.Fatal(e)
		}
		return plan
	}
	old := preview()
	team, e := s.Personas(p.ID)
	if e != nil {
		t.Fatal(e)
	}
	v := team[0]
	v.Mission = "Convites"
	if _, e = s.ChangePersona("edit", store.PersonaChange{Project: p.ID, ID: v.ID, Revision: 1, Profile: v.PersonaProfile, Action: "edit"}); e != nil {
		t.Fatal(e)
	}
	if _, e = s.ChangePersona("activate", store.PersonaChange{Project: p.ID, ID: v.ID, Revision: 2, ExpectedID: v.ID, ExpectedRevision: 1, Role: v.Role, Action: "activate"}); e != nil {
		t.Fatal(e)
	}
	fresh := preview()
	if fresh.Matches(old.Hash) || !fresh.Matches(preview().Hash) {
		t.Fatal("hash inválido")
	}
	var n int
	if e = s.DB.QueryRow("SELECT count(*) FROM orch_attempts").Scan(&n); e != nil || n != 0 {
		t.Fatal("a prévia disparou uma tentativa", e)
	}
	run, e := s.NewOrchRun(c.ID, 100)
	if e != nil {
		t.Fatal(e)
	}
	tp, e := runner.Tracing(t.Context(), s.DB, "")
	if e != nil {
		t.Fatal(e)
	}
	tracer := tp.Tracer("test")
	ctx, span := tracer.Start(t.Context(), "orch.run")
	r := runner.Runner{Store: s, Tracer: tracer, Authorize: func(_ context.Context, q runner.StepRequest, provider string) error {
		if q.Card != c.Key || !fresh.Matches(q.Revision) || provider != fresh.Steps[0].Provider {
			return fmt.Errorf("prévia inválida")
		}
		return nil
	}}
	q := runner.StepRequest{Card: c.Key, Step: "lead", Maximum: 20, Deadline: time.Now().Add(time.Minute), Revision: old.Hash, Run: run}
	if _, e = r.Execute(ctx, simulated{}, q); e == nil {
		t.Fatal("aceitou plano obsoleto")
	}
	q.Revision = fresh.Hash
	if _, e = r.Execute(ctx, simulated{}, q); e != nil {
		t.Fatal(e)
	}
	span.End()
	if e = tp.Shutdown(ctx); e != nil {
		t.Fatal(e)
	}
	if e = s.DB.QueryRow("SELECT sum(delta) FROM orch_cost_events").Scan(&n); e != nil || n != 10 {
		t.Fatal(n, e)
	}
	if e = s.Close(); e != nil {
		t.Fatal(e)
	}
	reopened, e := store.Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer reopened.Close()
	if profiles, e := reopened.Personas(p.ID); e != nil || len(profiles) != 5 {
		t.Fatal(profiles, e)
	}
}
