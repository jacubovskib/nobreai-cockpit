package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/team/cardmd"
	"github.com/nobretech/nobreai-cockpit/internal/team/scrum"
	"github.com/nobretech/nobreai-cockpit/internal/team/store"
)

const (
	msgNaoRevisao = "o card não está em Revisão"
	msgRespondida = "a pergunta já foi respondida"
	msgCancelado  = "o card já foi cancelado"
	msgRemovido   = "esse membro foi removido e não pode ser responsável"
	msgDescida    = "disponível quando a descida chegar (plano 2b)"
)

func parseID(w http.ResponseWriter, s string) (int64, bool) {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "filtro inválido")
		return 0, false
	}
	return n, true
}

func (s *server) listCards(w http.ResponseWriter, r *http.Request, me store.Member) {
	q := r.URL.Query()
	var f store.CardFilter
	if v := q.Get("project"); v != "" {
		id, ok := parseID(w, v)
		if !ok {
			return
		}
		f.ProjectID = &id
	}
	if v := q.Get("assignee"); v != "" {
		id, ok := parseID(w, v)
		if !ok {
			return
		}
		f.AssigneeID = &id
	}
	if v := q.Get("column"); v != "" {
		col := domain.Column(v)
		valid := false
		for _, c := range domain.Columns {
			valid = valid || c == col
		}
		if !valid {
			writeError(w, http.StatusBadRequest, "coluna inválida")
			return
		}
		f.Column = &col
	}
	f.Canceled = q.Get("canceled") == "1"
	cards, err := s.st.ListCards(f)
	if err != nil {
		fail(w, err, "")
		return
	}
	ptrs := make([]*store.Card, len(cards))
	for i := range cards {
		ptrs[i] = &cards[i]
	}
	s.filtraCusto(me, ptrs...)
	writeJSON(w, http.StatusOK, cards)
}

// filtraCusto é o único chamador de store.FilterCost: toda resposta que leva card passa por aqui.
func (s *server) filtraCusto(me store.Member, cs ...*store.Card) {
	store.FilterCost(scrumMember(me), s.can, cs...)
}

// conflito escolhe a mensagem do 409: a do próprio erro, quando ele traz uma
// (ErrConflict embrulhado com texto), senão a padrão do chamador.
func conflito(err error, padrao string) string {
	if msg := strings.TrimPrefix(err.Error(), store.ErrConflict.Error()+": "); msg != err.Error() {
		return msg
	}
	return padrao
}

func (s *server) createCard(w http.ResponseWriter, r *http.Request, me store.Member) {
	var in struct {
		ProjectID  int64    `json:"project_id"`
		Title      string   `json:"title"`
		Goal       string   `json:"goal"`
		DoneWhen   string   `json:"done_when"`
		AssigneeID *int64   `json:"assignee_id"`
		Type       string   `json:"type"`
		ParentID   *int64   `json:"parent_id"`
		Priority   string   `json:"priority"`
		Points     *float64 `json:"points"`
		Labels     []string `json:"labels"`
	}
	// O corpo é lido antes do allow só para saber a ação; quem decide é o allow.
	if !decode(w, r, &in) {
		return
	}
	acao := scrum.EditarBacklog
	if in.Type == string(domain.TypeEpico) {
		acao = scrum.EditarEpico
	}
	if !s.allow(w, me, acao, scrum.Alvo{}) {
		return
	}
	if strings.TrimSpace(in.Title) == "" {
		writeError(w, http.StatusBadRequest, "o título não pode ser vazio")
		return
	}
	c, err := s.st.CreateCard(store.NewCard{ProjectID: in.ProjectID, Title: in.Title, Goal: in.Goal,
		DoneWhen: in.DoneWhen, AssigneeID: in.AssigneeID, Type: in.Type, ParentID: in.ParentID,
		Priority: in.Priority, Points: in.Points, Labels: in.Labels}, me.ID, origem, s.deps.Now())
	if err != nil {
		fail(w, err, conflito(err, msgRemovido))
		return
	}
	s.filtraCusto(me, &c)
	writeJSON(w, http.StatusCreated, c)
}

// membrosDoCard reúne (inclusive removidos) todos os membros citados no card,
// nas mudanças e nas perguntas, para os nomes continuarem aparecendo.
func (s *server) membrosDoCard(c store.Card, chs []store.Change, qs []store.Question) (map[int64]store.Member, error) {
	ids := map[int64]bool{c.CreatedBy: true, c.Title.UpdatedBy: true, c.Goal.UpdatedBy: true, c.DoneWhen.UpdatedBy: true}
	for _, p := range []*int64{c.AssigneeID, c.AssignedBy} {
		if p != nil {
			ids[*p] = true
		}
	}
	for _, ch := range chs {
		ids[ch.MemberID] = true
		if ch.Field == "assignee_id" {
			for _, v := range []string{ch.Old, ch.New} {
				if n, err := strconv.ParseInt(v, 10, 64); err == nil {
					ids[n] = true
				}
			}
		}
	}
	for _, q := range qs {
		ids[q.AuthorID] = true
		if q.AnsweredBy != nil {
			ids[*q.AnsweredBy] = true
		}
	}
	out := map[int64]store.Member{}
	for id := range ids {
		m, err := s.st.MemberByID(id)
		if err != nil {
			if err == store.ErrNotFound {
				continue
			}
			return nil, err
		}
		out[id] = m
	}
	return out, nil
}

