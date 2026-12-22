package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/team/auth"
	"github.com/nobretech/nobreai-cockpit/internal/team/repourl"
	"github.com/nobretech/nobreai-cockpit/internal/team/scrum"
	"github.com/nobretech/nobreai-cockpit/internal/team/store"
)

var rePrefixo = regexp.MustCompile(`^[A-Z]{2,6}$`)

func (s *server) members(w http.ResponseWriter, r *http.Request, me store.Member) {
	ms, err := s.st.ListMembers()
	if err != nil {
		fail(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, ms)
}

func (s *server) projects(w http.ResponseWriter, r *http.Request, me store.Member) {
	ps, err := s.st.ListProjects()
	if err != nil {
		fail(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, ps)
}

func (s *server) settings(w http.ResponseWriter, r *http.Request, me store.Member) {
	name, prefix, err := s.st.Settings()
	if err != nil {
		fail(w, err, "")
		return
	}
	cfg, err := s.st.TeamConfig()
	if err != nil {
		fail(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "key_prefix": prefix,
		"stale_after_min": int(s.deps.StaleAfter / time.Minute),
		"po_member_id":    cfg.POMemberID, "timezone": cfg.Timezone,
		"sprint_days": cfg.SprintDays, "forecast_mode": cfg.ForecastMode})
}

func (s *server) putSettings(w http.ResponseWriter, r *http.Request, me store.Member) {
	if !s.allow(w, me, scrum.ConfigurarTime, scrum.Alvo{}) {
		return
	}
	var in struct {
		Name      string `json:"name"`
		KeyPrefix string `json:"key_prefix"`
		// po_member_id: ausente não mexe, null limpa.
		POMemberID json.RawMessage `json:"po_member_id"`
		Timezone   *string         `json:"timezone"`
		SprintDays *int            `json:"sprint_days"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if strings.EqualFold(in.KeyPrefix, "NAC") {
		writeError(w, http.StatusBadRequest, "NAC é a chave local do Cockpit; escolha outro prefixo")
		return
	}
	if !rePrefixo.MatchString(in.KeyPrefix) {
		writeError(w, http.StatusBadRequest, "o prefixo deve ter de 2 a 6 letras maiúsculas")
		return
	}
	if in.Name == "" {
		writeError(w, http.StatusBadRequest, "o nome do time não pode ser vazio")
		return
	}
	cfg, err := s.st.TeamConfig()
	if err != nil {
		fail(w, err, "")
		return
	}
	if in.POMemberID != nil {
		if string(in.POMemberID) == "null" {
			cfg.POMemberID = nil
		} else {
			var id int64
			if err := json.Unmarshal(in.POMemberID, &id); err != nil {
				writeError(w, http.StatusBadRequest, "po_member_id inválido")
				return
			}
			cfg.POMemberID = &id
		}
	}
	if in.Timezone != nil {
		cfg.Timezone = *in.Timezone
	}
	if in.SprintDays != nil {
		cfg.SprintDays = *in.SprintDays
	}
	// Valida tudo antes de gravar, para uma recusa não deixar o nome salvo pela metade.
	if err := s.st.ValidateTeamConfig(cfg); err != nil {
		fail(w, err, "")
		return
	}
	if err := s.st.SetSettings(in.Name, in.KeyPrefix); err != nil {
		fail(w, err, "")
		return
	}
	if err := s.st.SetTeamConfig(cfg); err != nil {
		fail(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": in.Name, "key_prefix": in.KeyPrefix,
		"po_member_id": cfg.POMemberID, "timezone": cfg.Timezone, "sprint_days": cfg.SprintDays})
}

func (s *server) invite(w http.ResponseWriter, r *http.Request, me store.Member) {
	var in struct{ Email, Role string }
	if !decode(w, r, &in) {
		return
	}
	tok, err := s.auth.Invite(in.Email, in.Role, me.ID)
	if errors.Is(err, auth.ErrInvalid) {
		writeError(w, http.StatusBadRequest, "e-mail ou papel inválido, ou e-mail de um membro ativo")
		return
	}
	if err != nil {
		fail(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"link": s.deps.PublicURL + "/convite/" + tok})
}

// listInvites lista os convites pendentes. Sem link: o banco guarda só o hash.
func (s *server) listInvites(w http.ResponseWriter, r *http.Request, me store.Member) {
	invs, err := s.st.ListPendingInvites(s.deps.Now())
	if err != nil {
		fail(w, err, "")
		return
	}
	out := make([]map[string]any, 0, len(invs))
	for _, i := range invs {
		out = append(out, map[string]any{"id": i.ID, "email": i.Email, "role": i.Role,
			"created_at": i.CreatedAt, "expires_at": i.ExpiresAt})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) revokeInvite(w http.ResponseWriter, r *http.Request, me store.Member) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "id inválido")
		return
	}
	if err := s.st.RevokeInvite(id, s.deps.Now()); err != nil {
		fail(w, err, "")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) removeMember(w http.ResponseWriter, r *http.Request, me store.Member) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "não encontrado")
		return
	}
	// O admin não remove a si mesmo (nem com outro admin no time): a remoção
	// apagaria a própria sessão no meio da ação. Outro admin faz isso.
	if id == me.ID {
		writeError(w, http.StatusConflict, "você não pode remover a si mesmo; peça a outro administrador")
		return
	}
	if err := s.st.RemoveMember(id, me.ID, origem, s.deps.Now()); err != nil {
		fail(w, err, "não dá para remover o último administrador")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setApprovalRoles substitui os papéis de aprovação do membro. Só admin.
func (s *server) setApprovalRoles(w http.ResponseWriter, r *http.Request, me store.Member) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "não encontrado")
		return
	}
	var in struct {
		Roles []string `json:"roles"`
	}
	if !decode(w, r, &in) {
		return
	}
	m, err := s.st.SetApprovalRoles(id, in.Roles, me.ID, s.deps.Now())
	if err != nil {
		fail(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, m)
}

type projectIn struct {
	Name    *string `json:"name"`
	RepoURL *string `json:"repo_url"`
}

// validaProjeto confere o nome e normaliza a URL dos campos presentes.
func validaProjeto(w http.ResponseWriter, in *projectIn) bool {
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		in.Name = &n
		if n == "" {
			writeError(w, http.StatusBadRequest, "o nome do projeto não pode ser vazio")
			return false
		}
	}
	if in.RepoURL != nil {
		norm, err := repourl.Normalize(*in.RepoURL)
		if err != nil {
			writeError(w, http.StatusBadRequest, "URL de repositório inválida")
			return false
		}
		in.RepoURL = &norm
	}
	return true
}

const msgRepoDuplicado = "esse repositório já é um projeto do time"

func (s *server) createProject(w http.ResponseWriter, r *http.Request, me store.Member) {
	var in projectIn
	if !decode(w, r, &in) {
		return
	}
	if in.Name == nil || in.RepoURL == nil {
		writeError(w, http.StatusBadRequest, "informe nome e repositório")
		return
	}
	if !validaProjeto(w, &in) {
		return
	}
	p, err := s.st.CreateProject(*in.Name, *in.RepoURL, s.deps.Now())
	if err != nil {
		fail(w, err, msgRepoDuplicado)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *server) patchProject(w http.ResponseWriter, r *http.Request, me store.Member) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "não encontrado")
		return
	}
	var in projectIn
	if !decode(w, r, &in) {
		return
	}
	if !validaProjeto(w, &in) {
		return
	}
	projs, err := s.st.ListProjects()
	if err != nil {
		fail(w, err, "")
		return
	}
	var cur *store.Project
	for i := range projs {
		if projs[i].ID == id {
			cur = &projs[i]
		}
	}
	if cur == nil {
		writeError(w, http.StatusNotFound, "não encontrado")
		return
	}
	name, repo := cur.Name, cur.RepoURL
	if in.Name != nil {
		name = *in.Name
	}
	if in.RepoURL != nil {
		repo = *in.RepoURL
	}
	p, err := s.st.UpdateProject(id, name, repo)
	if err != nil {
		fail(w, err, msgRepoDuplicado)
		return
	}
	writeJSON(w, http.StatusOK, p)
}
