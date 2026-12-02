package api

import (
	"net/http"
	"strings"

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
