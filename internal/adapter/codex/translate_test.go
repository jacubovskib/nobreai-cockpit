package codex

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
	"github.com/nobretech/nobreai-cockpit/internal/agentcore"
	"github.com/nobretech/nobreai-cockpit/internal/testpath"
)

// providerID é o session_id das capturas de testdata/hooks.
const providerID = "00000000-0000-4000-8000-000000000001"

var (
	testCwd        = testpath.Abs("/w/api")
	testTranscript = testpath.Abs("/t/rollout.jsonl")
)

// readFixture lê a captura de testdata/hooks sem trocar os marcadores.
func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "hooks", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// hookFixture lê a captura com {{cwd}} e {{transcript}} trocados pelos
// caminhos dos testes.
func hookFixture(t *testing.T, name string) []byte {
	t.Helper()
	r := strings.NewReplacer("{{cwd}}", testpath.Esc(testCwd), "{{transcript}}", testpath.Esc(testTranscript))
	return []byte(r.Replace(string(readFixture(t, name))))
}

func translate(t *testing.T, a *Adapter, name string) agentcore.Event {
	t.Helper()
	ev, err := a.Translate("", hookFixture(t, name))
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if ev.ProviderSessionID != providerID || ev.Cwd != testCwd || ev.TranscriptPath != testTranscript {
		t.Fatalf("%s: sessão %q, cwd %q, histórico %q", name, ev.ProviderSessionID, ev.Cwd, ev.TranscriptPath)
	}
	return ev
}

func TestTranslate(t *testing.T) {
	a := New(nil, adapter.Deps{})

	if ev := translate(t, a, "SessionStart"); ev.Kind != agentcore.Started || ev.Source != "startup" {
		t.Fatalf("SessionStart = %+v", ev)
	}
	if ev := translate(t, a, "SessionStartResume"); ev.Kind != agentcore.Started || ev.Source != "resume" {
		t.Fatalf("SessionStartResume = %+v", ev)
	}

	var prompt struct{ Prompt string }
	if err := json.Unmarshal(readFixture(t, "UserPromptSubmit"), &prompt); err != nil {
		t.Fatal(err)
	}
	if ev := translate(t, a, "UserPromptSubmit"); ev.Kind != agentcore.Prompt || ev.Prompt != prompt.Prompt || ev.Prompt == "" {
		t.Fatalf("UserPromptSubmit = %+v", ev)
	}

	ev := translate(t, a, "PreToolUseBash")
	if ev.Kind != agentcore.ToolBefore || ev.Tool.Name != "Bash" || ev.Tool.Kind != agentcore.ToolCommand ||
		ev.Tool.Command != "echo ola" || ev.Tool.ExitCode != nil {
		t.Fatalf("PreToolUseBash = %+v", ev)
	}

	// tool_response é texto: conta o texto, não o JSON com aspas.
	ev = translate(t, a, "PostToolUseBash")
	if ev.Kind != agentcore.ToolAfter || ev.Tool.Kind != agentcore.ToolCommand || ev.Tool.Command != "echo ola" ||
		ev.Tool.OutputBytes != int64(len("ola\n")) || ev.Tool.ExitCode != nil {
		t.Fatalf("PostToolUseBash = %+v", ev)
	}

	ev = translate(t, a, "PostToolUsePatch")
	if ev.Kind != agentcore.ToolAfter || ev.Tool.Name != "apply_patch" || ev.Tool.Kind != agentcore.ToolEdit ||
		ev.Tool.Path != filepath.Join(testCwd, "a.txt") || len(ev.Tool.ExtraPaths) != 0 {
		t.Fatalf("PostToolUsePatch = %+v", ev)
	}

	ev = translate(t, a, "PostToolUsePatchMulti")
	if ev.Tool.Kind != agentcore.ToolEdit || ev.Tool.Path != filepath.Join(testCwd, "a.txt") ||
		!reflect.DeepEqual(ev.Tool.ExtraPaths, []string{filepath.Join(testCwd, "b.txt")}) {
		t.Fatalf("PostToolUsePatchMulti = %+v", ev.Tool)
	}

	if ev := translate(t, a, "Stop"); ev.Kind != agentcore.TurnEnd || ev.StopActive {
		t.Fatalf("Stop = %+v", ev)
	}
	if ev := translate(t, a, "StopActive"); ev.Kind != agentcore.TurnEnd || !ev.StopActive {
		t.Fatalf("StopActive = %+v", ev)
	}
	if ev := translate(t, a, "SessionEnd"); ev.Kind != agentcore.Ended || ev.ReasonCode != "other" {
		t.Fatalf("SessionEnd = %+v", ev)
	}

	if ev := translate(t, a, "PostModelRequest"); ev.Kind != agentcore.Other {
		t.Fatalf("PostModelRequest = %+v", ev)
	}
	got := a.takeUsage(providerID)
	want := []modelUsage{{ResponseID: "resp_fake000107", Model: "gpt-6-luna", Kind: "sampling", Status: "completed",
		Input: 12664, Cached: 9600, CacheWrite: 0, Output: 27}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("takeUsage = %+v, quer %+v", got, want)
	}
	if got := a.takeUsage(providerID); len(got) != 0 {
		t.Fatalf("takeUsage não esvaziou a fila: %+v", got)
	}

	ev, err := a.Translate("PreCompact", []byte(`{"session_id":"s1","hook_event_name":"PreCompact"}`))
	if err != nil || ev.Kind != agentcore.Other || ev.ProviderSessionID != "s1" {
		t.Fatalf("PreCompact = %+v, %v", ev, err)
	}

	if _, err := a.Translate("Stop", []byte(`{"session_id":`)); err == nil {
		t.Fatal("JSON inválido sem erro")
	}
}

