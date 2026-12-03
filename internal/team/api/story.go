package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/team/cardmd"
	"github.com/nobretech/nobreai-cockpit/internal/team/scrum"
	"github.com/nobretech/nobreai-cockpit/internal/team/store"
)

// bringToBacklog traz o card avulso de um dispositivo para o fim do backlog (R1).
func (s *server) bringToBacklog(w http.ResponseWriter, r *http.Request, me store.Member) {
	if !s.allow(w, me, scrum.EditarBacklog, scrum.Alvo{}) {
		return
	}
	c, err := s.st.BringToBacklog(r.PathValue("key"), me.ID, origem, s.deps.Now())
	if err != nil {
		fail(w, err, "")
		return
	}
	s.filtraCusto(me, &c)
	writeJSON(w, http.StatusOK, c)
}

// accept aceita o item aberto e aprova os cards de implementação em revisão.
func (s *server) accept(w http.ResponseWriter, r *http.Request, me store.Member) {
	if !s.allow(w, me, scrum.Aceitar, scrum.Alvo{}) {
		return
	}
	c, err := s.st.Accept(r.PathValue("key"), me.ID, origem, s.deps.Now())
	if err != nil {
		fail(w, err, conflito(err, ""))
		return
	}
	s.filtraCusto(me, &c)
	writeJSON(w, http.StatusOK, c)
}

// reopen reabre o item aceito no sprint ativo.
func (s *server) reopen(w http.ResponseWriter, r *http.Request, me store.Member) {
	if !s.allow(w, me, scrum.Reabrir, scrum.Alvo{}) {
		return
	}
	c, err := s.st.Reopen(r.PathValue("key"), me.ID, origem, s.deps.Now())
	if err != nil {
		fail(w, err, conflito(err, ""))
		return
	}
	s.filtraCusto(me, &c)
	writeJSON(w, http.StatusOK, c)
}

// returnItem devolve o item em revisão ao dev com o motivo; returnCard já
// conferiu a política (devolver) e leu o corpo.
func (s *server) returnItem(w http.ResponseWriter, r *http.Request, me store.Member, reason string) {
	if strings.TrimSpace(reason) == "" {
		writeError(w, http.StatusBadRequest, "explique por que está devolvendo")
		return
	}
	c, q, err := s.st.ReturnItem(r.PathValue("key"), reason, me.ID, origem, s.deps.Now())
	if err != nil {
		fail(w, err, conflito(err, ""))
		return
	}
	s.filtraCusto(me, &c)
	writeJSON(w, http.StatusOK, map[string]any{"card": c, "question": q})
}

// checkCriterion marca ou desmarca um critério de aceite do item.
func (s *server) checkCriterion(w http.ResponseWriter, r *http.Request, me store.Member) {
	if !s.allow(w, me, scrum.MarcarCriterio, scrum.Alvo{}) {
		return
	}
	var in struct {
		Checked bool `json:"checked"`
	}
	if !decode(w, r, &in) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		fail(w, store.ErrNotFound, "")
		return
	}
	c, err := s.st.CheckCriterion(id, in.Checked, me.ID, origem, s.deps.Now())
	if err != nil {
		fail(w, err, conflito(err, ""))
		return
	}
	writeJSON(w, http.StatusOK, c)
}

// sprintBoard devolve o board do sprint ativo já calculado. Sem sprint ativo,
// 204 com o número do planejado em X-Sprint-Planejado (se houver).
func (s *server) sprintBoard(w http.ResponseWriter, r *http.Request, me store.Member) {
	b, err := s.st.SprintBoard(scrumMember(me), s.can, s.deps.Now(), s.deps.StaleAfter)
	if err != nil {
		fail(w, err, "")
		return
	}
	if b == nil {
		planned, err := s.st.Sprints("planejado")
		if err != nil {
			fail(w, err, "")
			return
		}
		if len(planned) > 0 {
			w.Header().Set("X-Sprint-Planejado", strconv.Itoa(planned[0].Number))
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

// story devolve a página da história do item já calculada, com o markdown do
// item e o pacote de retomada (o cardmd depende do store, por isso fica aqui).
func (s *server) story(w http.ResponseWriter, r *http.Request, me store.Member) {
	v, err := s.st.Story(r.PathValue("key"), scrumMember(me), s.can, s.deps.Now(), s.deps.StaleAfter)
	if errors.Is(err, store.ErrNotStory) {
		writeError(w, http.StatusNotFound, "não é uma história")
		return
	}
	if err != nil {
		fail(w, err, "")
		return
	}
	extra := &cardmd.ItemExtra{}
	if v.Sprint != nil {
		extra.SprintName = v.Sprint.Name
	}
	if v.Item.ParentKey != "" {
		ep, err := s.st.Card(v.Item.ParentKey)
		if err != nil {
			fail(w, err, "")
			return
		}
		extra.EpicTitle = ep.Title.Value
	}
	nomes := map[int64]string{}
	for _, ic := range v.Impl {
		l := cardmd.ImplLine{LocalKey: ic.LocalKey, State: ic.Status, WhereStopped: ic.Dev.WhereStopped}
		if l.LocalKey == "" {
			l.LocalKey = ic.Key
		}
		if id := ic.OwnerMemberID; id != nil {
			if _, ok := nomes[*id]; !ok {
				m, err := s.st.MemberByID(*id)
				if err != nil && !errors.Is(err, store.ErrNotFound) {
					fail(w, err, "")
					return
				}
				nomes[*id] = m.Name
			}
			l.Owner = nomes[*id]
		}
		extra.Impl = append(extra.Impl, l)
	}
	if v.Markdown, err = s.cardMarkdown(v.Item, extra); err != nil {
		fail(w, err, "")
		return
	}
	partes := []string{v.Markdown}
	for _, ic := range v.Impl {
		// O item que é o próprio card (P2) já está no markdown do item.
		if ic.ID == v.Item.ID || ic.Column == domain.Concluido || ic.CanceledAt != nil {
			continue
		}
		md, err := s.cardMarkdown(ic.Card, nil)
		if err != nil {
			fail(w, err, "")
			return
		}
		partes = append(partes, md)
	}
	v.Package = strings.Join(partes, "\n\n---\n\n")
	writeJSON(w, http.StatusOK, v)
}
