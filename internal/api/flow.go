package api

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	o "github.com/nobretech/nobreai-cockpit/internal/orchestrator"
	"github.com/nobretech/nobreai-cockpit/internal/orchestrator/runner"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

func randomTrace() [16]byte { var id [16]byte; rand.Read(id[:]); return id }

type flowCommand struct {
	o.Options
	Key     string `json:"request_id"`
	Hash    string `json:"hash"`
	Version int64  `json:"version"`
	Action  string `json:"action"`
	Comment string `json:"comment"`
	Digest  string `json:"digest"`
}

func (s *server) flowRoutes(mux *http.ServeMux) {
	for _, path := range []string{"POST /api/cards/{card}/runs", "GET /api/cards/{card}/runs", "GET /api/runs/{run}", "GET /api/runs/{run}/events", "POST /api/runs/{run}/actions", "POST /api/runs/{run}/decisions"} {
		mux.HandleFunc(path, s.flowRequest)
	}
}
func (s *server) flowRequest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	st, e := s.st.GetSettings()
	if e != nil || !st.Orchestration {
		writeError(w, 403, "Orquestração desativada.")
		return
	}
	var f o.Flow
	key := r.PathValue("card")
	if raw := r.PathValue("run"); raw != "" {
		id, _ := strconv.ParseInt(raw, 10, 64)
		f, e = s.st.Flow(id)
		if e != nil {
			writeStoreError(w, e, "execução não encontrada")
			return
		}
		key = f.Card
	}
	c, e := s.st.GetCard(key)
	if e != nil {
		writeStoreError(w, e, "card não encontrado")
		return
	}
	p, e := s.st.ProjectByID(c.ProjectID)
	if e != nil {
		writeStoreError(w, e, "projeto não encontrado")
		return
	}
	cfg, ok := s.pilot(p)
	if r.Method != http.MethodPost {
		if f.ID == 0 {
			f, e = s.st.LatestFlow(c.ID)
			if e != nil {
				writeStoreError(w, e, "")
				return
			}
		}
		if f.ID == 0 {
			writeJSON(w, 200, nil)
			return
		}
		if r.Pattern == "GET /api/runs/{run}/events" {
			s.flowStream(w, r, f)
			return
		}
		writeJSON(w, 200, f)
		return
	}
	actor, valid := cfg.authenticate(r.Header.Get("Authorization"))
	if !ok || !valid {
		writeError(w, 403, "Identidade não autorizada para este projeto.")
		return
	}
	var cmd flowCommand
	if !readJSON(w, r, &cmd) {
		return
	}
	if f.ID == 0 {
		if actor.Role != "Tecnologia" {
			writeError(w, 403, "Início exige Tecnologia.")
			return
		}
		plan, err := s.preview(p, c, cmd.Options)
		if err != nil || !plan.Executable || !plan.Matches(cmd.Hash) {
			writeError(w, 409, "Atualize a simulação e verifique orçamento, equipe e política.")
			return
		}
		var snapshot struct{ Input o.Input }
		if json.Unmarshal(plan.Snapshot, &snapshot) != nil {
			writeError(w, 422, "Prévia inválida.")
			return
		}
		f, e = s.st.StartFlow(p.ID, c.ID, cmd.Key, o.Flow{Owner: actor.Name, Trace: fmt.Sprintf("%x", randomTrace()), Plan: plan, Card: key, Base: snapshot.Input.Base, Budget: cmd.Budget * 10000, State: o.Ready})
	} else {
		if f.Version != cmd.Version {
			writeError(w, 409, "A execução mudou. Atualize o card.")
			return
		}
		if r.Pattern == "POST /api/runs/{run}/decisions" {
			if f.State != o.Waiting || cmd.Digest != f.Digest {
				writeError(w, 409, "Decisão antiga ou etapa sem aprovação pendente.")
				return
			}
			in, err := s.st.FlowInput(f.ID)
			if err != nil || in.Project != p.ID || cfg.policyHash() != in.Policy {
				writeError(w, 409, "Política alterada. Confira o worktree.")
				return
			}
			if _, _, err = s.stagePolicy(in); err != nil {
				writeError(w, 409, "O escopo ou a política foram alterados.")
				return
			}
			_, hash, err := cfg.Files.Read(f.Worktree)
			if err != nil || hash != f.Tree || s.deps.Git == nil || s.deps.Git.Head(f.Worktree) != f.Base {
				f.Suspend("O conteúdo mudou após a entrega. Aprovação invalidada.")
				if _, err = s.st.SaveFlow(f); err != nil {
					writeError(w, 409, "Estado alterado.")
					return
				}
				writeError(w, 409, "Conteúdo alterado. Confira o worktree.")
				return
			}
			e = f.Decide(actor.Name, actor.Role, cmd.Digest, cmd.Action, cmd.Comment)
		} else {
			if actor.Role != "Tecnologia" {
				writeError(w, 403, "Controle exige Tecnologia.")
				return
			}
			if f.State == o.Running && (cmd.Action == "pause" || cmd.Action == "cancel") {
				s.jobs.Lock()
				job := s.jobs.active[f.ID]
				if job != nil {
					job.pause = true
					if cmd.Action == "cancel" {
						job.cancel()
					}
				}
				s.jobs.Unlock()
				if job == nil {
					writeError(w, 409, "A etapa não está ativa.")
					return
				}
				if cmd.Action == "pause" {
					writeJSON(w, 202, f)
					return
				}
				select {
				case <-job.stopped:
				case <-r.Context().Done():
					return
				case <-time.After(10 * time.Second):
					writeError(w, 409, "Aguardando parada da etapa.")
					return
				}
				f, e = s.st.Flow(f.ID)
				if e != nil {
					writeStoreError(w, e, "")
					return
				}
			}
			e = f.Control(cmd.Action, actor.Name)
		}
		if e == nil {
			f, e = s.st.SaveFlow(f)
		}
	}
	switch {
	case errors.Is(e, o.ErrTransition), errors.Is(e, store.ErrPersonaConflict):
		writeError(w, 409, "Ação indisponível, versão antiga ou papel incorreto.")
		return
	case errors.Is(e, store.ErrPersonaInput), errors.Is(e, runner.ErrBlocked):
		writeError(w, 422, "Pedido incompleto.")
		return
	case e != nil:
		writeStoreError(w, e, "")
		return
	}
	s.hub.Publish("orchestration")
	if f.State == o.Ready {
		s.dispatch(f.ID)
	}
	writeJSON(w, 200, f)
}

