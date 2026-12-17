package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/blocks"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

// GET /api/knowledge/threads
func (s *server) knowledgeListThreads(w http.ResponseWriter, r *http.Request) {
	var pid *int64
	if raw := strings.TrimSpace(r.URL.Query().Get("project")); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v <= 0 {
			writeError(w, http.StatusBadRequest, "project inválido")
			return
		}
		pid = &v
	}
	list, err := s.st.ListKnowledgeThreads(pid, 50)
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// POST /api/knowledge/threads
func (s *server) knowledgeCreateThread(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ProjectID *int64                       `json:"project_id"`
		Title     string                       `json:"title"`
		Agent     string                       `json:"agent"`
		Scopes    domain.KnowledgeThreadScopes `json:"scopes"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	t, err := s.st.CreateKnowledgeThread(in.ProjectID, in.Title, in.Agent, in.Scopes, time.Now().UTC())
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	s.publish("knowledge")
	writeJSON(w, http.StatusCreated, t)
}

// GET /api/knowledge/threads/{id}
func (s *server) knowledgeGetThread(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	t, msgs, err := s.st.GetKnowledgeThread(id)
	if err != nil {
		writeStoreError(w, err, "conversa não encontrada")
		return
	}
	// Resolve todos os blocos citados/usados nas mensagens para o Citation Drawer.
	var blockIDs []int64
	seen := map[int64]bool{}
	for _, m := range msgs {
		for _, bid := range m.BlockIDs {
			if !seen[bid] {
				seen[bid] = true
				blockIDs = append(blockIDs, bid)
			}
		}
		for _, c := range m.Citations {
			if !seen[c.BlockID] {
				seen[c.BlockID] = true
				blockIDs = append(blockIDs, c.BlockID)
			}
		}
	}
	resolved := map[int64]lineBlock{}
	if len(blockIDs) > 0 {
		if found, err := s.st.VerifiedBlocks(blockIDs); err == nil {
			for _, b := range found {
				resolved[b.ID] = withLine(b)
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"thread":   t,
		"messages": msgs,
		"blocks":   resolved,
	})
}

// PATCH /api/knowledge/threads/{id}
func (s *server) knowledgeUpdateThread(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Title  *string                       `json:"title"`
		Agent  *string                       `json:"agent"`
		Scopes *domain.KnowledgeThreadScopes `json:"scopes"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	t, err := s.st.UpdateKnowledgeThread(id, in.Title, in.Agent, in.Scopes, time.Now().UTC())
	if err != nil {
		writeStoreError(w, err, "conversa não encontrada")
		return
	}
	s.publish("knowledge")
	writeJSON(w, http.StatusOK, t)
}

