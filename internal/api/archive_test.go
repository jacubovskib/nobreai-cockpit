package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/store"
	"github.com/nobretech/nobreai-cockpit/internal/testpath"
)

func archivedMsg(key string) string {
	return key + " está arquivado. Restaure-o antes de alterar."
}

func resumeArchivedMsg(key string) string {
	return key + " está arquivado. Restaure-o na página do card antes de retomar."
}

// newCard cria um card direto no banco.
func (a *testAPI) newCard(t *testing.T, c domain.Card) domain.Card {
	t.Helper()
	if c.Title == "" {
		c.Title = "t"
	}
	out, err := a.st.CreateCard(c)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// archive arquiva pela API.
func (a *testAPI) archive(t *testing.T, key string) {
	t.Helper()
	if rec := a.do(t, "POST", "/api/cards/"+key+"/archive", nil, 0); rec.Code != http.StatusOK {
		t.Fatalf("arquivar %s = %d %s", key, rec.Code, rec.Body)
	}
}

// forceArchive marca o card como arquivado mesmo com sessão aberta, o estado de
// uma corrida que ArchiveCard recusaria.
func (a *testAPI) forceArchive(t *testing.T, key string) {
	t.Helper()
	if _, err := a.st.DB.Exec(`UPDATE cards SET archived_at=? WHERE key=?`, testNow.Format(time.RFC3339Nano), key); err != nil {
		t.Fatal(err)
	}
}

func (a *testAPI) wantErrPID(t *testing.T, path string, body any, pid, code int, msg string) {
	t.Helper()
	rec := a.do(t, "POST", path, body, pid)
	if rec.Code != code || decode[map[string]string](t, rec)["error"] != msg {
		t.Fatalf("POST %s %v = %d %s, want %d %q", path, body, rec.Code, rec.Body, code, msg)
	}
}

func (a *testAPI) listedKeys(t *testing.T, query string) []string {
	t.Helper()
	var keys []string
	for _, c := range decode[[]CardSummary](t, a.do(t, "GET", "/api/cards"+query, nil, 0)) {
		keys = append(keys, c.Key)
	}
	return keys
}

func TestArchiveAndRestoreRoutes(t *testing.T) {
	a := newTestAPI(t)
	c := a.card(t)
	events, cancel := a.hub.Subscribe()
	defer cancel()

	post := func(action, field string, want ...string) {
		t.Helper()
		rec := a.do(t, "POST", "/api/cards/"+c.Key+"/"+action, nil, 0)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d %s", action, rec.Code, rec.Body)
		}
		got := decode[map[string][]string](t, rec)[field]
		if got == nil || !slices.Equal(got, want) {
			t.Fatalf("%s = %s, want %q %v", action, rec.Body, field, want)
		}
	}
	published := func() {
		t.Helper()
		select {
		case k := <-events:
			if k != "cards" {
				t.Fatalf("publicou %q", k)
			}
		default:
			t.Fatal("não publicou cards")
		}
	}

	post("archive", "archived", c.Key)
	published()
	if got := a.listedKeys(t, ""); len(got) != 0 {
		t.Fatalf("board = %v", got)
	}
	if got := a.listedKeys(t, "?archived=1"); !slices.Equal(got, []string{c.Key}) {
		t.Fatalf("arquivados = %v", got)
	}
	rec := a.do(t, "GET", "/api/cards/"+c.Key, nil, 0)
	if rec.Code != http.StatusOK || decode[map[string]any](t, rec)["archived_at"] == nil {
		t.Fatalf("GET = %d %s", rec.Code, rec.Body)
	}
	post("archive", "archived") // já arquivado: lista vazia, não null

	for len(events) > 0 {
		<-events
	}
	post("restore", "restored", c.Key)
	published()
	post("restore", "restored")
	if got := a.listedKeys(t, ""); !slices.Equal(got, []string{c.Key}) {
		t.Fatalf("board depois de restaurar = %v", got)
	}

	a.wantErr(t, "POST", "/api/cards/NAC-99/archive", nil, http.StatusNotFound, msgCardNotFound)
	a.wantErr(t, "POST", "/api/cards/NAC-99/restore", nil, http.StatusNotFound, msgCardNotFound)
}