// Cada evento traz o histórico acumulado, inclusive depois de uma reconexão.
func (s *server) flowStream(w http.ResponseWriter, r *http.Request, f o.Flow) {
	flush, ok := w.(http.Flusher)
	if !ok {
		writeError(w, 500, "Stream indisponível.")
		return
	}
	ch, release := s.hub.Subscribe()
	defer release()
	w.Header().Set("Content-Type", "text/event-stream")
	last, _ := strconv.ParseInt(r.Header.Get("Last-Event-ID"), 10, 64)
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		if f.Version != last {
			raw, e := json.Marshal(f)
			if e != nil {
				return
			}
			if _, e = fmt.Fprintf(w, "id: %d\ndata: %s\n\n", f.Version, raw); e != nil {
				return
			}
			last = f.Version
		} else {
			if _, e := fmt.Fprint(w, ": keepalive\n\n"); e != nil {
				return
			}
		}
		flush.Flush()
		if f.State == o.Completed || f.State == o.Cancelled {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case _, ok := <-ch:
			if !ok {
				return
			}
		case <-tick.C:
		}
		st, e := s.st.GetSettings()
		if e != nil || !st.Orchestration {
			return
		}
		f, e = s.st.Flow(f.ID)
		if e != nil {
			return
		}
	}
}
