package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/nobretech/nobreai-cockpit/internal/team/store"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

func (s *server) syncProjects(w http.ResponseWriter, r *http.Request, dev store.Device, me store.Member) {
	ps, err := s.st.ListProjects()
	if err != nil {
		fail(w, err, "")
		return
	}
	out := make([]syncproto.TeamProject, 0, len(ps))
	for _, p := range ps {
		out = append(out, syncproto.TeamProject{ID: p.ID, Name: p.Name, RepoURL: p.RepoURL})
	}
	writeJSON(w, http.StatusOK, out)
}

// syncHeartbeat só existe para o middleware gravar a última notícia.
func (s *server) syncHeartbeat(w http.ResponseWriter, r *http.Request, dev store.Device, me store.Member) {
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) syncPush(w http.ResponseWriter, r *http.Request, dev store.Device, me store.Member) {
	localID, err := strconv.ParseInt(r.PathValue("local_id"), 10, 64)
	if err != nil || localID <= 0 {
		writeError(w, http.StatusBadRequest, "id local inválido")
		return
	}
	var snap syncproto.Snapshot
	if !decodeSnapshot(w, r, &snap) {
		return
	}
	c, err := s.st.ApplySnapshot(dev, me, localID, snap, s.deps.Now())
	if err != nil {
		// O 409 leva o motivo (ex.: o card pertence a outro dispositivo).
		msg := ""
		if errors.Is(err, store.ErrConflict) {
			msg = strings.TrimPrefix(err.Error(), store.ErrConflict.Error()+": ")
		}
		fail(w, err, msg)
		return
	}
	writeJSON(w, http.StatusOK, syncproto.PushResult{Key: c.Key})
}

func (s *server) syncUnlink(w http.ResponseWriter, r *http.Request, dev store.Device, me store.Member) {
	var in struct {
		ProjectID int64 `json:"project_id"`
	}
	if !decodeSync(w, r, &in) {
		return
	}
	if err := s.st.StopSync(dev.ID, in.ProjectID, s.deps.Now()); err != nil {
		fail(w, err, "")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// syncLogout revoga o próprio dispositivo.
func (s *server) syncLogout(w http.ResponseWriter, r *http.Request, dev store.Device, me store.Member) {
	if err := s.st.RevokeDevice(dev.ID, s.deps.Now()); err != nil {
		fail(w, err, "")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// syncTriages devolve os cards atribuídos ao membro dono do dispositivo que
// aguardam resumo técnico pelo agente local.
func (s *server) syncTriages(w http.ResponseWriter, r *http.Request, dev store.Device, me store.Member) {
	items, err := s.st.PendingTriagesForMember(me.ID)
	if err != nil {
		fail(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, items)
}

// syncTriageUpdate grava o progresso ou resumo técnico enviado pelo nobred.
func (s *server) syncTriageUpdate(w http.ResponseWriter, r *http.Request, dev store.Device, me store.Member) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "id inválido")
		return
	}
	var in syncproto.TriageUpdate
	if !decodeSync(w, r, &in) {
		return
	}
	t, err := s.st.UpdateTriageStatus(id, me.ID, in.Status, in.Summary, in.Error, s.deps.Now())
	if err != nil {
		fail(w, err, conflito(err, "triagem pertence a outro membro"))
		return
	}
	writeJSON(w, http.StatusOK, t)
}