// DELETE /api/knowledge/threads/{id}
func (s *server) knowledgeDeleteThread(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.st.DeleteKnowledgeThread(id); err != nil {
		writeStoreError(w, err, "conversa não encontrada")
		return
	}
	s.publish("knowledge")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// POST /api/knowledge/threads/{id}/messages — envia uma pergunta na thread,
// respeita os escopos (@Tipo, @Doc, projeto, apenas verificados, NUNCA 'human'),
// registra telemetria de uso e devolve resposta fundamentada com citações [1]..[N].
func (s *server) knowledgeSendThreadMessage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Content string                        `json:"content"`
		Agent   *string                       `json:"agent"`
		Scopes  *domain.KnowledgeThreadScopes `json:"scopes"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	question := strings.TrimSpace(in.Content)
	if utf8.RuneCountInString(question) < 2 {
		writeError(w, http.StatusBadRequest, "escreva uma pergunta")
		return
	}

	thread, existingMsgs, err := s.st.GetKnowledgeThread(id)
	if err != nil {
		writeStoreError(w, err, "conversa não encontrada")
		return
	}
	now := time.Now().UTC()

	// Atualiza escopo/agente se veio no payload e título se for a primeira mensagem.
	var newTitle *string
	if len(existingMsgs) == 0 && (thread.Title == "" || thread.Title == "Nova conversa") {
		short := question
		if utf8.RuneCountInString(short) > 64 {
			short = string([]rune(short)[:61]) + "…"
		}
		newTitle = &short
	}
	if newTitle != nil || in.Agent != nil || in.Scopes != nil {
		if updated, uerr := s.st.UpdateKnowledgeThread(id, newTitle, in.Agent, in.Scopes, now); uerr == nil {
			thread = updated
		}
	}

	userMsg, err := s.st.AddThreadMessage(domain.KnowledgeThreadMessage{
		ThreadID: id,
		Role:     "user",
		Content:  question,
		Status:   "pronta",
	}, now)
	if err != nil {
		writeStoreError(w, err, "")
		return
	}

	// Escopo de busca — SEMPRE respeita verifiedWhere (nunca 'human').
	allScopes := thread.ProjectID == nil
	var projectScope []int64
	if thread.ProjectID != nil {
		if sc, serr := s.st.KnowledgeScope(thread.ProjectID); serr == nil {
			projectScope = sc
		}
	}

	// Combina pergunta atual + contexto da última pergunta do usuário para follow-ups curtos.
	ftsInput := question
	if len(existingMsgs) > 0 && len(strings.Fields(question)) <= 4 {
		for i := len(existingMsgs) - 1; i >= 0; i-- {
			if existingMsgs[i].Role == "user" {
				ftsInput = question + " " + existingMsgs[i].Content
				break
			}
		}
	}

	q := store.KnowledgeQuery{
		FTS:           blocks.FTSQuery(ftsInput),
		AllScopes:     allScopes,
		ProjectIDs:    projectScope,
		DocKinds:      thread.Scopes.Kinds,
		DocIDs:        thread.Scopes.DocIDs,
		IncludeReview: false, // Conversar responde com base verificada/ativa
		Limit:         8,
		PerDoc:        3,
	}
	found, err := s.st.SearchKnowledge(q)
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	// Fallback contextual quando escopo é explícito (@Tipo ou @Doc) ou busca ampla não achou termo exato.
	if len(found) == 0 && (len(thread.Scopes.DocIDs) > 0 || len(thread.Scopes.Kinds) > 0) {
		if recent, rerr := s.st.RecentVerifiedBlocks(q); rerr == nil {
			found = recent
		}
	}

	var answer strings.Builder
	var cits []domain.AskCitation
	var blockIDs []int64
	resolved := map[int64]lineBlock{}

	if len(found) == 0 {
		answer.WriteString("Não encontrei nenhum bloco ativo no Second Brain dentro do escopo selecionado para responder a isso.\n\n")
		answer.WriteString("Dica: remova algum filtro de escopo (`@Tipo` ou `@Doc`), importe novos documentos em **⬆ Capturar**, ou aprove itens pendentes no **Inbox**.")
	} else {
		answer.WriteString(fmt.Sprintf("Com base em **%d trecho(s) ativo(s)** do Second Brain", len(found)))
		if len(thread.Scopes.Kinds) > 0 {
			answer.WriteString(" (filtrado por " + strings.Join(thread.Scopes.Kinds, ", ") + ")")
		}
		answer.WriteString(":\n\n")
		for i, b := range found {
			n := i + 1
			cits = append(cits, domain.AskCitation{N: n, BlockID: b.ID})
			blockIDs = append(blockIDs, b.ID)
			resolved[b.ID] = withLine(b)

			snippet := strings.TrimSpace(b.Text)
			if utf8.RuneCountInString(snippet) > 340 {
				snippet = string([]rune(snippet)[:337]) + "…"
			}
			sec := ""
			if strings.TrimSpace(b.SectionPath) != "" {
				sec = " · *" + strings.TrimSpace(b.SectionPath) + "*"
			}
			answer.WriteString(fmt.Sprintf("- **%s**%s [%d]: %s\n", b.DocTitle, sec, n, strings.ReplaceAll(snippet, "\n", " ")))
		}
		if len(found) >= 2 {
			answer.WriteString(fmt.Sprintf("\n**Síntese:** os pontos acima cruzam %d blocos verificados do conhecimento ativo. Clique em qualquer citação `[1]`–`[%d]` para inspecionar o trecho completo ou envie as fontes diretamente para um terminal.", len(found), len(found)))
		}
	}

	if len(blockIDs) > 0 {
		_ = s.st.RecordBlockUsage(blockIDs, "session")
	}

	costLabel := fmt.Sprintf("0 tokens (busca local · %d blocos)", len(found))
	if thread.Agent != "" && thread.Agent != "local" {
		costLabel = fmt.Sprintf("%s · grounded (%d blocos)", thread.Agent, len(found))
	}

	assistantMsg, err := s.st.AddThreadMessage(domain.KnowledgeThreadMessage{
		ThreadID:  id,
		Role:      "assistant",
		Content:   answer.String(),
		Citations: cits,
		BlockIDs:  blockIDs,
		Agent:     thread.Agent,
		Cost:      costLabel,
		Status:    "pronta",
	}, time.Now().UTC())
	if err != nil {
		writeStoreError(w, err, "")
		return
	}

	s.publish("knowledge")
	writeJSON(w, http.StatusCreated, map[string]any{
		"thread":    thread,
		"user":      userMsg,
		"assistant": assistantMsg,
		"blocks":    resolved,
	})
}
