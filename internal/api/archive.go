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
	c, err := s.st.GetCard(s.localKey(r.PathValue("key")))
	if err != nil {
		writeStoreError(w, err, msgCardNotFound)
		return
	}
	if c.ArchivedAt == nil { // já arquivado: nada muda, nada a conferir
		// As mesmas que o arquivamento leva: o card e, no épico, as filhas.
		children, err := s.st.ListChildren(c.ID)
		if err != nil {
			writeStoreError(w, err, "")
			return
		}
		keys := []string{c.Key}
		for _, f := range children {
			keys = append(keys, f.Key)
		}
		if k := s.openTerminalCard(keys...); k != "" {
			writeError(w, http.StatusConflict, k+" tem um terminal aberto; feche-o antes de arquivar.")
			return
		}
	}
	keys, err := s.st.ArchiveCard(c.Key, s.now())
	var open *store.OpenSessionError
	if errors.As(err, &open) {
		msg := open.Key + " tem uma sessão aberta; encerre-a antes de arquivar."
		if open.Dead { // não há o que a pessoa encerrar
			msg = open.Key + ": o processo do agente encerrou há pouco; a sessão fecha sozinha em alguns minutos. Tente arquivar de novo depois."
		}
		writeError(w, http.StatusConflict, msg)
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
	if s.openTerminalCard(key) != "" {
		writeError(w, http.StatusConflict, key+" tem um terminal aberto; feche-o antes de excluir.")
		return
	}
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

// openTerminalCard devolve a primeira das chaves com um terminal ainda rodando,
// ou "". O terminal segura o card antes de o agente registrar a sessão.
func (s *server) openTerminalCard(keys ...string) string {
	if s.deps.Terminals == nil {
		return ""
	}
	open := map[string]bool{}
	for _, t := range s.deps.Terminals.List() {
		if t.EndedAt == nil {
			open[t.CardKey] = true
		}
	}
	for _, k := range keys {
		if open[k] {
			return k
		}
	}
	return ""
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
