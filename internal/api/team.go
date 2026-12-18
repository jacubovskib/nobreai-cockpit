package api

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/gitinfo"
	"github.com/nobretech/nobreai-cockpit/internal/pathx"
	"github.com/nobretech/nobreai-cockpit/internal/store"
	"github.com/nobretech/nobreai-cockpit/internal/team/repourl"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
	"github.com/nobretech/nobreai-cockpit/internal/teamsync"
)

// kvShareCost é a chave do KV: se o custo dos cards sobe para o servidor do time.
const kvShareCost = "team_share_cost"

// teamTimeout limita cada conversa com o servidor do time numa rota.
const teamTimeout = 15 * time.Second

// TeamSync é a sincronização com o servidor do time (teamsync.Syncer). Só o
// worker e as rotas /api/team* falam com ele; hooks e comandos nobre nunca.
type TeamSync interface {
	Status() teamsync.Status
	StartLogin(ctx context.Context, url string) (teamsync.LoginState, error)
	Logout(ctx context.Context) error
	Projects(ctx context.Context) ([]syncproto.TeamProject, error)
	Unlink(ctx context.Context, teamProjectID int64) error
	Kick()
}

func (s *server) teamRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/team", s.teamOn(s.teamGet))
	mux.HandleFunc("POST /api/team/login", s.teamOn(s.teamLogin))
	mux.HandleFunc("POST /api/team/logout", s.teamOn(s.teamLogout))
	mux.HandleFunc("POST /api/team/link", s.teamOn(s.teamLink))
	mux.HandleFunc("POST /api/team/unlink", s.teamOn(s.teamUnlink))
	mux.HandleFunc("PUT /api/team/share-cost", s.teamOn(s.teamShareCost))
	mux.HandleFunc("GET /api/team/notifications", s.teamNotifications)
	mux.HandleFunc("POST /api/team/notifications/{id}/read", s.teamNotificationRead)
}

// teamOn devolve 503 sem sincronização (modo demo).
func (s *server) teamOn(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.deps.Team == nil {
			writeError(w, http.StatusServiceUnavailable, "sincronização desligada no modo demo")
			return
		}
		h(w, r)
	}
}

// localKey aceita a chave local (NAC-n) ou a do time (PRD-n) e devolve a
// local; chave desconhecida volta normalizada, para o chamador dar o 404 dele.
func (s *server) localKey(raw string) string {
	if k, err := s.st.ResolveCardKey(raw); err == nil {
		return k
	}
	return normKey(raw)
}

func (s *server) shareCost() (bool, error) {
	share := true
	if _, err := s.st.GetKV(kvShareCost, &share); err != nil {
		return true, err
	}
	return share, nil
}

func (s *server) teamGet(w http.ResponseWriter, r *http.Request) {
	links, err := s.st.TeamLinks()
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	if links == nil {
		links = []store.TeamLink{}
	}
	share, err := s.shareCost()
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": s.deps.Team.Status(), "links": links, "share_cost": share})
}

func (s *server) teamLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL string `json:"url"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.URL) == "" {
		writeError(w, http.StatusBadRequest, "informe a URL do servidor do time")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), teamTimeout)
	defer cancel()
	st, err := s.deps.Team.StartLogin(ctx, strings.TrimSpace(in.URL))
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	s.publish("team")
	writeJSON(w, http.StatusOK, st)
}

func (s *server) teamLogout(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), teamTimeout)
	defer cancel()
	if err := s.deps.Team.Logout(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.publish("team")
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) teamShareCost(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Share bool `json:"share"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	cur, err := s.shareCost()
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	if err := s.st.PutKV(kvShareCost, in.Share); err != nil {
		writeStoreError(w, err, "")
		return
	}
	if cur != in.Share {
		// O retrato muda (custo some ou volta): todos os cards sobem de novo.
		if _, err := s.st.EnqueueSyncedCards(); err != nil {
			writeStoreError(w, err, "")
			return
		}
		s.deps.Team.Kick()
	}
	s.publish("team")
	w.WriteHeader(http.StatusNoContent)
}

