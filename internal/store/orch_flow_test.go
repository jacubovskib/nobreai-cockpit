package store

import (
	"errors"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/orchestrator"
)

func TestFlowRecovery(t *testing.T) {
	s := newTestStore(t)
	c := seedCard(t, s, domain.Backlog)
	p, e := orchestrator.Build(orchestrator.Input{Options: orchestrator.Options{Scope: "back"}})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.SavePreview("preview", c.ProjectID, c.ID, p); e != nil {
		t.Fatal(e)
	}
	initial := Flow{Card: c.Key, Plan: p, State: orchestrator.Ready, Budget: 100, Base: "abc"}
	f, e := s.StartFlow(c.ProjectID, c.ID, "x", initial)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.StartFlow(c.ProjectID, c.ID, "y", initial); !errors.Is(e, orchestrator.ErrTransition) {
		t.Fatal(e)
	}
	if e = s.DeleteCard(c.Key); !errors.Is(e, ErrHasHistory) {
		t.Fatal("apagou o histórico", e)
	}
	if e = f.Begin(); e != nil {
		t.Fatal(e)
	}
	if _, e = s.SaveFlow(f); e != nil {
		t.Fatal(e)
	}
	if _, e = s.SaveFlow(f); !errors.Is(e, orchestrator.ErrTransition) {
		t.Fatal(e)
	}
	if e = s.RecoverFlows(); e != nil {
		t.Fatal(e)
	}
	f, e = s.LatestFlow(c.ID)
	if e != nil || f.State != orchestrator.Reconciling {
		t.Fatal(f, e)
	}
}
