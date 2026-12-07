package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/team/scrum"
	"github.com/nobretech/nobreai-cockpit/internal/team/store"
)

// ChatMessage é um turno da conversa no chat de produto.
type ChatMessage struct {
	Role    string `json:"role"`    // user | assistant
	Content string `json:"content"`
}

// ChatDraft é o rascunho estruturado de card sugerido pelo assistente.
type ChatDraft struct {
	Title    string   `json:"title"`
	Goal     string   `json:"goal"`
	DoneWhen string   `json:"done_when"`
	Type     string   `json:"type"` // historia | bug | tarefa
	Criteria []string `json:"criteria"`
}

// ChatResponse é a resposta de POST /api/chat.
type ChatResponse struct {
	Reply string     `json:"reply"`
	Draft *ChatDraft `json:"draft,omitempty"`
	Agent string     `json:"agent,omitempty"`
}

// ChatRunner executa o agente de terminal por baixo do chat de produto.
type ChatRunner interface {
	Ask(ctx context.Context, prompt string) (reply string, agent string, err error)
}

// CLIChatRunner executa um agente CLI local (claude, agy ou kiro-cli) sem
// ferramentas em um diretório temporário vazio.
type CLIChatRunner struct{}

func findAgentBin() (kind, bin string) {
	home, _ := os.UserHomeDir()
	localBin := filepath.Join(home, ".local", "bin")
	for _, k := range []string{"claude", "agy", "kiro-cli"} {
		if p, err := exec.LookPath(k); err == nil {
			return k, p
		}
		cand := filepath.Join(localBin, k)
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return k, cand
		}
	}
	return "", ""
}

func cleanAgentEnv() []string {
	var out []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		switch k {
		case "NOBRE_RESUME", "NOBRE_AGENT_PID":
			continue
		}
		out = append(out, kv)
	}
	return out
}

func (CLIChatRunner) Ask(ctx context.Context, prompt string) (string, string, error) {
	kind, bin := findAgentBin()
	if bin == "" {
		return "", "", errors.New("nenhum agente CLI encontrado (instale claude, agy ou kiro-cli)")
	}
	dir, err := os.MkdirTemp("", "nobre-team-chat-*")
	if err != nil {
		return "", kind, err
	}
	defer os.RemoveAll(dir)

	var argv []string
	switch kind {
	case "claude":
		argv = []string{bin, "-p", prompt,
			"--output-format", "text",
			"--tools", "",
			"--strict-mcp-config",
			"--disable-slash-commands",
			"--no-session-persistence",
			"--settings", `{"disableAllHooks":true}`,
		}
	case "agy":
		argv = []string{bin, "-p", prompt,
			"--output-format", "text",
			"--mode", "plan",
			"--disable-slash-commands",
			"--print-timeout", "90s",
		}
	case "kiro-cli":
		argv = []string{bin, "chat", "--no-interactive", prompt}
	}

	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Env = cleanAgentEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", kind, fmt.Errorf("%s falhou: %s", kind, msg)
	}
	return strings.TrimSpace(stdout.String()), kind, nil
}

const productChatSystem = `Você é o assistente de produto do NobreAI Cockpit.
Ajude a pessoa de produto a refinar uma ideia em um card claro para enviar a um engenheiro.
Responda SEMPRE em português do Brasil, de forma concisa e direta.

Responda EXCLUSIVAMENTE com um objeto JSON válido (sem texto fora do JSON) no formato:
{
  "reply": "sua resposta conversacional para a pessoa de produto",
  "draft": {
    "title": "título curto e acionável (máx 80 chars)",
    "goal": "objetivo claro em 1-2 frases",
    "done_when": "como saber que está concluído",
    "type": "historia",
    "criteria": ["critério de aceite 1", "critério de aceite 2"]
  }
}

Regras:
- "type" deve ser "historia", "bug" ou "tarefa".
- Se o pedido ainda estiver muito vago, faça 1 ou 2 perguntas rápidas em "reply" e omita "draft" (ou envie um rascunho inicial para a pessoa ajustar).
- Quando o pedido já tiver substância mínima (o que fazer e por quê), SEMPRE preencha "draft" com um rascunho pronto para envio ao engenheiro.`

func buildChatPrompt(msgs []ChatMessage, projects []store.Project, members []store.Member) string {
	var b strings.Builder
	b.WriteString(productChatSystem)
	b.WriteString("\n\nContexto do time:\n")
	if len(projects) > 0 {
		b.WriteString("- Projetos: ")
		names := make([]string, 0, len(projects))
		for _, p := range projects {
			names = append(names, p.Name)
		}
		b.WriteString(strings.Join(names, ", "))
		b.WriteString("\n")
	}
	if len(members) > 0 {
		b.WriteString("- Membros: ")
		names := make([]string, 0, len(members))
		for _, m := range members {
			names = append(names, m.Name)
		}
		b.WriteString(strings.Join(names, ", "))
		b.WriteString("\n")
	}
	b.WriteString("\nConversa:\n")
	for _, m := range msgs {
		role := "Produto"
		if m.Role == "assistant" {
			role = "Assistente"
		}
		fmt.Fprintf(&b, "%s: %s\n", role, strings.TrimSpace(m.Content))
	}
	b.WriteString("\nResponda agora somente com o JSON:")
	return b.String()
}

