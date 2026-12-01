package teamsync

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

func openStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(t.TempDir() + "/cockpit.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// snapFixture: projeto ligado ao projeto 7 do time e um card com conteúdo.
type snapFixture struct {
	st   *store.Store
	link store.TeamLink
	card domain.Card
	proj domain.Project
}

func newSnapFixture(t *testing.T) *snapFixture {
	t.Helper()
	st := openStore(t)
	p, err := st.CreateProject("loja", "/w/loja")
	must(t, err)
	link := store.TeamLink{ProjectID: p.ID, TeamProjectID: 7, TeamProjectName: "Loja"}
	_, err = st.LinkTeamProject(link, false)
	must(t, err)
	c, err := st.CreateCard(domain.Card{Title: "Login", Goal: "Entrar", DoneWhen: "Entra", ProjectID: p.ID})
	must(t, err)
	return &snapFixture{st: st, link: link, card: c, proj: p}
}

func (f *snapFixture) session(t *testing.T, id string, started time.Time, ended *time.Time) {
	t.Helper()
	cid, pid := f.card.ID, f.proj.ID
	must(t, f.st.StartSession(domain.Session{ID: id, Agent: "claude", Model: "m", CardID: &cid, ProjectID: &pid,
		PID: 4242, Cwd: "/home/x/cwd-secreto", TranscriptPath: "/home/x/transcript-secreto.jsonl", StartedAt: started}))
	if ended != nil {
		_, err := f.st.DB.Exec(`UPDATE sessions SET ended_at=? WHERE id=?`, ended.UTC().Format(time.RFC3339Nano), id)
		must(t, err)
	}
}

func (f *snapFixture) usage(t *testing.T, sid, msg string, in, out int64) {
	t.Helper()
	must(t, f.st.UpsertUsage([]domain.UsageRow{{SessionID: sid, MessageID: msg, Model: "m", Input: in, Output: out, At: time.Now()}}))
}

func TestBuildSnapshot_SoWhitelist(t *testing.T) {
	f := newSnapFixture(t)
	t0 := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	f.session(t, "s1", t0, nil)
	must(t, f.st.UpsertEssentialFile(domain.EssentialFile{CardID: f.card.ID, Path: "cmd/x.go", Lines: "1-9", Why: "entrada"}))
	must(t, f.st.UpsertEssentialFile(domain.EssentialFile{CardID: f.card.ID, Path: "/etc/x", Why: "abs"}))
	must(t, f.st.UpsertEssentialFile(domain.EssentialFile{CardID: f.card.ID, Path: "../fora", Why: "fora"}))
	snap, _, err := BuildSnapshot(f.st, f.card.ID, f.link, true)
	must(t, err)
	raw, _ := json.Marshal(snap)
	js := string(raw)
	for _, bad := range []string{"cwd", "transcript", "pid", "/etc/x", "../fora", "secreto", "4242"} {
		if strings.Contains(js, bad) {
			t.Errorf("retrato contém %q: %s", bad, js)
		}
	}
	if !strings.Contains(js, "cmd/x.go") || len(snap.Dev.Files) != 1 {
		t.Fatalf("arquivos = %+v", snap.Dev.Files)
	}
	if snap.ProjectID != 7 || snap.LocalKey != f.card.Key || len(snap.Dev.Sessions) != 1 || !snap.Live {
		t.Fatalf("snap = %+v", snap)
	}
}

func TestBuildSnapshot_SoCamposMudados(t *testing.T) {
	f := newSnapFixture(t)
	// primeiro envio: tudo vai
	snap, state, err := BuildSnapshot(f.st, f.card.ID, f.link, true)
	must(t, err)
	if snap.Title == nil || snap.Goal == nil || snap.DoneWhen == nil || snap.Title.Value != "Login" {
		t.Fatalf("primeiro envio: %+v", snap)
	}
	must(t, f.st.MarkPushed(f.card.ID, 1, "PRD-1", state, time.Now()))
	// nada mudou: nil
	snap, _, err = BuildSnapshot(f.st, f.card.ID, f.link, true)
	must(t, err)
	if snap.Title != nil || snap.Goal != nil || snap.DoneWhen != nil {
		t.Fatalf("sem mudança: %+v %+v %+v", snap.Title, snap.Goal, snap.DoneWhen)
	}
	// título mudou: vai com At = updated_at
	c := f.card
	c.Title = "Login novo"
	must(t, f.st.UpdateCard(c))
	cur, err := f.st.GetCardByID(f.card.ID)
	must(t, err)
	snap, state, err = BuildSnapshot(f.st, f.card.ID, f.link, true)
	must(t, err)
	if snap.Title == nil || snap.Title.Value != "Login novo" || !snap.Title.At.Equal(cur.UpdatedAt) || snap.Goal != nil {
		t.Fatalf("título mudado: %+v goal=%v", snap.Title, snap.Goal)
	}
	if state.TeamKey != "PRD-1" || state.SentTitle == nil || *state.SentTitle != "Login novo" {
		t.Fatalf("estado = %+v", state)
	}
}

func TestBuildSnapshot_SemCompartilharCusto(t *testing.T) {
	f := newSnapFixture(t)
	t0 := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	end := t0.Add(90 * time.Second)
	f.session(t, "s1", t0, &end)
	f.usage(t, "s1", "m1", 1000, 500)
	must(t, f.st.PutPrice(domain.Price{Model: "m", InputPerM: 1, OutputPerM: 1}))

	snap, _, err := BuildSnapshot(f.st, f.card.ID, f.link, true)
	must(t, err)
	s := snap.Dev.Sessions[0]
	if snap.Dev.CostUSD == nil || s.CostUSD == nil || s.Input == nil || *s.Input != 1000 || *s.Output != 500 {
		t.Fatalf("compartilhando: %+v cost=%v", s, snap.Dev.CostUSD)
	}

	snap, _, err = BuildSnapshot(f.st, f.card.ID, f.link, false)
	must(t, err)
	s = snap.Dev.Sessions[0]
	if snap.Dev.CostUSD != nil || s.CostUSD != nil || s.Input != nil || s.Output != nil || s.CacheRead != nil || s.CacheWrite != nil {
		t.Fatalf("sem compartilhar: %+v cost=%v", s, snap.Dev.CostUSD)
	}
	if s.DurationS != 90 {
		t.Fatalf("duração = %d", s.DurationS)
	}
}

func TestBuildSnapshot_DuracaoSemFimUsaUltimoEvento(t *testing.T) {
	f := newSnapFixture(t)
	t0 := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	f.session(t, "s1", t0, nil)
	_, err := f.st.DB.Exec(`UPDATE sessions SET last_event_at=? WHERE id='s1'`, t0.Add(5*time.Minute).Format(time.RFC3339Nano))
	must(t, err)
	snap, _, err := BuildSnapshot(f.st, f.card.ID, f.link, false)
	must(t, err)
	if snap.Dev.Sessions[0].DurationS != 300 || snap.Dev.Sessions[0].EndedAt != nil {
		t.Fatalf("sessão = %+v", snap.Dev.Sessions[0])
	}
}

func TestBuildSnapshot_Teto200SessoesCustoTotal(t *testing.T) {
	f := newSnapFixture(t)
	must(t, f.st.PutPrice(domain.Price{Model: "m", InputPerM: 1000000, OutputPerM: 0}))
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 205; i++ {
		id := fmt.Sprintf("s%03d", i)
		f.session(t, id, t0.Add(time.Duration(i)*time.Hour), nil)
		f.usage(t, id, "m", 1, 0) // US$ 1 por sessão
	}
	snap, _, err := BuildSnapshot(f.st, f.card.ID, f.link, true)
	must(t, err)
	if len(snap.Dev.Sessions) != 200 {
		t.Fatalf("sessões = %d", len(snap.Dev.Sessions))
	}
	// as 200 mais recentes: a mais antiga enviada é a s005
	if !snap.Dev.Sessions[0].StartedAt.Equal(t0.Add(5 * time.Hour)) {
		t.Fatalf("primeira enviada = %v", snap.Dev.Sessions[0].StartedAt)
	}
	if snap.Dev.CostUSD == nil || *snap.Dev.CostUSD < 204.99 || *snap.Dev.CostUSD > 205.01 {
		t.Fatalf("custo do card = %v, quer 205", snap.Dev.CostUSD)
	}
}

func TestShareCost_PadraoETrue(t *testing.T) {
	st := openStore(t)
	if !ShareCost(st) {
		t.Fatal("padrão deveria ser true")
	}
	must(t, st.PutKV("team_share_cost", false))
	if ShareCost(st) {
		t.Fatal("deveria ser false")
	}
}
