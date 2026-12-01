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
			return f.s.AnswerQuestion(q.ID, "sim")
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
