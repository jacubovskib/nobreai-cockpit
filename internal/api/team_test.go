package api

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/store"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
	"github.com/nobretech/nobreai-cockpit/internal/teamsync"
)

// fakeTeam é o TeamSync dos testes: nada sai para a rede.
type fakeTeam struct {
	status    teamsync.Status
	projects  []syncproto.TeamProject
	unlinked  []int64
	kicks     int
	loginURL  string
	loggedOut bool
}

func (f *fakeTeam) Status() teamsync.Status { return f.status }
func (f *fakeTeam) StartLogin(_ context.Context, url string) (teamsync.LoginState, error) {
	f.loginURL = url
	return teamsync.LoginState{UserCode: "ABCD-1234", State: "pendente"}, nil
}
func (f *fakeTeam) Logout(context.Context) error { f.loggedOut = true; return nil }
func (f *fakeTeam) Projects(context.Context) ([]syncproto.TeamProject, error) {
	return f.projects, nil
}
func (f *fakeTeam) Unlink(_ context.Context, id int64) error {
	f.unlinked = append(f.unlinked, id)
	return nil
}
func (f *fakeTeam) Kick() { f.kicks++ }

func newTeamAPI(t *testing.T, ft *fakeTeam) *testAPI {
	t.Helper()
	st, err := store.Open(t.TempDir() + "/cockpit.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	hub := NewHub()
	t.Cleanup(hub.Close)
	deps := Deps{Now: func() time.Time { return testNow }, Hub: hub}
	if ft != nil {
		deps.Team = ft
	}
	return &testAPI{st: st, h: New(st, deps), hub: hub}
}

// gitRepo cria um repositório git temporário com origin remote (se não vazio).
func gitRepo(t *testing.T, remote string) string {
	t.Helper()
	dir := t.TempDir()
	if dir2, err := filepath.EvalSymlinks(dir); err == nil {
		dir = dir2
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Skipf("git indisponível: %v %s", err, out)
		}
	}
	if remote != "" {
		if out, err := exec.Command("git", "-C", dir, "remote", "add", "origin", remote).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	return dir
}

func TestTeam_StatusELinks(t *testing.T) {
	ft := &fakeTeam{status: teamsync.Status{Connected: true, URL: "https://time.example"}}
	a := newTeamAPI(t, ft)
	p := a.project(t)
	if _, err := a.st.LinkTeamProject(store.TeamLink{ProjectID: p.ID, TeamProjectID: 7, TeamProjectName: "API", RepoURL: "github.com/o/api"}, false); err != nil {
		t.Fatal(err)
	}
	rec := a.do(t, "GET", "/api/team", nil, 0)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	out := decode[struct {
		Status    teamsync.Status  `json:"status"`
		Links     []store.TeamLink `json:"links"`
		ShareCost bool             `json:"share_cost"`
	}](t, rec)
	if !out.Status.Connected || len(out.Links) != 1 || out.Links[0].TeamProjectName != "API" || !out.ShareCost {
		t.Fatalf("resposta: %+v", out)
	}
	if rec := a.do(t, "PUT", "/api/team/share-cost", map[string]bool{"share": false}, 0); rec.Code != 204 {
		t.Fatalf("share-cost %d %s", rec.Code, rec.Body)
	}
	out = decode[struct {
		Status    teamsync.Status  `json:"status"`
		Links     []store.TeamLink `json:"links"`
		ShareCost bool             `json:"share_cost"`
	}](t, a.do(t, "GET", "/api/team", nil, 0))
	if out.ShareCost {
		t.Fatal("share_cost deveria ser false")
	}
	rec = a.do(t, "POST", "/api/team/login", map[string]string{"url": "https://time.example"}, 0)
	if rec.Code != 200 || ft.loginURL != "https://time.example" {
		t.Fatalf("login %d %s", rec.Code, rec.Body)
	}
	if rec := a.do(t, "POST", "/api/team/logout", nil, 0); rec.Code != 204 || !ft.loggedOut {
		t.Fatalf("logout %d", rec.Code)
	}
}

func TestTeam_LinkPreviewEConfirma(t *testing.T) {
	ft := &fakeTeam{
		status:   teamsync.Status{Connected: true},
		projects: []syncproto.TeamProject{{ID: 9, Name: "API do time", RepoURL: "github.com/o/api"}},
	}
	a := newTeamAPI(t, ft)
	dir := gitRepo(t, "git@github.com:o/api.git")
	p, err := a.st.CreateProject("api", dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.CreateCard(domain.Card{Title: "aberto", ProjectID: p.ID}); err != nil {
		t.Fatal(err)
	}
	done, _ := a.st.CreateCard(domain.Card{Title: "feito", ProjectID: p.ID})
	if err := a.st.MoveCard(done.Key, domain.Concluido); err != nil {
		t.Fatal(err)
	}

	rec := a.do(t, "POST", "/api/team/link", map[string]any{"path": dir}, 0)
	if rec.Code != 200 {
		t.Fatalf("preview %d %s", rec.Code, rec.Body)
	}
	prev := decode[struct {
		ProjectName string `json:"project_name"`
		TeamProject struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"team_project"`
		OpenCards int `json:"open_cards"`
	}](t, rec)
	if prev.ProjectName != "api" || prev.TeamProject.ID != 9 || prev.TeamProject.Name != "API do time" || prev.OpenCards != 1 {
		t.Fatalf("preview: %+v", prev)
	}
	if ls, _ := a.st.TeamLinks(); len(ls) != 0 {
		t.Fatal("preview não pode ligar")
	}

	rec = a.do(t, "POST", "/api/team/link", map[string]any{"path": dir, "confirm": true, "upload_open": true}, 0)
	if rec.Code != 200 {
		t.Fatalf("confirma %d %s", rec.Code, rec.Body)
	}
	if q := decode[map[string]int](t, rec)["queued"]; q != 1 {
		t.Fatalf("queued = %d", q)
	}
	ls, _ := a.st.TeamLinks()
	if len(ls) != 1 || ls[0].ProjectID != p.ID || ls[0].TeamProjectID != 9 || ls[0].RepoURL != "github.com/o/api" {
		t.Fatalf("links: %+v", ls)
	}
	if ft.kicks != 1 {
		t.Fatalf("kicks = %d", ft.kicks)
	}

	// já ligado
	rec = a.do(t, "POST", "/api/team/link", map[string]any{"path": dir}, 0)
	if rec.Code != 409 || decode[map[string]string](t, rec)["error"] != "já ligado a API do time" {
		t.Fatalf("já ligado: %d %s", rec.Code, rec.Body)
	}

	// desligar: avisa o servidor e apaga o link local
	if rec := a.do(t, "POST", "/api/team/unlink", map[string]any{"path": dir}, 0); rec.Code != 204 {
		t.Fatalf("unlink %d %s", rec.Code, rec.Body)
	}
	if len(ft.unlinked) != 1 || ft.unlinked[0] != 9 {
		t.Fatalf("servidor não avisado: %v", ft.unlinked)
	}
	if ls, _ := a.st.TeamLinks(); len(ls) != 0 {
		t.Fatalf("link local ficou: %+v", ls)
	}
}

func TestTeam_LinkErros(t *testing.T) {
	ft := &fakeTeam{projects: []syncproto.TeamProject{{ID: 1, Name: "Outro", RepoURL: "github.com/o/outro"}}}
	a := newTeamAPI(t, ft)
	link := func(path string) (int, string) {
		rec := a.do(t, "POST", "/api/team/link", map[string]any{"path": path}, 0)
		return rec.Code, decode[map[string]string](t, rec)["error"]
	}
	check := func(name string, code int, msg string, gotCode int, gotMsg string) {
		t.Helper()
		if gotCode != code || gotMsg != msg {
			t.Fatalf("%s: %d %q, quer %d %q", name, gotCode, gotMsg, code, msg)
		}
	}

	withRemote := gitRepo(t, "git@github.com:o/api.git")
	if _, err := a.st.CreateProject("api", withRemote); err != nil {
		t.Fatal(err)
	}
	c, m := link(withRemote)
	check("não conectado", 409, "rode nobre team login <url> primeiro", c, m)

	ft.status.Connected = true
	c, m = link(withRemote)
	check("sem projeto no time", 404, "nenhum projeto do time com a URL github.com/o/api; peça ao admin para cadastrar", c, m)

	noRemote := gitRepo(t, "")
	if _, err := a.st.CreateProject("sem", noRemote); err != nil {
		t.Fatal(err)
	}
	c, m = link(noRemote)
	check("sem remote", 400, "o repositório não tem remote; o projeto do time é achado pela URL do remote", c, m)

	groupDir := t.TempDir()
	if g, err := a.st.CreateGroupAt("grupo", groupDir); err != nil || g.ID == 0 {
		t.Fatalf("grupo: %v", err)
	}
	c, m = link(groupDir)
	check("grupo", 400, "ligue o repositório, não o grupo", c, m)
}

func TestTeam_LinkSubProjetoLigaOPai(t *testing.T) {
	ft := &fakeTeam{
		status:   teamsync.Status{Connected: true},
		projects: []syncproto.TeamProject{{ID: 3, Name: "Mono", RepoURL: "github.com/o/mono"}},
	}
	a := newTeamAPI(t, ft)
	dir := gitRepo(t, "https://github.com/o/mono")
	parent, err := a.st.CreateProject("mono", dir)
	if err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dir, "apps", "web")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.st.CreateChild("web", sub, parent.ID); err != nil {
		t.Fatal(err)
	}
	rec := a.do(t, "POST", "/api/team/link", map[string]any{"path": sub, "confirm": true}, 0)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	ls, _ := a.st.TeamLinks()
	if len(ls) != 1 || ls[0].ProjectID != parent.ID {
		t.Fatalf("o link deveria ser do pai (%d): %+v", parent.ID, ls)
	}
}

func TestTeam_DemoDevolve503(t *testing.T) {
	a := newTeamAPI(t, nil)
	for _, r := range [][2]string{{"GET", "/api/team"}, {"POST", "/api/team/login"}, {"POST", "/api/team/logout"},
		{"POST", "/api/team/link"}, {"POST", "/api/team/unlink"}, {"PUT", "/api/team/share-cost"}} {
		rec := a.do(t, r[0], r[1], map[string]any{}, 0)
		if rec.Code != http.StatusServiceUnavailable || decode[map[string]string](t, rec)["error"] != "sincronização desligada no modo demo" {
			t.Fatalf("%s %s = %d %s", r[0], r[1], rec.Code, rec.Body)
		}
	}
}

// cardComChave cria um card e grava a chave do time dele.
func cardComChave(t *testing.T, a *testAPI, teamKey string) domain.Card {
	t.Helper()
	p := a.project(t)
	c, err := a.st.CreateCard(domain.Card{Title: "OAuth2", ProjectID: p.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.MarkPushed(c.ID, 0, teamKey, store.TeamCardState{}, testNow); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCards_TeamKeyNoBoardENaPagina(t *testing.T) {
	a := newTeamAPI(t, nil)
	c := cardComChave(t, a, "PRD-3")
	other, _ := a.st.CreateCard(domain.Card{Title: "sem chave", ProjectID: c.ProjectID})

	list := decode[[]struct {
		Key     string `json:"key"`
		TeamKey string `json:"team_key"`
	}](t, a.do(t, "GET", "/api/cards", nil, 0))
	got := map[string]string{}
	for _, x := range list {
		got[x.Key] = x.TeamKey
	}
	if got[c.Key] != "PRD-3" || got[other.Key] != "" {
		t.Fatalf("board: %v", got)
	}
	d := decode[map[string]any](t, a.do(t, "GET", "/api/cards/"+c.Key, nil, 0))
	if d["team_key"] != "PRD-3" {
		t.Fatalf("página: %v", d["team_key"])
	}
	d = decode[map[string]any](t, a.do(t, "GET", "/api/cards/"+other.Key, nil, 0))
	if _, ok := d["team_key"]; ok {
		t.Fatal("team_key deveria sumir sem chave")
	}
}

func TestGetCard_AceitaChaveDoTime(t *testing.T) {
	a := newTeamAPI(t, nil)
	c := cardComChave(t, a, "PRD-3")
	for _, k := range []string{"PRD-3", "prd-3"} {
		rec := a.do(t, "GET", "/api/cards/"+k, nil, 0)
		if rec.Code != 200 || decode[map[string]any](t, rec)["key"] != c.Key {
			t.Fatalf("%s: %d %s", k, rec.Code, rec.Body)
		}
	}
	if rec := a.do(t, "GET", "/api/cards/PRD-99", nil, 0); rec.Code != 404 {
		t.Fatalf("inexistente = %d", rec.Code)
	}
	// outras rotas por chave também aceitam a do time
	rec := a.do(t, "POST", "/api/cards/PRD-3/todos", map[string]string{"text": "x"}, 0)
	if rec.Code >= 300 {
		t.Fatalf("todos por chave do time: %d %s", rec.Code, rec.Body)
	}
}

func TestMeResume_AceitaChaveDoTime(t *testing.T) {
	a := newTeamAPI(t, nil)
	c := cardComChave(t, a, "PRD-3")
	a.liveSession(t, "claude:x", 4242, "")
	rec := a.do(t, "POST", "/api/me/resume", map[string]any{"key": "PRD-3"}, 4242)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if k := decode[map[string]string](t, rec)["key"]; k != c.Key {
		t.Fatalf("key = %q, quer %q", k, c.Key)
	}
}

// Mudar "compartilhar custo" põe todos os cards sincronizados na fila: desligar
// tem de tirar do servidor do time o custo que já subiu.
func TestTeam_CompartilharCustoReenviaCards(t *testing.T) {
	ft := &fakeTeam{status: teamsync.Status{Connected: true}}
	a := newTeamAPI(t, ft)
	p := a.project(t)
	if _, err := a.st.LinkTeamProject(store.TeamLink{ProjectID: p.ID, TeamProjectID: 7, TeamProjectName: "API"}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.CreateCard(domain.Card{Title: "c", ProjectID: p.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.DB.Exec(`DELETE FROM team_outbox`); err != nil {
		t.Fatal(err)
	}
	if rec := a.do(t, "PUT", "/api/team/share-cost", map[string]bool{"share": false}, 0); rec.Code != 204 {
		t.Fatalf("share-cost %d %s", rec.Code, rec.Body)
	}
	if n, _, _ := a.st.OutboxStats(); n != 1 || ft.kicks == 0 {
		t.Fatalf("fila = %d, kicks = %d", n, ft.kicks)
	}
	// sem mudança, nada entra na fila
	if _, err := a.st.DB.Exec(`DELETE FROM team_outbox`); err != nil {
		t.Fatal(err)
	}
	a.do(t, "PUT", "/api/team/share-cost", map[string]bool{"share": false}, 0)
	if n, _, _ := a.st.OutboxStats(); n != 0 {
		t.Fatalf("fila sem mudança = %d", n)
	}
}

func TestTeamNotificationRead_MarcaPendenteDeEnvio(t *testing.T) {
	ft := &fakeTeam{}
	a := newTeamAPI(t, ft)
	if _, err := a.st.UpsertInboxNotification(syncproto.InboxItem{ID: 9, Seq: 1, Kind: "card_assigned", CardKey: "PRD-1", Title: "Ana atribuiu", CreatedAt: testNow}, "", "", testNow); err != nil {
		t.Fatal(err)
	}
	ns, _ := a.st.ListTeamNotifications(10)
	rec := a.do(t, "POST", "/api/team/notifications/"+strconv.FormatInt(ns[0].ID, 10)+"/read", nil, 0)
	if rec.Code != 204 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if p, _ := a.st.PendingInboxReads(); len(p) != 1 || p[0] != 9 {
		t.Fatalf("pendentes = %v", p)
	}
	if ft.kicks != 1 {
		t.Fatalf("kicks = %d, a leitura deveria acordar o sync", ft.kicks)
	}
}
