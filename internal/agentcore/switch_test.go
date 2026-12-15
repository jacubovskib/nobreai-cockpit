package agentcore

import (
	"strings"
	"testing"
	"time"
)

type claudeDriver struct{ fakeDriver }

func (d *claudeDriver) Name() string { return "claude" }

type fakeSwitcher struct {
	hold    string
	handled bool
	calls   []bool // stopActive de cada chamada
	needs   []bool
	ended   []string
}

func (f *fakeSwitcher) TurnEnd(_ string, stop, needs bool) (string, bool) {
	f.calls = append(f.calls, stop)
	f.needs = append(f.needs, needs)
	return f.hold, f.handled
}

func (f *fakeSwitcher) SessionEnded(id string) { f.ended = append(f.ended, id) }

func newClaudeEnv(t *testing.T, sw *fakeSwitcher) (*env, *claudeDriver) {
	d := &claudeDriver{}
	e := newEnv(t, d)
	e.c.Deps().AccountSwitch = sw
	return e, d
}

func TestSwitchHoldsTurnWithoutOtherReminders(t *testing.T) {
	sw := &fakeSwitcher{hold: "registre o Onde parei", handled: true}
	e, d := newClaudeEnv(t, sw)
	e.cardSession(t, &d.fakeDriver)
	e.c.Deps().Now = func() time.Time { return t0.Add(time.Minute) }
	e.handle(t, &d.fakeDriver, Event{Kind: ToolAfter, Tool: Tool{Kind: ToolEdit, Path: "/w/api/auth/oauth.go"}})
	e.c.Deps().Now = func() time.Time { return t0.Add(2 * time.Minute) }
	e.handle(t, &d.fakeDriver, Event{Kind: TurnEnd})
	r := lastReply(t, &d.fakeDriver)
	if r.HoldTurn == nil || r.HoldTurn.Reason != "registre o Onde parei" {
		t.Fatalf("HoldTurn = %+v", r.HoldTurn)
	}
	if strings.Contains(r.HoldTurn.Reason, "Antes de encerrar") {
		t.Fatal("juntou o lembrete de handoff")
	}
	if len(sw.needs) != 1 || !sw.needs[0] {
		t.Fatalf("needsWhereStopped = %v", sw.needs)
	}
}

func TestSwitchStopActiveClosesTurn(t *testing.T) {
	sw := &fakeSwitcher{handled: true}
	e, d := newClaudeEnv(t, sw)
	e.cardSession(t, &d.fakeDriver)
	e.handle(t, &d.fakeDriver, Event{Kind: TurnEnd, StopActive: true})
	if len(sw.calls) != 1 || !sw.calls[0] {
		t.Fatalf("calls = %v", sw.calls)
	}
	if r := lastReply(t, &d.fakeDriver); r.HoldTurn != nil || len(r.Context) != 0 {
		t.Fatalf("Reply = %+v", r)
	}
}

func TestSwitchNotHandledKeepsBehavior(t *testing.T) {
	sw := &fakeSwitcher{}
	e, d := newClaudeEnv(t, sw)
	e.cardSession(t, &d.fakeDriver)
	e.c.Deps().Now = func() time.Time { return t0.Add(time.Minute) }
	e.handle(t, &d.fakeDriver, Event{Kind: ToolAfter, Tool: Tool{Kind: ToolEdit, Path: "/w/api/auth/oauth.go"}})
	e.c.Deps().Now = func() time.Time { return t0.Add(2 * time.Minute) }
	e.handle(t, &d.fakeDriver, Event{Kind: TurnEnd})
	r := lastReply(t, &d.fakeDriver)
	if r.HoldTurn == nil || !strings.Contains(r.HoldTurn.Reason, "Antes de encerrar") {
		t.Fatalf("HoldTurn = %+v", r.HoldTurn)
	}
}

func TestSwitchSemCardConsultaOLivro(t *testing.T) {
	sw := &fakeSwitcher{handled: true}
	e, d := newClaudeEnv(t, sw)
	e.project(t)
	e.handle(t, &d.fakeDriver, Event{Kind: Started})
	e.handle(t, &d.fakeDriver, Event{Kind: TurnEnd})
	if len(sw.calls) != 1 || len(sw.needs) != 1 || sw.needs[0] {
		t.Fatalf("esperava chamada com needs=false: calls=%v needs=%v", sw.calls, sw.needs)
	}
	if r := lastReply(t, &d.fakeDriver); r.HoldTurn != nil || len(r.Context) != 0 {
		t.Fatalf("handled=true deveria suprimir lembretes: %+v", r)
	}
}

func TestSwitchEndedCallsSessionEnded(t *testing.T) {
	sw := &fakeSwitcher{}
	e, d := newClaudeEnv(t, sw)
	e.project(t)
	e.handle(t, &d.fakeDriver, Event{Kind: Started})
	e.handle(t, &d.fakeDriver, Event{Kind: Ended})
	if len(sw.ended) != 1 {
		t.Fatalf("ended = %v", sw.ended)
	}
}

func TestSwitchOutroAgenteConsultaOLivro(t *testing.T) {
	sw := &fakeSwitcher{hold: "registre onde parou", handled: true}
	d := &fakeDriver{}
	e := newEnv(t, d)
	e.c.Deps().AccountSwitch = sw
	e.cardSession(t, d)
	e.c.Deps().Now = func() time.Time { return t0.Add(time.Minute) }
	e.handle(t, d, Event{Kind: ToolAfter, Tool: Tool{Kind: ToolEdit, Path: "/w/api/x.go"}})
	e.c.Deps().Now = func() time.Time { return t0.Add(2 * time.Minute) }
	e.handle(t, d, Event{Kind: TurnEnd})
	r := lastReply(t, d)
	if r.HoldTurn == nil || r.HoldTurn.Reason != "registre onde parou" {
		t.Fatalf("HoldTurn = %+v", r.HoldTurn)
	}
	e.handle(t, d, Event{Kind: Ended})
	if len(sw.ended) != 1 {
		t.Fatalf("ended = %v", sw.ended)
	}
}
