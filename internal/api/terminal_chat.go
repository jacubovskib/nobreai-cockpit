package api

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/pty"
)

const (
	maxChatMessages    = 120
	maxChatToolInput   = 420
	maxTranscriptBytes = 8 << 20
)

type ChatToolCall struct {
	Name    string `json:"name"`
	Summary string `json:"summary"`
	Input   string `json:"input,omitempty"`
}

type ChatMessage struct {
	ID    string         `json:"id"`
	Role  string         `json:"role"` // "user" | "assistant" | "event"
	Text  string         `json:"text"`
	Tools []ChatToolCall `json:"tools,omitempty"`
	At    string         `json:"at,omitempty"`
}

type TerminalChatResponse struct {
	TerminalID string        `json:"terminal_id"`
	SessionID  string        `json:"session_id,omitempty"`
	Source     string        `json:"source"` // "transcript" | "events" | "none"
	Agent      string        `json:"agent"`
	Model      string        `json:"model,omitempty"`
	Messages   []ChatMessage `json:"messages"`
}

// terminalMessages: GET /api/terminals/{id}/messages lê o transcript JSONL da
// sessão ligada ao terminal (ou faz fallback para eventos da sessão).
func (s *server) terminalMessages(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	tm, ok := s.deps.Terminals.Get(id)
	if !ok {
		writeError(w, http.StatusNotFound, msgTerminalMissing)
		return
	}
	resp := s.buildTerminalChatResponse(tm, strings.TrimSpace(r.URL.Query().Get("session")))
	writeJSON(w, http.StatusOK, resp)
}

func (s *server) buildTerminalChatResponse(tm *pty.Terminal, sessionHint string) TerminalChatResponse {
	info := tm.Info()
	resp := TerminalChatResponse{
		TerminalID: info.ID,
		Source:     "none",
		Agent:      info.Agent,
		Messages:   []ChatMessage{},
	}

	var sess *domain.Session
	if sessionHint != "" {
		if got, err := s.st.GetSession(sessionHint); err == nil {
			sess = &got
		}
	}
	if sess == nil && info.PID > 0 {
		if got, err := s.st.SessionByPID(info.PID); err == nil && got != nil {
			sess = got
		}
	}
	if sess == nil {
		return resp
	}

	resp.SessionID = sess.ID
	resp.Model = sess.Model
	if sess.Agent != "" {
		resp.Agent = sess.Agent
	}

	if sess.TranscriptPath != "" {
		if msgs, err := parseTranscriptJSONL(sess.TranscriptPath, maxChatMessages); err == nil && len(msgs) > 0 {
			resp.Source = "transcript"
			resp.Messages = msgs
			return resp
		}
	}

	if evs, err := s.st.SessionEvents([]string{sess.ID}, 80); err == nil && len(evs) > 0 {
		// SessionEvents retorna mais recente primeiro; invertimos para ordem cronológica.
		msgs := make([]ChatMessage, 0, len(evs))
		for i := len(evs) - 1; i >= 0; i-- {
			ev := evs[i]
			msgs = append(msgs, ChatMessage{
				ID:   fmt.Sprintf("ev-%d", ev.ID),
				Role: "event",
				Text: formatEventFallback(ev),
				At:   ev.At.UTC().Format(time.RFC3339),
			})
		}
		resp.Source = "events"
		resp.Messages = msgs
	}
	return resp
}

