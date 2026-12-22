package teamsync

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/orchestrator"
	"github.com/nobretech/nobreai-cockpit/internal/store"
	teamstore "github.com/nobretech/nobreai-cockpit/internal/team/store"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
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

func runes(s string) int { return len([]rune(s)) }

// Texto além do limite do servidor é cortado com "…"; o título vira uma linha.
func TestBuildSnapshot_CortaNosLimites(t *testing.T) {
	f := newSnapFixture(t)
	long := func(n int) string { return strings.Repeat("é", n) }
	c, err := f.st.GetCardByID(f.card.ID)
	must(t, err)
	c.Title = "linha 1\nlinha 2\r\n" + long(300)
	c.Goal, c.DoneWhen, c.HowToTest = long(5000), long(5000), long(5000)
	c.Branch, c.PauseReason, c.BlockedBy = long(300), long(300), long(300)
	must(t, f.st.UpdateCard(c))
	must(t, f.st.SetWhereStopped(c.ID, long(5000), time.Now()))
	_, err = f.st.AddDecision(domain.Decision{CardID: c.ID, What: long(5000), Why: long(5000)})
	must(t, err)
	must(t, f.st.UpsertEssentialFile(domain.EssentialFile{CardID: c.ID, Path: "a.go", Lines: long(200), Why: long(5000)}))
	_, err = f.st.AddTodo(domain.Todo{CardID: c.ID, Text: long(5000)})
	must(t, err)
	_, err = f.st.AddQuestion(domain.Question{CardID: c.ID, Text: long(3000), Answer: long(3000)})
	must(t, err)
	cid, pid := c.ID, f.proj.ID
	must(t, f.st.StartSession(domain.Session{ID: "s1", Agent: long(200), Model: long(200), CardID: &cid, ProjectID: &pid, StartedAt: time.Now()}))

	snap, _, err := BuildSnapshot(f.st, c.ID, f.link, true)
	must(t, err)
	if strings.ContainsAny(snap.Title.Value, "\r\n") || !strings.HasPrefix(snap.Title.Value, "linha 1 linha 2 ") {
		t.Fatalf("título = %q", snap.Title.Value)
	}
	d := snap.Dev
	for _, x := range []struct {
		campo string
		v     string
		max   int
	}{
		{"título", snap.Title.Value, syncproto.MaxTitle}, {"objetivo", snap.Goal.Value, syncproto.MaxText},
		{"critério", snap.DoneWhen.Value, syncproto.MaxText}, {"onde parei", d.WhereStopped, syncproto.MaxText},
		{"como testar", d.HowToTest, syncproto.MaxText}, {"branch", d.Branch, syncproto.MaxShort},
		{"pausa", d.PauseReason, syncproto.MaxShort}, {"bloqueio", d.BlockedBy, syncproto.MaxShort},
		{"decisão", d.Decisions[0].What, syncproto.MaxText}, {"motivo", d.Decisions[0].Why, syncproto.MaxText},
		{"linhas", d.Files[0].Lines, syncproto.MaxLines}, {"motivo do arquivo", d.Files[0].Why, syncproto.MaxText},
		{"pendência", d.Todos[0].Text, syncproto.MaxText}, {"pergunta", snap.Questions[0].Text, syncproto.MaxQuestion},
		{"resposta", snap.Questions[0].Answer, syncproto.MaxQuestion},
		{"agente", d.Sessions[0].Agent, syncproto.MaxLabel}, {"modelo", d.Sessions[0].Model, syncproto.MaxLabel},
	} {
		if runes(x.v) != x.max || !strings.HasSuffix(x.v, "…") {
			t.Errorf("%s: %d caracteres (limite %d), fim %q", x.campo, runes(x.v), x.max, string([]rune(x.v)[runes(x.v)-1:]))
		}
	}
}