func (s *server) getCard(w http.ResponseWriter, r *http.Request, me store.Member) {
	c, err := s.st.Card(r.PathValue("key"))
	if err != nil {
		fail(w, err, "")
		return
	}
	qs, err := s.st.Questions(c.ID)
	if err != nil {
		fail(w, err, "")
		return
	}
	chs, err := s.st.Changes(c.ID)
	if err != nil {
		fail(w, err, "")
		return
	}
	ms, err := s.membrosDoCard(c, chs, qs)
	if err != nil {
		fail(w, err, "")
		return
	}
	// Mesmas contagens da listagem.
	for _, q := range qs {
		if q.AnsweredAt == nil {
			c.OpenQuestions++
			if q.AddressedTo == "product" {
				c.OpenQuestionsForProduct++
			}
		}
	}
	s.filtraCusto(me, &c)
	writeJSON(w, http.StatusOK, map[string]any{"card": c, "questions": qs, "changes": chs, "members_by_id": ms})
}

func (s *server) patchCard(w http.ResponseWriter, r *http.Request, me store.Member) {
	var in struct {
		Title      *string         `json:"title"`
		Goal       *string         `json:"goal"`
		DoneWhen   *string         `json:"done_when"`
		AssigneeID json.RawMessage `json:"assignee_id"` // ausente = não mexe; null = limpa
		Type       *string         `json:"type"`
		ParentID   json.RawMessage `json:"parent_id"` // ausente = não mexe; null = tira do épico
		Priority   *string         `json:"priority"`
		Points     json.RawMessage `json:"points"` // ausente = não mexe; null = sem pontos
		Labels     *[]string       `json:"labels"`
	}
	// O corpo e o card são lidos antes do allow só para saber a ação; quem decide é o allow.
	if !decode(w, r, &in) {
		return
	}
	acao := scrum.EditarBacklog
	if in.Type != nil && *in.Type == string(domain.TypeEpico) {
		acao = scrum.EditarEpico
	} else if cur, err := s.st.Card(r.PathValue("key")); err == nil && cur.Type == string(domain.TypeEpico) {
		acao = scrum.EditarEpico
	}
	if !s.allow(w, me, acao, scrum.Alvo{}) {
		return
	}
	if in.Title != nil && strings.TrimSpace(*in.Title) == "" {
		writeError(w, http.StatusBadRequest, "o título não pode ser vazio")
		return
	}
	if in.AssigneeID != nil && s.cardSincronizado(w, r.PathValue("key")) {
		return
	}
	p := store.CardPatch{Title: in.Title, Goal: in.Goal, DoneWhen: in.DoneWhen,
		Type: in.Type, Priority: in.Priority, Labels: in.Labels}
	if in.ParentID != nil {
		var id *int64
		if err := json.Unmarshal(in.ParentID, &id); err != nil {
			writeError(w, http.StatusBadRequest, "parent_id inválido")
			return
		}
		p.ParentID = &id
	}
	if in.Points != nil {
		var pts *float64
		if err := json.Unmarshal(in.Points, &pts); err != nil {
			writeError(w, http.StatusBadRequest, "points inválido")
			return
		}
		p.Points = &pts
	}
	if in.AssigneeID != nil {
		var id *int64
		if err := json.Unmarshal(in.AssigneeID, &id); err != nil {
			writeError(w, http.StatusBadRequest, "assignee_id inválido")
			return
		}
		p.AssigneeID = &id
	}
	c, chs, err := s.st.PatchCard(r.PathValue("key"), p, me.ID, origem, s.deps.Now())
	if err != nil {
		fail(w, err, conflito(err, msgRemovido))
		return
	}
	s.filtraCusto(me, &c)
	writeJSON(w, http.StatusOK, map[string]any{"card": c, "changes": chs})
}

// msgTransicao escolhe a mensagem do 409 de aprovar/devolver: card cancelado
// ou fora de Revisão.
func (s *server) msgTransicao(key string, err error) string {
	if msg := conflito(err, ""); msg != "" {
		return msg
	}
	if errors.Is(err, store.ErrConflict) {
		if c, e := s.st.Card(key); e == nil && c.CanceledAt != nil {
			return "o card foi cancelado"
		}
	}
	return msgNaoRevisao
}

