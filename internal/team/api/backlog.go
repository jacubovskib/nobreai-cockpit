package api

import (
	"net/http"

	"github.com/nobretech/nobreai-cockpit/internal/team/scrum"
	"github.com/nobretech/nobreai-cockpit/internal/team/store"
)

func (s *server) backlog(w http.ResponseWriter, r *http.Request, me store.Member) {
	v, err := s.st.Backlog(r.URL.Query().Get("mode"))
	if err != nil {
		fail(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *server) moveBacklog(w http.ResponseWriter, r *http.Request, me store.Member) {
	if !s.allow(w, me, scrum.EditarBacklog, scrum.Alvo{}) {
		return
	}
	var in store.Move
	if !decode(w, r, &in) {
		return
	}
	if err := s.st.MoveItem(in, me.ID, origem, s.deps.Now()); err != nil {
		fail(w, err, conflito(err, ""))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// teamStatus alimenta o rodapé da barra lateral: membros e dispositivos com notícia recente.
func (s *server) teamStatus(w http.ResponseWriter, r *http.Request, me store.Member) {
	members, synced, err := s.st.TeamStatus(s.deps.Now().Add(-s.deps.StaleAfter))
	if err != nil {
		fail(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"members": members, "devices_synced": synced})
}
