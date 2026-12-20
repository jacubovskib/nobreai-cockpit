package store

import (
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

// contentTables são as tabelas de conteúdo que pertencem só ao card.
var contentTables = []string{"decisions", "essential_files", "todos", "questions", "plan_tasks", "card_labels"}

// fillCard dá ao card uma linha em cada tabela de conteúdo.
func fillCard(t *testing.T, s *Store, c domain.Card) {
	t.Helper()
	at := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	c.Labels = []string{"engano"}
	if err := s.UpdateCard(c); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddDecision(domain.Decision{CardID: c.ID, What: "d"}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertEssentialFile(domain.EssentialFile{CardID: c.ID, Path: "a.go"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddTodo(domain.Todo{CardID: c.ID, Text: "p"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddQuestion(domain.Question{CardID: c.ID, Text: "q?"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetPlan(c.ID, "plano.md", []string{"um"}, "", "", at); err != nil {
		t.Fatal(err)
	}
}

// wantContent confere quantas linhas o card tem em cada tabela de conteúdo.
func wantContent(t *testing.T, s *Store, cardID int64, want int) {
	t.Helper()
	for _, table := range contentTables {
		var n int
		if err := s.DB.QueryRow(`SELECT count(*) FROM `+table+` WHERE card_id=?`, cardID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != want {
			t.Errorf("%s = %d linhas, quero %d", table, n, want)
		}
	}
}

func wantNoFKViolation(t *testing.T, s *Store) {
	t.Helper()
	rows, err := s.DB.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() {
		t.Fatal("foreign_key_check devolveu linhas")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

// Tabela nova que referencia cards precisa entrar em DeleteCard: este teste
// quebra até alguém decidir como tratá-la.
func TestDeleteCardKnowsEveryReference(t *testing.T) {
	s := newTestStore(t)
	rows, err := s.DB.Query(`SELECT m.name || '.' || f."from" FROM sqlite_master m, pragma_foreign_key_list(m.name) f
		WHERE m.type='table' AND f."table"='cards'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]bool{}
	for rows.Next() {
		var ref string
		if err := rows.Scan(&ref); err != nil {
			t.Fatal(err)
		}
		got[ref] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{
		// histórico e filhas: recusam a exclusão
		"sessions.card_id": true, "usage.card_id": true, "events.card_id": true, "cards.parent_id": true,
		// conteúdo: apagado junto
		"decisions.card_id": true, "essential_files.card_id": true, "todos.card_id": true,
		"questions.card_id": true, "plan_tasks.card_id": true, "card_labels.card_id": true,
		// caem em cascata
		"orch_plans.card_id": true, "orch_runs.card_id": true,
		"team_cards.card_id": true, "team_outbox.card_id": true, "trello_cards.card_id": true,
	}
	if !maps.Equal(got, want) {
		t.Fatalf("referências a cards = %v, quero %v", got, want)
	}
}

func TestDeleteCardRemovesContentAndBlocks(t *testing.T) {
	s := newTestStore(t)
	c := seedCard(t, s, domain.Backlog)
	fillCard(t, s, c)
	wantContent(t, s, c.ID, 1)
	other := seedCard(t, s, domain.Backlog)
	fillCard(t, s, other)
	other.BlockedBy = c.Key
	other.Labels = []string{"engano"}
	if err := s.UpdateCard(other); err != nil {
		t.Fatal(err)
	}

	if err := s.DeleteCard(c.Key); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetCard(c.Key); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetCard = %v", err)
	}
	wantContent(t, s, c.ID, 0)
	wantContent(t, s, other.ID, 1) // o conteúdo dos outros fica
	got, err := s.GetCard(other.Key)
	if err != nil {
		t.Fatal(err)
	}
	if got.BlockedBy != "" {
		t.Fatalf("blocked_by = %q", got.BlockedBy)
	}
	wantNoFKViolation(t, s)
	if err := s.DeleteCard(c.Key); !errors.Is(err, ErrNotFound) {
		t.Fatalf("excluir de novo = %v", err)
	}
}

func TestDeletedKeyIsNeverReused(t *testing.T) {
	s := newTestStore(t)
	seedCard(t, s, domain.Backlog)
	last := seedCard(t, s, domain.Backlog)
	if err := s.DeleteCard(last.Key); err != nil {
		t.Fatal(err)
	}
	next := seedCard(t, s, domain.Backlog)
	if next.Key == last.Key || next.ID <= last.ID {
		t.Fatalf("chave reutilizada: excluí %s (%d), criei %s (%d)", last.Key, last.ID, next.Key, next.ID)
	}
}

func TestDeleteArchivedCard(t *testing.T) {
	s := newTestStore(t)
	c := seedCard(t, s, domain.Backlog)
	mustArchive(t, s, c.Key, c.Key)
	if err := s.DeleteCard(c.Key); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteChildRecalculatesEpic(t *testing.T) {
	s := newTestStore(t)
	seed := seedCard(t, s, domain.Backlog)
	epic := newEpic(t, s, seed.ProjectID)
	child := func(col domain.Column) domain.Card {
		c, err := s.CreateCard(domain.Card{ProjectID: seed.ProjectID, Title: "filha", ParentID: &epic.ID, Column: col})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	child(domain.Concluido)
	open := child(domain.EmAndamento)
	wantCol(t, s, epic.Key, domain.EmAndamento, "antes")
	if err := s.DeleteCard(open.Key); err != nil {
		t.Fatal(err)
	}
	wantCol(t, s, epic.Key, domain.Revisao, "depois de excluir a filha aberta")
}

func TestDeleteRefusals(t *testing.T) {
	at := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	// withSession devolve um card com conteúdo e uma sessão que passou por ele.
	withSession := func(t *testing.T) (*Store, domain.Card) {
		s := newTestStore(t)
		c := seedCard(t, s, domain.Backlog)
		fillCard(t, s, c)
		if err := s.StartSession(domain.Session{ID: "claude:s", Agent: "claude", PID: 4242, StartedAt: at}); err != nil {
			t.Fatal(err)
		}
		return s, c
	}
	refused := func(t *testing.T, s *Store, c domain.Card, want error) {
		t.Helper()
		blocked := seedCard(t, s, domain.Backlog)
		blocked.BlockedBy = c.Key
		if err := s.UpdateCard(blocked); err != nil {
			t.Fatal(err)
		}
		if err := s.DeleteCard(c.Key); !errors.Is(err, want) {
			t.Fatalf("DeleteCard = %v, quero %v", err, want)
		}
		if _, err := s.GetCard(c.Key); err != nil {
			t.Fatalf("o card sumiu: %v", err)
		}
		wantContent(t, s, c.ID, 1)
		if got, err := s.GetCard(blocked.Key); err != nil || got.BlockedBy != c.Key {
			t.Fatalf("bloqueio = %q, %v", got.BlockedBy, err)
		}
	}

	t.Run("sessão encerrada", func(t *testing.T) {
		s, c := withSession(t)
		if err := s.AttachSession("claude:s", c.Key, false); err != nil {
			t.Fatal(err)
		}
		if err := s.EndSession("claude:s", "exit", at); err != nil {
			t.Fatal(err)
		}
		refused(t, s, c, ErrHasHistory)
	})
	t.Run("só uso", func(t *testing.T) {
		s, c := withSession(t)
		if err := s.UpsertUsage([]domain.UsageRow{{SessionID: "claude:s", MessageID: "m", Model: "m", Input: 1, At: at}}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.DB.Exec(`UPDATE usage SET card_id=?`, c.ID); err != nil {
			t.Fatal(err)
		}
		refused(t, s, c, ErrHasHistory)
	})
	t.Run("só evento", func(t *testing.T) {
		s, c := withSession(t)
		if err := s.AddEvent(domain.Event{SessionID: "claude:s", CardID: &c.ID, Kind: "x", At: at}); err != nil {
			t.Fatal(err)
		}
		refused(t, s, c, ErrHasHistory)
	})
	t.Run("filha arquivada", func(t *testing.T) {
		s := newTestStore(t)
		seed := seedCard(t, s, domain.Backlog)
		epic := newEpic(t, s, seed.ProjectID)
		fillCard(t, s, epic)
		child, err := s.CreateCard(domain.Card{ProjectID: seed.ProjectID, Title: "filha", ParentID: &epic.ID})
		if err != nil {
			t.Fatal(err)
		}
		mustArchive(t, s, child.Key, child.Key)
		refused(t, s, epic, ErrHasChildren)
	})
}
