package codex

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
	"github.com/nobretech/nobreai-cockpit/internal/agentcore"
)

func render(t *testing.T, kind agentcore.Kind, r agentcore.Reply) adapter.HookReply {
	t.Helper()
	out, err := New(nil, adapter.Deps{}).Render(agentcore.Event{Kind: kind, ProviderSessionID: "s1"}, r)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func decode(t *testing.T, out adapter.HookReply) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(out.Stdout), &m); err != nil {
		t.Fatalf("resposta %q: %v", out.Stdout, err)
	}
	return m
}

func TestRenderBlock(t *testing.T) {
	got := decode(t, render(t, agentcore.ToolBefore, agentcore.Reply{Block: &agentcore.Decision{Reason: "limite <diário>"}}))
	want := map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": "limite <diário>",
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("bloqueio = %v", got)
	}
}

func TestRenderHoldTurn(t *testing.T) {
	got := decode(t, render(t, agentcore.TurnEnd, agentcore.Reply{HoldTurn: &agentcore.Decision{Reason: "atualize o card"}}))
	want := map[string]any{"decision": "block", "reason": "atualize o card"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("segurar turno = %v", got)
	}
}

// O contexto vai como additionalContext com o nome do gancho do evento, o
// PostToolUse inclusive (confirmado ao vivo: chega ao modelo).
func TestRenderContext(t *testing.T) {
	for kind, name := range map[agentcore.Kind]string{
		agentcore.Started:   "SessionStart",
		agentcore.Prompt:    "UserPromptSubmit",
		agentcore.ToolAfter: "PostToolUse",
	} {
		out := render(t, kind, agentcore.Reply{Context: []string{"um", "", "dois & <três>"}})
		want := map[string]any{"hookSpecificOutput": map[string]any{
			"hookEventName": name, "additionalContext": "um\n\ndois & <três>",
		}}
		if got := decode(t, out); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: contexto = %v", name, got)
		}
	}
}

func TestRenderEmpty(t *testing.T) {
	for _, kind := range []agentcore.Kind{agentcore.Started, agentcore.Prompt, agentcore.ToolBefore, agentcore.ToolAfter,
		agentcore.TurnEnd, agentcore.Ended} {
		if out := render(t, kind, agentcore.Reply{Context: []string{"", ""}}); out != (adapter.HookReply{}) {
			t.Fatalf("evento %d: resposta vazia virou %+v", kind, out)
		}
	}
	// Evento sem gancho próprio no Codex (Other) não tem onde entregar contexto.
	if out := render(t, agentcore.Other, agentcore.Reply{Context: []string{"x"}}); out != (adapter.HookReply{}) {
		t.Fatalf("Other com contexto = %+v", out)
	}
}

func TestLaunchAndResumeCommands(t *testing.T) {
	a := New(nil, adapter.Deps{})
	if a.Name() != "codex" || !reflect.DeepEqual(a.ProcessNames(), []string{"codex"}) || a.SessionEnv() != "CODEX_THREAD_ID" ||
		a.GuideName() != "as instruções do Cockpit no AGENTS.md do Codex" {
		t.Fatalf("identidade: %q %q %q %q", a.Name(), a.ProcessNames(), a.SessionEnv(), a.GuideName())
	}
	for _, c := range []struct {
		got, want []string
	}{
		{a.LaunchCommand("/bin/codex", "corrija o login"), []string{"/bin/codex", "corrija o login"}},
		{a.LaunchCommand("/bin/codex", ""), []string{"/bin/codex"}},
		{a.ResumeCommand("/bin/codex", "abc"), []string{"/bin/codex", "resume", "abc"}},
		{a.ResumeCommand("/bin/codex", ""), []string{"/bin/codex"}},
	} {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Fatalf("comando = %q, quer %q", c.got, c.want)
		}
	}
}
