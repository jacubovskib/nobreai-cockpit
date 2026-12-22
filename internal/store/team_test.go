package store

import (
	"errors"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

// teamFixture: projeto ligado (com um sub-projeto) e projeto não ligado, cada
// um com um card, já com team_cards.
type teamFixture struct {
	s                      *Store
	linked, sub, unlinked  int64
	cLinked, cSub, cUnlink domain.Card
}

func newTeamFixture(t *testing.T) *teamFixture {
	t.Helper()
	s := newTestStore(t)
	mk := func(name string) int64 {
		p, err := s.CreateProject(name, "/w/"+name)
		if err != nil {
			t.Fatal(err)
		}
		return p.ID
	}
	f := &teamFixture{s: s, linked: mk("ligado"), sub: mk("filho"), unlinked: mk("solto")}
	if _, err := s.DB.Exec(`UPDATE projects SET parent_id=? WHERE id=?`, f.linked, f.sub); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LinkTeamProject(TeamLink{ProjectID: f.linked, TeamProjectID: 7, TeamProjectName: "Time"}, false); err != nil {
		t.Fatal(err)
	}
	mkCard := func(pid int64) domain.Card {
		c, err := s.CreateCard(domain.Card{Title: "t", ProjectID: pid})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	f.cLinked, f.cSub, f.cUnlink = mkCard(f.linked), mkCard(f.sub), mkCard(f.unlinked)
	// Cards novos já entram sozinhos; zera a fila para medir só a escrita.
	if _, err := s.DB.Exec(`DELETE FROM team_outbox`); err != nil {
		t.Fatal(err)
	}
	return f
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (f *teamFixture) rev(t *testing.T, cardID int64) int64 {
	t.Helper()
	var r int64
	err := f.s.DB.QueryRow(`SELECT rev FROM team_outbox WHERE card_id=?`, cardID).Scan(&r)
	if err != nil {
		return 0
	}
	return r
}

func TestTeamTriggers_CadaEscritaMarcaSujo(t *testing.T) {
	type write struct {
		name string
		fn   func(f *teamFixture, c domain.Card) error
	}
	writes := []write{
		{"UpdateCard", func(f *teamFixture, c domain.Card) error {
			c.Title = "novo título"
			return f.s.UpdateCard(c)
		}},
		{"SetWhereStopped", func(f *teamFixture, c domain.Card) error {
			return f.s.SetWhereStopped(c.ID, "parei aqui", time.Now())
		}},
		{"AddDecision", func(f *teamFixture, c domain.Card) error {
			_, err := f.s.AddDecision(domain.Decision{CardID: c.ID, What: "x", At: time.Now()})
			return err
		}},
		{"UpsertEssentialFile", func(f *teamFixture, c domain.Card) error {
			return f.s.UpsertEssentialFile(domain.EssentialFile{CardID: c.ID, Path: "a.go", Why: "w"})
		}},
		{"AddTodo", func(f *teamFixture, c domain.Card) error {
			_, err := f.s.AddTodo(domain.Todo{CardID: c.ID, Text: "x"})
			return err
		}},
		{"SetTodoDone", func(f *teamFixture, c domain.Card) error {
			td, err := f.s.AddTodo(domain.Todo{CardID: c.ID, Text: "y"})
			if err != nil {
				return err
			}
			if _, err := f.s.DB.Exec(`DELETE FROM team_outbox`); err != nil {
				return err
			}
			return f.s.SetTodoDone(td.ID, true)
		}},
		{"AddQuestion", func(f *teamFixture, c domain.Card) error {
			_, err := f.s.AddQuestion(domain.Question{CardID: c.ID, Text: "?"})
			return err
		}},
		{"AnswerQuestion", func(f *teamFixture, c domain.Card) error {
			q, err := f.s.AddQuestion(domain.Question{CardID: c.ID, Text: "?"})
			if err != nil {
				return err
			}
			if _, err := f.s.DB.Exec(`DELETE FROM team_outbox`); err != nil {
				return err
			}
			return f.s.AnswerQuestion(q.ID, "sim", time.Now())
		}},
		{"MoveCard", func(f *teamFixture, c domain.Card) error {
			return f.s.MoveCard(c.Key, domain.Revisao)
		}},
		{"SetCardBranch", func(f *teamFixture, c domain.Card) error {
			_, err := f.s.SetCardBranch(c.ID, "feat/x")
			return err
		}},
		{"SessaoInsert", func(f *teamFixture, c domain.Card) error {
			x := newSession("claude:i"+c.Key, 1)
			x.CardID = &c.ID
			return f.s.StartSession(x)
		}},
		{"SessaoEndedAt", func(f *teamFixture, c domain.Card) error {
			x := newSession("claude:e"+c.Key, 1)
			x.CardID = &c.ID
			if err := f.s.StartSession(x); err != nil {
				return err
			}
			if _, err := f.s.DB.Exec(`DELETE FROM team_outbox`); err != nil {
				return err
			}
			return f.s.EndSession(x.ID, "fim", time.Now())
		}},
		{"SessaoPidDeadAt", func(f *teamFixture, c domain.Card) error {
			x := newSession("claude:p"+c.Key, 1)
			x.CardID = &c.ID
			if err := f.s.StartSession(x); err != nil {
				return err
			}
			if _, err := f.s.DB.Exec(`DELETE FROM team_outbox`); err != nil {
				return err
			}
			return f.s.MarkPIDDead(x.ID, time.Now())
		}},
		{"SessaoActiveS", func(f *teamFixture, c domain.Card) error {
			x := newSession("claude:a"+c.Key, 1)
			x.CardID = &c.ID
			if err := f.s.StartSession(x); err != nil {
				return err
			}
			at := time.Now()
			if err := f.s.TurnStart(x.ID, at.Add(-time.Minute)); err != nil {
				return err
			}
			if _, err := f.s.DB.Exec(`DELETE FROM team_outbox`); err != nil {
				return err
			}
			return f.s.CloseOpenTurn(x.ID, at)
		}},
		{"UsageComCard", func(f *teamFixture, c domain.Card) error {
			x := newSession("claude:u"+c.Key, 1)
			x.CardID = &c.ID
			if err := f.s.StartSession(x); err != nil {
				return err
			}
			if _, err := f.s.DB.Exec(`DELETE FROM team_outbox`); err != nil {
				return err
			}
			return f.s.UpsertUsage([]domain.UsageRow{{SessionID: x.ID, MessageID: "m", Model: "m", Input: 5, At: time.Now()}})
		}},
	}
	for _, w := range writes {
		t.Run(w.name, func(t *testing.T) {
			f := newTeamFixture(t)
			for name, c := range map[string]domain.Card{"ligado": f.cLinked, "sub-projeto": f.cSub} {
				if _, err := f.s.DB.Exec(`DELETE FROM team_outbox`); err != nil {
					t.Fatal(err)
				}
				if err := w.fn(f, c); err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				if f.rev(t, c.ID) < 1 {
					t.Errorf("%s: escrita não marcou o card como sujo", name)
				}
			}
			if _, err := f.s.DB.Exec(`DELETE FROM team_outbox`); err != nil {
				t.Fatal(err)
			}
			if err := w.fn(f, f.cUnlink); err != nil {
				t.Fatal(err)
			}
			var n int
			if err := f.s.DB.QueryRow(`SELECT count(*) FROM team_outbox WHERE card_id=?`, f.cUnlink.ID).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n != 0 {
				t.Errorf("card do projeto não ligado entrou na fila")
			}
		})
	}
}

func TestTeamTriggers_CardNovoEmProjetoLigado(t *testing.T) {
	f := newTeamFixture(t)
	for name, pid := range map[string]int64{"ligado": f.linked, "sub-projeto": f.sub} {
		c, err := f.s.CreateCard(domain.Card{Title: "novo", ProjectID: pid})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.TeamCard(c.ID); err != nil {
			t.Errorf("%s: sem team_cards: %v", name, err)
		}
		if f.rev(t, c.ID) != 1 {
			t.Errorf("%s: rev = %d, quer 1", name, f.rev(t, c.ID))
		}
	}
	c, err := f.s.CreateCard(domain.Card{Title: "solto", ProjectID: f.unlinked})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.TeamCard(c.ID); !errors.Is(err, ErrNotFound) || f.rev(t, c.ID) != 0 {
		t.Errorf("card de projeto não ligado entrou: err=%v", err)
	}
}

func TestUnlink_EscritasNaoEntramNaFila(t *testing.T) {
	f := newTeamFixture(t)
	if err := f.s.UnlinkTeamProject(f.linked); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SetWhereStopped(f.cLinked.ID, "x", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SetWhereStopped(f.cSub.ID, "x", time.Now()); err != nil {
		t.Fatal(err)
	}
	if f.rev(t, f.cLinked.ID) != 0 || f.rev(t, f.cSub.ID) != 0 {
		t.Fatal("escrita após desligar entrou na fila")
	}
	if _, err := f.s.TeamCard(f.cLinked.ID); err != nil {
		t.Fatalf("team_cards deve continuar: %v", err)
	}
	if _, err := f.s.LinkTeamProject(TeamLink{ProjectID: f.linked, TeamProjectID: 7}, false); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SetWhereStopped(f.cLinked.ID, "y", time.Now()); err != nil {
		t.Fatal(err)
	}
	if f.rev(t, f.cLinked.ID) != 1 {
		t.Fatalf("religado: rev = %d, quer 1", f.rev(t, f.cLinked.ID))
	}
}

func TestLinkTeamProject_SubirAbertos(t *testing.T) {
	for _, up := range []bool{true, false} {
		s := newTestStore(t)
		p, err := s.CreateProject("a", "/w/a")
		must(t, err)
		sub, err := s.CreateProject("b", "/w/b")
		must(t, err)
		_, err = s.DB.Exec(`UPDATE projects SET parent_id=? WHERE id=?`, p.ID, sub.ID)
		must(t, err)
		var open, done, subOpen domain.Card
		open, err = s.CreateCard(domain.Card{Title: "a", ProjectID: p.ID})
		must(t, err)
		done, err = s.CreateCard(domain.Card{Title: "b", ProjectID: p.ID, Column: domain.Concluido})
		must(t, err)
		subOpen, err = s.CreateCard(domain.Card{Title: "c", ProjectID: sub.ID, Column: domain.Revisao})
		must(t, err)
		if n, err := s.OpenCardsCount(p.ID); err != nil || n != 2 {
			t.Fatalf("OpenCardsCount = %d err=%v", n, err)
		}
		q, err := s.LinkTeamProject(TeamLink{ProjectID: p.ID, TeamProjectID: 1}, up)
		if err != nil {
			t.Fatal(err)
		}
		dueIDs := func() map[int64]bool {
			items, err := s.DueOutbox(time.Now(), 0, 100)
			must(t, err)
			m := map[int64]bool{}
			for _, it := range items {
				m[it.CardID] = true
			}
			return m
		}
		got := dueIDs()
		if up {
			if q != 2 || !got[open.ID] || !got[subOpen.ID] || got[done.ID] {
				t.Errorf("up=true: queued=%d fila=%v", q, got)
			}
		} else {
			if q != 0 || len(got) != 0 {
				t.Errorf("up=false: queued=%d fila=%v", q, got)
			}
			// Mudar o card não o põe na fila: segue fora da sincronização.
			if err := s.SetWhereStopped(open.ID, "x", time.Now()); err != nil {
				t.Fatal(err)
			}
			if len(dueIDs()) != 0 {
				t.Errorf("up=false: card antigo entrou na fila após mudar")
			}
		}
		if l, err := s.TeamLinkFor(sub.ID); err != nil || l == nil || l.ProjectID != p.ID {
			t.Errorf("TeamLinkFor(sub) = %+v err=%v", l, err)
		}
		if ls, err := s.TeamLinks(); err != nil || len(ls) != 1 {
			t.Errorf("TeamLinks = %d", len(ls))
		}
	}
}

func TestMarkPushed_NaoPerdeMudancaDuranteEnvio(t *testing.T) {
	f := newTeamFixture(t)
	id := f.cLinked.ID
	if err := f.s.SetWhereStopped(id, "1", time.Now()); err != nil {
		t.Fatal(err)
	}
	items, err := f.s.DueOutbox(time.Now(), 0, 10)
	must(t, err)
	if len(items) != 1 || items[0].Rev != 1 {
		t.Fatalf("fila: %+v", items)
	}
	if err := f.s.SetWhereStopped(id, "2", time.Now()); err != nil { // rev 2 durante o envio
		t.Fatal(err)
	}
	title := "t"
	if err := f.s.MarkPushed(id, 1, "PRD-1", TeamCardState{SentTitle: &title}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if f.rev(t, id) != 2 {
		t.Fatalf("fila perdeu a mudança: rev=%d", f.rev(t, id))
	}
	if err := f.s.MarkPushed(id, 2, "PRD-1", TeamCardState{SentTitle: &title}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if f.rev(t, id) != 0 {
		t.Fatal("fila deveria esvaziar")
	}
	st, err := f.s.TeamCard(id)
	if err != nil || st.TeamKey != "PRD-1" || st.SentTitle == nil || *st.SentTitle != "t" || st.PushedAt == nil {
		t.Fatalf("estado: %+v err=%v", st, err)
	}
	if k, err := f.s.TeamKeys(); err != nil || k[id] != "PRD-1" {
		t.Fatalf("TeamKeys: %v", k)
	}
}

func TestDueOutbox_RespeitaEsperaEIntervalo(t *testing.T) {
	f := newTeamFixture(t)
	a, b := f.cLinked.ID, f.cSub.ID
	must(t, f.s.SetWhereStopped(a, "x", time.Now()))
	must(t, f.s.SetWhereStopped(b, "x", time.Now()))
	now := time.Now()
	if err := f.s.MarkPushFailed(a, 1, now.Add(time.Minute), "boom"); err != nil {
		t.Fatal(err)
	}
	if p, fl, err := f.s.OutboxStats(); err != nil || p != 2 || fl != 1 {
		t.Fatalf("stats = %d/%d", p, fl)
	}
	items, err := f.s.DueOutbox(now, 0, 10)
	must(t, err)
	if len(items) != 1 || items[0].CardID != b {
		t.Fatalf("espera: %+v", items)
	}
	items, err = f.s.DueOutbox(now.Add(2*time.Minute), 0, 10)
	must(t, err)
	if len(items) != 2 {
		t.Fatalf("depois da espera: %+v", items)
	}
	// Intervalo mínimo entre envios do mesmo card.
	must(t, f.s.MarkPushed(b, 1, "PRD-2", TeamCardState{}, now))
	must(t, f.s.SetWhereStopped(b, "y", time.Now()))
	items, err = f.s.DueOutbox(now.Add(2*time.Minute), 5*time.Minute, 10)
	must(t, err)
	for _, it := range items {
		if it.CardID == b {
			t.Fatalf("card enviado há 2min saiu antes do intervalo: %+v", items)
		}
	}
	items, err = f.s.DueOutbox(now.Add(10*time.Minute), 5*time.Minute, 10)
	must(t, err)
	if len(items) != 2 {
		t.Fatalf("depois do intervalo: %+v", items)
	}
	if items, err = f.s.DueOutbox(now.Add(10*time.Minute), 5*time.Minute, 1); err != nil || len(items) != 1 {
		t.Fatalf("limit: %+v", items)
	}
	if err := f.s.DropFromOutbox(a, "recusado"); err != nil {
		t.Fatal(err)
	}
	if st, err := f.s.TeamCard(a); err != nil || st.Error != "recusado" {
		t.Fatalf("erro não gravado: %+v", st)
	}
	if p, _, err := f.s.OutboxStats(); err != nil || p != 1 {
		t.Fatalf("pending = %d", p)
	}
}

func TestResolveCardKey(t *testing.T) {
	f := newTeamFixture(t)
	c := f.cLinked
	if err := f.s.MarkPushed(c.ID, 1, "PRD-3", TeamCardState{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, in := range []string{c.Key, "nac-" + c.Key[4:], "PRD-3", "prd-3"} {
		got, err := f.s.ResolveCardKey(in)
		if err != nil || got != c.Key {
			t.Errorf("ResolveCardKey(%q) = %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"PRD-99", "NAC-9999", ""} {
		if _, err := f.s.ResolveCardKey(in); !errors.Is(err, ErrNotFound) {
			t.Errorf("ResolveCardKey(%q) err = %v", in, err)
		}
	}
}

func TestMigracao024_MantemDados(t *testing.T) {
	path := t.TempDir() + "/cockpit.db"
	s, err := openUpTo(path, 23)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO projects(name, path) VALUES ('a','/a')`,
		`INSERT INTO cards(key, project_id, title, created_at, updated_at) VALUES ('NAC-1',1,'c','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`,
	} {
		if _, err := s.DB.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	c, err := s.GetCard("NAC-1")
	if err != nil || c.Title != "c" {
		t.Fatalf("card: %+v err=%v", c, err)
	}
	if _, err := s.DB.Exec(`SELECT 1 FROM team_links, team_cards, team_outbox LIMIT 1`); err != nil {
		t.Fatal(err)
	}
}

// O monitoramento reescreve branch_head/branch_diverged a cada ciclo: sem
// mudar nada que sobe no retrato, o card não pode voltar para a fila.
func TestTeamTriggers_CampoQueNaoSobeNaoSuja(t *testing.T) {
	f := newTeamFixture(t)
	id := f.cLinked.ID
	if _, err := f.s.SetCardBranch(id, "feat/x"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.SetBranchHead(id, "feat/x", "abc", false); err != nil {
		t.Fatal(err)
	}
	must(t, f.s.MarkPushed(id, f.rev(t, id), "PRD-1", TeamCardState{}, time.Now()))
	if f.rev(t, id) != 0 {
		t.Fatal("fila deveria estar vazia")
	}
	// Mesmos valores, e depois um head novo: nenhum dos dois suja.
	for _, head := range []string{"abc", "def"} {
		if _, err := f.s.SetBranchHead(id, "feat/x", head, false); err != nil {
			t.Fatal(err)
		}
		if f.rev(t, id) != 0 {
			t.Fatalf("SetBranchHead(%s) sujou o card", head)
		}
	}
	if _, err := f.s.DB.Exec(`UPDATE cards SET plan_path='p.md', updated_at='x' WHERE id=?`, id); err != nil {
		t.Fatal(err)
	}
	if f.rev(t, id) != 0 {
		t.Fatal("plan_path/updated_at sujaram o card")
	}
	// Campo que sobe continua sujando.
	if _, err := f.s.SetCardBranch(id, "feat/y"); err != nil {
		t.Fatal(err)
	}
	if f.rev(t, id) != 1 {
		t.Fatalf("SetCardBranch: rev = %d, quer 1", f.rev(t, id))
	}
	must(t, f.s.MoveCard(f.cLinked.Key, domain.Revisao))
	if f.rev(t, id) != 2 {
		t.Fatalf("MoveCard: rev = %d, quer 2", f.rev(t, id))
	}
}

// Cada campo de produto tem a data da própria mudança: escrever outro campo
// (onde parei, coluna) não mexe nela.
func TestTeamCard_DataDeCadaCampo(t *testing.T) {
	f := newTeamFixture(t)
	c0, err := f.s.GetCardByID(f.cLinked.ID)
	must(t, err)
	st, err := f.s.TeamCard(c0.ID)
	must(t, err)
	if st.TitleAt == nil || st.GoalAt == nil || st.DoneWhenAt == nil || !st.TitleAt.Equal(c0.UpdatedAt) {
		t.Fatalf("datas iniciais = %v %v %v (card %v)", st.TitleAt, st.GoalAt, st.DoneWhenAt, c0.UpdatedAt)
	}
	t0 := *st.TitleAt
	time.Sleep(5 * time.Millisecond)
	must(t, f.s.SetWhereStopped(c0.ID, "parei", time.Now()))
	if st, _ = f.s.TeamCard(c0.ID); !st.TitleAt.Equal(t0) {
		t.Fatalf("onde parei mexeu na data do título: %v -> %v", t0, st.TitleAt)
	}
	cur, err := f.s.GetCardByID(c0.ID)
	must(t, err)
	cur.Title = "novo"
	must(t, f.s.UpdateCard(cur))
	cur, _ = f.s.GetCardByID(c0.ID)
	st, _ = f.s.TeamCard(c0.ID)
	if !st.TitleAt.Equal(cur.UpdatedAt) || !st.GoalAt.Equal(t0) || !st.DoneWhenAt.Equal(t0) {
		t.Fatalf("depois do título: título %v (card %v), objetivo %v, critério %v", st.TitleAt, cur.UpdatedAt, st.GoalAt, st.DoneWhenAt)
	}
}

func TestLinkTeamProject_DataDosCamposDosCardsAbertos(t *testing.T) {
	s := newTestStore(t)
	p, err := s.CreateProject("p", "/w/p")
	must(t, err)
	c, err := s.CreateCard(domain.Card{Title: "t", ProjectID: p.ID})
	must(t, err)
	c, _ = s.GetCardByID(c.ID)
	_, err = s.LinkTeamProject(TeamLink{ProjectID: p.ID, TeamProjectID: 1}, true)
	must(t, err)
	st, err := s.TeamCard(c.ID)
	must(t, err)
	if st.TitleAt == nil || !st.TitleAt.Equal(c.UpdatedAt) {
		t.Fatalf("data do título = %v, quer %v", st.TitleAt, c.UpdatedAt)
	}
}

// O estado da sincronização pertence a (url, dispositivo).
func TestClaimTeamSync(t *testing.T) {
	f := newTeamFixture(t)
	title := "t"
	must(t, f.s.MarkPushed(f.cLinked.ID, 0, "PRD-1", TeamCardState{SentTitle: &title, SentGoal: &title, SentDoneWhen: &title}, time.Now()))
	must(t, f.s.DropFromOutbox(f.cSub.ID, "recusado"))
	before, _ := f.s.TeamCard(f.cLinked.ID)

	claim, err := f.s.ClaimTeamSync("https://time.x.com", 1)
	must(t, err)
	if claim != ClaimPrimeiro {
		t.Fatalf("primeiro = %q", claim)
	}
	if st, _ := f.s.TeamCard(f.cLinked.ID); st.SentTitle == nil || st.TeamKey != "PRD-1" {
		t.Fatalf("primeiro registro mexeu no estado: %+v", st)
	}
	// mesmo dono (com barra no fim): nada muda
	if claim, err = f.s.ClaimTeamSync("https://time.x.com/", 1); err != nil || claim != ClaimMesmo {
		t.Fatalf("mesmo dono = %q %v", claim, err)
	}

	// dispositivo novo no mesmo servidor: esquece o que foi enviado e põe todos na fila
	must(t, f.s.AddPendingUnlink(9))
	if claim, err = f.s.ClaimTeamSync("https://time.x.com", 2); err != nil || claim != ClaimDispositivo {
		t.Fatalf("dispositivo novo = %q %v", claim, err)
	}
	st, _ := f.s.TeamCard(f.cLinked.ID)
	if st.SentTitle != nil || st.SentGoal != nil || st.SentDoneWhen != nil || st.PushedAt != nil || st.TeamKey != "PRD-1" {
		t.Fatalf("estado depois do dispositivo novo: %+v", st)
	}
	if st.TitleAt == nil || !st.TitleAt.Equal(*before.TitleAt) {
		t.Fatalf("data do título mudou: %v -> %v", before.TitleAt, st.TitleAt)
	}
	if sub, _ := f.s.TeamCard(f.cSub.ID); sub.Error != "" {
		t.Fatalf("recusa antiga ficou: %q", sub.Error)
	}
	if f.rev(t, f.cLinked.ID) == 0 || f.rev(t, f.cSub.ID) == 0 || f.rev(t, f.cUnlink.ID) != 0 {
		t.Fatal("fila depois do dispositivo novo")
	}
	if ids, _ := f.s.PendingUnlinks(); len(ids) != 1 {
		t.Fatalf("aviso pendente sumiu no mesmo servidor: %v", ids)
	}

	// outro servidor: começa do zero
	if claim, err = f.s.ClaimTeamSync("https://outro.x.com", 2); err != nil || claim != ClaimServidor {
		t.Fatalf("outro servidor = %q %v", claim, err)
	}
	var n int
	must(t, f.s.DB.QueryRow(`SELECT (SELECT count(*) FROM team_links) + (SELECT count(*) FROM team_cards) + (SELECT count(*) FROM team_outbox)`).Scan(&n))
	if n != 0 {
		t.Fatalf("restos do servidor antigo: %d", n)
	}
	if ids, _ := f.s.PendingUnlinks(); len(ids) != 0 {
		t.Fatalf("avisos pendentes do servidor antigo: %v", ids)
	}
}

func TestPendingUnlinks(t *testing.T) {
	f := newTeamFixture(t)
	must(t, f.s.AddPendingUnlink(3))
	must(t, f.s.AddPendingUnlink(3))
	must(t, f.s.AddPendingUnlink(4))
	if ids, err := f.s.PendingUnlinks(); err != nil || len(ids) != 2 || ids[0].TeamProjectID != 3 || ids[1].TeamProjectID != 4 {
		t.Fatalf("pendentes = %v %v", ids, err)
	}
	// falha: guarda tentativas e próxima tentativa; guardar de novo não zera
	next := time.UnixMilli(1_700_000_000_000)
	must(t, f.s.DelayPendingUnlink(3, 2, next))
	must(t, f.s.AddPendingUnlink(3))
	if ids, _ := f.s.PendingUnlinks(); ids[0] != (PendingUnlink{TeamProjectID: 3, Attempts: 2, NextTryMs: next.UnixMilli()}) || ids[1].Attempts != 0 {
		t.Fatalf("depois da falha = %+v", ids)
	}
	must(t, f.s.RemovePendingUnlink(3))
	// ligar de novo o projeto do time tira o aviso pendente dele
	p, err := f.s.CreateProject("outro", "/w/outro")
	must(t, err)
	_, err = f.s.LinkTeamProject(TeamLink{ProjectID: p.ID, TeamProjectID: 4}, false)
	must(t, err)
	if ids, _ := f.s.PendingUnlinks(); len(ids) != 0 {
		t.Fatalf("pendentes = %v", ids)
	}
}

// A lista antiga (só os números) continua legível e editável.
func TestPendingUnlinks_LeFormatoAntigo(t *testing.T) {
	f := newTeamFixture(t)
	_, err := f.s.DB.Exec(`INSERT INTO settings(key, value) VALUES ('team_pending_unlinks', '[3,4,5]')`)
	must(t, err)
	ids, err := f.s.PendingUnlinks()
	if err != nil || len(ids) != 3 || ids[0] != (PendingUnlink{TeamProjectID: 3}) || ids[2].TeamProjectID != 5 {
		t.Fatalf("pendentes = %+v %v", ids, err)
	}
	must(t, f.s.DelayPendingUnlink(4, 1, time.UnixMilli(5000)))
	// ligar de novo também lê o formato misto
	p, err := f.s.CreateProject("outro", "/w/outro")
	must(t, err)
	_, err = f.s.LinkTeamProject(TeamLink{ProjectID: p.ID, TeamProjectID: 5}, false)
	must(t, err)
	ids, err = f.s.PendingUnlinks()
	if err != nil || len(ids) != 2 || ids[0] != (PendingUnlink{TeamProjectID: 3}) ||
		ids[1] != (PendingUnlink{TeamProjectID: 4, Attempts: 1, NextTryMs: 5000}) {
		t.Fatalf("depois = %+v %v", ids, err)
	}
}

// Dono http://localhost:7430 e login novo em http://127.0.0.1:7430/: é o
// mesmo servidor, nada é apagado.
func TestClaimTeamSync_URLEquivalenteNaoApaga(t *testing.T) {
	f := newTeamFixture(t)
	title := "t"
	must(t, f.s.MarkPushed(f.cLinked.ID, 0, "PRD-1", TeamCardState{SentTitle: &title, SentGoal: &title, SentDoneWhen: &title}, time.Now()))
	must(t, f.s.AddPendingUnlink(9))
	_, err := f.s.ClaimTeamSync("http://localhost:7430", 1)
	must(t, err)
	if claim, err := f.s.ClaimTeamSync("http://127.0.0.1:7430/", 1); err != nil || claim != ClaimMesmo {
		t.Fatalf("mesmo dispositivo = %q %v", claim, err)
	}
	if st, _ := f.s.TeamCard(f.cLinked.ID); st.SentTitle == nil || st.TeamKey != "PRD-1" {
		t.Fatalf("estado mexido: %+v", st)
	}
	// outro dispositivo no mesmo servidor: só o caminho de dispositivo novo
	if claim, err := f.s.ClaimTeamSync("HTTP://LOCALHOST:7430/", 2); err != nil || claim != ClaimDispositivo {
		t.Fatalf("outro dispositivo = %q %v", claim, err)
	}
	st, _ := f.s.TeamCard(f.cLinked.ID)
	if st.SentTitle != nil || st.TeamKey != "PRD-1" {
		t.Fatalf("estado depois do dispositivo novo: %+v", st)
	}
	if l, _ := f.s.TeamLinkFor(f.linked); l == nil {
		t.Fatal("ligação apagada")
	}
	if ids, _ := f.s.PendingUnlinks(); len(ids) != 1 {
		t.Fatalf("aviso pendente sumiu: %v", ids)
	}
}

// Cards recusados voltam para a fila, sem a recusa; os que não sincronizam ficam.
func TestRequeueTeamRejected(t *testing.T) {
	f := newTeamFixture(t)
	must(t, f.s.DropFromOutbox(f.cLinked.ID, "o card PRD-1 pertence a outro dispositivo"))
	n, err := f.s.RequeueTeamRejected()
	if err != nil || n != 1 {
		t.Fatalf("n = %d %v", n, err)
	}
	if st, _ := f.s.TeamCard(f.cLinked.ID); st.Error != "" {
		t.Fatalf("recusa ficou: %q", st.Error)
	}
	if f.rev(t, f.cLinked.ID) == 0 || f.rev(t, f.cSub.ID) != 0 {
		t.Fatal("fila errada")
	}
	if n, _, _ := f.s.TeamRejected(); n != 0 {
		t.Fatalf("recusados = %d", n)
	}
	if n, err := f.s.RequeueTeamRejected(); err != nil || n != 0 {
		t.Fatalf("sem recusa: %d %v", n, err)
	}
}

func TestEnqueueSyncedCards(t *testing.T) {
	f := newTeamFixture(t)
	must(t, f.s.SetWhereStopped(f.cLinked.ID, "x", time.Now()))
	r0 := f.rev(t, f.cLinked.ID)
	n, err := f.s.EnqueueSyncedCards()
	must(t, err)
	if n != 2 || f.rev(t, f.cLinked.ID) != r0+1 || f.rev(t, f.cSub.ID) != 1 || f.rev(t, f.cUnlink.ID) != 0 {
		t.Fatalf("n=%d revs=%d %d %d", n, f.rev(t, f.cLinked.ID), f.rev(t, f.cSub.ID), f.rev(t, f.cUnlink.ID))
	}
}

func TestTeamRejected(t *testing.T) {
	f := newTeamFixture(t)
	if n, msg, err := f.s.TeamRejected(); err != nil || n != 0 || msg != "" {
		t.Fatalf("sem recusa: %d %q %v", n, msg, err)
	}
	must(t, f.s.DropFromOutbox(f.cLinked.ID, "título grande demais"))
	must(t, f.s.DropFromOutbox(f.cSub.ID, "outro motivo"))
	if n, msg, err := f.s.TeamRejected(); err != nil || n != 2 || msg == "" {
		t.Fatalf("recusas: %d %q %v", n, msg, err)
	}
	// recusa de projeto desligado não conta
	must(t, f.s.UnlinkTeamProject(f.linked))
	if n, _, _ := f.s.TeamRejected(); n != 0 {
		t.Fatalf("recusas depois de desligar = %d", n)
	}
}

// Apagar um projeto ligado (sem cards) ou um card sincronizado não esbarra
// nas tabelas da sincronização.
func TestApagarProjetoLigadoECardSincronizado(t *testing.T) {
	s := newTestStore(t)
	p, err := s.CreateProject("p", "/w/p")
	must(t, err)
	_, err = s.LinkTeamProject(TeamLink{ProjectID: p.ID, TeamProjectID: 1}, false)
	must(t, err)
	q, err := s.CreateProject("q", "/w/q")
	must(t, err)
	_, err = s.LinkTeamProject(TeamLink{ProjectID: q.ID, TeamProjectID: 2}, false)
	must(t, err)
	c, err := s.CreateCard(domain.Card{Title: "t", ProjectID: q.ID})
	must(t, err)
	if _, err := s.DB.Exec(`DELETE FROM cards WHERE id = ?`, c.ID); err != nil {
		t.Fatalf("apagar card sincronizado: %v", err)
	}
	if err := s.DeleteProject(p.ID); err != nil {
		t.Fatalf("apagar projeto ligado: %v", err)
	}
	if l, _ := s.TeamLinkFor(p.ID); l != nil {
		t.Fatal("ligação ficou")
	}
}

func TestTeamOutbox_CamposDeProdutoSujam(t *testing.T) {
	f := newTeamFixture(t)
	id := f.cLinked.ID
	epic, err := f.s.CreateCard(domain.Card{Title: "E", ProjectID: f.linked, Type: domain.TypeEpico})
	must(t, err)
	must(t, f.s.MarkPushed(id, f.rev(t, id), "PRD-1", TeamCardState{}, time.Now()))
	must(t, f.s.MarkPushed(epic.ID, f.rev(t, epic.ID), "PRD-2", TeamCardState{}, time.Now()))
	if f.rev(t, id) != 0 {
		t.Fatal("fila deveria estar vazia")
	}
	pts := 3.0
	steps := []struct {
		name string
		edit func(c *domain.Card)
	}{
		{"tipo", func(c *domain.Card) { c.Type = domain.TypeBug }},
		{"prioridade", func(c *domain.Card) { c.Priority = domain.PrioAlta }},
		{"pontos", func(c *domain.Card) { c.Points = &pts }},
		{"épico", func(c *domain.Card) { c.ParentID = &epic.ID }},
		{"label posta", func(c *domain.Card) { c.Labels = []string{"a"} }},
		{"label tirada", func(c *domain.Card) { c.Labels = nil }},
	}
	want := int64(0)
	for _, s := range steps {
		c, err := f.s.GetCardByID(id)
		must(t, err)
		s.edit(&c)
		must(t, f.s.UpdateCard(c))
		want++
		if got := f.rev(t, id); got < want {
			t.Fatalf("%s não sujou a fila: rev=%d", s.name, got)
		}
		want = f.rev(t, id)
	}
	must(t, f.s.MarkPushed(id, f.rev(t, id), "PRD-1", TeamCardState{}, time.Now()))
	if _, err := f.s.DB.Exec(`UPDATE cards SET updated_at='x' WHERE id=?`, id); err != nil {
		t.Fatal(err)
	}
	if f.rev(t, id) != 0 {
		t.Fatal("updated_at sozinho sujou")
	}
}

func TestTeamOutbox_EpicoGanhaChaveSujaFilhas(t *testing.T) {
	f := newTeamFixture(t)
	epic, err := f.s.CreateCard(domain.Card{Title: "E", ProjectID: f.linked, Type: domain.TypeEpico})
	must(t, err)
	kid, err := f.s.CreateCard(domain.Card{Title: "F", ProjectID: f.linked, ParentID: &epic.ID})
	must(t, err)
	must(t, f.s.MarkPushed(kid.ID, f.rev(t, kid.ID), "PRD-3", TeamCardState{}, time.Now()))
	if _, err := f.s.DB.Exec(`UPDATE team_cards SET team_key='' WHERE card_id=?`, epic.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.DB.Exec(`DELETE FROM team_outbox`); err != nil {
		t.Fatal(err)
	}
	must(t, f.s.MarkPushed(epic.ID, 1, "PRD-9", TeamCardState{}, time.Now()))
	if f.rev(t, kid.ID) == 0 {
		t.Fatal("filha não foi suja")
	}
	// Chave que só muda de valor (ou já existia) não suja a filha.
	must(t, f.s.MarkPushed(kid.ID, f.rev(t, kid.ID), "PRD-3", TeamCardState{}, time.Now()))
	must(t, f.s.MarkPushed(epic.ID, 1, "PRD-9", TeamCardState{}, time.Now()))
	if f.rev(t, kid.ID) != 0 {
		t.Fatal("filha suja sem o épico ganhar chave")
	}
}

func TestColAt_GatilhoGravaHoraDaMudanca(t *testing.T) {
	f := newTeamFixture(t)
	c := f.cLinked
	if err := f.s.MoveCard(c.Key, domain.Revisao); err != nil {
		t.Fatal(err)
	}
	got, err := f.s.GetCardByID(c.ID)
	if err != nil || got.ColumnAt == nil || !got.ColumnAt.Equal(got.UpdatedAt) {
		t.Fatalf("col_at = %v, updated_at = %v, err = %v", got.ColumnAt, got.UpdatedAt, err)
	}
	antes := *got.ColumnAt
	// O relógio do Windows anda em passos: sem a pausa, os dois updated_at empatam.
	time.Sleep(20 * time.Millisecond)
	// Atualização que não muda a coluna não mexe em col_at.
	must(t, f.s.SetWhereStopped(c.ID, "parei", time.Now().Add(time.Minute)))
	got, _ = f.s.GetCardByID(c.ID)
	if got.ColumnAt == nil || !got.ColumnAt.Equal(antes) || got.UpdatedAt.Equal(antes) {
		t.Fatalf("col_at = %v, quer %v (updated_at %v)", got.ColumnAt, antes, got.UpdatedAt)
	}
	// Mover de novo muda.
	time.Sleep(20 * time.Millisecond)
	must(t, f.s.MoveCard(c.Key, domain.EmAndamento))
	got, _ = f.s.GetCardByID(c.ID)
	if !got.ColumnAt.Equal(got.UpdatedAt) || got.ColumnAt.Equal(antes) {
		t.Fatalf("col_at = %v, updated_at = %v", got.ColumnAt, got.UpdatedAt)
	}
}

func TestTeamOutbox_PlanoSujaCard(t *testing.T) {
	f := newTeamFixture(t)
	c := f.cLinked
	passos := []struct {
		nome string
		fn   func() error
	}{
		{"SetPlan", func() error {
			_, err := f.s.SetPlan(c.ID, "p.md", []string{"A", "B"}, "", "s", time.Now())
			return err
		}},
		{"SetTaskStatus", func() error {
			_, err := f.s.SetTaskStatus(c.ID, 1, domain.TaskDone, "s", time.Now())
			return err
		}},
		{"Risco", func() error {
			_, err := f.s.DB.Exec(`UPDATE cards SET plan_risk = 'medio' WHERE id = ?`, c.ID)
			return err
		}},
	}
	for _, p := range passos {
		antes := f.rev(t, c.ID)
		must(t, p.fn())
		if f.rev(t, c.ID) <= antes {
			t.Errorf("%s: rev = %d, antes %d", p.nome, f.rev(t, c.ID), antes)
		}
	}
}

// Card concluído quando o projeto foi ligado fica fora da sincronização; ao
// ser reaberto, entra, tenha a ligação subido os cards abertos ou não.
func TestCardConcluidoNaLigacaoSobeAoReabrir(t *testing.T) {
	for _, up := range []bool{true, false} {
		s := newTestStore(t)
		p, err := s.CreateProject("a", "/w/a")
		must(t, err)
		outro, err := s.CreateProject("solto", "/w/solto")
		must(t, err)
		done, err := s.CreateCard(domain.Card{Title: "pronto", ProjectID: p.ID, Column: domain.Concluido})
		must(t, err)
		aberto, err := s.CreateCard(domain.Card{Title: "aberto", ProjectID: p.ID})
		must(t, err)
		solto, err := s.CreateCard(domain.Card{Title: "solto", ProjectID: outro.ID, Column: domain.Concluido})
		must(t, err)
		_, err = s.LinkTeamProject(TeamLink{ProjectID: p.ID, TeamProjectID: 1}, up)
		must(t, err)
		if _, err := s.TeamCard(done.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("up=%v: concluído entrou na ligação: %v", up, err)
		}
		must(t, s.MoveCard(done.Key, domain.EmAndamento))
		must(t, s.MoveCard(aberto.Key, domain.EmAndamento))
		must(t, s.MoveCard(solto.Key, domain.EmAndamento))

		st, err := s.TeamCard(done.ID)
		if err != nil || st.TitleAt == nil || st.GoalAt == nil || st.DoneWhenAt == nil {
			t.Fatalf("up=%v: reaberto fora da sincronização: %+v %v", up, st, err)
		}
		var n int
		must(t, s.DB.QueryRow(`SELECT count(*) FROM team_outbox WHERE card_id = ?`, done.ID).Scan(&n))
		if n != 1 {
			t.Fatalf("up=%v: reaberto fora da fila", up)
		}
		// Card aberto deixado de fora na ligação não entra só por mudar de coluna.
		if _, err := s.TeamCard(aberto.ID); up == errors.Is(err, ErrNotFound) {
			t.Fatalf("up=%v: card aberto: err=%v", up, err)
		}
		// Projeto sem ligação: reabrir não sincroniza.
		if _, err := s.TeamCard(solto.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("up=%v: card de projeto não ligado entrou: %v", up, err)
		}
	}
}
