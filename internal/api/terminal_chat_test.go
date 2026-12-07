package api

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestParseTranscriptJSONL_ClaudeAndCodex(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "session.jsonl")
	content := "" +
		`{"type":"user","uuid":"u1","timestamp":"2026-12-06T10:00:00Z","message":{"role":"user","content":"Corrija o bug de login"}}` + "\n" +
		`{"type":"assistant","uuid":"a1","timestamp":"2026-12-06T10:00:05Z","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hmm"},{"type":"text","text":"Vou inspecionar o arquivo."},{"type":"tool_use","name":"Read","input":{"file_path":"auth/login.go"}}]}}` + "\n" +
		`{"type":"user","uuid":"u2","timestamp":"2026-12-06T10:00:06Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"1","content":"ok"}]}}` + "\n" +
		`{"type":"event_msg","timestamp":"2026-12-06T10:01:00Z","payload":{"type":"agent_message","message":"Pronto, corrigido."}}` + "\n"
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	msgs, err := parseTranscriptJSONL(p, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 3 {
		t.Fatalf("len(msgs) = %d, want 3: %+v", len(msgs), msgs)
	}
	if msgs[0].Role != "user" || msgs[0].Text != "Corrija o bug de login" {
		t.Fatalf("msg[0] = %+v", msgs[0])
	}
	if msgs[1].Role != "assistant" || msgs[1].Text != "Vou inspecionar o arquivo." || len(msgs[1].Tools) != 1 || msgs[1].Tools[0].Name != "Read" || msgs[1].Tools[0].Summary != "auth/login.go" {
		t.Fatalf("msg[1] = %+v", msgs[1])
	}
	if msgs[2].Role != "assistant" || msgs[2].Text != "Pronto, corrigido." {
		t.Fatalf("msg[2] = %+v", msgs[2])
	}
}

func TestModelEffortArgs(t *testing.T) {
	if got := modelEffortArgs("claude", "cheapest", "low"); !slices.Equal(got, []string{"--model", "haiku", "--effort", "low"}) {
		t.Fatalf("claude cheapest = %v", got)
	}
	if got := modelEffortArgs("codex", "cheapest", "high"); !slices.Equal(got, []string{"--model", "gpt-5.1-codex-mini", "-c", "model_reasoning_effort=high"}) {
		t.Fatalf("codex cheapest = %v", got)
	}
	if got := modelEffortArgs("agy", "cheapest", "medium"); !slices.Equal(got, []string{"--model", "flash"}) {
		t.Fatalf("agy cheapest = %v", got)
	}
	if got := insertFlagsAfterBin([]string{"/bin/claude", "--", "oi"}, []string{"--model", "sonnet"}); !slices.Equal(got, []string{"/bin/claude", "--model", "sonnet", "--", "oi"}) {
		t.Fatalf("insertFlagsAfterBin = %v", got)
	}
	if _, _, err := validateModelEffort("sonnet", "ultra"); err == nil {
		t.Fatal("expected error for invalid effort")
	}
}
