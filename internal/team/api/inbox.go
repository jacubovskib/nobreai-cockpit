package api

import (
	"net/http"
	"strconv"

	"github.com/nobretech/nobreai-cockpit/internal/team/store"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

// inboxLimit é quantos avisos a web lista de uma vez.
const inboxLimit = 50

// listInbox devolve os avisos do membro da sessão, mais novos primeiro, e a
// contagem de não lidos.
func (s *server) listInbox(w http.ResponseWriter, r *http.Request, me store.Member) {
	items, unread, err := s.st.InboxList(me.ID, inboxLimit)
	if err != nil {
		fail(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "unread": unread})
}

func inboxID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "id inválido")
		return 0, false
	}
	return id, true
}

// readInbox marca um aviso do membro como lido (web).
func (s *server) readInbox(w http.ResponseWriter, r *http.Request, me store.Member) {
	id, ok := inboxID(w, r)
	if !ok {
		return
	}
	if err := s.st.InboxMarkRead(me.ID, id, s.deps.Now()); err != nil {
		fail(w, err, "")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// readAllInbox marca todos os avisos do membro como lidos (web).
func (s *server) readAllInbox(w http.ResponseWriter, r *http.Request, me store.Member) {
	if err := s.st.InboxMarkAllRead(me.ID, s.deps.Now()); err != nil {
		fail(w, err, "")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// syncInbox devolve os avisos do membro dono do dispositivo com seq > after.
// Os avisos de triagem ficam de fora: o nobred já tem a triagem pelo caminho
// próprio e o aviso pertence ao sino da web.
func (s *server) syncInbox(w http.ResponseWriter, r *http.Request, dev store.Device, me store.Member) {
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	if after < 0 {
		after = 0
	}
	rows, err := s.st.InboxAfter(me.ID, after, "triage_done", "triage_error")
	if err != nil {
		fail(w, err, "")
		return
	}
	out := make([]syncproto.InboxItem, 0, len(rows))
	for _, it := range rows {
		out = append(out, syncproto.InboxItem{ID: it.ID, Seq: it.Seq, Kind: it.Kind, CardKey: it.CardKey,
			Title: it.Title, CreatedAt: it.CreatedAt, ReadAt: it.ReadAt})
	}
	writeJSON(w, http.StatusOK, out)
}

// syncInboxRead marca como lido, pelo dispositivo, um aviso do dono dele.
func (s *server) syncInboxRead(w http.ResponseWriter, r *http.Request, dev store.Device, me store.Member) {
	id, ok := inboxID(w, r)
	if !ok {
		return
	}
	if err := s.st.InboxMarkRead(me.ID, id, s.deps.Now()); err != nil {
		fail(w, err, "")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
