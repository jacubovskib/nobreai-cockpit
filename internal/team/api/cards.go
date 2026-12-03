package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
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
		ProjectID    *int64   `json:"project_id"` // ausente ou null = sem projeto (só item)
		Title        string   `json:"title"`
		Goal         string   `json:"goal"`
		DoneWhen     string   `json:"done_when"`
		AssigneeID   *int64   `json:"assignee_id"`
		Type         string   `json:"type"`
		ParentID     *int64   `json:"parent_id"`
		Priority     string   `json:"priority"`
		Points       *float64 `json:"points"`
		Labels       []string `json:"labels"`
		Criteria     []string `json:"criteria"`
		SprintID     *int64   `json:"sprint_id"`
		CreatedVia   string   `json:"created_via"`
		Origin       string   `json:"origin"` // web | markdown
		EpicColor    string   `json:"epic_color"`
		TargetSprint *int     `json:"target_sprint"`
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
		Priority: in.Priority, Points: in.Points, Labels: in.Labels,
		Criteria: in.Criteria, SprintID: in.SprintID, CreatedVia: in.CreatedVia, Origin: in.Origin,
		EpicColor: in.EpicColor, TargetSprint: in.TargetSprint}, me.ID, origem, s.deps.Now())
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
	crit, err := s.criteriosDoItem(c)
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
	writeJSON(w, http.StatusOK, map[string]any{"card": c, "questions": qs, "changes": chs, "criteria": crit, "members_by_id": ms})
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
		// ausente = não mexe; null = sem projeto (só item), sem meta.
		ProjectID    json.RawMessage `json:"project_id"`
		EpicColor    *string         `json:"epic_color"`
		TargetSprint json.RawMessage `json:"target_sprint"`
		StoryKey     *string         `json:"story_key"` // "" = desliga
	}
	// O corpo e o card são lidos antes do allow só para saber as ações; quem decide é o allow.
	if !decode(w, r, &in) {
		return
	}
	pontos, epico := in.Points != nil, in.EpicColor != nil || in.TargetSprint != nil
	outros := in.Title != nil || in.Goal != nil || in.DoneWhen != nil || in.AssigneeID != nil || in.Type != nil ||
		in.ParentID != nil || in.Priority != nil || in.Labels != nil || in.ProjectID != nil
	// Ligar a uma história pede editar_backlog, junto das ações dos outros campos.
	acoes := []scrum.Action{scrum.EditarBacklog}
	if pontos || epico || outros || in.StoryKey == nil {
		acoes = s.acoesDoPatch(r.PathValue("key"), in.Type, pontos, epico, outros)
		if in.StoryKey != nil && !slices.Contains(acoes, scrum.EditarBacklog) {
			acoes = append(acoes, scrum.EditarBacklog)
		}
	}
	for _, acao := range acoes {
		if !s.allow(w, me, acao, scrum.Alvo{}) {
			return
		}
	}
	if in.Title != nil && strings.TrimSpace(*in.Title) == "" {
		writeError(w, http.StatusBadRequest, "o título não pode ser vazio")
		return
	}
	if in.AssigneeID != nil && s.cardSincronizado(w, r.PathValue("key")) {
		return
	}
	p := store.CardPatch{Title: in.Title, Goal: in.Goal, DoneWhen: in.DoneWhen,
		Type: in.Type, Priority: in.Priority, Labels: in.Labels, EpicColor: in.EpicColor, StoryKey: in.StoryKey}
	if in.ProjectID != nil {
		var id *int64
		if err := json.Unmarshal(in.ProjectID, &id); err != nil {
			writeError(w, http.StatusBadRequest, "project_id inválido")
			return
		}
		p.ProjectID = &id
	}
	if in.TargetSprint != nil {
		var n *int
		if err := json.Unmarshal(in.TargetSprint, &n); err != nil {
			writeError(w, http.StatusBadRequest, "target_sprint inválido")
			return
		}
		p.TargetSprint = &n
	}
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

