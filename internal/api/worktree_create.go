package api

import (
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/gitinfo"
)

var branchSlugRe = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

func defaultWorktreePath(repoPath, branch string) string {
	slug := strings.Trim(branchSlugRe.ReplaceAllString(branch, "-"), "-.")
	if slug == "" {
		slug = "worktree"
	}
	base := filepath.Base(filepath.Clean(repoPath))
	parent := filepath.Dir(filepath.Clean(repoPath))
	return filepath.Join(parent, base+"-"+slug)
}

// createWorktree: POST /api/worktrees cria um novo worktree para o projeto e
// opcionalmente vincula a branch ao card informado.
func (s *server) createWorktree(w http.ResponseWriter, r *http.Request) {
	wc, ok := s.deps.Git.(gitinfo.WorktreeCreator)
	if !ok {
		writeError(w, http.StatusNotImplemented, "criação de worktrees indisponível neste daemon")
		return
	}
	var in struct {
		ProjectID int64  `json:"project_id"`
		Branch    string `json:"branch"`
		Base      string `json:"base"`
		Path      string `json:"path"`
		CardKey   string `json:"card_key"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.ProjectID <= 0 {
		writeError(w, http.StatusBadRequest, "project_id é obrigatório")
		return
	}
	branch := strings.TrimSpace(in.Branch)
	if branch == "" {
		writeError(w, http.StatusBadRequest, "branch é obrigatória")
		return
	}
	p, err := s.projectByID(in.ProjectID)
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	if p == nil {
		writeError(w, http.StatusNotFound, "projeto não encontrado")
		return
	}
	repo, err := s.st.RepoProject(*p)
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	if repo.IsGroup() || repo.Path == "" {
		writeError(w, http.StatusBadRequest, "projeto sem repositório git")
		return
	}
	wtPath := strings.TrimSpace(in.Path)
	if wtPath == "" {
		wtPath = defaultWorktreePath(repo.Path, branch)
	} else {
		wtPath = filepath.Clean(wtPath)
		if !filepath.IsAbs(wtPath) {
			writeError(w, http.StatusBadRequest, "path precisa ser um caminho absoluto")
			return
		}
	}
	base := strings.TrimSpace(in.Base)
	if base == "" {
		base = repo.BaseBranch
	}
	// O card é conferido antes: a recusa não pode deixar um worktree criado.
	// Chave desconhecida só não liga card nenhum.
	var card *domain.Card
	if key := strings.TrimSpace(in.CardKey); key != "" {
		if c, err := s.st.GetCard(s.localKey(key)); err == nil {
			if refuseArchived(w, c) {
				return
			}
			card = &c
		}
	}
	if err := wc.AddWorktree(repo.Path, wtPath, branch, base); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if card != nil {
		_, _ = s.st.SetCardBranch(card.ID, branch)
		s.publish("cards")
	}
	s.publish("worktrees")
	writeJSON(w, http.StatusCreated, map[string]any{
		"project_id": repo.ID,
		"path":       wtPath,
		"branch":     branch,
	})
}

// worktreeDiff: GET /api/worktrees/diff?project=<id>&path=<wt>&file=<rel>.
func (s *server) worktreeDiff(w http.ResponseWriter, r *http.Request) {
	dr, ok := s.deps.Git.(gitinfo.DiffReader)
	if !ok {
		writeError(w, http.StatusNotImplemented, "leitura de diff indisponível neste daemon")
		return
	}
	id, err := strconv.ParseInt(r.URL.Query().Get("project"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "project inválido")
		return
	}
	wtPath := filepath.Clean(r.URL.Query().Get("path"))
	file := r.URL.Query().Get("file")
	if wtPath == "" || wtPath == "." || file == "" {
		writeError(w, http.StatusBadRequest, "path e file são obrigatórios")
		return
	}
	p, err := s.projectByID(id)
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	if p == nil {
		writeError(w, http.StatusNotFound, "projeto não encontrado")
		return
	}
	repo, err := s.st.RepoProject(*p)
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	pw, err := s.projectWorktrees(repo)
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	found := false
	for _, v := range pw.Worktrees {
		if v.Path == wtPath {
			found = true
			break
		}
	}
	if !found {
		writeError(w, http.StatusNotFound, msgWorktreeNotFound)
		return
	}
	scope := r.URL.Query().Get("scope")
	var diff string
	if scope == "branch" {
		base := repo.BaseBranch
		if base == "" {
			for _, v := range pw.Worktrees {
				if v.Main && v.Branch != "" {
					base = v.Branch
					break
				}
			}
		}
		diff, err = dr.BranchFileDiff(wtPath, base, file)
	} else {
		diff, err = dr.FileDiff(wtPath, file)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"diff": diff})
}
