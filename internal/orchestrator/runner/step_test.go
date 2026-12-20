package runner

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

type fake []ExecEvent

func (fake) Name() string               { return "codex" }
func (fake) Kind() string               { return "cli" }
func (fake) Capabilities() Capabilities { return Capabilities{true, true, true} }
func (f fake) Run(context.Context, StepRequest) (<-chan ExecEvent, error) {
	ch := make(chan ExecEvent, len(f))
	for _, e := range f {
		ch <- e
	}
	close(ch)
	return ch, nil
}

func TestStep(t *testing.T) {
	s, e := store.Open(t.TempDir() + "/db")
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	p, e := s.CreateProject("demo", t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	c, e := s.CreateCard(domain.Card{Title: "Convites", ProjectID: p.ID})
	if e != nil {
		t.Fatal(e)
	}
	run, e := s.NewOrchRun(c.ID, 100)
	if e != nil {
		t.Fatal(e)
	}
	ctx := t.Context()
	tp, e := Tracing(ctx, s.DB, "http://127.0.0.1:0/v1/traces")
	if e != nil {
		t.Fatal(e)
	}
	tracer := tp.Tracer("cockpit")
	ctx, span := tracer.Start(ctx, "orch.run")
	r := Runner{Store: s, Tracer: tracer, Authorize: func(context.Context, StepRequest, string) error { return nil }}
	q := StepRequest{Run: run, Card: c.Key, Step: "lead", Maximum: 20, Revision: "abc", Prompt: "privado", Deadline: time.Now().Add(time.Minute)}
	u := ExecEvent{Sequence: 1, Kind: "usage", MicroUSD: 15, Origin: "event"}
	f := fake{u, u, {Sequence: 2, Kind: "artifact", Summary: "ok", Revision: "abc"}, {Sequence: 3, Kind: "done"}}
	if got, e := r.Execute(ctx, f, q); e != nil || got != "ok" {
		t.Fatal(got, e)
	}
	if _, e = r.Execute(ctx, f[:3], q); !errors.Is(e, ErrUncertain) {
		t.Fatal(e)
	}
	span.End()
	_ = tp.Shutdown(ctx)
	var n int
	if e = s.DB.QueryRow("SELECT count(*) FROM orch_spans WHERE name IN ('orch.step','orch.attempt','orch.run')").Scan(&n); e != nil || n != 5 {
		t.Fatal(n, e)
	}
}