func (s *server) approve(w http.ResponseWriter, r *http.Request, me store.Member) {
	if !s.allow(w, me, scrum.Aceitar, scrum.Alvo{}) {
		return
	}
	c, err := s.st.Approve(r.PathValue("key"), me.ID, origem, s.deps.Now())
	if err != nil {
		fail(w, err, s.msgTransicao(r.PathValue("key"), err))
		return
	}
	s.filtraCusto(me, &c)
	writeJSON(w, http.StatusOK, c)
}

func (s *server) returnCard(w http.ResponseWriter, r *http.Request, me store.Member) {
	if !s.allow(w, me, scrum.Devolver, scrum.Alvo{}) {
		return
	}
	var in struct {
		Question string `json:"question"`
	}
	if !decode(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Question) == "" {
		writeError(w, http.StatusBadRequest, "explique por que está devolvendo")
		return
	}
	c, q, err := s.st.Return(r.PathValue("key"), in.Question, me.ID, origem, s.deps.Now())
	if err != nil {
		fail(w, err, s.msgTransicao(r.PathValue("key"), err))
		return
	}
	s.filtraCusto(me, &c)
	writeJSON(w, http.StatusOK, map[string]any{"card": c, "question": q})
}

func (s *server) cancel(w http.ResponseWriter, r *http.Request, me store.Member) {
	if !s.allow(w, me, scrum.Cancelar, scrum.Alvo{}) {
		return
	}
	if s.cardSincronizado(w, r.PathValue("key")) {
		return
	}
	c, err := s.st.Cancel(r.PathValue("key"), me.ID, origem, s.deps.Now())
	if err != nil {
		fail(w, err, msgCancelado)
		return
	}
	s.filtraCusto(me, &c)
	writeJSON(w, http.StatusOK, c)
}

func (s *server) ask(w http.ResponseWriter, r *http.Request, me store.Member) {
	var in struct {
		Text        string `json:"text"`
		AddressedTo string `json:"addressed_to"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.AddressedTo != "product" && in.AddressedTo != "dev" {
		writeError(w, http.StatusBadRequest, "addressed_to deve ser product ou dev")
		return
	}
	if strings.TrimSpace(in.Text) == "" {
		writeError(w, http.StatusBadRequest, "a pergunta não pode ser vazia")
		return
	}
	c, err := s.st.Card(r.PathValue("key"))
	if err != nil {
		fail(w, err, "")
		return
	}
	q, err := s.st.AddQuestion(c.ID, me.ID, in.Text, origem, "product", in.AddressedTo, s.deps.Now())
	if err != nil {
		fail(w, err, "")
		return
	}
	writeJSON(w, http.StatusCreated, q)
}

func (s *server) answer(w http.ResponseWriter, r *http.Request, me store.Member) {
	var in struct {
		Answer string `json:"answer"`
	}
	if !decode(w, r, &in) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "não encontrado")
		return
	}
	if cur, err := s.st.Question(id); err == nil && cur.FromDevice {
		writeError(w, http.StatusConflict, msgDescida)
		return
	}
	q, err := s.st.AnswerQuestion(id, me.ID, in.Answer, origem, s.deps.Now())
	if err != nil {
		fail(w, err, msgRespondida)
		return
	}
	writeJSON(w, http.StatusOK, q)
}

func (s *server) markdown(w http.ResponseWriter, r *http.Request, me store.Member) {
	c, err := s.st.Card(r.PathValue("key"))
	if err != nil {
		fail(w, err, "")
		return
	}
	projs, err := s.st.ListProjects()
	if err != nil {
		fail(w, err, "")
		return
	}
	var proj store.Project
	for _, p := range projs {
		if p.ID == c.ProjectID {
			proj = p
		}
	}
	qs, err := s.st.Questions(c.ID)
	if err != nil {
		fail(w, err, "")
		return
	}
	chs, err := s.st.Changes(c.ID)
	if err != nil {
		fail(w, err, "")
		return
	}
	ms, err := s.membrosDoCard(c, chs, qs)
	if err != nil {
		fail(w, err, "")
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Write([]byte(cardmd.Render(c, proj, ms, qs)))
}

func (s *server) parseMarkdown(w http.ResponseWriter, r *http.Request, me store.Member) {
	var in struct {
		Text string `json:"text"`
	}
	if !decode(w, r, &in) {
		return
	}
	f := cardmd.Parse(in.Text)
	writeJSON(w, http.StatusOK, map[string]string{"title": f.Title, "goal": f.Goal, "done_when": f.DoneWhen})
}

// cardSincronizado responde 409 e devolve true se o card tem sincronização
// ativa: cancelar e trocar o responsável ainda não descem para o dispositivo.
// Card inexistente segue adiante para o store responder 404.
func (s *server) cardSincronizado(w http.ResponseWriter, key string) bool {
	c, err := s.st.Card(key)
	if err != nil || !c.Synced {
		return false
	}
	writeError(w, http.StatusConflict, msgDescida)
	return true
}