func TestArchiveRefusesOpenSession(t *testing.T) {
	a := newTestAPI(t)
	p := a.project(t)
	epic := a.epic(t, p)
	child := a.newCard(t, domain.Card{ProjectID: p.ID, ParentID: &epic.ID})
	a.liveSession(t, "claude:s", 4242, child.Key)
	// A mensagem cita o card que tem a sessão, mesmo pedindo o épico.
	a.wantErr(t, "POST", "/api/cards/"+epic.Key+"/archive", nil, http.StatusConflict,
		child.Key+" tem uma sessão aberta; encerre-a antes de arquivar.")
	if got := a.listedKeys(t, ""); len(got) != 2 {
		t.Fatalf("nada podia ser arquivado: %v", got)
	}
}

// Só sessões de processo morto: a pessoa não tem o que encerrar, é esperar.
func TestArchiveRefusesDeadSessionInGrace(t *testing.T) {
	a := newTestAPI(t)
	p := a.project(t)
	epic := a.epic(t, p)
	dead := a.newCard(t, domain.Card{ProjectID: p.ID, ParentID: &epic.ID})
	alive := a.newCard(t, domain.Card{ProjectID: p.ID, ParentID: &epic.ID})
	a.liveSession(t, "claude:morta", 4242, dead.Key)
	if err := a.st.MarkPIDDead("claude:morta", testNow); err != nil {
		t.Fatal(err)
	}
	const wait = ": o processo do agente encerrou há pouco; a sessão fecha sozinha em alguns minutos. Tente arquivar de novo depois."
	for _, key := range []string{dead.Key, epic.Key} {
		a.wantErr(t, "POST", "/api/cards/"+key+"/archive", nil, http.StatusConflict, dead.Key+wait)
	}
	// Com uma irmã ainda viva, esperar não basta: a mensagem aponta para ela.
	a.liveSession(t, "claude:viva", 4343, alive.Key)
	a.wantErr(t, "POST", "/api/cards/"+epic.Key+"/archive", nil, http.StatusConflict,
		alive.Key+" tem uma sessão aberta; encerre-a antes de arquivar.")
}

func TestArchivedCardRefusesWrites(t *testing.T) {
	a := newTestAPI(t)
	c := a.card(t)
	td, err := a.st.AddTodo(domain.Todo{CardID: c.ID, Text: "x"})
	if err != nil {
		t.Fatal(err)
	}
	q, err := a.st.AddQuestion(domain.Question{CardID: c.ID, Text: "x?"})
	if err != nil {
		t.Fatal(err)
	}
	a.liveSession(t, "claude:s", 4242, "")
	a.archive(t, c.Key)
	base, msg := "/api/cards/"+c.Key, archivedMsg(c.Key)

	for _, body := range []map[string]any{{"title": "outro"}, {"column": "concluido"}, {"blocked_by": ""}} {
		a.wantErr(t, "PATCH", base, body, http.StatusConflict, msg)
	}
	for path, body := range map[string]map[string]any{
		"/todos":     {"text": "x"},
		"/decisions": {"what": "x"},
		"/questions": {"text": "x"},
		"/files":     {"path": "a.go"},
		"/summarize": {},
	} {
		a.wantErr(t, "POST", base+path, body, http.StatusConflict, msg)
	}
	a.wantErr(t, "PATCH", "/api/todos/"+strconv.FormatInt(td.ID, 10), map[string]any{"done": true}, http.StatusConflict, msg)
	a.wantErr(t, "PATCH", "/api/questions/"+strconv.FormatInt(q.ID, 10), map[string]any{"answer": "sim"}, http.StatusConflict, msg)
	a.wantErrPID(t, "/api/me/card-set", map[string]any{"key": c.Key, "priority": "alta"}, 4242, http.StatusConflict, msg)

	got, err := a.st.GetCard(c.Key)
	if err != nil {
		t.Fatal(err)
	}
	ct, err := a.st.CardContent(c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != c.Title || got.Column != c.Column || got.Priority != c.Priority ||
		len(ct.Todos) != 1 || ct.Todos[0].Done || len(ct.Questions) != 1 || ct.Questions[0].Answer != "" ||
		len(ct.Decisions) != 0 || len(ct.Files) != 0 {
		t.Fatalf("card arquivado mudou: %+v %+v", got, ct)
	}
	// A leitura continua aberta.
	for _, path := range []string{base, base + "/resume"} {
		if rec := a.do(t, "GET", path, nil, 0); rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d %s", path, rec.Code, rec.Body)
		}
	}
}

