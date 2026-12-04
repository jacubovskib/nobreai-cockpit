package agy

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/nobretech/nobreai-cockpit/internal/agentcore"
)

// toolCallPayload é o objeto toolCall enviado pelo agy em PreToolUse e PostToolUse.
type toolCallPayload struct {
	ID   string          `json:"id"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

// payload é o JSON camelCase que o agy manda no stdin de cada hook.
type payload struct {
	ConversationID     string           `json:"conversationId"`
	RootConversationID string           `json:"rootConversationId"`
	HookEventName      string           `json:"hookEventName"`
	Cwd                string           `json:"cwd"`
	WorkspacePaths     []string         `json:"workspacePaths"`
	TranscriptPath     string           `json:"transcriptPath"`
	ModelName          string           `json:"modelName"`
	LastUserInput      string           `json:"lastUserInput"`
	InvocationNum      int              `json:"invocationNum"`
	InitialNumSteps    int              `json:"initialNumSteps"`
	StepIdx            int              `json:"stepIdx"`
	ToolCall           *toolCallPayload `json:"toolCall"`
	Result             string           `json:"result"`
	Error              string           `json:"error"`
	ContinuationActive bool             `json:"continuationActive"`
	TerminationReason  string           `json:"terminationReason"`
}

// Translate traduz o hook do agy para o evento normalizado do núcleo.
func (a *Adapter) Translate(event string, raw []byte) (agentcore.Event, error) {
	var p payload
	if err := json.Unmarshal(raw, &p); err != nil {
		return agentcore.Event{}, fmt.Errorf("payload do hook inválido: %w", err)
	}
	if event == "" {
		event = p.HookEventName
	}
	sid := p.ConversationID
	subagent := ""
	if p.RootConversationID != "" && p.RootConversationID != p.ConversationID {
		sid = p.RootConversationID
		subagent = p.ConversationID
	}
	cwd := p.Cwd
	if cwd == "" && len(p.WorkspacePaths) > 0 {
		cwd = p.WorkspacePaths[0]
	}
	ev := agentcore.Event{
		ProviderSessionID: sid,
		SubagentID:        subagent,
		Cwd:               cwd,
		TranscriptPath:    p.TranscriptPath,
	}
	switch event {
	case "SessionStart":
		ev.Kind = agentcore.Started
		ev.Source = "startup"
	case "PreInvocation":
		// PreInvocation dispara antes de cada chamada ao modelo (inclusive em
		// loops de ferramenta e após um Stop segurado). Só o primeiro passo de
		// um novo turno do usuário (invocationNum == 0 e sem continuação de
		// Stop) conta como Prompt.
		wasHeld := a.consumeHeldTurn(sid)
		if p.InvocationNum == 0 && !wasHeld && p.LastUserInput != "" && subagent == "" {
			ev.Kind = agentcore.Prompt
			ev.Prompt = p.LastUserInput
		} else {
			ev.Kind = agentcore.Other
		}
	case "PreToolUse":
		ev.Kind = agentcore.ToolBefore
	case "PostToolUse":
		ev.Kind = agentcore.ToolAfter
	case "Stop":
		ev.Kind = agentcore.TurnEnd
		ev.StopActive = p.ContinuationActive
	default:
		ev.Kind = agentcore.Other
	}
	if p.ToolCall != nil && p.ToolCall.Name != "" {
		ev.Tool = translateTool(p, cwd)
	}
	return ev, nil
}

// toolKinds mapeia as ferramentas nativas do Antigravity CLI.
var toolKinds = map[string]agentcore.ToolKind{
	"read_file":                  agentcore.ToolRead,
	"view_file":                  agentcore.ToolRead,
	"view_file_outline":          agentcore.ToolRead,
	"view_code_item":             agentcore.ToolRead,
	"grep_search":                agentcore.ToolRead,
	"find_by_name":               agentcore.ToolRead,
	"list_dir":                   agentcore.ToolRead,
	"edit_file":                  agentcore.ToolEdit,
	"write_file":                 agentcore.ToolEdit,
	"write_to_file":              agentcore.ToolEdit,
	"replace_file_content":       agentcore.ToolEdit,
	"multi_replace_file_content": agentcore.ToolEdit,
	"delete_file":                agentcore.ToolEdit,
	"run_command":                agentcore.ToolCommand,
}

var fileTools = map[string]bool{
	"read_file":                  true,
	"view_file":                  true,
	"view_file_outline":          true,
	"view_code_item":             true,
	"edit_file":                  true,
	"write_file":                 true,
	"write_to_file":              true,
	"replace_file_content":       true,
	"multi_replace_file_content": true,
	"delete_file":                true,
}

func translateTool(p payload, cwd string) agentcore.Tool {
	tc := p.ToolCall
	outBytes := int64(len(p.Result))
	if outBytes == 0 && p.Error != "" {
		outBytes = int64(len(p.Error))
	}
	t := agentcore.Tool{
		Name:        tc.Name,
		Kind:        toolKinds[tc.Name],
		RawInput:    tc.Args,
		OutputBytes: outBytes,
	}
	if p.Result != "" {
		if b, err := json.Marshal(p.Result); err == nil {
			t.RawOutput = b
		}
	}
	var in struct {
		Path         string `json:"Path"`
		TargetFile   string `json:"TargetFile"`
		AbsolutePath string `json:"AbsolutePath"`
		FilePath     string `json:"FilePath"`
		PathLower    string `json:"path"`
		CommandLine  string `json:"CommandLine"`
		Command      string `json:"command"`
	}
	_ = json.Unmarshal(tc.Args, &in)
	switch {
	case fileTools[tc.Name]:
		path := firstNonEmpty(in.Path, in.TargetFile, in.AbsolutePath, in.FilePath, in.PathLower)
		t.Path = absPath(path, cwd)
	case t.Kind == agentcore.ToolCommand:
		t.Command = firstNonEmpty(in.CommandLine, in.Command)
		if code, ok := exitCode(p.Result, p.Error); ok {
			t.ExitCode = &code
		}
	}
	return t
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

func absPath(path, cwd string) string {
	if path == "" || cwd == "" || filepath.IsAbs(path) || strings.HasPrefix(path, "~") {
		return path
	}
	return filepath.Join(cwd, path)
}

var (
	reCmdExit  = regexp.MustCompile(`(?m)^Command exited with code (-?\d+)\.`)
	reErrExit  = regexp.MustCompile(`exit status (-?\d+)`)
)

func exitCode(result, errStr string) (int, bool) {
	if m := reCmdExit.FindStringSubmatch(result); m != nil {
		code, err := strconv.Atoi(m[1])
		return code, err == nil
	}
	if m := reErrExit.FindStringSubmatch(errStr); m != nil {
		code, err := strconv.Atoi(m[1])
		return code, err == nil
	}
	return 0, false
}