// Cada lista leva só os 200 itens mais recentes.
func TestBuildSnapshot_Mantem200MaisRecentes(t *testing.T) {
	f := newSnapFixture(t)
	id := f.card.ID
	const n = syncproto.MaxListItems + 10
	for i := 1; i <= n; i++ {
		s := fmt.Sprint(i)
		_, err := f.st.AddDecision(domain.Decision{CardID: id, What: "d" + s})
		must(t, err)
		must(t, f.st.UpsertEssentialFile(domain.EssentialFile{CardID: id, Path: "f" + s + ".go"}))
		_, err = f.st.AddTodo(domain.Todo{CardID: id, Text: "t" + s})
		must(t, err)
		_, err = f.st.AddQuestion(domain.Question{CardID: id, Text: "q" + s})
		must(t, err)
	}
	snap, _, err := BuildSnapshot(f.st, id, f.link, true)
	must(t, err)
	d := snap.Dev
	if len(d.Decisions) != 200 || d.Decisions[0].What != "d11" || d.Decisions[199].What != "d210" {
		t.Errorf("decisões: %d, %+v", len(d.Decisions), d.Decisions[0])
	}
	if len(d.Files) != 200 || d.Files[0].Path != "f11.go" || d.Files[199].Path != "f210.go" {
		t.Errorf("arquivos: %d, %+v", len(d.Files), d.Files[0])
	}
	if len(d.Todos) != 200 || d.Todos[0].Text != "t11" {
		t.Errorf("pendências: %d, %+v", len(d.Todos), d.Todos[0])
	}
	if len(snap.Questions) != 200 || snap.Questions[0].Text != "q11" || snap.Questions[199].Text != "q210" {
		t.Errorf("perguntas: %d, %+v", len(snap.Questions), snap.Questions[0])
	}
}

// O caminho sobe limpo (a/../b vira b); caminho que nem cabe no limite não sobe.
func TestBuildSnapshot_CaminhoLimpo(t *testing.T) {
	f := newSnapFixture(t)
	must(t, f.st.UpsertEssentialFile(domain.EssentialFile{CardID: f.card.ID, Path: "a/../b.go"}))
	must(t, f.st.UpsertEssentialFile(domain.EssentialFile{CardID: f.card.ID, Path: "./web/x.ts"}))
	must(t, f.st.UpsertEssentialFile(domain.EssentialFile{CardID: f.card.ID, Path: strings.Repeat("d/", 300) + "x.go"}))
	snap, _, err := BuildSnapshot(f.st, f.card.ID, f.link, true)
	must(t, err)
	if len(snap.Dev.Files) != 2 || snap.Dev.Files[0].Path != "b.go" || snap.Dev.Files[1].Path != "web/x.ts" {
		t.Fatalf("arquivos = %+v", snap.Dev.Files)
	}
}

// O retrato leva a chave do time já conhecida e a data da mudança de cada
// campo (não o updated_at do card, que anda com qualquer escrita).
func TestBuildSnapshot_ChaveDoTimeEDataDoCampo(t *testing.T) {
	f := newSnapFixture(t)
	snap, state, err := BuildSnapshot(f.st, f.card.ID, f.link, true)
	must(t, err)
	if snap.TeamKey != "" {
		t.Fatalf("primeiro envio com chave %q", snap.TeamKey)
	}
	must(t, f.st.MarkPushed(f.card.ID, 1, "PRD-1", state, time.Now()))
	c, _ := f.st.GetCardByID(f.card.ID)
	c.Title = "Novo"
	must(t, f.st.UpdateCard(c))
	c, _ = f.st.GetCardByID(f.card.ID)
	titleAt := c.UpdatedAt
	time.Sleep(5 * time.Millisecond)
	must(t, f.st.SetWhereStopped(c.ID, "parei", time.Now()))
	snap, _, err = BuildSnapshot(f.st, f.card.ID, f.link, true)
	must(t, err)
	if snap.TeamKey != "PRD-1" || snap.Title == nil || !snap.Title.At.Equal(titleAt) {
		t.Fatalf("chave %q, título %+v, quer data %v", snap.TeamKey, snap.Title, titleAt)
	}
}

