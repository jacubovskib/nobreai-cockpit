package agentcore

import (
	"context"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/testpath"
)

// markCall é uma chamada de Mark ou Forget gravada.
type markCall struct {
	forget bool
	pid    int
	state  string
}

// recorder é o ActivityRecorder de teste: grava as chamadas e faz Mark
// devolver changed.
type recorder struct {
	calls   []markCall
	changed bool
}

func (r *recorder) Mark(pid int, state string, _ time.Time) bool {
	r.calls = append(r.calls, markCall{pid: pid, state: state})
	return r.changed
}

func (r *recorder) Forget(pid int) { r.calls = append(r.calls, markCall{forget: true, pid: pid}) }

func (r *recorder) last() markCall {
	if len(r.calls) == 0 {
		return markCall{}
	}
	return r.calls[len(r.calls)-1]
}

func activityEnv(t *testing.T) (*env, *fakeDriver, *recorder, *[]string) {
	t.Helper()
	e, d := newFake(t)
	rec := &recorder{changed: true}
	pub := &[]string{}
	e.c.Deps().Activity = rec
	e.c.Deps().Publish = func(k string) { *pub = append(*pub, k) }
	return e, d, rec, pub
}

func TestPromptToolBeforeToolAfterMarcamImplementando(t *testing.T) {
	for _, k := range []Kind{Prompt, ToolBefore, ToolAfter} {
		e, d, rec, _ := activityEnv(t)
		e.handle(t, d, Event{Kind: k})
		if got := rec.last(); got.pid != 4242 || got.state != domain.ActivityWorking {
			t.Fatalf("kind %d: Mark = %+v", k, got)
		}
	}
}

func TestTurnEndMarcaConcluido(t *testing.T) {
	e, d, rec, _ := activityEnv(t)
	e.handle(t, d, Event{Kind: TurnEnd})
	if got := rec.last(); got.pid != 4242 || got.state != domain.ActivityDone {
		t.Fatalf("Mark = %+v", got)
	}
}

func TestTurnEndSeguradoContinuaImplementando(t *testing.T) {
	e, d, rec, _ := activityEnv(t)
	e.cardSession(t, d)
	e.at(time.Minute)
	e.handle(t, d, Event{Kind: ToolAfter, Tool: Tool{Kind: ToolEdit, Path: testpath.Abs("/w/api/auth/oauth.go")}})
	e.at(2 * time.Minute)
	e.handle(t, d, Event{Kind: TurnEnd})
	if lastReply(t, d).HoldTurn == nil {
		t.Fatal("o turno devia ser segurado (pré-condição do teste)")
	}
	if got := rec.last(); got.state != domain.ActivityWorking {
		t.Fatalf("turno segurado virou %q", got.state)
	}
	// A continuação (StopActive) já pode concluir.
	e.handle(t, d, Event{Kind: TurnEnd, StopActive: true})
	if got := rec.last(); got.state != domain.ActivityDone {
		t.Fatalf("depois da continuação = %q", got.state)
	}
}

func TestPidZeroNaoMarca(t *testing.T) {
	e, d, rec, pub := activityEnv(t)
	d.next = Event{Kind: Prompt, ProviderSessionID: "s1", Cwd: testpath.Abs("/w/api")}
	if _, err := e.c.Handle(context.Background(), adapter.HookCall{AgentPID: 0}); err != nil {
		t.Fatal(err)
	}
	if len(rec.calls) != 0 {
		t.Fatalf("PID 0 marcou: %+v", rec.calls)
	}
	for _, k := range *pub {
		if k == "terminals" {
			t.Fatal("PID 0 avisou terminals")
		}
	}
}

func TestEndedEsquece(t *testing.T) {
	e, d, rec, pub := activityEnv(t)
	e.handle(t, d, Event{Kind: Started, Source: "startup"})
	*pub = nil
	e.handle(t, d, Event{Kind: Ended})
	if got := rec.last(); !got.forget || got.pid != 4242 {
		t.Fatalf("última chamada = %+v", got)
	}
	if !contains(*pub, "terminals") {
		t.Fatalf("Ended não avisou terminals: %v", *pub)
	}
}

func TestHookIgnoradoNaoMarca(t *testing.T) {
	e, d, dir, _ := ignoreEnv(t)
	rec := &recorder{changed: true}
	e.c.Deps().Activity = rec
	e.handle(t, d, Event{Kind: Prompt, Cwd: dir})
	if len(rec.calls) != 0 {
		t.Fatalf("hook ignorado marcou: %+v", rec.calls)
	}
}

func TestMudancaPublicaTerminals(t *testing.T) {
	e, d, rec, pub := activityEnv(t)
	e.handle(t, d, Event{Kind: Prompt})
	if !contains(*pub, "terminals") {
		t.Fatalf("mudança não avisou: %v", *pub)
	}
	rec.changed = false
	*pub = nil
	e.handle(t, d, Event{Kind: ToolBefore})
	if contains(*pub, "terminals") {
		t.Fatalf("sem mudança avisou: %v", *pub)
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func TestAttentionMarcaAguardando(t *testing.T) {
	for _, notice := range []string{"permission_prompt", ""} {
		e, d, rec, pub := activityEnv(t)
		e.handle(t, d, Event{Kind: Attention, Notice: notice})
		if got := rec.last(); got.pid != 4242 || got.state != domain.ActivityWaiting {
			t.Fatalf("notice %q: Mark = %+v", notice, got)
		}
		if !contains(*pub, "terminals") {
			t.Fatalf("notice %q: não avisou terminals", notice)
		}
	}
}

func TestIdlePromptNaoViraAguardando(t *testing.T) {
	e, d, rec, _ := activityEnv(t)
	e.handle(t, d, Event{Kind: TurnEnd})
	n := len(rec.calls)
	e.handle(t, d, Event{Kind: Attention, Notice: "idle_prompt"})
	if len(rec.calls) != n {
		t.Fatalf("idle_prompt marcou: %+v", rec.calls[n:])
	}
}

func TestAuthSuccessIgnorado(t *testing.T) {
	e, d, rec, _ := activityEnv(t)
	e.handle(t, d, Event{Kind: Attention, Notice: "auth_success"})
	if len(rec.calls) != 0 {
		t.Fatalf("auth_success marcou: %+v", rec.calls)
	}
}

func TestPromptDepoisDeAttentionVoltaImplementando(t *testing.T) {
	e, d, rec, _ := activityEnv(t)
	e.handle(t, d, Event{Kind: Attention, Notice: "permission_prompt"})
	e.handle(t, d, Event{Kind: Prompt})
	if got := rec.last(); got.state != domain.ActivityWorking {
		t.Fatalf("Mark = %+v", got)
	}
}

func TestAttentionNaoMudaResposta(t *testing.T) {
	e, d, _, _ := activityEnv(t)
	e.handle(t, d, Event{Kind: Attention, Notice: "permission_prompt"})
	r := lastReply(t, d)
	if len(r.Context) != 0 || r.Block != nil || r.HoldTurn != nil {
		t.Fatalf("resposta = %+v", r)
	}
}