// teamRepo acha o projeto-repositório de path: o projeto mais fundo que contém
// o caminho e, num app de monorepo, o projeto principal. Grupo não liga.
func (s *server) teamRepo(path string) (domain.Project, int, string) {
	p, err := s.st.ProjectForPath(pathx.Trim(filepath.FromSlash(path)))
	if err != nil {
		return domain.Project{}, http.StatusInternalServerError, err.Error()
	}
	if p == nil {
		return domain.Project{}, http.StatusNotFound, "essa pasta não está em nenhum projeto do Cockpit"
	}
	repo, err := s.st.RepoProject(*p)
	if err != nil {
		return domain.Project{}, http.StatusInternalServerError, err.Error()
	}
	if repo.IsGroup() || repo.Path == "" {
		return domain.Project{}, http.StatusBadRequest, "ligue o repositório, não o grupo"
	}
	return repo, 0, ""
}

func (s *server) teamLink(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path       string `json:"path"`
		Confirm    bool   `json:"confirm"`
		UploadOpen bool   `json:"upload_open"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !s.deps.Team.Status().Connected {
		writeError(w, http.StatusConflict, "rode nobre team login <url> primeiro")
		return
	}
	if strings.TrimSpace(in.Path) == "" {
		writeError(w, http.StatusBadRequest, "caminho obrigatório")
		return
	}
	repo, code, msg := s.teamRepo(in.Path)
	if code != 0 {
		writeError(w, code, msg)
		return
	}
	if l, err := s.st.TeamLinkFor(repo.ID); err != nil {
		writeStoreError(w, err, "")
		return
	} else if l != nil {
		writeError(w, http.StatusConflict, "já ligado a "+l.TeamProjectName)
		return
	}
	raw, err := gitinfo.RemoteURL(repo.Path)
	if errors.Is(err, gitinfo.ErrNoRemote) {
		writeError(w, http.StatusBadRequest, "o repositório não tem remote; o projeto do time é achado pela URL do remote")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "não consegui ler o remote do repositório")
		return
	}
	url, err := repourl.Normalize(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, "URL do remote não reconhecida: "+raw)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), teamTimeout)
	defer cancel()
	projects, err := s.deps.Team.Projects(ctx)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	var tp *syncproto.TeamProject
	for i := range projects {
		if n, err := repourl.Normalize(projects[i].RepoURL); err == nil && n == url {
			tp = &projects[i]
			break
		}
	}
	if tp == nil {
		writeError(w, http.StatusNotFound, "nenhum projeto do time com a URL "+url+"; peça ao admin para cadastrar")
		return
	}
	if !in.Confirm {
		open, err := s.st.OpenCardsCount(repo.ID)
		if err != nil {
			writeStoreError(w, err, "")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"project_name": repo.Name,
			"team_project": map[string]any{"id": tp.ID, "name": tp.Name},
			"open_cards":   open,
		})
		return
	}
	queued, err := s.st.LinkTeamProject(store.TeamLink{ProjectID: repo.ID, TeamProjectID: tp.ID,
		TeamProjectName: tp.Name, RepoURL: url, LinkedAt: s.deps.Now()}, in.UploadOpen)
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	s.deps.Team.Kick()
	s.publish("team", "cards")
	writeJSON(w, http.StatusOK, map[string]int{"queued": queued})
}

// teamUnlink desliga o projeto: avisa o servidor primeiro, mas uma falha de
// rede não impede o desligamento local (desligar tem de parar o envio); o
// aviso fica pendente e o worker reenvia (TeamSync.Unlink).
func (s *server) teamUnlink(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path string `json:"path"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	repo, code, msg := s.teamRepo(in.Path)
	if code != 0 {
		writeError(w, code, msg)
		return
	}
	l, err := s.st.TeamLinkFor(repo.ID)
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	if l == nil {
		writeError(w, http.StatusNotFound, "o projeto não está ligado ao time")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), teamTimeout)
	defer cancel()
	if err := s.deps.Team.Unlink(ctx, l.TeamProjectID); err != nil {
		log.Printf("time: avisar o desligamento (fica pendente se foi a rede): %v", err)
	}
	if err := s.st.UnlinkTeamProject(repo.ID); err != nil {
		writeStoreError(w, err, "")
		return
	}
	s.publish("team", "cards")
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) teamNotifications(w http.ResponseWriter, r *http.Request) {
	items, err := s.st.ListTeamNotifications(30)
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *server) teamNotificationRead(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "id inválido")
		return
	}
	if err := s.st.MarkTeamNotificationRead(id, time.Now()); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "notificação não encontrada")
			return
		}
		writeStoreError(w, err, "")
		return
	}
	s.publish("notifications")
	if s.deps.Team != nil {
		s.deps.Team.Kick() // manda a leitura ao servidor sem esperar o próximo ciclo
	}
	w.WriteHeader(http.StatusNoContent)
}