// terminalMessagesStream: GET /api/terminals/{id}/messages/stream transmite
// atualizações do chat via SSE assim que o transcript ou os eventos mudam.
func (s *server) terminalMessagesStream(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	tm, ok := s.deps.Terminals.Get(id)
	if !ok {
		writeError(w, http.StatusNotFound, msgTerminalMissing)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "stream não suportado")
		return
	}

	sessionHint := strings.TrimSpace(r.URL.Query().Get("session"))
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	var lastPayload []byte
	sendIfChanged := func(force bool) {
		resp := s.buildTerminalChatResponse(tm, sessionHint)
		b, err := json.Marshal(resp)
		if err != nil {
			return
		}
		if !force && bytes.Equal(b, lastPayload) {
			return
		}
		lastPayload = b
		fmt.Fprintf(w, "event: messages\ndata: %s\n\n", b)
		flusher.Flush()
	}

	sendIfChanged(true)

	var hubCh <-chan string
	if s.deps.Hub != nil {
		var cancel func()
		hubCh, cancel = s.deps.Hub.Subscribe()
		defer cancel()
	}

	poll := time.NewTicker(350 * time.Millisecond)
	defer poll.Stop()
	hb := time.NewTicker(20 * time.Second)
	defer hb.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case _, ok := <-hubCh:
			if !ok {
				hubCh = nil
				continue
			}
			sendIfChanged(false)
		case <-poll.C:
			sendIfChanged(false)
		case <-hb.C:
			fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}

// validateModelEffort valida e normaliza os campos opcionais model e effort.
func validateModelEffort(model, effort string) (string, string, error) {
	model = strings.TrimSpace(model)
	effort = strings.ToLower(strings.TrimSpace(effort))
	if utf8.RuneCountInString(model) > 80 || strings.IndexFunc(model, unicode.IsControl) >= 0 {
		return "", "", errors.New("modelo inválido")
	}
	switch effort {
	case "", "low", "medium", "high":
	default:
		return "", "", errors.New("esforço inválido (use low, medium ou high)")
	}
	return model, effort, nil
}

// resolveCheapestModel devolve o modelo mais econômico conhecido de cada agente.
func resolveCheapestModel(agent string) string {
	switch agent {
	case "claude":
		return "haiku"
	case "codex":
		return "gpt-6-luna"
	case "agy":
		return "flash"
	default:
		return ""
	}
}

// modelEffortArgs traduz model/effort nas flags do CLI de cada agente.
func modelEffortArgs(agent, model, effort string) []string {
	if model == "cheapest" {
		model = resolveCheapestModel(agent)
	}
	var args []string
	switch agent {
	case "claude":
		if model != "" {
			args = append(args, "--model", model)
		}
		if effort != "" {
			args = append(args, "--effort", effort)
		}
	case "codex":
		if model != "" {
			args = append(args, "--model", model)
		}
		if effort != "" {
			args = append(args, "-c", "model_reasoning_effort="+effort)
		}
	default:
		if model != "" {
			args = append(args, "--model", model)
		}
	}
	return args
}

// insertFlagsAfterBin insere flags logo após o binário (antes de "--" ou prompt).
func insertFlagsAfterBin(argv, flags []string) []string {
	if len(argv) == 0 || len(flags) == 0 {
		return argv
	}
	out := make([]string, 0, len(argv)+len(flags))
	out = append(out, argv[0])
	out = append(out, flags...)
	out = append(out, argv[1:]...)
	return out
}

// codexInlineFlag abre o Codex sem tela alternativa nem captura do mouse. Na
// tela alternativa o xterm da web não guarda histórico e a roda do mouse vira
// evento para o Codex (que quem só assiste nem chega a mandar): a resposta
// longa fica cortada na altura do PTY, sem como rolar.
const codexInlineFlag = "--no-alt-screen"

// ptyArgv é o argv do agente para um PTY do Cockpit: o do Codex ganha
// codexInlineFlag logo depois do binário (vale antes de "resume" também),
// uma vez só. Não muda a entrada.
func ptyArgv(agent string, argv []string) []string {
	if agent != "codex" || len(argv) == 0 {
		return argv
	}
	for _, a := range argv[1:] {
		if a == "--" {
			break
		}
		if a == codexInlineFlag {
			return argv
		}
	}
	return insertFlagsAfterBin(argv, []string{codexInlineFlag})
}

