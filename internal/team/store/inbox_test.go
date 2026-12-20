package store

import (
	"database/sql"
	"errors"
	"testing"
	"time"
)

// inboxBase cria dois membros e um card para os testes da caixa de entrada.
func inboxBase(t *testing.T) (*Store, Member, Member, Card) {
	t.Helper()
	s := novo(t)
	ana, p := base(t, s)
	beto, err := s.CreateMember("beto@x.com", "Beto", "membro", "hash", t0)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "Card A"}, ana.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	return s, ana, beto, c
}

func notificar(t *testing.T, s *Store, in NotifyIn, at time.Time) {
	t.Helper()
	if err := s.tx(func(tx *sql.Tx) error { return notify(tx, in, at) }); err != nil {
		t.Fatal(err)
	}
}

func TestNotify_GravaComSeqCrescente(t *testing.T) {
	s, ana, beto, c := inboxBase(t)
	notificar(t, s, NotifyIn{MemberID: beto.ID, CardID: c.ID, Kind: "card_assigned", Title: "um", ActorID: &ana.ID}, t0)
	notificar(t, s, NotifyIn{MemberID: beto.ID, CardID: c.ID, Kind: "card_canceled", Title: "dois"}, t0.Add(time.Minute))
	items, unread, err := s.InboxList(beto.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || unread != 2 {
		t.Fatalf("items=%d unread=%d", len(items), unread)
	}
	// mais novas primeiro
	if items[0].Kind != "card_canceled" || items[1].Kind != "card_assigned" {
		t.Fatalf("ordem = %s, %s", items[0].Kind, items[1].Kind)
	}
	if items[1].Seq != 1 || items[0].Seq != 2 {
		t.Fatalf("seq = %d, %d", items[1].Seq, items[0].Seq)
	}
	if items[1].CardKey != c.Key || items[1].ActorID == nil || *items[1].ActorID != ana.ID || items[0].ActorID != nil {
		t.Fatalf("itens = %+v", items)
	}
}

func TestNotify_AgrupaNaoLidaDoMesmoCardEKind(t *testing.T) {
	s, _, beto, c := inboxBase(t)
	notificar(t, s, NotifyIn{MemberID: beto.ID, CardID: c.ID, Kind: "scope_changed", Title: "primeira", Group: true}, t0)
	notificar(t, s, NotifyIn{MemberID: beto.ID, CardID: c.ID, Kind: "scope_changed", Title: "segunda", Group: true}, t0.Add(time.Minute))
	items, unread, _ := s.InboxList(beto.ID, 10)
	if len(items) != 1 || unread != 1 {
		t.Fatalf("items=%d unread=%d", len(items), unread)
	}
	if items[0].Title != "segunda" || items[0].Seq != 2 || !items[0].UpdatedAt.Equal(t0.Add(time.Minute)) {
		t.Fatalf("item = %+v", items[0])
	}
}

func TestNotify_NaoAgrupaDepoisDeLida(t *testing.T) {
	s, _, beto, c := inboxBase(t)
	notificar(t, s, NotifyIn{MemberID: beto.ID, CardID: c.ID, Kind: "scope_changed", Title: "a", Group: true}, t0)
	items, _, _ := s.InboxList(beto.ID, 10)
	if err := s.InboxMarkRead(beto.ID, items[0].ID, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	notificar(t, s, NotifyIn{MemberID: beto.ID, CardID: c.ID, Kind: "scope_changed", Title: "b", Group: true}, t0.Add(2*time.Minute))
	items, unread, _ := s.InboxList(beto.ID, 10)
	if len(items) != 2 || unread != 1 {
		t.Fatalf("items=%d unread=%d", len(items), unread)
	}
}

func TestInboxMarkRead_AvancaSeqEIgnoraOutroMembro(t *testing.T) {
	s, ana, beto, c := inboxBase(t)
	notificar(t, s, NotifyIn{MemberID: beto.ID, CardID: c.ID, Kind: "card_assigned", Title: "x"}, t0)
	items, _, _ := s.InboxList(beto.ID, 10)
	id, seq := items[0].ID, items[0].Seq
	if err := s.InboxMarkRead(ana.ID, id, t0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("outro membro: err = %v", err)
	}
	if err := s.InboxMarkRead(beto.ID, id, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	items, unread, _ := s.InboxList(beto.ID, 10)
	if unread != 0 || items[0].ReadAt == nil || items[0].Seq <= seq {
		t.Fatalf("item = %+v unread=%d", items[0], unread)
	}
	// já lida: sem erro e sem novo seq
	seq = items[0].Seq
	if err := s.InboxMarkRead(beto.ID, id, t0.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	items, _, _ = s.InboxList(beto.ID, 10)
	if items[0].Seq != seq {
		t.Fatalf("seq mudou: %d -> %d", seq, items[0].Seq)
	}
}

func TestInboxMarkAllRead(t *testing.T) {
	s, _, beto, c := inboxBase(t)
	notificar(t, s, NotifyIn{MemberID: beto.ID, CardID: c.ID, Kind: "card_assigned", Title: "x"}, t0)
	notificar(t, s, NotifyIn{MemberID: beto.ID, CardID: c.ID, Kind: "card_canceled", Title: "y"}, t0)
	if err := s.InboxMarkAllRead(beto.ID, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	_, unread, _ := s.InboxList(beto.ID, 10)
	if unread != 0 {
		t.Fatalf("unread = %d", unread)
	}
	got, _ := s.InboxAfter(beto.ID, 2)
	if len(got) != 2 {
		t.Fatalf("cada leitura deve avançar o seq: %d itens depois de 2", len(got))
	}
}

func TestInboxAfter_TrazMudancaDeLidaEExcluiKinds(t *testing.T) {
	s, _, beto, c := inboxBase(t)
	notificar(t, s, NotifyIn{MemberID: beto.ID, CardID: c.ID, Kind: "card_assigned", Title: "x"}, t0)
	notificar(t, s, NotifyIn{MemberID: beto.ID, CardID: c.ID, Kind: "triage_done", Title: "t", Ref: 7}, t0)
	got, err := s.InboxAfter(beto.ID, 0)
	if err != nil || len(got) != 2 {
		t.Fatalf("got=%d err=%v", len(got), err)
	}
	got, _ = s.InboxAfter(beto.ID, 0, "triage_done", "triage_error")
	if len(got) != 1 || got[0].Kind != "card_assigned" {
		t.Fatalf("got = %+v", got)
	}
	if err := s.InboxMarkRead(beto.ID, got[0].ID, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	got, _ = s.InboxAfter(beto.ID, 2)
	if len(got) != 1 || got[0].ReadAt == nil {
		t.Fatalf("a leitura deveria reaparecer depois do seq 2: %+v", got)
	}
}

func TestInboxMarkReadByRef(t *testing.T) {
	s, _, beto, c := inboxBase(t)
	notificar(t, s, NotifyIn{MemberID: beto.ID, CardID: c.ID, Kind: "triage_done", Title: "t", Ref: 7}, t0)
	notificar(t, s, NotifyIn{MemberID: beto.ID, CardID: c.ID, Kind: "triage_done", Title: "outra", Ref: 8}, t0)
	err := s.tx(func(tx *sql.Tx) error {
		return s.InboxMarkReadByRef(tx, beto.ID, []string{"triage_done", "triage_error"}, 7, t0.Add(time.Minute))
	})
	if err != nil {
		t.Fatal(err)
	}
	_, unread, _ := s.InboxList(beto.ID, 10)
	if unread != 1 {
		t.Fatalf("unread = %d", unread)
	}
}

func TestNotify_ApagaLidasCom90Dias(t *testing.T) {
	s, _, beto, c := inboxBase(t)
	notificar(t, s, NotifyIn{MemberID: beto.ID, CardID: c.ID, Kind: "card_assigned", Title: "velha"}, t0)
	items, _, _ := s.InboxList(beto.ID, 10)
	if err := s.InboxMarkRead(beto.ID, items[0].ID, t0); err != nil {
		t.Fatal(err)
	}
	maxAntes := items[0].Seq + 1 // a leitura gastou um seq
	depois := t0.Add(91 * 24 * time.Hour)
	notificar(t, s, NotifyIn{MemberID: beto.ID, CardID: c.ID, Kind: "card_canceled", Title: "nova"}, depois)
	items, _, _ = s.InboxList(beto.ID, 10)
	if len(items) != 1 || items[0].Kind != "card_canceled" {
		t.Fatalf("items = %+v", items)
	}
	if items[0].Seq <= maxAntes {
		t.Fatalf("seq reaproveitado: %d <= %d", items[0].Seq, maxAntes)
	}
}