func TestBuildSnapshot_CamposDeProduto(t *testing.T) {
	f := newSnapFixture(t)
	epic, err := f.st.CreateCard(domain.Card{Title: "E", ProjectID: f.proj.ID, Type: domain.TypeEpico})
	must(t, err)
	must(t, f.st.MarkPushed(epic.ID, 1, "PRD-9", store.TeamCardState{}, time.Now()))
	pts := 2.0
	kid, err := f.st.CreateCard(domain.Card{Title: "F", ProjectID: f.proj.ID, Type: domain.TypeHistoria,
		Priority: domain.PrioAlta, Points: &pts, Labels: []string{"a"}, ParentID: &epic.ID})
	must(t, err)
	snap, _, err := BuildSnapshot(f.st, kid.ID, f.link, true)
	must(t, err)
	if *snap.Type != "historia" || *snap.EpicKey != "PRD-9" || *snap.Priority != "alta" ||
		!snap.Points.Set || *snap.Points.Value != 2 || len(*snap.Labels) != 1 || (*snap.Labels)[0] != "a" {
		t.Fatalf("retrato: %+v", snap)
	}
	// Sem pai, sem pontos e sem labels: tudo vai, vazio.
	snap, _, err = BuildSnapshot(f.st, f.card.ID, f.link, true)
	must(t, err)
	if *snap.EpicKey != "" || *snap.Type != "tarefa" || *snap.Priority != "media" ||
		!snap.Points.Set || snap.Points.Value != nil || snap.Labels == nil || len(*snap.Labels) != 0 {
		t.Fatalf("retrato sem pai: %+v", snap)
	}
	// Pai ainda sem chave do time: EpicKey vazio.
	snap, _, err = BuildSnapshot(f.st, kid.ID, f.link, true)
	must(t, err)
	if _, err := f.st.DB.Exec(`UPDATE team_cards SET team_key='' WHERE card_id=?`, epic.ID); err != nil {
		t.Fatal(err)
	}
	snap, _, err = BuildSnapshot(f.st, kid.ID, f.link, true)
	must(t, err)
	if *snap.EpicKey != "" {
		t.Fatalf("pai sem chave: %q", *snap.EpicKey)
	}
}

func TestBuildSnapshot_Plano(t *testing.T) {
	f := newSnapFixture(t)
	t0 := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	_, err := f.st.SetPlan(f.card.ID, "docs/p.md", []string{"A\nB", "C", "D"}, "medio", "s1", t0)
	must(t, err)
	_, err = f.st.SetTaskStatus(f.card.ID, 2, domain.TaskDone, "s1", t0.Add(time.Minute))
	must(t, err)
	snap, _, err := BuildSnapshot(f.st, f.card.ID, f.link, false)
	must(t, err)
	p := snap.Dev.Plan
	if p == nil || p.Done != 1 || p.Total != 3 || p.Risk != "medio" || len(p.Tasks) != 3 {
		t.Fatalf("plano = %+v", p)
	}
	if p.Tasks[0].Title != "A B" || p.Tasks[0].Status != "a_fazer" || p.Tasks[1].N != 2 || p.Tasks[1].Status != "concluida" {
		t.Fatalf("tarefas = %+v", p.Tasks)
	}
}

func TestBuildSnapshot_PlanoCortaNoTetoEContaTudo(t *testing.T) {
	f := newSnapFixture(t)
	t0 := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	var titles []string
	for i := 0; i < syncproto.MaxPlanTasks+5; i++ {
		titles = append(titles, fmt.Sprintf("T%d", i))
	}
	_, err := f.st.SetPlan(f.card.ID, "docs/p.md", titles, "", "s1", t0)
	must(t, err)
	last := len(titles)
	_, err = f.st.SetTaskStatus(f.card.ID, last, domain.TaskDone, "s1", t0)
	must(t, err)
	snap, _, err := BuildSnapshot(f.st, f.card.ID, f.link, false)
	must(t, err)
	p := snap.Dev.Plan
	if len(p.Tasks) != syncproto.MaxPlanTasks || p.Total != last || p.Done != 1 || p.Tasks[0].N != 1 {
		t.Fatalf("plano = total %d done %d enviadas %d", p.Total, p.Done, len(p.Tasks))
	}
}