func TestArchivedSessionCardRefusesAgentWrites(t *testing.T) {
	a := newTestAPI(t)
	key := a.doingCard(t).Key
	c, err := a.st.GetCard(key)
	if err != nil {
		t.Fatal(err)
	}
	a.forceArchive(t, c.Key)
	msg := archivedMsg(c.Key)
	for path, body := range map[string]map[string]any{
		"/api/me/done":     {"force": true},
		"/api/me/note":     {"text": "x"},
		"/api/me/test":     {"text": "x"},
		"/api/me/block":    {"key": ""},
		"/api/me/branch":   {"branch": "feat/y"},
		"/api/me/todo":     {"text": "x"},
		"/api/me/card-set": {"priority": "alta"},
	} {
		a.wantErrPID(t, path, body, 4242, http.StatusConflict, msg)
	}
	got, err := a.st.GetCard(c.Key)
	if err != nil {
		t.Fatal(err)
	}
	if got.Column != c.Column || got.Branch != c.Branch || got.WhereStopped != c.WhereStopped {
		t.Fatalf("card arquivado mudou: %+v", got)
	}
	a.wantErr(t, "POST", "/api/sessions/claude:s/restart-clean", map[string]any{"where_stopped": "x"}, http.StatusConflict, msg)
	if rec := a.do(t, "GET", "/api/me/status", nil, 4242); rec.Code != http.StatusOK {
		t.Fatalf("status = %d %s", rec.Code, rec.Body)
	}
}

func TestArchivedCardRefusesNewWorktree(t *testing.T) {
	main, _ := gitRepoWithWorktree(t)
	a := worktreesAPI(t)
	p, err := a.st.CreateProject("demo", main)
	if err != nil {
		t.Fatal(err)
	}
	c := a.newCard(t, domain.Card{ProjectID: p.ID})
	a.archive(t, c.Key)
	wtPath := filepath.Join(t.TempDir(), "demo-feat-x")
	a.wantErr(t, "POST", "/api/worktrees", map[string]any{"project_id": p.ID, "branch": "feat/x", "path": wtPath, "card_key": c.Key},
		http.StatusConflict, archivedMsg(c.Key))
	if got, _ := a.st.GetCard(c.Key); got.Branch != "" {
		t.Fatalf("branch = %q", got.Branch)
	}
	if matches, _ := filepath.Glob(wtPath); len(matches) != 0 {
		t.Fatal("o worktree não podia ser criado")
	}
}