// parseChatOutput extrai {reply, draft} do texto retornado pelo CLI (aceita JSON
// puro, JSON dentro de bloco ```json ... ``` ou texto livre como fallback).
func parseChatOutput(raw string) ChatResponse {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ChatResponse{Reply: "Não recebi resposta do agente. Tente novamente."}
	}
	tryJSON := func(cand string) (ChatResponse, bool) {
		var out ChatResponse
		if err := json.Unmarshal([]byte(cand), &out); err == nil && strings.TrimSpace(out.Reply) != "" {
			if out.Draft != nil && strings.TrimSpace(out.Draft.Title) == "" {
				out.Draft = nil
			}
			if out.Draft != nil {
				switch out.Draft.Type {
				case "historia", "bug", "tarefa":
				default:
					out.Draft.Type = "historia"
				}
				if out.Draft.Criteria == nil {
					out.Draft.Criteria = []string{}
				}
			}
			return out, true
		}
		return ChatResponse{}, false
	}
	if out, ok := tryJSON(s); ok {
		return out
	}
	if i := strings.Index(s, "{"); i >= 0 {
		if j := strings.LastIndex(s, "}"); j > i {
			if out, ok := tryJSON(s[i : j+1]); ok {
				return out
			}
		}
	}
	return ChatResponse{Reply: s}
}

func (s *server) productChat(w http.ResponseWriter, r *http.Request, me store.Member) {
	var in struct {
		Messages []ChatMessage `json:"messages"`
	}
	if !decode(w, r, &in) {
		return
	}
	if len(in.Messages) == 0 {
		writeError(w, http.StatusBadRequest, "envie pelo menos uma mensagem")
		return
	}
	if len(in.Messages) > 30 {
		in.Messages = in.Messages[len(in.Messages)-30:]
	}
	projects, _ := s.st.ListProjects()
	members, _ := s.st.ListMembers()
	prompt := buildChatPrompt(in.Messages, projects, members)

	runner := s.deps.ChatRunner
	if runner == nil {
		runner = CLIChatRunner{}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()

	raw, agent, err := runner.Ask(ctx, prompt)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	resp := parseChatOutput(raw)
	resp.Agent = agent
	writeJSON(w, http.StatusOK, resp)
}

func (s *server) chatDispatch(w http.ResponseWriter, r *http.Request, me store.Member) {
	var in struct {
		ProjectID  *int64   `json:"project_id"`
		AssigneeID *int64   `json:"assignee_id"`
		Title      string   `json:"title"`
		Goal       string   `json:"goal"`
		DoneWhen   string   `json:"done_when"`
		Type       string   `json:"type"`
		Criteria   []string `json:"criteria"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !s.allow(w, me, scrum.EditarBacklog, scrum.Alvo{}) {
		return
	}
	if in.AssigneeID == nil || *in.AssigneeID <= 0 {
		writeError(w, http.StatusBadRequest, "escolha um engenheiro para receber o card")
		return
	}
	if strings.TrimSpace(in.Title) == "" {
		writeError(w, http.StatusBadRequest, "o título do card é obrigatório")
		return
	}
	typ := strings.TrimSpace(in.Type)
	if typ == "" {
		typ = "historia"
	}
	criteria := make([]string, 0, len(in.Criteria)+1)
	for _, c := range in.Criteria {
		if t := strings.TrimSpace(c); t != "" {
			criteria = append(criteria, t)
		}
	}
	if dw := strings.TrimSpace(in.DoneWhen); dw != "" && len(criteria) == 0 {
		criteria = append(criteria, dw)
	}
	now := s.deps.Now()
	card, err := s.st.CreateCard(store.NewCard{
		ProjectID:  in.ProjectID,
		Title:      in.Title,
		Goal:       in.Goal,
		AssigneeID: in.AssigneeID,
		Type:       typ,
		Criteria:   criteria,
	}, me.ID, origem, now)
	if err != nil {
		fail(w, err, conflito(err, "não foi possível criar o card"))
		return
	}
	triage, err := s.st.CreateTriage(card.ID, *in.AssigneeID, me.ID, now)
	if err != nil {
		fail(w, err, "")
		return
	}
	s.filtraCusto(me, &card)
	writeJSON(w, http.StatusCreated, map[string]any{
		"card":   card,
		"triage": triage,
	})
}

func (s *server) listTriages(w http.ResponseWriter, r *http.Request, me store.Member) {
	items, err := s.st.ListTriages(30)
	if err != nil {
		fail(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *server) markTriageSeen(w http.ResponseWriter, r *http.Request, me store.Member) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "id inválido")
		return
	}
	if err := s.st.MarkTriageSeen(id, s.deps.Now()); err != nil {
		fail(w, err, "")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