func TestBuildSnapshot_SemPlanoNil(t *testing.T) {
	f := newSnapFixture(t)
	snap, _, err := BuildSnapshot(f.st, f.card.ID, f.link, false)
	must(t, err)
	if snap.Dev.Plan != nil {
		t.Fatalf("plano = %+v", snap.Dev.Plan)
	}
}

func TestBuildSnapshot_ActiveSLimitadoADuracao(t *testing.T) {
	f := newSnapFixture(t)
	t0 := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	end := t0.Add(60 * time.Second)
	f.session(t, "s1", t0, &end)
	f.session(t, "s2", t0.Add(time.Hour), nil) // sem medida
	f.session(t, "s3", t0.Add(2*time.Hour), &end)
	_, err := f.st.DB.Exec(`UPDATE sessions SET active_s=500 WHERE id='s1'`)
	must(t, err)
	_, err = f.st.DB.Exec(`UPDATE sessions SET active_s=20 WHERE id='s3'`)
	must(t, err)
	snap, _, err := BuildSnapshot(f.st, f.card.ID, f.link, false)
	must(t, err)
	got := map[int64]*int64{}
	for _, s := range snap.Dev.Sessions {
		got[s.StartedAt.Unix()] = s.ActiveS
	}
	a1, a2, a3 := got[t0.Unix()], got[t0.Add(time.Hour).Unix()], got[t0.Add(2*time.Hour).Unix()]
	if a1 == nil || *a1 != snap.Dev.Sessions[0].DurationS || a2 != nil {
		t.Fatalf("active_s s1=%v s2=%v", a1, a2)
	}
	if a3 == nil {
		t.Fatalf("s3 sem active_s")
	}
}

func TestBuildSnapshot_PerguntaParaProduto(t *testing.T) {
	f := newSnapFixture(t)
	t0 := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	_, err := f.st.AddQuestion(domain.Question{CardID: f.card.ID, Text: "dev?", AskedAt: t0})
	must(t, err)
	q2, err := f.st.AddQuestion(domain.Question{CardID: f.card.ID, Text: "prod?", AddressedTo: "product", AskedAt: t0})
	must(t, err)
	must(t, f.st.AnswerQuestion(q2.ID, "sim", t0.Add(time.Hour)))
	snap, _, err := BuildSnapshot(f.st, f.card.ID, f.link, false)
	must(t, err)
	qs := snap.Questions
	if len(qs) != 2 || qs[0].AddressedTo != "" || qs[1].AddressedTo != "product" {
		t.Fatalf("perguntas = %+v", qs)
	}
	if qs[0].AskedAt == nil || !qs[0].AskedAt.Equal(t0) || qs[0].AnsweredAt != nil {
		t.Fatalf("dev = %+v", qs[0])
	}
	if qs[1].AnsweredAt == nil || !qs[1].AnsweredAt.Equal(t0.Add(time.Hour)) {
		t.Fatalf("produto = %+v", qs[1])
	}
}

func TestBuildSnapshot_PerguntaAntigaSemHoraManda_Nil(t *testing.T) {
	f := newSnapFixture(t)
	q, err := f.st.AddQuestion(domain.Question{CardID: f.card.ID, Text: "velha"})
	must(t, err)
	_, err = f.st.DB.Exec(`UPDATE questions SET asked_at=NULL WHERE id=?`, q.ID)
	must(t, err)
	snap, _, err := BuildSnapshot(f.st, f.card.ID, f.link, false)
	must(t, err)
	if len(snap.Questions) != 1 || snap.Questions[0].AskedAt != nil {
		t.Fatalf("perguntas = %+v", snap.Questions)
	}
}

