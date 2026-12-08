package store

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

func newSession(id string, pid int) domain.Session {
	now := time.Now().UTC()
	return domain.Session{ID: id, Agent: "claude", ProviderSessionID: id, PID: pid, StartedAt: now, LastEventAt: now}
}

func seedCard(t *testing.T, s *Store, col domain.Column) domain.Card {
	t.Helper()
	var pid int64
	if err := s.DB.QueryRow(`SELECT COALESCE(MAX(id),0) FROM projects`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if pid == 0 {
		p, err := s.CreateProject("api", "/w/api")
		if err != nil {
			t.Fatal(err)
		}
		pid = p.ID
	}
	c, err := s.CreateCard(domain.Card{Title: "t", ProjectID: pid, Column: col})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestStartSessionIdempotent(t *testing.T) {
	s := newTestStore(t)
	a := newSession("claude:1", 10)
	if err := s.StartSession(a); err != nil {
		t.Fatal(err)
	}
	a.Model = "outro"
	if err := s.StartSession(a); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetSession("claude:1")
	if err != nil || got.Model != "" || got.PID != 10 || got.EndedAt != nil {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err := s.GetSession("nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestSessionByPID(t *testing.T) {
	s := newTestStore(t)
	old := newSession("claude:old", 10)
	old.StartedAt = time.Now().UTC().Add(-time.Hour)
	cur := newSession("claude:cur", 10)
	for _, x := range []domain.Session{old, cur} {
		if err := s.StartSession(x); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.SessionByPID(10)
	if err != nil || got == nil || got.ID != "claude:cur" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if err := s.EndSession("claude:cur", "exit", time.Now()); err != nil {
		t.Fatal(err)
	}
	got, _ = s.SessionByPID(10)
	if got == nil || got.ID != "claude:old" {
		t.Fatalf("got %+v", got)
	}
	if got, err := s.SessionByPID(99); err != nil || got != nil {
		t.Fatalf("got %+v, %v", got, err)
	}
}

// Duas sessões não encerradas com o mesmo PID: vale a que o processo está
// usando (viva, com a atividade mais recente), não a de início mais recente.
func TestSessionByPIDPrefersLiveAndRecentActivity(t *testing.T) {
	s := newTestStore(t)
	now := time.Now().UTC()
	older := newSession("claude:older", 10)
	older.StartedAt, older.LastEventAt = now.Add(-2*time.Hour), now
	newer := newSession("claude:newer", 10)
	newer.StartedAt, newer.LastEventAt = now.Add(-time.Hour), now.Add(-30*time.Minute)
	for _, x := range []domain.Session{older, newer} {
		if err := s.StartSession(x); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := s.SessionByPID(10); err != nil || got == nil || got.ID != "claude:older" {
		t.Fatalf("got %+v, %v", got, err)
	}
	// Processo dado como morto (carência) perde para a viva.
	if err := s.MarkPIDDead("claude:older", now); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.SessionByPID(10); got == nil || got.ID != "claude:newer" {
		t.Fatalf("got %+v", got)
	}
}

func TestSessionByProviderPID(t *testing.T) {
	s := newTestStore(t)
	main := newSession("claude:S", 100)
	main.ProviderSessionID = "S"
	main.StartedAt = time.Now().UTC().Add(-time.Hour)
	child := newSession("claude:S@200", 200)
	child.ProviderSessionID, child.ParentSessionID = "S", "claude:S"
	other := newSession("claude:T", 200)
	other.ProviderSessionID = "T"
	for _, x := range []domain.Session{main, child, other} {
		if err := s.StartSession(x); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.SessionByProviderPID("claude", "S", 200)
	if err != nil || got == nil || got.ID != "claude:S@200" || got.ParentSessionID != "claude:S" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if got, _ := s.SessionByProviderPID("claude", "S", 100); got == nil || got.ID != "claude:S" || got.ParentSessionID != "" {
		t.Fatalf("got %+v", got)
	}
	// Encerrada continua achada (viva ou não).
	if err := s.EndSession("claude:S@200", "exit", time.Now()); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.SessionByProviderPID("claude", "S", 200); got == nil || got.ID != "claude:S@200" {
		t.Fatalf("got %+v", got)
	}
	if got, err := s.SessionByProviderPID("codex", "S", 200); err != nil || got != nil {
		t.Fatalf("outro agente: got %+v, %v", got, err)
	}
	if got, err := s.SessionByProviderPID("claude", "S", 300); err != nil || got != nil {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestAttachSessionOneOwner(t *testing.T) {
	s := newTestStore(t)
	c := seedCard(t, s, domain.Backlog)
	for _, id := range []string{"claude:a", "claude:b"} {
		if err := s.StartSession(newSession(id, 1)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AttachSession("claude:a", c.Key, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetCard(c.Key); got.Column != domain.EmAndamento {
		t.Fatalf("column = %s", got.Column)
	}
	if err := s.AttachSession("claude:b", c.Key, false); !errors.Is(err, ErrCardBusy) {
		t.Fatalf("err = %v, want ErrCardBusy", err)
	}
	if b, _ := s.GetSession("claude:b"); b.CardID != nil {
		t.Fatal("B não deveria ter card")
	}
	if err := s.AttachSession("claude:b", c.Key, true); err != nil {
		t.Fatal(err)
	}
	a, _ := s.GetSession("claude:a")
	b, _ := s.GetSession("claude:b")
	if a.CardID != nil || b.CardID == nil || *b.CardID != c.ID {
		t.Fatalf("a=%v b=%v", a.CardID, b.CardID)
	}
	// reanexar a mesma sessão não é conflito
	if err := s.AttachSession("claude:b", c.Key, false); err != nil {
		t.Fatal(err)
	}
	// sessão encerrada não bloqueia
	if err := s.EndSession("claude:b", "exit", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.StartSession(newSession("claude:c", 2)); err != nil {
		t.Fatal(err)
	}
	if err := s.AttachSession("claude:c", c.Key, false); err != nil {
		t.Fatalf("err = %v", err)
	}
	if err := s.AttachSession("claude:c", "NAC-99", false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	if err := s.AttachSession("nope", c.Key, false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestAttachCopiesEvents(t *testing.T) {
	s := newTestStore(t)
	c := seedCard(t, s, domain.Backlog)
	if err := s.StartSession(newSession("claude:a", 1)); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := s.AddEvent(domain.Event{SessionID: "claude:a", Kind: domain.EvFileEdit, Data: json.RawMessage(`{"path":"a.go"}`), At: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	evs, _ := s.RecentEvents(10)
	if len(evs) != 2 || evs[0].CardID != nil {
		t.Fatalf("evs = %+v", evs)
	}
	if err := s.AttachSession("claude:a", c.Key, false); err != nil {
		t.Fatal(err)
	}
	evs, _ = s.RecentEvents(10)
	for _, e := range evs {
		if e.CardID == nil || *e.CardID != c.ID {
			t.Fatalf("event sem card: %+v", e)
		}
	}
	// evento novo já nasce com card_id
	if err := s.AddEvent(domain.Event{SessionID: "claude:a", Kind: domain.EvPrompt, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	evs, _ = s.RecentEvents(1)
	if len(evs) != 1 || evs[0].Kind != domain.EvPrompt || evs[0].CardID == nil || string(evs[0].Data) != "{}" {
		t.Fatalf("evs = %+v", evs)
	}
}

func TestEndSessionMovesCard(t *testing.T) {
	s := newTestStore(t)
	c := seedCard(t, s, domain.Backlog)
	if err := s.StartSession(newSession("claude:a", 1)); err != nil {
		t.Fatal(err)
	}
	if err := s.AttachSession("claude:a", c.Key, false); err != nil {
		t.Fatal(err)
	}
	if err := s.EndSession("claude:a", "exit", time.Now()); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetCard(c.Key); got.Column != domain.Pausado {
		t.Fatalf("column = %s", got.Column)
	}
	a, _ := s.GetSession("claude:a")
	if a.EndedAt == nil || a.EndReason != "exit" {
		t.Fatalf("a = %+v", a)
	}

	c2 := seedCard(t, s, domain.Backlog)
	if err := s.StartSession(newSession("claude:b", 2)); err != nil {
		t.Fatal(err)
	}
	if err := s.AttachSession("claude:b", c2.Key, false); err != nil {
		t.Fatal(err)
	}
	if err := s.MoveCard(c2.Key, domain.Revisao); err != nil {
		t.Fatal(err)
	}
	if err := s.EndSession("claude:b", "exit", time.Now()); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetCard(c2.Key); got.Column != domain.Revisao {
		t.Fatalf("column = %s", got.Column)
	}
	if err := s.EndSession("nope", "x", time.Now()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestLiveTouchRemindForCard(t *testing.T) {
	s := newTestStore(t)
	c := seedCard(t, s, domain.Backlog)
	for i, id := range []string{"claude:a", "claude:b"} {
		if err := s.StartSession(newSession(id, i+1)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AttachSession("claude:a", c.Key, false); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Add(time.Minute)
	if err := s.TouchSession("claude:a", at); err != nil {
		t.Fatal(err)
	}
	if err := s.TouchSession("nope", at); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	a, _ := s.GetSession("claude:a")
	if !a.LastEventAt.Equal(at) {
		t.Fatalf("last = %v want %v", a.LastEventAt, at)
	}
	if err := s.MarkReminded("claude:a"); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkReminded("nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	if err := s.EndSession("claude:b", "exit", time.Now()); err != nil {
		t.Fatal(err)
	}
	live, err := s.LiveSessions()
	if err != nil || len(live) != 1 || live[0].ID != "claude:a" {
		t.Fatalf("live = %+v, %v", live, err)
	}
	for_card, err := s.SessionsForCard(c.ID)
	if err != nil || len(for_card) != 1 || for_card[0].ID != "claude:a" {
		t.Fatalf("for card = %+v, %v", for_card, err)
	}
}

func TestAttachEndedSessionLeavesCardPaused(t *testing.T) {
	s := newTestStore(t)
	c := seedCard(t, s, domain.Backlog)
	if err := s.StartSession(newSession("claude:old", 1)); err != nil {
		t.Fatal(err)
	}
	if err := s.AddEvent(domain.Event{SessionID: "claude:old", Kind: domain.EvFileEdit, Data: json.RawMessage(`{"path":"a.go"}`), At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := s.EndSession("claude:old", "exit", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.AttachSession("claude:old", c.Key, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetCard(c.Key); got.Column != domain.Pausado {
		t.Fatalf("column = %s, want pausado", got.Column)
	}
	if x, _ := s.GetSession("claude:old"); x.CardID == nil || *x.CardID != c.ID {
		t.Fatalf("session card = %v", x.CardID)
	}
	evs, _ := s.RecentEvents(10)
	if len(evs) != 1 || evs[0].CardID == nil || *evs[0].CardID != c.ID {
		t.Fatalf("evs = %+v", evs)
	}
}

func TestRecentSessions(t *testing.T) {
	s := newTestStore(t)
	base := time.Now().UTC().Add(-time.Hour)
	for i, id := range []string{"claude:1", "claude:2", "claude:3"} {
		x := newSession(id, i+1)
		x.StartedAt = base.Add(time.Duration(i) * time.Minute)
		if err := s.StartSession(x); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.RecentSessions(2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "claude:3" || got[1].ID != "claude:2" {
		t.Fatalf("got %+v", got)
	}
}

func TestReattachMovesPreviousCardToPaused(t *testing.T) {
	s := newTestStore(t)
	c1 := seedCard(t, s, domain.Backlog)
	c2 := seedCard(t, s, domain.Backlog)
	if err := s.StartSession(newSession("claude:a", 1)); err != nil {
		t.Fatal(err)
	}
	if err := s.AttachSession("claude:a", c1.Key, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetCard(c1.Key); got.Column != domain.EmAndamento {
		t.Fatalf("c1 = %s", got.Column)
	}
	edit := func(path string) {
		t.Helper()
		data, _ := json.Marshal(map[string]string{"path": path})
		if err := s.AddEvent(domain.Event{SessionID: "claude:a", Kind: domain.EvFileEdit, Data: data, At: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	edit("antes.go")
	before, err := s.TouchedFiles(c1.ID)
	if err != nil || len(before) != 1 {
		t.Fatalf("before = %+v, %v", before, err)
	}
	if err := s.AttachSession("claude:a", c2.Key, false); err != nil {
		t.Fatal(err)
	}
	edit("depois.go")
	// eventos de antes da troca ficam no card anterior; os novos vão para o novo
	if after, _ := s.TouchedFiles(c1.ID); len(after) != 1 || after[0] != before[0] {
		t.Fatalf("c1 touched = %+v, want %+v", after, before)
	}
	if b, _ := s.TouchedFiles(c2.ID); len(b) != 1 || b[0].Path != "depois.go" {
		t.Fatalf("c2 touched = %+v", b)
	}
	if got, _ := s.GetCard(c1.Key); got.Column != domain.Pausado {
		t.Fatalf("c1 = %s, want pausado", got.Column)
	}
	if got, _ := s.GetCard(c2.Key); got.Column != domain.EmAndamento {
		t.Fatalf("c2 = %s, want em_andamento", got.Column)
	}

	// card anterior com outra sessão viva continua em andamento
	if err := s.StartSession(newSession("claude:b", 2)); err != nil {
		t.Fatal(err)
	}
	if err := s.StartSession(newSession("claude:c", 3)); err != nil {
		t.Fatal(err)
	}
	c3 := seedCard(t, s, domain.Backlog)
	if err := s.AttachSession("claude:b", c3.Key, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`UPDATE sessions SET card_id=? WHERE id='claude:c'`, c3.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.AttachSession("claude:b", c1.Key, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetCard(c3.Key); got.Column != domain.EmAndamento {
		t.Fatalf("c3 = %s, want em_andamento (claude:c ainda viva)", got.Column)
	}
}

func TestCreateCardAndAttachAtomic(t *testing.T) {
	s := newTestStore(t)
	p, err := s.CreateProject("api", "/w/api")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.StartSession(newSession("claude:s", 4242)); err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateCardAndAttach(domain.Card{Title: "novo", ProjectID: p.ID}, "claude:s")
	if err != nil {
		t.Fatal(err)
	}
	sess, _ := s.SessionByPID(4242)
	if sess == nil || sess.CardID == nil || *sess.CardID != c.ID {
		t.Fatalf("sessão não ligada: %+v", sess)
	}
	// Sessão inexistente: a ligação falha e o card não pode sobrar.
	if _, err := s.CreateCardAndAttach(domain.Card{Title: "órfão", ProjectID: p.ID}, "claude:nope"); err == nil {
		t.Fatal("esperava erro")
	}
	cards, _ := s.ListCards(CardFilter{})
	if len(cards) != 1 {
		t.Fatalf("cards = %d, esperava 1 (sem órfão)", len(cards))
	}
}

func TestSessionWorktree(t *testing.T) {
	s := newTestStore(t)
	x := newSession("claude:wt", 10)
	x.Cwd, x.Worktree, x.WorktreeLinked = "/w/api-feat/pkg", "/w/api-feat", true
	if err := s.StartSession(x); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetSession(x.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Worktree != "/w/api-feat" || !got.WorktreeLinked {
		t.Fatalf("worktree = %q linked=%v", got.Worktree, got.WorktreeLinked)
	}

	// Mudar de diretório no meio da sessão (EnterWorktree) atualiza o local.
	if err := s.UpdateSessionLocation(x.ID, SessionLocation{Cwd: "/w/api", Branch: "main", GitHead: "abc", Worktree: "/w/api"}); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetSession(x.ID)
	if got.Cwd != "/w/api" || got.Branch != "main" || got.GitHead != "abc" || got.Worktree != "/w/api" || got.WorktreeLinked {
		t.Fatalf("após UpdateSessionLocation = %+v", got)
	}
	if err := s.UpdateSessionLocation("claude:nao-existe", SessionLocation{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("sessão inexistente: %v", err)
	}
}

func TestTurnStartECloseOpenTurn(t *testing.T) {
	s := newTestStore(t)
	h10 := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	x := newSession("claude:t", 10)
	if err := s.StartSession(x); err != nil {
		t.Fatal(err)
	}
	active := func() *int64 {
		t.Helper()
		got, err := s.GetSession(x.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got.ActiveS
	}
	// Sem turno aberto não grava nada: continua nil.
	if err := s.CloseOpenTurn(x.ID, h10); err != nil {
		t.Fatal(err)
	}
	if a := active(); a != nil {
		t.Fatalf("sem turno: active_s = %d", *a)
	}
	// Dois turnos somam.
	if err := s.TurnStart(x.ID, h10); err != nil {
		t.Fatal(err)
	}
	if err := s.CloseOpenTurn(x.ID, h10.Add(90*time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := s.TurnStart(x.ID, h10.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := s.CloseOpenTurn(x.ID, h10.Add(6*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if a := active(); a == nil || *a != 150 {
		t.Fatalf("active_s = %v, quer 150", a)
	}
	// Fechar de novo não soma.
	if err := s.CloseOpenTurn(x.ID, h10.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	// Fim antes do início (relógio) soma zero.
	if err := s.TurnStart(x.ID, h10.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := s.CloseOpenTurn(x.ID, h10.Add(9*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if a := active(); a == nil || *a != 150 {
		t.Fatalf("active_s = %v, quer 150", a)
	}
	// A lista do card também lê o tempo ativo.
	c := seedCard(t, s, domain.Backlog)
	if _, err := s.DB.Exec(`UPDATE sessions SET card_id=? WHERE id=?`, c.ID, x.ID); err != nil {
		t.Fatal(err)
	}
	list, err := s.SessionsForCard(c.ID)
	if err != nil || len(list) != 1 || list[0].ActiveS == nil || *list[0].ActiveS != 150 {
		t.Fatalf("SessionsForCard = %+v, %v", list, err)
	}
	if err := s.TurnStart("claude:nada", h10); !errors.Is(err, ErrNotFound) {
		t.Fatalf("TurnStart sem sessão = %v", err)
	}
}

func TestLiveSessionByProvider(t *testing.T) {
	s := newTestStore(t)
	x := newSession("claude:p1", 100)
	x.ProviderSessionID = "p1"
	if err := s.StartSession(x); err != nil {
		t.Fatal(err)
	}
	got, err := s.LiveSessionByProvider("claude", "p1")
	if err != nil || got == nil || got.ID != "claude:p1" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if got, _ := s.LiveSessionByProvider("kiro", "p1"); got != nil {
		t.Fatalf("outro agente = %+v", got)
	}
	if err := s.EndSession("claude:p1", "exit", time.Now()); err != nil {
		t.Fatal(err)
	}
	if got, err := s.LiveSessionByProvider("claude", "p1"); err != nil || got != nil {
		t.Fatalf("encerrada = %+v, %v", got, err)
	}
}

func TestTurnOpen(t *testing.T) {
	s := newTestStore(t)
	h10 := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	x := newSession("claude:aberto", 10)
	if err := s.StartSession(x); err != nil {
		t.Fatal(err)
	}
	open := func() bool {
		t.Helper()
		got, err := s.TurnOpen(x.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if open() {
		t.Fatal("sessão nova com turno aberto")
	}
	if err := s.TurnStart(x.ID, h10); err != nil {
		t.Fatal(err)
	}
	if !open() {
		t.Fatal("turno iniciado deveria estar aberto")
	}
	if err := s.CloseOpenTurn(x.ID, h10.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if open() {
		t.Fatal("turno fechado continua aberto")
	}
	if _, err := s.TurnOpen("claude:nao-existe"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("sessão inexistente: %v", err)
	}
}
