package store

import (
	"errors"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

func TestOrchBudget(t *testing.T) {
	s := newTestStore(t)
	c := seedCard(t, s, domain.Backlog)
	run, e := s.NewOrchRun(c.ID, 100)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.NewOrchRun(c.ID, 100); e == nil {
		t.Fatal("duas execuções ativas")
	}
	id, e := s.ReserveStep(run, "lead", 60)
	if e != nil {
		t.Fatal(e)
	}
	for range 2 {
		if e = s.Meter(id, "cli", "a", 30, false); e != nil {
			t.Fatal(e)
		}
	}
	if e = s.Meter(id, "cli", "b", 60, true); e != nil {
		t.Fatal(e)
	}
	if _, e = s.ReserveStep(run, "arch", 30); e != nil {
		t.Fatal(e)
	}
	if _, e = s.ReserveStep(run, "back", 11); !errors.Is(e, ErrBudget) {
		t.Fatal(e)
	}
	r := make(chan error, 2)
	for _, name := range []string{"back", "front"} {
		go func() { _, e := s.ReserveStep(run, name, 10); r <- e }()
	}
	x, y := <-r, <-r
	if !(x == nil && errors.Is(y, ErrBudget) || y == nil && errors.Is(x, ErrBudget)) {
		t.Fatal(x, y)
	}
}

func TestPersonaCapAcrossRoutes(t *testing.T) {
	s := newTestStore(t)
	c := seedCard(t, s, domain.Backlog)
	run, e := s.NewOrchRun(c.ID, 100)
	if e != nil {
		t.Fatal(e)
	}
	r := RouteReservation{PersonaID: 1, Limit: 40, Provider: "claude"}
	id, e := s.ReserveRoute(run, "back", 30, r)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.Meter(id, "cli", "event", 25, true); e != nil {
		t.Fatal(e)
	}
	r.Provider = "openai"
	if _, e = s.ReserveRoute(run, "front", 16, r); !errors.Is(e, ErrBudget) {
		t.Fatal(e)
	}
	if _, e = s.ReserveRoute(run, "front", 15, r); e != nil {
		t.Fatal(e)
	}
	r.PersonaID = 2
	if _, e = s.ReserveRoute(run, "qa", 40, r); e != nil {
		t.Fatal(e)
	}
}