func TestArchivedEpicRefusesChildren(t *testing.T) {
	a := newTestAPI(t)
	p := a.project(t)
	epic := a.epic(t, p)
	c := a.newCard(t, domain.Card{ProjectID: p.ID})
	a.liveSession(t, "claude:s", 4242, c.Key)
	a.archive(t, epic.Key)
	msg := "o épico " + epic.Key + " está arquivado"

	a.wantErr(t, "POST", "/api/cards", map[string]any{"title": "x", "project_id": p.ID, "parent_key": epic.Key}, http.StatusBadRequest, msg)
	a.wantErr(t, "PATCH", "/api/cards/"+c.Key, map[string]any{"parent_key": epic.Key}, http.StatusBadRequest, msg)
	a.wantErrPID(t, "/api/me/start", map[string]any{"title": "x", "parent_key": epic.Key}, 4242, http.StatusBadRequest, msg)
	a.wantErrPID(t, "/api/me/cards", map[string]any{"title": "x", "parent_key": epic.Key}, 4242, http.StatusBadRequest, msg)
	a.wantErrPID(t, "/api/me/card-set", map[string]any{"parent_key": epic.Key}, 4242, http.StatusBadRequest, msg)
	if got := a.listedKeys(t, ""); !slices.Equal(got, []string{c.Key}) {
		t.Fatalf("cards = %v", got)
	}
}

func TestArchivedCardRefusesResume(t *testing.T) {
	a := newTestAPI(t)
	c := a.card(t)
	a.liveSession(t, "claude:s", 4242, "")
	a.archive(t, c.Key)
	msg := resumeArchivedMsg(c.Key)
	a.wantErr(t, "POST", "/api/cards/"+c.Key+"/attach", map[string]any{"session_id": "claude:s"}, http.StatusConflict, msg)
	a.wantErrPID(t, "/api/me/resume", map[string]any{"key": c.Key, "force": true}, 4242, http.StatusConflict, msg)
	// Mesmo sem lançador configurado, a recusa fala do arquivamento.
	a.wantErr(t, "POST", "/api/cards/"+c.Key+"/continue", map[string]any{}, http.StatusConflict, msg)

	full, l := continueAPI(t, &fakeGit{branch: "main", clean: true})
	full.archive(t, "NAC-1")
	if got := errOf(t, full, http.StatusConflict, map[string]any{"force": true}); got != resumeArchivedMsg("NAC-1") {
		t.Fatalf("continue = %q", got)
	}
	if len(l.calls) != 0 {
		t.Fatalf("abriu o terminal: %v", l.calls)
	}
}

