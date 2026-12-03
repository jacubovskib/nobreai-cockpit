package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/team/scrum"
	"github.com/nobretech/nobreai-cockpit/internal/team/store"
)

func (s *server) listSprints(w http.ResponseWriter, r *http.Request, me store.Member) {
	out, err := s.st.Sprints(r.URL.Query().Get("state"))
	if err != nil {
		fail(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// sprintID lê {id} do caminho; responde 404 se não for número.
func sprintID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "não encontrado")
		return 0, false
	}
	return id, true
}

// opcional lê um campo que pode estar ausente (nil), null (ponteiro nulo) ou ter valor.
func opcional[T any](raw json.RawMessage) (**T, bool) {
	if raw == nil {
		return nil, true
	}
	var v *T
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, false
	}
	return &v, true
}

func (s *server) planSprint(w http.ResponseWriter, r *http.Request, me store.Member) {
	if !s.allow(w, me, scrum.PlanejarSprint, scrum.Alvo{}) {
		return
	}
	var in struct {
		Goal          string   `json:"goal"`
		ScrumMasterID *int64   `json:"scrum_master_id"`
		AIBudgetUSD   *float64 `json:"ai_budget_usd"`
	}
	if !decode(w, r, &in) {
		return
	}
	sp, err := s.st.PlanSprint(store.SprintInput{Goal: in.Goal, ScrumMasterID: in.ScrumMasterID, AIBudgetUSD: in.AIBudgetUSD},
		me.ID, s.deps.Now())
	if err != nil {
		fail(w, err, conflito(err, "já existe um sprint planejado"))
		return
	}
	writeJSON(w, http.StatusCreated, sp)
}

func (s *server) patchSprint(w http.ResponseWriter, r *http.Request, me store.Member) {
	if !s.allow(w, me, scrum.EditarSprint, scrum.Alvo{}) {
		return
	}
	id, ok := sprintID(w, r)
	if !ok {
		return
	}
	var in struct {
		Name          *string         `json:"name"`
		Goal          *string         `json:"goal"`
		ScrumMasterID json.RawMessage `json:"scrum_master_id"` // ausente não mexe, null limpa
		AIBudgetUSD   json.RawMessage `json:"ai_budget_usd"`
	}
	if !decode(w, r, &in) {
		return
	}
	p := store.SprintPatch{Name: in.Name, Goal: in.Goal}
	var okSM, okB bool
	if p.ScrumMasterID, okSM = opcional[int64](in.ScrumMasterID); !okSM {
		writeError(w, http.StatusBadRequest, "scrum_master_id inválido")
		return
	}
	if p.AIBudgetUSD, okB = opcional[float64](in.AIBudgetUSD); !okB {
		writeError(w, http.StatusBadRequest, "ai_budget_usd inválido")
		return
	}
	sp, err := s.st.PatchSprint(id, p)
	if err != nil {
		fail(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, sp)
}

func (s *server) startSprint(w http.ResponseWriter, r *http.Request, me store.Member) {
	if !s.allow(w, me, scrum.IniciarSprint, scrum.Alvo{}) {
		return
	}
	id, ok := sprintID(w, r)
	if !ok {
		return
	}
	cfg, err := s.st.TeamConfig()
	if err != nil {
		fail(w, err, "")
		return
	}
	loc, err := time.LoadLocation(cfg.Timezone)
	if err != nil {
		writeError(w, http.StatusBadRequest, "fuso do time inválido")
		return
	}
	sp, err := s.st.StartSprint(id, s.deps.Now(), loc, cfg.SprintDays)
	if err != nil {
		fail(w, err, conflito(err, "só um sprint planejado pode ser iniciado"))
		return
	}
	writeJSON(w, http.StatusOK, sp)
}

func (s *server) putSprintItem(w http.ResponseWriter, r *http.Request, me store.Member) {
	if !s.allow(w, me, scrum.EditarBacklog, scrum.Alvo{}) {
		return
	}
	id, ok := sprintID(w, r)
	if !ok {
		return
	}
	if err := s.st.PutSprintItem(id, r.PathValue("key"), me.ID, origem, s.deps.Now()); err != nil {
		fail(w, err, conflito(err, ""))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) removeSprintItem(w http.ResponseWriter, r *http.Request, me store.Member) {
	if !s.allow(w, me, scrum.EditarBacklog, scrum.Alvo{}) {
		return
	}
	id, ok := sprintID(w, r)
	if !ok {
		return
	}
	if err := s.st.RemoveSprintItem(id, r.PathValue("key"), me.ID, origem, s.deps.Now()); err != nil {
		fail(w, err, conflito(err, ""))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// closeSprint encerra o sprint ativo; items diz o destino de cada não aceito
// ("next" ou "backlog"), e quem falta vai para o próximo.
func (s *server) closeSprint(w http.ResponseWriter, r *http.Request, me store.Member) {
	if !s.allow(w, me, scrum.EncerrarSprint, scrum.Alvo{}) {
		return
	}
	id, ok := sprintID(w, r)
	if !ok {
		return
	}
	var in struct {
		Items map[string]store.CloseChoice `json:"items"`
	}
	if !decode(w, r, &in) {
		return
	}
	closed, next, err := s.st.CloseSprint(id, in.Items, me.ID, origem, s.deps.Now())
	if err != nil {
		fail(w, err, conflito(err, "só o sprint ativo pode ser encerrado"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]store.Sprint{"closed": closed, "next": next})
}
