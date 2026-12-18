package codex

import "encoding/json"

// payload é o JSON (snake_case, como o do Claude Code) que o Codex entrega aos
// ganchos. Todo evento tem session_id, transcript_path, cwd e
// hook_event_name; os demais campos dependem do evento. Os campos de forma
// variável ficam brutos: um formato inesperado não derruba o gancho.
type payload struct {
	SessionID      string `json:"session_id"`
	TranscriptPath string `json:"transcript_path"`
	Cwd            string `json:"cwd"`
	HookEventName  string `json:"hook_event_name"`
	Model          string `json:"model"`
	// SessionStart: startup | resume | clear | compact | fork.
	Source string `json:"source"`
	// UserPromptSubmit.
	Prompt string `json:"prompt"`
	// PreToolUse / PostToolUse. tool_response é o texto da saída (sem código
	// de saída no Bash).
	ToolName     string          `json:"tool_name"`
	ToolInput    json.RawMessage `json:"tool_input"`
	ToolResponse json.RawMessage `json:"tool_response"`
	// Stop.
	StopHookActive bool `json:"stop_hook_active"`
	// SessionEnd.
	Reason string `json:"reason"`
	// PostModelRequest. kind é "sampling" nas chamadas normais do turno.
	Kind       string      `json:"kind"`
	Status     string      `json:"status"`
	ResponseID string      `json:"response_id"`
	TokenUsage *tokenUsage `json:"token_usage"`
	// AgentID vem preenchido quando o gancho dispara dentro de um subagente
	// (que usa o session_id da sessão principal).
	AgentID string `json:"agent_id"`
}

// tokenUsage é o uso de uma chamada de modelo. input_tokens já inclui os de
// cache e output_tokens já inclui o raciocínio.
type tokenUsage struct {
	Input      int64 `json:"input_tokens"`
	Cached     int64 `json:"cached_input_tokens"`
	CacheWrite int64 `json:"cache_write_input_tokens"`
	Output     int64 `json:"output_tokens"`
}

type toolInput struct {
	Command string `json:"command"`
}

func (p payload) input() toolInput {
	var in toolInput
	_ = json.Unmarshal(p.ToolInput, &in)
	return in
}

// responseText é o tool_response como texto: o Codex manda uma string; outro
// formato fica como veio.
func (p payload) responseText() string {
	var s string
	if json.Unmarshal(p.ToolResponse, &s) == nil {
		return s
	}
	return string(p.ToolResponse)
}