// terminalKey: POST /api/terminals/{id}/key envia teclas de controle rápidas
// (aprovar, recusar, Enter, Esc, Ctrl+C) para o PTY sem sair do modo Chat.
func (s *server) terminalKey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Key string `json:"key"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	var seq []byte
	switch in.Key {
	case "enter":
		seq = []byte("\r")
	case "esc":
		seq = []byte("\x1b")
	case "ctrl_c":
		seq = []byte("\x03")
	case "yes":
		seq = []byte("y\r")
	case "no":
		seq = []byte("n\r")
	default:
		writeError(w, http.StatusBadRequest, "tecla inválida")
		return
	}
	tm, ok := s.deps.Terminals.Get(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, msgTerminalMissing)
		return
	}
	switch err := tm.Write(seq); {
	case errors.Is(err, pty.ErrEnded):
		writeError(w, http.StatusConflict, "terminal encerrado")
		return
	case errors.Is(err, os.ErrDeadlineExceeded):
		writeError(w, http.StatusGatewayTimeout, "o agente não leu a entrada")
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, "não consegui enviar a tecla: "+err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// parseTranscriptJSONL lê arquivos JSONL de sessão (Claude Code, Codex ou
// formato genérico role/content) devolvendo até maxMsgs mensagens recentes.
func parseTranscriptJSONL(path string, maxMsgs int) ([]ChatMessage, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	// Se o arquivo for muito grande, lê apenas os últimos maxTranscriptBytes.
	if fi, err := f.Stat(); err == nil && fi.Size() > maxTranscriptBytes {
		if _, err := f.Seek(fi.Size()-maxTranscriptBytes, 0); err == nil {
			// Descarta a primeira linha possivelmente cortada.
			r := bufio.NewReader(f)
			_, _ = r.ReadBytes('\n')
			return scanTranscriptReader(r, maxMsgs), nil
		}
	}
	return scanTranscriptReader(bufio.NewReader(f), maxMsgs), nil
}

func scanTranscriptReader(r *bufio.Reader, maxMsgs int) []ChatMessage {
	var out []ChatMessage
	idx := 0
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			if msg, ok := parseTranscriptLine(line, idx); ok {
				out = append(out, msg)
				idx++
			}
		}
		if err != nil {
			break
		}
	}
	if maxMsgs > 0 && len(out) > maxMsgs {
		out = out[len(out)-maxMsgs:]
	}
	return out
}

type transcriptEnvelope struct {
	Type      string          `json:"type"`
	Role      string          `json:"role"`
	UUID      string          `json:"uuid"`
	Timestamp string          `json:"timestamp"`
	Content   json.RawMessage `json:"content"`
	Message   *struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	Payload *struct {
		Type    string          `json:"type"`
		Role    string          `json:"role"`
		Message string          `json:"message"`
		Content json.RawMessage `json:"content"`
	} `json:"payload"`
}

func parseTranscriptLine(line []byte, idx int) (ChatMessage, bool) {
	trimmed := strings.TrimSpace(string(line))
	if trimmed == "" || trimmed[0] != '{' {
		return ChatMessage{}, false
	}
	var env transcriptEnvelope
	if err := json.Unmarshal([]byte(trimmed), &env); err != nil {
		return ChatMessage{}, false
	}

	id := env.UUID
	if id == "" {
		id = fmt.Sprintf("m-%d", idx)
	}

	// 1. Formato Claude Code: {"type":"user"|"assistant", "message":{"role":..., "content":...}}
	if env.Message != nil && (env.Type == "user" || env.Type == "assistant" || env.Message.Role == "user" || env.Message.Role == "assistant") {
		role := normalizeRole(env.Message.Role, env.Type)
		if role == "" {
			return ChatMessage{}, false
		}
		text, tools := extractContent(env.Message.Content)
		if text == "" && len(tools) == 0 {
			return ChatMessage{}, false
		}
		return ChatMessage{ID: id, Role: role, Text: text, Tools: tools, At: env.Timestamp}, true
	}

	// 2. Formato Codex JSONL: response_item ou event_msg
	if env.Payload != nil {
		if env.Type == "response_item" && (env.Payload.Role == "user" || env.Payload.Role == "assistant") {
			text, tools := extractContent(env.Payload.Content)
			if text == "" && len(tools) == 0 {
				return ChatMessage{}, false
			}
			return ChatMessage{ID: id, Role: env.Payload.Role, Text: text, Tools: tools, At: env.Timestamp}, true
		}
		if env.Type == "event_msg" {
			switch env.Payload.Type {
			case "user_message":
				t := strings.TrimSpace(env.Payload.Message)
				if t != "" {
					return ChatMessage{ID: id, Role: "user", Text: t, At: env.Timestamp}, true
				}
			case "agent_message":
				t := strings.TrimSpace(env.Payload.Message)
				if t != "" {
					return ChatMessage{ID: id, Role: "assistant", Text: t, At: env.Timestamp}, true
				}
			}
		}
	}

	// 3. Formato genérico: {"role":"user"|"assistant", "content":...}
	if env.Role == "user" || env.Role == "assistant" {
		text, tools := extractContent(env.Content)
		if text == "" && len(tools) == 0 {
			return ChatMessage{}, false
		}
		return ChatMessage{ID: id, Role: env.Role, Text: text, Tools: tools, At: env.Timestamp}, true
	}

	return ChatMessage{}, false
}

func normalizeRole(role, fallback string) string {
	switch role {
	case "user", "assistant":
		return role
	}
	switch fallback {
	case "user", "assistant":
		return fallback
	}
	return ""
}

func extractContent(raw json.RawMessage) (string, []ChatToolCall) {
	if len(raw) == 0 {
		return "", nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return strings.TrimSpace(s), nil
	}
	var blocks []struct {
		Type  string          `json:"type"`
		Text  string          `json:"text"`
		Name  string          `json:"name"`
		Input json.RawMessage `json:"input"`
	}
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return "", nil
	}
	var parts []string
	var tools []ChatToolCall
	for _, b := range blocks {
		switch b.Type {
		case "text", "input_text", "output_text":
			if t := strings.TrimSpace(b.Text); t != "" {
				parts = append(parts, t)
			}
		case "tool_use":
			if b.Name == "" {
				continue
			}
			tools = append(tools, summarizeToolUse(b.Name, b.Input))
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n\n")), tools
}

func summarizeToolUse(name string, rawInput json.RawMessage) ChatToolCall {
	tc := ChatToolCall{Name: name}
	if len(rawInput) == 0 {
		return tc
	}
	var m map[string]any
	if err := json.Unmarshal(rawInput, &m); err == nil {
		for _, k := range []string{"command", "file_path", "path", "pattern", "query", "description", "url"} {
			if v, ok := m[k]; ok {
				if s := strings.TrimSpace(fmt.Sprint(v)); s != "" {
					tc.Summary = truncateText(s, 120)
					break
				}
			}
		}
	}
	tc.Input = truncateText(strings.TrimSpace(string(rawInput)), maxChatToolInput)
	return tc
}

func truncateText(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}

func formatEventFallback(ev domain.Event) string {
	if len(ev.Data) > 0 {
		var m map[string]any
		if err := json.Unmarshal(ev.Data, &m); err == nil {
			for _, k := range []string{"text", "summary", "command", "file_path", "path", "message", "tool"} {
				if v, ok := m[k]; ok {
					if s := strings.TrimSpace(fmt.Sprint(v)); s != "" {
						if ev.Kind != "" && k != "text" && k != "summary" {
							return ev.Kind + ": " + truncateText(s, 180)
						}
						return truncateText(s, 220)
					}
				}
			}
		}
	}
	return ev.Kind
}
