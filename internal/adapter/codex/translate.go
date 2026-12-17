package codex

import (
	"encoding/json"
	"fmt"
	"log"
	"path/filepath"
	"strings"

	"github.com/nobretech/nobreai-cockpit/internal/agentcore"
)

// kinds traduz o nome do gancho do Codex; os demais eventos (PostModelRequest
// inclusive) só tocam a sessão (agentcore.Other).
var kinds = map[string]agentcore.Kind{
	"SessionStart":     agentcore.Started,
	"UserPromptSubmit": agentcore.Prompt,
	"PreToolUse":       agentcore.ToolBefore,
	"PostToolUse":      agentcore.ToolAfter,
	"Stop":             agentcore.TurnEnd,
	"SessionEnd":       agentcore.Ended,
}

// Translate traduz o gancho do Codex (event vazio: o hook_event_name do
// payload) para o evento do núcleo. PostModelRequest guarda o uso da chamada
// para takeUsage; SessionEnd descarta o que a sessão ainda tinha guardado.
func (a *Adapter) Translate(event string, raw []byte) (agentcore.Event, error) {
	var p payload
	if err := json.Unmarshal(raw, &p); err != nil {
		return agentcore.Event{}, fmt.Errorf("payload do hook inválido: %w", err)
	}
	if event == "" {
		event = p.HookEventName
	}
	ev := agentcore.Event{Kind: kinds[event], ProviderSessionID: p.SessionID, Cwd: p.Cwd, Source: p.Source,
		Prompt: p.Prompt, Reason: endReason(p.Reason), ReasonCode: p.Reason, TranscriptPath: p.TranscriptPath,
		SubagentID: p.AgentID, StopActive: p.StopHookActive}
	if p.ToolName != "" {
		ev.Tool = translateTool(p)
	}
	switch {
	case event == "PostModelRequest" && p.TokenUsage != nil:
		a.queueUsage(p.SessionID, modelUsage{ResponseID: p.ResponseID, Model: p.Model, Kind: p.Kind, AgentID: p.AgentID,
			Status: p.Status, Input: p.TokenUsage.Input, Cached: p.TokenUsage.Cached,
			CacheWrite: p.TokenUsage.CacheWrite, Output: p.TokenUsage.Output})
	case ev.Kind == agentcore.Ended:
		a.dropUsage(p.SessionID)
	}
	return ev, nil
}

// endReason é o motivo do fim no texto do Cockpit: "other" (o que o Codex
// manda ao sair) fica com o padrão do núcleo; outro motivo, como veio.
func endReason(code string) string {
	if code == "other" {
		return ""
	}
	return code
}

// translateTool mapeia as ferramentas do Codex: Bash é comando (sem código de
// saída: o Codex não o informa e ele nunca é inventado); apply_patch é edição
// dos arquivos citados no patch. Leitura de arquivo é feita pelo shell: não
// há ferramenta de leitura.
func translateTool(p payload) agentcore.Tool {
	t := agentcore.Tool{Name: p.ToolName, RawInput: p.ToolInput, RawOutput: p.ToolResponse,
		OutputBytes: int64(len(p.responseText()))}
	switch p.ToolName {
	case "Bash":
		t.Kind, t.Command = agentcore.ToolCommand, p.input().Command
	case "apply_patch":
		t.Kind = agentcore.ToolEdit
		if paths := patchPaths(p.input().Command, p.Cwd); len(paths) > 0 {
			t.Path = paths[0]
			if len(paths) > 1 {
				t.ExtraPaths = paths[1:]
			}
		}
	}
	return t
}

// patchHeaders são as linhas do apply_patch que citam um arquivo; o caminho
// vem logo depois do prefixo.
var patchHeaders = []string{"*** Update File: ", "*** Add File: ", "*** Delete File: ", "*** Move to: "}

// patchPaths devolve os arquivos que o patch toca (o destino de um "Move to"
// inclusive), na ordem do patch e sem repetir, resolvidos contra cwd quando
// relativos. Só valem cabeçalhos no começo da linha: dentro de um trecho as
// linhas começam com "+", "-" ou espaço.
func patchPaths(patch, cwd string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(patch, "\n") {
		line = strings.TrimRight(line, "\r")
		for _, h := range patchHeaders {
			rest, ok := strings.CutPrefix(line, h)
			if !ok {
				continue
			}
			path := strings.TrimSpace(rest)
			if path == "" {
				break
			}
			if cwd != "" && !filepath.IsAbs(path) {
				path = filepath.Join(cwd, path)
			}
			if !seen[path] {
				seen[path] = true
				out = append(out, path)
			}
			break
		}
	}
	return out
}

// maxQueuedUsage limita o uso guardado por sessão: passando dele, os mais
// antigos são descartados.
const maxQueuedUsage = 256

// modelUsage é o uso de uma chamada de modelo (PostModelRequest), como o
// Codex o informa: Input já inclui Cached e CacheWrite; Output já inclui o
// raciocínio. Kind ("sampling"...) e AgentID (subagente) dizem de que chamada
// é; Status, se completou.
type modelUsage struct {
	ResponseID, Model, Kind, AgentID, Status string
	Input, Cached, CacheWrite, Output        int64
}

func (a *Adapter) queueUsage(sessionID string, u modelUsage) {
	if sessionID == "" {
		return
	}
	a.usageMu.Lock()
	defer a.usageMu.Unlock()
	a.usage[sessionID] = capUsage(sessionID, append(a.usage[sessionID], u))
}

// capUsage corta a fila no limite, descartando os mais antigos (com uma linha
// no log).
func capUsage(sessionID string, q []modelUsage) []modelUsage {
	if len(q) <= maxQueuedUsage {
		return q
	}
	log.Printf("hook codex: fila de uso da sessão %s passou de %d; %d chamada(s) mais antiga(s) descartada(s)",
		sessionID, maxQueuedUsage, len(q)-maxQueuedUsage)
	return append([]modelUsage(nil), q[len(q)-maxQueuedUsage:]...)
}

// requeueUsage devolve ao começo da fila o lote que não foi gravado, antes do
// que chegou enquanto isso; o limite da fila continua valendo. Regravar é
// seguro: o uso é gravado por response_id.
func (a *Adapter) requeueUsage(sessionID string, us []modelUsage) {
	if sessionID == "" || len(us) == 0 {
		return
	}
	a.usageMu.Lock()
	defer a.usageMu.Unlock()
	q := append(append([]modelUsage(nil), us...), a.usage[sessionID]...)
	a.usage[sessionID] = capUsage(sessionID, q)
}

// takeUsage devolve e esvazia o uso guardado da sessão (id da sessão no
// Codex), na ordem em que chegou.
func (a *Adapter) takeUsage(sessionID string) []modelUsage {
	a.usageMu.Lock()
	defer a.usageMu.Unlock()
	q := a.usage[sessionID]
	delete(a.usage, sessionID)
	return q
}

// dropUsage esquece a fila da sessão no fim dela. Normalmente está vazia
// (cada PostModelRequest é gravado no próprio gancho); se não estiver, o uso
// se perde e fica uma linha no log.
func (a *Adapter) dropUsage(sessionID string) {
	a.usageMu.Lock()
	n := len(a.usage[sessionID])
	delete(a.usage, sessionID)
	a.usageMu.Unlock()
	if n > 0 {
		log.Printf("hook codex: fim da sessão %s com %d chamada(s) de modelo sem gravar; o uso delas se perdeu", sessionID, n)
	}
}
