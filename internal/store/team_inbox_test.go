package store

import (
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

var inboxNow = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

func inboxItem(id, seq int64, kind, title string) syncproto.InboxItem {
	return syncproto.InboxItem{ID: id, Seq: seq, Kind: kind, CardKey: "PRD-1", Title: title, CreatedAt: inboxNow}
}

func TestMigracao038_PreservaLinhasDeTriagem(t *testing.T) {
	s, err := openUpTo(t.TempDir()+"/cockpit.db", 37)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`INSERT INTO team_notifications (triage_id, card_key, title, status, summary, received_at, read_at)
		VALUES (42, 'PRD-9', 'Exportar CSV', 'done', 'resumo', '2026-12-01T10:00:00Z', '2026-12-02T10:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := s.migrateUpTo(1 << 30); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ns, err := s.ListTeamNotifications(10)
	if err != nil || len(ns) != 1 {
		t.Fatalf("%+v %v", ns, err)
	}
	n := ns[0]
	if n.Kind != "triage" || n.TriageID != 42 || n.Title != "Exportar CSV" || n.Summary != "resumo" || n.ReadAt == nil {
		t.Fatalf("linha não preservada: %+v", n)
	}
	// triage_id agora pode faltar e a unicidade continua valendo.
	if _, ok, err := s.CreateTeamNotificationIfNew(TeamNotification{TriageID: 42, CardKey: "PRD-9", Title: "x"}); err != nil || ok {
		t.Fatalf("triagem repetida deveria ser ignorada: ok=%v err=%v", ok, err)
	}
	if _, err := s.UpsertInboxNotification(inboxItem(5, 1, "card_assigned", "a"), "", "", inboxNow); err != nil {
		t.Fatal(err)
	}
}

func TestUpsertInboxNotification_IdempotenteEAtualizaLida(t *testing.T) {
	s := newTestStore(t)
	it := inboxItem(7, 3, "question_answered", "Ana respondeu")
	ch, err := s.UpsertInboxNotification(it, "", "", inboxNow)
	if err != nil || !ch {
		t.Fatalf("primeira: ch=%v err=%v", ch, err)
	}
	ch, err = s.UpsertInboxNotification(it, "", "", inboxNow.Add(time.Minute))
	if err != nil || ch {
		t.Fatalf("repetida não deveria mudar: ch=%v err=%v", ch, err)
	}
	// título agrupado e leitura na web voltam pelo seq maior
	r := inboxNow.Add(time.Hour)
	it2 := inboxItem(7, 5, "question_answered", "Ana respondeu de novo")
	it2.ReadAt = &r
	ch, err = s.UpsertInboxNotification(it2, "", "", inboxNow.Add(2*time.Hour))
	if err != nil || !ch {
		t.Fatalf("atualização: ch=%v err=%v", ch, err)
	}
	ns, _ := s.ListTeamNotifications(10)
	if len(ns) != 1 {
		t.Fatalf("esperava 1 linha, veio %d", len(ns))
	}
	n := ns[0]
	if n.Kind != "question_answered" || n.Title != "Ana respondeu de novo" || n.ReadAt == nil || n.Status != "done" || n.TriageID != 0 {
		t.Fatalf("%+v", n)
	}
	if p, _ := s.PendingInboxReads(); len(p) != 0 {
		t.Fatalf("lida vinda do servidor não deve voltar: %v", p)
	}
}

func TestInboxCursor_UsaMaiorServerSeq(t *testing.T) {
	s := newTestStore(t)
	if c, err := s.InboxCursor(); err != nil || c != 0 {
		t.Fatalf("vazio: %d %v", c, err)
	}
	for _, it := range []syncproto.InboxItem{inboxItem(1, 4, "card_assigned", "a"), inboxItem(2, 9, "card_assigned", "b"), inboxItem(3, 6, "card_assigned", "c")} {
		if _, err := s.UpsertInboxNotification(it, "", "", inboxNow); err != nil {
			t.Fatal(err)
		}
	}
	if c, _ := s.InboxCursor(); c != 9 {
		t.Fatalf("cursor = %d", c)
	}
}

func TestInboxLeituraLocalFicaPendenteAteEnviar(t *testing.T) {
	s := newTestStore(t)
	if _, err := s.UpsertInboxNotification(inboxItem(7, 1, "card_assigned", "a"), "", "", inboxNow); err != nil {
		t.Fatal(err)
	}
	ns, _ := s.ListTeamNotifications(10)
	if err := s.MarkTeamNotificationRead(ns[0].ID, inboxNow); err != nil {
		t.Fatal(err)
	}
	p, err := s.PendingInboxReads()
	if err != nil || len(p) != 1 || p[0] != 7 {
		t.Fatalf("pendentes = %v %v", p, err)
	}
	if err := s.MarkInboxReadPushed(7); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.PendingInboxReads(); len(p) != 0 {
		t.Fatalf("depois de enviar: %v", p)
	}
}

func TestMarkTeamNotificationRead_TriagemNaoViraPendente(t *testing.T) {
	s := newTestStore(t)
	n, _, err := s.CreateTeamNotificationIfNew(TeamNotification{TriageID: 1, CardKey: "PRD-1", Title: "t"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.MarkTeamNotificationRead(n.ID, inboxNow); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.PendingInboxReads(); len(p) != 0 {
		t.Fatalf("triagem não tem server_id: %v", p)
	}
}
