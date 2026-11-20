package api

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/nobretech/nobreai-cockpit/internal/team/auth"
	"github.com/nobretech/nobreai-cockpit/internal/team/repourl"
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
	writeJSON(w, http.StatusOK, map[string]string{"name": name, "key_prefix": prefix})
}

func (s *server) putSettings(w http.ResponseWriter, r *http.Request, me store.Member) {
	var in struct {
		Name      string `json:"name"`
		KeyPrefix string `json:"key_prefix"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if !rePrefixo.MatchString(in.KeyPrefix) {
		writeError(w, http.StatusBadRequest, "o prefixo deve ter de 2 a 6 letras maiúsculas")
		return
	}
	if in.Name == "" {
		writeError(w, http.StatusBadRequest, "o nome do time não pode ser vazio")
		return
	}
	if err := s.st.SetSettings(in.Name, in.KeyPrefix); err != nil {
		fail(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"name": in.Name, "key_prefix": in.KeyPrefix})
}

func (s *server) invite(w http.ResponseWriter, r *http.Request, me store.Member) {
	var in struct{ Email, Role string }
	if !decode(w, r, &in) {
		return
	}
	tok, err := s.auth.Invite(in.Email, in.Role, me.ID)
	if errors.Is(err, auth.ErrInvalid) {
		writeError(w, http.StatusBadRequest, "e-mail ou papel inválido, ou e-mail já cadastrado")
		return
	}
	if err != nil {
		fail(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"link": s.deps.PublicURL + "/convite/" + tok})
}

func (s *server) removeMember(w http.ResponseWriter, r *http.Request, me store.Member) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "não encontrado")
		return
	}
	if err := s.st.RemoveMember(id, s.deps.Now()); err != nil {
		fail(w, err, "não dá para remover o último administrador")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type projectIn struct {
	Name    string `json:"name"`
	RepoURL string `json:"repo_url"`
}

// lerProjeto decodifica e valida o corpo de projeto (nome + URL normalizada).
func lerProjeto(w http.ResponseWriter, r *http.Request) (projectIn, bool) {
	var in projectIn
	if !decode(w, r, &in) {
		return in, false
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		writeError(w, http.StatusBadRequest, "o nome do projeto não pode ser vazio")
		return in, false
	}
	norm, err := repourl.Normalize(in.RepoURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, "URL de repositório inválida")
		return in, false
	}
	in.RepoURL = norm
	return in, true
}

const msgRepoDuplicado = "esse repositório já é um projeto do time"

func (s *server) createProject(w http.ResponseWriter, r *http.Request, me store.Member) {
	in, ok := lerProjeto(w, r)
	if !ok {
		return
	}
	p, err := s.st.CreateProject(in.Name, in.RepoURL, s.deps.Now())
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
	in, ok := lerProjeto(w, r)
	if !ok {
		return
	}
	p, err := s.st.UpdateProject(id, in.Name, in.RepoURL)
	if err != nil {
		fail(w, err, msgRepoDuplicado)
		return
	}
	writeJSON(w, http.StatusOK, p)
}