// acoesDoPatch escolhe as ações do PATCH de card, uma por grupo de campos
// presente: pontos pedem estimar; cor e meta do épico, editar_epico; os
// demais campos (ou corpo vazio), editar_backlog, ou editar_epico quando o
// card é ou vira épico.
func (s *server) acoesDoPatch(key string, typ *string, pontos, epico, outros bool) []scrum.Action {
	var out []scrum.Action
	if pontos {
		out = append(out, scrum.Estimar)
	}
	if epico {
		out = append(out, scrum.EditarEpico)
	}
	if outros || len(out) == 0 {
		acao := scrum.EditarBacklog
		if typ != nil && *typ == string(domain.TypeEpico) {
			acao = scrum.EditarEpico
		} else if cur, err := s.st.Card(key); err == nil && cur.Type == string(domain.TypeEpico) {
			acao = scrum.EditarEpico
		}
		if !epico || acao != scrum.EditarEpico {
			out = append(out, acao)
		}
	}
	return out
}

// criteriosDoItem lista os critérios do item; fora de item, lista vazia (o
// épico que já foi item guarda as linhas antigas no banco).
func (s *server) criteriosDoItem(c store.Card) ([]store.Criterion, error) {
	if !c.IsItem {
		return []store.Criterion{}, nil
	}
	return s.st.Criteria(c.ID)
}

// putCriteria troca a lista de critérios do item pela do corpo, na ordem.
func (s *server) putCriteria(w http.ResponseWriter, r *http.Request, me store.Member) {
	if !s.allow(w, me, scrum.EditarCriterios, scrum.Alvo{}) {
		return
	}
	var in []store.CriterionInput
	if !decode(w, r, &in) {
		return
	}
	cs, err := s.st.SetCriteria(r.PathValue("key"), in, me.ID, origem, s.deps.Now())
	if err != nil {
		fail(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"criteria": cs})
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
	// question num card; reason num item (ReturnItem).
	var in struct {
		Question string `json:"question"`
		Reason   string `json:"reason"`
	}
	if !decode(w, r, &in) {
		return
	}
	if cur, err := s.st.Card(r.PathValue("key")); err == nil && cur.IsItem {
		s.returnItem(w, r, me, in.Reason)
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
	// Pergunta do dispositivo ao dev só com a descida; a de produto se responde
	// aqui e fica guardada até a descida levá-la ao card (P6).
	if cur, err := s.st.Question(id); err == nil && cur.FromDevice && cur.AddressedTo != "product" {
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
	md, err := s.cardMarkdown(c, nil)
	if err != nil {
		fail(w, err, "")
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Write([]byte(md))
}

// cardMarkdown lê projeto, perguntas, critérios e membros do card e devolve o
// markdown dele (cardmd.Render); extra só na página da história.
func (s *server) cardMarkdown(c store.Card, extra *cardmd.ItemExtra) (string, error) {
	projs, err := s.st.ListProjects()
	if err != nil {
		return "", err
	}
	var proj *store.Project
	if c.ProjectID != nil {
		proj = &store.Project{}
		for _, p := range projs {
			if p.ID == *c.ProjectID {
				*proj = p
			}
		}
	}
	qs, err := s.st.Questions(c.ID)
	if err != nil {
		return "", err
	}
	chs, err := s.st.Changes(c.ID)
	if err != nil {
		return "", err
	}
	crit, err := s.criteriosDoItem(c)
	if err != nil {
		return "", err
	}
	ms, err := s.membrosDoCard(c, chs, qs)
	if err != nil {
		return "", err
	}
	return cardmd.Render(c, proj, ms, qs, crit, extra), nil
}

func (s *server) parseMarkdown(w http.ResponseWriter, r *http.Request, me store.Member) {
	var in struct {
		Text string `json:"text"`
	}
	if !decode(w, r, &in) {
		return
	}
	f := cardmd.Parse(in.Text)
	if f.Criteria == nil {
		f.Criteria = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"title": f.Title, "goal": f.Goal, "done_when": f.DoneWhen,
		"criteria": f.Criteria, "points": f.Points, "type": f.Type, "epic": f.Epic})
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
