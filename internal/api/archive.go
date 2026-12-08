package api

import (
	"errors"
	"net/http"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

// archiveCard: POST /api/cards/{key}/archive devolve as chaves arquivadas agora
// (o épico leva as filhas).
func (s *server) archiveCard(w http.ResponseWriter, r *http.Request) {
	keys, err := s.st.ArchiveCard(s.localKey(r.PathValue("key")), s.now())
	var open *store.OpenSessionError
	if errors.As(err, &open) {
		writeError(w, http.StatusConflict, open.Key+" tem uma sessão aberta; encerre-a antes de arquivar.")
		return
	}
	if err != nil {
		writeStoreError(w, err, msgCardNotFound)
		return
	}
	s.publish("cards")
	writeJSON(w, http.StatusOK, map[string][]string{"archived": nonNil(keys)})
}

// restoreCard: POST /api/cards/{key}/restore devolve as chaves restauradas.
func (s *server) restoreCard(w http.ResponseWriter, r *http.Request) {
	keys, err := s.st.RestoreCard(s.localKey(r.PathValue("key")))
	if err != nil {
		writeStoreError(w, err, msgCardNotFound)
		return
	}
	s.publish("cards")
	writeJSON(w, http.StatusOK, map[string][]string{"restored": nonNil(keys)})
}

// deleteCard: DELETE /api/cards/{key} exclui de vez um card sem histórico de
// agente e sem filhas.
func (s *server) deleteCard(w http.ResponseWriter, r *http.Request) {
	key := s.localKey(r.PathValue("key"))
	switch err := s.st.DeleteCard(key); {
	case errors.Is(err, store.ErrHasHistory):
		writeError(w, http.StatusConflict, key+" tem histórico de agente e não pode ser excluído. Arquive-o: o histórico e o custo ficam.")
	case errors.Is(err, store.ErrHasChildren):
		writeError(w, http.StatusConflict, key+" tem filhas (arquivadas ou não) e não pode ser excluído. Tire as filhas antes ou arquive-o.")
	case err != nil:
		writeStoreError(w, err, msgCardNotFound)
	default:
		s.publish("cards")
		w.WriteHeader(http.StatusNoContent)
	}
}

// refuseArchived recusa a escrita num card arquivado; devolve true se já
// respondeu.
func refuseArchived(w http.ResponseWriter, c domain.Card) bool {
	if c.ArchivedAt == nil {
		return false
	}
	writeError(w, http.StatusConflict, c.Key+" está arquivado. Restaure-o antes de alterar.")
	return true
}

// resumeArchivedMessage é a recusa de ligar uma sessão a um card arquivado.
func resumeArchivedMessage(key string) string {
	return key + " está arquivado. Restaure-o na página do card antes de retomar."
}