func TestArchivedCardLeavesOverviewButKeepsCost(t *testing.T) {
	a := newTestAPI(t)
	p := a.project(t)
	company, err := a.st.CreateCompany(domain.Company{Name: "Exemplo"})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetProjectCompany(p.ID, &company.ID); err != nil {
		t.Fatal(err)
	}
	// A sessão é de outro projeto: o custo só entra no filtro pelo card.
	other, err := a.st.CreateProject("outro", testpath.Abs("/w/outro"))
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.PutPrice(domain.Price{Model: "m", InputPerM: 1}); err != nil {
		t.Fatal(err)
	}
	c := a.newCard(t, domain.Card{ProjectID: p.ID})
	if err := a.st.StartSession(domain.Session{ID: "claude:s", Agent: "claude", PID: 4242, ProjectID: &other.ID, StartedAt: testNow.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := a.st.AttachSession("claude:s", c.Key, false); err != nil {
		t.Fatal(err)
	}
	if err := a.st.UpsertUsage([]domain.UsageRow{
		{SessionID: "claude:s", MessageID: "hoje", Model: "m", Input: 2_000_000, At: testNow},
		{SessionID: "claude:s", MessageID: "ontem", Model: "m", Input: 3_000_000, At: testNow.AddDate(0, 0, -1)},
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.st.EndSession("claude:s", "exit", testNow); err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetHandoffIncomplete(c.ID, true, testNow); err != nil {
		t.Fatal(err)
	}
	setIncompleteAction(t, a, "mark")

	queries := []string{"", "?project=" + strconv.FormatInt(p.ID, 10), "?company=" + strconv.FormatInt(company.ID, 10)}
	get := func(q string) Overview {
		t.Helper()
		return decode[Overview](t, a.do(t, "GET", "/api/overview"+q, nil, 0))
	}
	incomplete := func(o Overview) bool {
		return slices.ContainsFunc(o.Alerts, func(al Alert) bool { return al.CardKey == c.Key })
	}
	listed := func(o Overview) int { return len(o.Yesterday.Implemented) + len(o.Yesterday.ToContinue) }
	for _, q := range queries {
		if o := get(q); o.Today.CostUSD != 2 || o.Yesterday.CostUSD != 3 || !incomplete(o) || listed(o) != 1 {
			t.Fatalf("antes %q: hoje=%v ontem=%v alertas=%v ontem=%+v", q, o.Today.CostUSD, o.Yesterday.CostUSD, o.Alerts, o.Yesterday)
		}
	}
	// Controle: o filtro vale mesmo. O projeto e a empresa da sessão (e não do
	// card) não somam nada, antes e depois de arquivar.
	second, err := a.st.CreateCompany(domain.Company{Name: "Outra"})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetProjectCompany(other.ID, &second.ID); err != nil {
		t.Fatal(err)
	}
	outside := func() {
		t.Helper()
		for _, q := range []string{"?project=" + strconv.FormatInt(other.ID, 10), "?company=" + strconv.FormatInt(second.ID, 10)} {
			if o := get(q); o.Today.CostUSD != 0 || o.Yesterday.CostUSD != 0 || incomplete(o) || listed(o) != 0 {
				t.Fatalf("fora do escopo %q: hoje=%v ontem=%v alertas=%v ontem=%+v", q, o.Today.CostUSD, o.Yesterday.CostUSD, o.Alerts, o.Yesterday)
			}
		}
	}
	outside()
	a.archive(t, c.Key)
	outside()
	for _, q := range queries {
		if o := get(q); o.Today.CostUSD != 2 || o.Yesterday.CostUSD != 3 || incomplete(o) || listed(o) != 0 {
			t.Fatalf("depois %q: hoje=%v ontem=%v alertas=%v ontem=%+v", q, o.Today.CostUSD, o.Yesterday.CostUSD, o.Alerts, o.Yesterday)
		}
		totals := decode[[]store.Total](t, a.do(t, "GET", "/api/usage/totals"+q, nil, 0))
		if len(totals) != 1 || totals[0].CostUSD != 5 {
			t.Fatalf("totais %q = %+v", q, totals)
		}
	}
}

func TestArchivedCardNotCountedInProgress(t *testing.T) {
	a := newTestAPI(t)
	c := a.card(t)
	if err := a.st.MoveCard(c.Key, domain.EmAndamento); err != nil {
		t.Fatal(err)
	}
	count := func() int {
		t.Helper()
		return decode[Overview](t, a.do(t, "GET", "/api/overview", nil, 0)).Today.CardsInProgress
	}
	if n := count(); n != 1 {
		t.Fatalf("antes = %d", n)
	}
	a.archive(t, c.Key)
	if n := count(); n != 0 {
		t.Fatalf("depois = %d", n)
	}
}

func TestArchivedBlockerStillBlocks(t *testing.T) {
	a := newTestAPI(t)
	blocker := a.card(t)
	c := a.newCard(t, domain.Card{ProjectID: blocker.ProjectID})
	c.BlockedBy = blocker.Key
	if err := a.st.UpdateCard(c); err != nil {
		t.Fatal(err)
	}
	a.archive(t, blocker.Key)
	list := decode[[]CardSummary](t, a.do(t, "GET", "/api/cards", nil, 0))
	if len(list) != 1 || list[0].Signal != domain.SignalBloqueado {
		t.Fatalf("cards = %+v", list)
	}
}

func TestArchivedChildStillCountsInEpicTotals(t *testing.T) {
	a := newTestAPI(t)
	p := a.project(t)
	epic := a.epic(t, p)
	a.newCard(t, domain.Card{ProjectID: p.ID, ParentID: &epic.ID})
	gone := a.newCard(t, domain.Card{ProjectID: p.ID, ParentID: &epic.ID})
	if err := a.st.PutPrice(domain.Price{Model: "m", InputPerM: 1}); err != nil {
		t.Fatal(err)
	}
	a.liveSession(t, "claude:s", 4242, gone.Key)
	if err := a.st.UpsertUsage([]domain.UsageRow{{SessionID: "claude:s", MessageID: "m1", Model: "m", Input: 2_000_000, At: testNow}}); err != nil {
		t.Fatal(err)
	}
	if err := a.st.EndSession("claude:s", "exit", testNow); err != nil {
		t.Fatal(err)
	}
	summary := func() CardSummary {
		t.Helper()
		for _, s := range decode[[]CardSummary](t, a.do(t, "GET", "/api/cards", nil, 0)) {
			if s.Key == epic.Key {
				return s
			}
		}
		t.Fatal("épico fora da lista")
		return CardSummary{}
	}
	before := summary()
	a.archive(t, gone.Key)
	after := summary()
	if before.Children.Total != 2 || after.Children.Total != 1 {
		t.Fatalf("filhas: %+v → %+v", before.Children, after.Children)
	}
	if after.ChildrenTotals.CostUSD != 2 || *after.ChildrenTotals != *before.ChildrenTotals || *after.TreeTotals != *before.TreeTotals {
		t.Fatalf("totais: %+v %+v → %+v %+v", before.ChildrenTotals, before.TreeTotals, after.ChildrenTotals, after.TreeTotals)
	}
	d := decode[CardDetail](t, a.do(t, "GET", "/api/cards/"+epic.Key, nil, 0))
	if len(d.ChildCards) != 1 || d.TreeTotals.CostUSD != 2 {
		t.Fatalf("detalhe: %+v %+v", d.ChildCards, d.TreeTotals)
	}
}

func TestDeleteCardRoute(t *testing.T) {
	a := newTestAPI(t)
	c := a.card(t)
	events, cancel := a.hub.Subscribe()
	defer cancel()

	rec := a.do(t, "DELETE", "/api/cards/"+c.Key, nil, 0)
	if rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
		t.Fatalf("DELETE = %d %s", rec.Code, rec.Body)
	}
	select {
	case k := <-events:
		if k != "cards" {
			t.Fatalf("publicou %q", k)
		}
	default:
		t.Fatal("não publicou cards")
	}
	a.wantErr(t, "DELETE", "/api/cards/"+c.Key, nil, http.StatusNotFound, msgCardNotFound)

	// Arquivado sem histórico nem filhas também pode.
	gone := a.newCard(t, domain.Card{ProjectID: c.ProjectID})
	a.archive(t, gone.Key)
	if rec := a.do(t, "DELETE", "/api/cards/"+gone.Key, nil, 0); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE arquivado = %d %s", rec.Code, rec.Body)
	}
}

func TestDeleteCardRouteRefusals(t *testing.T) {
	a := newTestAPI(t)
	p := a.project(t)
	epic := a.epic(t, p)
	child := a.newCard(t, domain.Card{ProjectID: p.ID, ParentID: &epic.ID})
	used := a.newCard(t, domain.Card{ProjectID: p.ID})
	a.liveSession(t, "claude:s", 4242, used.Key)

	a.wantErr(t, "DELETE", "/api/cards/"+used.Key, nil, http.StatusConflict,
		used.Key+" tem histórico de agente e não pode ser excluído. Arquive-o: o histórico e o custo ficam.")
	a.wantErr(t, "DELETE", "/api/cards/"+epic.Key, nil, http.StatusConflict,
		epic.Key+" tem filhas (arquivadas ou não) e não pode ser excluído. Tire as filhas antes ou arquive-o.")
	if got := a.listedKeys(t, ""); len(got) != 3 || !slices.Contains(got, child.Key) {
		t.Fatalf("nada podia ser excluído: %v", got)
	}
}

func TestCreateTerminalRefusesArchivedResumeKey(t *testing.T) {
	e := newTermEnv(t, catBin(t))
	p, err := e.st.CreateProject("api", testpath.Abs("/w/api"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := e.st.CreateCard(domain.Card{Title: "t", ProjectID: p.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.ArchiveCard(c.Key, testNow); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]any{"resume_key": c.Key, "dir": e.dir})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Post(e.srv.URL+"/api/terminals", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	// "code" é o que faz o `nobre run` desistir em vez de abrir o agente por fora.
	if resp.StatusCode != http.StatusConflict || out["error"] != resumeArchivedMsg(c.Key) || out["code"] != "card_arquivado" {
		t.Fatalf("POST = %d %v", resp.StatusCode, out)
	}
	if l := e.mgr.List(); len(l) != 0 {
		t.Fatalf("abriu o terminal: %+v", l)
	}
}

// request manda um POST/DELETE ao servidor do termEnv e devolve status e erro.
func (e *termEnv) request(t *testing.T, method, path string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, e.srv.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct{ Error string }
	if resp.StatusCode >= 400 {
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
	}
	return resp.StatusCode, out.Error
}

// epicAndChild cria um épico com uma filha no banco do termEnv.
func (e *termEnv) epicAndChild(t *testing.T) (epic, child domain.Card) {
	t.Helper()
	p, err := e.st.CreateProject("api", testpath.Abs("/w/api"))
	if err != nil {
		t.Fatal(err)
	}
	if epic, err = e.st.CreateCard(domain.Card{Title: "épico", ProjectID: p.ID, Type: domain.TypeEpico}); err != nil {
		t.Fatal(err)
	}
	if child, err = e.st.CreateCard(domain.Card{Title: "filha", ProjectID: p.ID, ParentID: &epic.ID}); err != nil {
		t.Fatal(err)
	}
	return epic, child
}

func TestOpenTerminalBlocksDeleteAndArchive(t *testing.T) {
	e := newTermEnv(t, catBin(t))
	epic, child := e.epicAndChild(t)
	if resp, _ := e.create(t, map[string]any{"card_key": child.Key}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("terminal = %d", resp.StatusCode)
	}
	refused := func(method, path, msg string) {
		t.Helper()
		if code, got := e.request(t, method, path); code != http.StatusConflict || got != msg {
			t.Fatalf("%s %s = %d %q, quero 409 %q", method, path, code, got, msg)
		}
	}
	refused("DELETE", "/api/cards/"+child.Key, child.Key+" tem um terminal aberto; feche-o antes de excluir.")
	refused("POST", "/api/cards/"+child.Key+"/archive", child.Key+" tem um terminal aberto; feche-o antes de arquivar.")
	// O épico leva a filha: o terminal dela segura o épico, e a mensagem a cita.
	refused("POST", "/api/cards/"+epic.Key+"/archive", child.Key+" tem um terminal aberto; feche-o antes de arquivar.")
	for _, k := range []string{epic.Key, child.Key} {
		if c, err := e.st.GetCard(k); err != nil || c.ArchivedAt != nil {
			t.Fatalf("%s mudou: %+v, %v", k, c.ArchivedAt, err)
		}
	}
}

func TestExitedTerminalDoesNotBlock(t *testing.T) {
	// Um echo só: é o que o agente falso do Windows sabe imitar.
	e := newTermEnv(t, writeScript(t, "#!/bin/sh\necho fim\n"))
	epic, child := e.epicAndChild(t)
	resp, info := e.create(t, map[string]any{"card_key": child.Key})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("terminal = %d", resp.StatusCode)
	}
	<-mustTerm(t, e, info.ID).Done()
	if l := e.mgr.List(); len(l) != 1 || l[0].EndedAt == nil {
		t.Fatalf("quero o terminal encerrado ainda na lista: %+v", l)
	}
	if code, msg := e.request(t, "POST", "/api/cards/"+epic.Key+"/archive"); code != http.StatusOK {
		t.Fatalf("arquivar = %d %q", code, msg)
	}
	if code, msg := e.request(t, "DELETE", "/api/cards/"+child.Key); code != http.StatusNoContent {
		t.Fatalf("excluir = %d %q", code, msg)
	}
}