func TestBuildSnapshot_ColumnAt(t *testing.T) {
	f := newSnapFixture(t)
	at := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	_, err := f.st.DB.Exec(`UPDATE cards SET col_at=? WHERE id=?`, at.Format(time.RFC3339Nano), f.card.ID)
	must(t, err)
	snap, _, err := BuildSnapshot(f.st, f.card.ID, f.link, false)
	must(t, err)
	if snap.ColumnAt == nil || !snap.ColumnAt.Equal(at) {
		t.Fatalf("column_at = %v", snap.ColumnAt)
	}
}

func TestBuildSnapshot_GatePendenteDoOrquestrador(t *testing.T) {
	f := newSnapFixture(t)
	gate := func() *syncproto.Orchestration {
		t.Helper()
		snap, _, err := BuildSnapshot(f.st, f.card.ID, f.link, true)
		must(t, err)
		return snap.Orchestration
	}
	// Card sem execução: o campo vai, sem gate.
	if o := gate(); o == nil || o.Gate != nil {
		t.Fatalf("sem execução = %+v", o)
	}
	plan, err := orchestrator.Build(orchestrator.Input{Options: orchestrator.Options{Scope: "back"}})
	must(t, err)
	_, err = f.st.SavePreview("preview", f.proj.ID, f.card.ID, plan)
	must(t, err)
	flow, err := f.st.StartFlow(f.proj.ID, f.card.ID, "start", store.Flow{Card: f.card.Key, Plan: plan, State: orchestrator.Ready, Budget: 100, Base: "abc"})
	must(t, err)
	if o := gate(); o == nil || o.Gate != nil {
		t.Fatalf("execução sem espera = %+v", o)
	}
	for i, step := range plan.Steps {
		if len(step.Gates) > 0 {
			flow.Index = i
			break
		}
	}
	step := flow.Current()
	flow.State, flow.Pending, flow.Digest = orchestrator.Waiting, step.Gates[len(step.Gates)-1:], strings.Repeat("a", 64)
	flow.History = append(flow.History, orchestrator.Record{Step: step.ID, Kind: "pass", Detail: "Contrato definido.\n" + strings.Repeat("ç", syncproto.MaxText)},
		orchestrator.Record{Step: step.ID, Kind: "approve", Detail: "ok"})
	_, err = f.st.DB.Exec(`DELETE FROM team_outbox`)
	must(t, err)
	flow, err = f.st.SaveFlow(flow)
	must(t, err)
	// Salvar o fluxo devolve o card à fila do time.
	var n int
	must(t, f.st.DB.QueryRow(`SELECT COUNT(*) FROM team_outbox WHERE card_id = ?`, f.card.ID).Scan(&n))
	if n != 1 {
		t.Fatalf("fila = %d", n)
	}
	g := gate().Gate
	if g == nil || g.RunID != flow.ID || g.Step != step.ID || g.Version != flow.Version || g.Digest != flow.Digest ||
		len(g.Roles) != len(step.Gates) || len(g.Pending) != 1 || g.Pending[0] != gateRoles[step.Gates[len(step.Gates)-1]] {
		t.Fatalf("gate = %+v", g)
	}
	if !strings.HasPrefix(g.Summary, "Contrato definido.") || utf8.RuneCountInString(g.Summary) != syncproto.MaxText {
		t.Fatalf("resumo com %d caracteres", utf8.RuneCountInString(g.Summary))
	}
	if err := teamstore.CheckGate(*g); err != nil {
		t.Fatalf("o servidor recusaria o gate: %v", err)
	}
	// Gate que o servidor recusaria não sobe, e o retrato não mexe no que já está lá.
	flow.Digest = "curto"
	flow, err = f.st.SaveFlow(flow)
	must(t, err)
	if o := gate(); o != nil {
		t.Fatalf("gate inválido subiu: %+v", o)
	}
	flow.Digest = strings.Repeat("a", 64)
	// Pergunta bloqueante não sobe como gate.
	flow.Question = true
	_, err = f.st.SaveFlow(flow)
	must(t, err)
	if o := gate(); o == nil || o.Gate != nil {
		t.Fatalf("pergunta virou gate: %+v", o.Gate)
	}
}
