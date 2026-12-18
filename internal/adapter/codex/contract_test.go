package codex

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
	"github.com/nobretech/nobreai-cockpit/internal/agentcore/contracttest"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

// contractFixture lê a captura de testdata/hooks com o session_id trocado pelo
// marcador da bateria de contrato ({{cwd}} e {{transcript}} já são marcadores).
func contractFixture(t *testing.T, name string) []byte {
	t.Helper()
	return []byte(strings.ReplaceAll(string(readFixture(t, name)), providerID, "{{session}}"))
}

// TestAgentContract roda a bateria de contrato dos drivers contra o Codex. O
// Codex não tem ferramenta de leitura (lê pelo shell): ReadAfter fica vazio.
func TestAgentContract(t *testing.T) {
	var prompt struct{ Prompt string }
	if err := json.Unmarshal(readFixture(t, "UserPromptSubmit"), &prompt); err != nil {
		t.Fatal(err)
	}
	contracttest.Run(t, func(st *store.Store, deps adapter.Deps) adapter.Adapter {
		return New(st, deps)
	}, contracttest.Fixtures{
		Start:        contractFixture(t, "SessionStart"),
		Prompt:       contractFixture(t, "UserPromptSubmit"),
		EditAfter:    contractFixture(t, "PostToolUsePatch"),
		CommandAfter: contractFixture(t, "PostToolUseBash"),
		Stop:         contractFixture(t, "Stop"),
		End:          contractFixture(t, "SessionEnd"),
		// O `nobre hook codex <Evento>` repassa o nome do evento.
		Events: contracttest.EventNames{Start: "SessionStart", Prompt: "UserPromptSubmit",
			EditAfter: "PostToolUse", CommandAfter: "PostToolUse", Stop: "Stop", End: "SessionEnd"},
		PromptText: prompt.Prompt,
		EditPath:   "a.txt",
		Command:    "echo ola",
		DecodeContext: func(r adapter.HookReply) []string {
			var m struct {
				HookSpecificOutput struct {
					AdditionalContext string `json:"additionalContext"`
				} `json:"hookSpecificOutput"`
			}
			if r.Exit != 0 || r.Stdout == "" || json.Unmarshal([]byte(r.Stdout), &m) != nil ||
				m.HookSpecificOutput.AdditionalContext == "" {
				return nil
			}
			return []string{m.HookSpecificOutput.AdditionalContext}
		},
		DecodeHold: func(r adapter.HookReply) (string, bool) {
			var m map[string]any
			if r.Exit != 0 || r.Stdout == "" || json.Unmarshal([]byte(r.Stdout), &m) != nil || m["decision"] != "block" {
				return "", false
			}
			reason, _ := m["reason"].(string)
			return reason, true
		},
	})
}