// O nome do evento repassado pelo `nobre hook codex <Evento>` vence o do payload.
func TestTranslateEventNameFromHookCall(t *testing.T) {
	a := New(nil, adapter.Deps{})
	ev, err := a.Translate("Stop", []byte(`{"session_id":"s1","hook_event_name":"UserPromptSubmit"}`))
	if err != nil || ev.Kind != agentcore.TurnEnd {
		t.Fatalf("evento = %+v, %v", ev, err)
	}
}

func TestTranslateSubagent(t *testing.T) {
	a := New(nil, adapter.Deps{})
	ev, err := a.Translate("PostToolUse", []byte(`{"session_id":"s1","agent_id":"ag1","tool_name":"Bash","tool_input":{"command":"ls"}}`))
	if err != nil || ev.SubagentID != "ag1" {
		t.Fatalf("evento = %+v, %v", ev, err)
	}
}

func TestTranslateToleratesUnexpectedShapes(t *testing.T) {
	a := New(nil, adapter.Deps{})
	// tool_response em objeto, error em objeto e token_usage nulo não
	// derrubam o hook.
	ev, err := a.Translate("PostToolUse", []byte(`{"session_id":"s1","tool_name":"mcp__x","tool_input":{},"tool_response":{"ok":true}}`))
	if err != nil || ev.Tool.Kind != agentcore.ToolOther || ev.Tool.OutputBytes != int64(len(`{"ok":true}`)) {
		t.Fatalf("evento = %+v, %v", ev, err)
	}
	ev, err = a.Translate("PostModelRequest", []byte(`{"session_id":"s1","status":"failed","error":{"message":"x"},"token_usage":null}`))
	if err != nil || ev.Kind != agentcore.Other {
		t.Fatalf("evento = %+v, %v", ev, err)
	}
	if got := a.takeUsage("s1"); len(got) != 0 {
		t.Fatalf("uso sem token_usage: %+v", got)
	}
}

func modelRequest(sid, responseID string) []byte {
	return []byte(`{"session_id":"` + sid + `","hook_event_name":"PostModelRequest","status":"completed","model":"m",` +
		`"response_id":"` + responseID + `","token_usage":{"input_tokens":1,"output_tokens":1}}`)
}

func TestUsageQueueKeepsLast256(t *testing.T) {
	a := New(nil, adapter.Deps{})
	for i := 0; i < maxQueuedUsage+10; i++ {
		if _, err := a.Translate("", modelRequest("s1", "r"+strconv.Itoa(i))); err != nil {
			t.Fatal(err)
		}
	}
	got := a.takeUsage("s1")
	if len(got) != maxQueuedUsage || got[0].ResponseID != "r10" || got[len(got)-1].ResponseID != "r"+strconv.Itoa(maxQueuedUsage+9) {
		t.Fatalf("fila = %d itens, de %q a %q", len(got), got[0].ResponseID, got[len(got)-1].ResponseID)
	}
}

func TestUsageQueueDroppedOnEnd(t *testing.T) {
	a := New(nil, adapter.Deps{})
	for _, sid := range []string{"s1", "s2"} {
		if _, err := a.Translate("", modelRequest(sid, "r-"+sid)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.Translate("SessionEnd", []byte(`{"session_id":"s1","reason":"other"}`)); err != nil {
		t.Fatal(err)
	}
	if got := a.takeUsage("s1"); len(got) != 0 {
		t.Fatalf("fila da sessão encerrada: %+v", got)
	}
	if got := a.takeUsage("s2"); len(got) != 1 {
		t.Fatalf("fila da outra sessão: %+v", got)
	}
}

func TestPatchPaths(t *testing.T) {
	cwd := testpath.Abs("/w/api")
	abs := testpath.Abs("/outro/x.go")
	patch := strings.Join([]string{
		"*** Begin Patch",
		"*** Update File: src/a.go",
		"*** Move to: src/b.go",
		"@@",
		"-*** Add File: falso.go",
		" *** Delete File: tambem_falso.go",
		"*** Delete File: velho.txt\r",
		"*** Add File: " + abs,
		"+novo",
		"*** Update File: src/a.go",
		"*** End Patch",
	}, "\n")
	want := []string{
		filepath.Join(cwd, "src", "a.go"),
		filepath.Join(cwd, "src", "b.go"),
		filepath.Join(cwd, "velho.txt"),
		abs,
	}
	if got := patchPaths(patch, cwd); !reflect.DeepEqual(got, want) {
		t.Fatalf("patchPaths = %q, quer %q", got, want)
	}
	if got := patchPaths("*** Add File: a.txt", ""); !reflect.DeepEqual(got, []string{"a.txt"}) {
		t.Fatalf("sem cwd = %q", got)
	}
	if got := patchPaths("", cwd); len(got) != 0 {
		t.Fatalf("patch vazio = %q", got)
	}
}
