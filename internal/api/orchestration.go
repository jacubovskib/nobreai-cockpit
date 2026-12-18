package api

import (
	"errors"
	"net/http"
	"os"
	"strconv"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/orchestrator"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

func (s *server) orchestrationRoutes(mux *http.ServeMux) {
	for _, pattern := range []string{
		"GET /api/projects/{project}/personas",
		"POST /api/projects/{project}/personas",
		"PUT /api/projects/{project}/personas/{role}",
		"POST /api/personas/{persona}/versions",
		"POST /api/personas/{persona}/archive",
		"POST /api/cards/{key}/plans",
	} {
		mux.HandleFunc(pattern, s.orchestration)
	}
}

type orchInput struct {
	orchestrator.Options
	ExpectedID       int64                 `json:"expected_id"`
	ExpectedRevision int                   `json:"expected_revision"`
	Request          string                `json:"request_id"`
	Project          int64                 `json:"project_id"`
	ID               int64                 `json:"id"`
	Revision         int                   `json:"revision"`
	Profile          domain.PersonaProfile `json:"profile"`
}

func (s *server) orchestration(w http.ResponseWriter, r *http.Request) {
	settings, e := s.st.GetSettings()
	if e != nil {
		writeStoreError(w, e, "")
		return
	}
	if !settings.Orchestration {
		writeError(w, 403, "Ative a orquestração em Configuração.")
		return
	}
	var in orchInput
	if r.Method != "GET" && r.Method != "HEAD" && !readJSON(w, r, &in) {
		return
	}
	project := in.Project
	var c domain.Card
	if k := r.PathValue("key"); k != "" {
		c, e = s.st.GetCard(k)
		if e != nil {
			writeStoreError(w, e, "card não encontrado")
			return
		}
		project = c.ProjectID
	} else if id := r.PathValue("project"); id != "" {
		project, _ = strconv.ParseInt(id, 10, 64)
	}
	if project <= 0 || in.Project != 0 && in.Project != project {
		writeError(w, 403, "Projeto incompatível.")
		return
	}
	p, e := s.st.ProjectByID(project)
	if e != nil {
		writeStoreError(w, e, "projeto não encontrado")
		return
	}
	var result any
	switch {
	case r.Method == "GET" || r.Method == "HEAD":
		result, e = s.st.Personas(project)
	case c.ID != 0:
		var plan orchestrator.Plan
		plan, e = s.preview(p, c, in.Options)
		if e == nil {
			result, e = s.st.SavePreview(in.Request, project, c.ID, plan)
		}
	default:
		m := store.PersonaChange{Project: project, Action: "create", ID: in.ID, Revision: in.Revision, Role: r.PathValue("role"), Profile: in.Profile}
		if m.Role != "" {
			m.Action = "activate"
			m.ExpectedID = in.ExpectedID
			m.ExpectedRevision = in.ExpectedRevision
		} else if id := r.PathValue("persona"); id != "" {
			m.ID, _ = strconv.ParseInt(id, 10, 64)
			if m.ID <= 0 || in.ID != 0 && m.ID != in.ID {
				writeError(w, 422, "Persona incompatível.")
				return
			}
			m.Action = "edit"
			if r.Pattern == "POST /api/personas/{persona}/archive" {
				m.Action = "archive"
			}
		}
		result, e = s.st.ChangePersona(in.Request, m)
	}
	switch {
	case e == nil:
		writeJSON(w, 200, result)
	case errors.Is(e, store.ErrPersonaConflict):
		writeError(w, 409, e.Error())
	case errors.Is(e, store.ErrPersonaInput):
		writeError(w, 422, e.Error())
	default:
		writeStoreError(w, e, "projeto não encontrado")
	}
}

func (s *server) preview(p domain.Project, c domain.Card, options orchestrator.Options) (orchestrator.Plan, error) {
	var empty orchestrator.Plan
	team, e := s.st.Personas(p.ID)
	if e != nil {
		return empty, e
	}
	// A prévia só usa a referência já observada pelo Cockpit. Não invoca git.
	in := orchestrator.Input{Project: p.ID, Card: c.Key, Title: c.Title, Goal: c.Goal, Criteria: c.DoneWhen, Base: p.BaseBranch + "@" + c.BranchHead, Options: options, Team: team, Blocked: map[string]string{}, Prices: map[string]domain.Price{}}
	prices, e := s.st.ListPrices()
	if e != nil {
		return empty, e
	}
	if p.CompanyID == nil && p.ParentID != nil {
		parent, e := s.st.ProjectByID(*p.ParentID)
		if e != nil {
			return empty, e
		}
		p.CompanyID = parent.CompanyID
	}
	cfg, enabled := s.pilot(p)
	in.Unavailable = map[string]string{}
	in.AllowedAccounts = map[int64]string{}
	in.Exhausted = map[string]bool{}
	checked := map[string]bool{}
	for _, v := range team {
		if !v.Active {
			continue
		}
		for _, src := range v.Sources {
			if p.Path == "" {
				return empty, errors.Join(store.ErrPersonaInput, errors.New("projeto sem pasta"))
			}
			root, err := os.OpenRoot(p.Path)
			if err != nil {
				return empty, err
			}
			_, e := root.Stat(src)
			root.Close()
			if e != nil {
				return empty, errors.Join(store.ErrPersonaInput, errors.New("fonte indisponível ou fora do projeto"))
			}
		}
		for _, routes := range v.Routes {
			for _, r := range routes {
				if enabled {
					b, ok := cfg.route(r)
					if !ok {
						in.Unavailable[r.Key()] = "rota não configurada neste projeto"
					} else if !b.Available() {
						in.Unavailable[r.Key()] = "conta ou transporte indisponível"
					}
				}
				if !checked[r.Provider] {
					checked[r.Provider] = true
					windows, err := s.st.LatestPlanLimitsFor(r.Provider, "", "")
					if err != nil {
						return empty, err
					}
					for _, w := range windows {
						if w.UsedPct >= 100 && w.ResetsAt != nil && w.ResetsAt.After(s.deps.Now()) {
							in.Exhausted[r.Provider] = true
						}
					}
					reason, e := s.checkProjectProvider(&p, r.Provider)
					if e != nil {
						return empty, e
					}
					if reason != "" {
						in.Blocked[r.Provider] = reason
					}
				}
				for _, price := range prices {
					if price.Model == r.Model {
						in.Prices[r.Model] = price
					}
				}
			}
		}
	}
	if enabled && s.deps.Git != nil {
		in.Base = s.deps.Git.Head(p.Path)
		in.Policy = cfg.policyHash()
	}
	plan, e := orchestrator.Build(in)
	if e != nil {
		return empty, errors.Join(store.ErrPersonaInput, e)
	}
	if enabled {
		for _, check := range cfg.Checks {
			if in.Scope == "both" || check.Target == in.Scope {
				plan.Checks = append(plan.Checks, check)
			}
		}
	}
	if enabled && cfg.available(in, plan) && (len(cfg.Checks) == 0 || len(plan.Checks) > 0) {
		plan.Executable = true
		plan.Paths = cfg.Files
	}
	return plan, nil
}
