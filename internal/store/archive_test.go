package store

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/testpath"
)

func cardKeys(cards []domain.Card) []string {
	var out []string
	for _, c := range cards {
		out = append(out, c.Key)
	}
	return out
}

func mustArchive(t *testing.T, s *Store, key string, want ...string) {
	t.Helper()
	got, err := s.ArchiveCard(key, time.Now())
	if err != nil {
		t.Fatalf("arquivar %s: %v", key, err)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("arquivar %s = %v, quero %v", key, got, want)
	}
}

func mustRestore(t *testing.T, s *Store, key string, want ...string) {
	t.Helper()
	got, err := s.RestoreCard(key)
	if err != nil {
		t.Fatalf("restaurar %s: %v", key, err)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("restaurar %s = %v, quero %v", key, got, want)
	}
}

func isArchived(t *testing.T, s *Store, key string) bool {
	t.Helper()
	c, err := s.GetCard(key)
	if err != nil {
		t.Fatal(err)
	}
	return c.ArchivedAt != nil
}

func listKeys(t *testing.T, s *Store, f CardFilter) []string {
	t.Helper()
	cards, err := s.ListCards(f)
	if err != nil {
		t.Fatal(err)
	}
	return cardKeys(cards)
}

func TestArchiveHidesAndRestoreKeepsColumn(t *testing.T) {
	s := newTestStore(t)
	c := seedCard(t, s, domain.Revisao)
	at := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)

	got, err := s.ArchiveCard(c.Key, at)
	if err != nil || !slices.Equal(got, []string{c.Key}) {
		t.Fatalf("arquivar = %v, %v", got, err)
	}
	if k := listKeys(t, s, CardFilter{}); len(k) != 0 {
		t.Fatalf("lista padrão = %v", k)
	}
	if k := listKeys(t, s, CardFilter{Archived: true}); !slices.Equal(k, []string{c.Key}) {
		t.Fatalf("lista de arquivados = %v", k)
	}
	a, err := s.GetCard(c.Key)
	if err != nil {
		t.Fatal(err)
	}
	if a.ArchivedAt == nil || !a.ArchivedAt.Equal(at) {
		t.Fatalf("ArchivedAt = %v", a.ArchivedAt)
	}
	wantCol(t, s, c.Key, domain.Revisao, "arquivado")
	// Já arquivado: nada a fazer, e a data original fica.
	mustArchive(t, s, c.Key)
	if a, _ = s.GetCardByID(c.ID); a.ArchivedAt == nil || !a.ArchivedAt.Equal(at) {
		t.Fatalf("ArchivedAt depois de arquivar de novo = %v", a.ArchivedAt)
	}

	mustRestore(t, s, c.Key, c.Key)
	wantCol(t, s, c.Key, domain.Revisao, "restaurado")
	if isArchived(t, s, c.Key) {
		t.Fatal("restaurado segue arquivado")
	}
	if k := listKeys(t, s, CardFilter{}); !slices.Equal(k, []string{c.Key}) {
		t.Fatalf("lista depois de restaurar = %v", k)
	}
	if k := listKeys(t, s, CardFilter{Archived: true}); len(k) != 0 {
		t.Fatalf("arquivados depois de restaurar = %v", k)
	}
	mustRestore(t, s, c.Key) // não arquivado: nada a fazer

	if _, err := s.ArchiveCard("NAC-999", at); !errors.Is(err, ErrNotFound) {
		t.Fatalf("arquivar inexistente = %v", err)
	}
	if _, err := s.RestoreCard("NAC-999"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("restaurar inexistente = %v", err)
	}
}

func TestArchiveEpicTakesChildren(t *testing.T) {
	s := newTestStore(t)
	p := seedCard(t, s, domain.Backlog).ProjectID
	e := newEpic(t, s, p)
	a := newChild(t, s, p, e.ID, domain.Concluido)
	b := newChild(t, s, p, e.ID, domain.EmAndamento)
	c := newChild(t, s, p, e.ID, domain.Backlog)
	mustArchive(t, s, a.Key, a.Key)
	wantCol(t, s, e.Key, domain.EmAndamento, "antes de arquivar o épico")

	mustArchive(t, s, e.Key, e.Key, b.Key, c.Key)
	wantCol(t, s, e.Key, domain.EmAndamento, "épico arquivado")

	visible, err := s.ListChildren(e.ID)
	if err != nil {
		t.Fatal(err)
	}
	if k := cardKeys(visible); !slices.Equal(k, []string{b.Key, c.Key}) {
		t.Fatalf("filhas visíveis do épico arquivado = %v", k)
	}
	all, err := s.ListAllChildren(e.ID)
	if err != nil {
		t.Fatal(err)
	}
	if k := cardKeys(all); !slices.Equal(k, []string{a.Key, b.Key, c.Key}) {
		t.Fatalf("todas as filhas = %v", k)
	}
	if n, err := s.CountChildren(e.ID); err != nil || n != 3 {
		t.Fatalf("CountChildren = %d, %v", n, err)
	}

	// Escrita numa filha não mexe na coluna do épico arquivado.
	if err := s.MoveCard(b.Key, domain.Concluido); err != nil {
		t.Fatal(err)
	}
	wantCol(t, s, e.Key, domain.EmAndamento, "filha de épico arquivado movida")
	if err := s.MoveCard(b.Key, domain.EmAndamento); err != nil {
		t.Fatal(err)
	}

	mustRestore(t, s, e.Key, e.Key, b.Key, c.Key)
	for _, k := range []string{e.Key, b.Key, c.Key} {
		if isArchived(t, s, k) {
			t.Fatalf("%s segue arquivado", k)
		}
	}
	if !isArchived(t, s, a.Key) {
		t.Fatal("a filha arquivada antes não deveria voltar")
	}
	wantCol(t, s, e.Key, domain.EmAndamento, "épico restaurado")
	visible, err = s.ListChildren(e.ID)
	if err != nil {
		t.Fatal(err)
	}
	if k := cardKeys(visible); !slices.Equal(k, []string{b.Key, c.Key}) {
		t.Fatalf("filhas visíveis do épico restaurado = %v", k)
	}
}

func TestRestoreChildRestoresEpicOnly(t *testing.T) {
	s := newTestStore(t)
	p := seedCard(t, s, domain.Backlog).ProjectID
	e := newEpic(t, s, p)
	b := newChild(t, s, p, e.ID, domain.Concluido)
	c := newChild(t, s, p, e.ID, domain.Backlog)
	mustArchive(t, s, e.Key, e.Key, b.Key, c.Key)

	mustRestore(t, s, b.Key, e.Key, b.Key)
	if isArchived(t, s, e.Key) || isArchived(t, s, b.Key) || !isArchived(t, s, c.Key) {
		t.Fatal("esperado épico e B restaurados, C arquivada")
	}
	wantCol(t, s, b.Key, domain.Concluido, "B restaurada")
	wantCol(t, s, e.Key, domain.Revisao, "épico só com B")

	mustArchive(t, s, e.Key, e.Key, b.Key)
	mustRestore(t, s, e.Key, e.Key, b.Key)
	if !isArchived(t, s, c.Key) {
		t.Fatal("C não deveria voltar com o épico")
	}
}

func TestArchiveChildRecalculatesEpic(t *testing.T) {
	s := newTestStore(t)
	p := seedCard(t, s, domain.Backlog).ProjectID
	e := newEpic(t, s, p)
	newChild(t, s, p, e.ID, domain.Concluido)
	b := newChild(t, s, p, e.ID, domain.EmAndamento)
	wantCol(t, s, e.Key, domain.EmAndamento, "antes")

	mustArchive(t, s, b.Key, b.Key)
	wantCol(t, s, e.Key, domain.Revisao, "filha em andamento arquivada")
	mustRestore(t, s, b.Key, b.Key)
	wantCol(t, s, e.Key, domain.EmAndamento, "filha restaurada")
}

func wantOpenSession(t *testing.T, s *Store, key, culprit, step string) {
	t.Helper()
	got, err := s.ArchiveCard(key, time.Now())
	var open *OpenSessionError
	if !errors.As(err, &open) {
		t.Fatalf("%s: erro = %v, quero *OpenSessionError", step, err)
	}
	if open.Key != culprit || got != nil {
		t.Fatalf("%s: chave = %s (quero %s), arquivadas = %v", step, open.Key, culprit, got)
	}
}

func TestArchiveRefusesOpenSession(t *testing.T) {
	s := newTestStore(t)
	c := seedCard(t, s, domain.Backlog)
	startSession(t, s, "claude:a")
	if err := s.AttachSession("claude:a", c.Key, false); err != nil {
		t.Fatal(err)
	}
	wantOpenSession(t, s, c.Key, c.Key, "sessão viva")
	if err := s.MarkPIDDead("claude:a", time.Now()); err != nil {
		t.Fatal(err)
	}
	wantOpenSession(t, s, c.Key, c.Key, "processo morto")
	if err := s.EndSession("claude:a", "fim", time.Now()); err != nil {
		t.Fatal(err)
	}
	mustArchive(t, s, c.Key, c.Key)

	e := newEpic(t, s, c.ProjectID)
	a := newChild(t, s, c.ProjectID, e.ID, "")
	b := newChild(t, s, c.ProjectID, e.ID, "")
	startSession(t, s, "claude:b")
	if err := s.AttachSession("claude:b", b.Key, false); err != nil {
		t.Fatal(err)
	}
	wantOpenSession(t, s, e.Key, b.Key, "filha com sessão")
	for _, k := range []string{e.Key, a.Key, b.Key} {
		if isArchived(t, s, k) {
			t.Fatalf("%s não deveria ter sido arquivado", k)
		}
	}
}

func TestArchivedRefusesAttach(t *testing.T) {
	s := newTestStore(t)
	c := seedCard(t, s, domain.Revisao)
	mustArchive(t, s, c.Key, c.Key)
	startSession(t, s, "claude:a")
	for _, force := range []bool{false, true} {
		if err := s.AttachSession("claude:a", c.Key, force); !errors.Is(err, ErrArchived) {
			t.Fatalf("force=%v: erro = %v", force, err)
		}
	}
	x, err := s.GetSession("claude:a")
	if err != nil {
		t.Fatal(err)
	}
	if x.CardID != nil {
		t.Fatalf("sessão ficou no card %d", *x.CardID)
	}
	wantCol(t, s, c.Key, domain.Revisao, "attach recusado")
}

func TestReopenSessionOnArchivedCardDetaches(t *testing.T) {
	s := newTestStore(t)
	c := seedCard(t, s, domain.Backlog)
	startSession(t, s, "claude:a")
	if err := s.AttachSession("claude:a", c.Key, false); err != nil {
		t.Fatal(err)
	}
	if err := s.EndSession("claude:a", "fim", time.Now()); err != nil {
		t.Fatal(err)
	}
	wantCol(t, s, c.Key, domain.Pausado, "sessão encerrada")
	mustArchive(t, s, c.Key, c.Key)

	if err := s.ReopenSession("claude:a", 11, time.Now()); err != nil {
		t.Fatal(err)
	}
	x, err := s.GetSession("claude:a")
	if err != nil {
		t.Fatal(err)
	}
	if x.CardID != nil || x.EndedAt != nil || x.PID != 11 {
		t.Fatalf("sessão = card %v, ended %v, pid %d", x.CardID, x.EndedAt, x.PID)
	}
	wantCol(t, s, c.Key, domain.Pausado, "reaberta em card arquivado")
}

func TestArchivedSkippedBySyncAndIntegration(t *testing.T) {
	s := newTestStore(t)
	c := seedCard(t, s, domain.Revisao)
	if _, err := s.SetCardBranch(c.ID, "feat/x"); err != nil {
		t.Fatal(err)
	}
	other := seedCard(t, s, domain.Backlog)
	mustArchive(t, s, c.Key, c.Key)

	cands, err := s.ListIntegrationCandidates()
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 0 {
		t.Fatalf("candidatos = %v", cardKeys(cands))
	}
	if n, err := s.OpenCardsCount(c.ProjectID); err != nil || n != 1 {
		t.Fatalf("OpenCardsCount = %d, %v", n, err)
	}
	n, err := s.LinkTeamProject(TeamLink{ProjectID: c.ProjectID, TeamProjectID: 7}, true)
	if err != nil || n != 1 {
		t.Fatalf("LinkTeamProject = %d, %v", n, err)
	}
	if _, err := s.TeamCard(c.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("arquivado entrou na sincronização: %v", err)
	}
	if _, err := s.TeamCard(other.ID); err != nil {
		t.Fatalf("card aberto fora da sincronização: %v", err)
	}
}

func TestArchiveDoesNotDirtyTeamQueue(t *testing.T) {
	f := newTeamFixture(t)
	mustArchive(t, f.s, f.cLinked.Key, f.cLinked.Key)
	mustRestore(t, f.s, f.cLinked.Key, f.cLinked.Key)
	mustArchive(t, f.s, f.cLinked.Key, f.cLinked.Key)
	pending, failing, err := f.s.OutboxStats()
	if err != nil || pending != 0 || failing != 0 {
		t.Fatalf("OutboxStats = %d, %d, %v", pending, failing, err)
	}
}

func TestRestoreEpicIgnoresArchivedChildMovedAway(t *testing.T) {
	s := newTestStore(t)
	p, err := s.CreateProject("api", testpath.Abs("/w/api"))
	if err != nil {
		t.Fatal(err)
	}
	mk := func(title string, typ domain.CardType, parent *int64) domain.Card {
		c, err := s.CreateCard(domain.Card{Title: title, ProjectID: p.ID, Type: typ, ParentID: parent})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	old := mk("antigo", domain.TypeEpico, nil)
	other := mk("novo", domain.TypeEpico, nil)
	stays := mk("fica", domain.TypeTarefa, &old.ID)
	moved := mk("sai", domain.TypeTarefa, &old.ID)
	mustArchive(t, s, old.Key, old.Key, stays.Key, moved.Key)
	c, err := s.GetCard(moved.Key)
	if err != nil {
		t.Fatal(err)
	}
	c.ParentID = &other.ID
	if err := s.UpdateCard(c); err != nil {
		t.Fatal(err)
	}
	mustRestore(t, s, old.Key, old.Key, stays.Key)
	if !isArchived(t, s, moved.Key) {
		t.Fatal("a filha que mudou de épico não volta pelo épico antigo")
	}
}

// Corrida entre listar os candidatos à integração e arquivar o card.
func TestRecordIntegrationSkipsArchivedCard(t *testing.T) {
	s := newTestStore(t)
	p, err := s.CreateProject("api", testpath.Abs("/w/api"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateCard(domain.Card{Title: "t", ProjectID: p.ID, Branch: "feat/x"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.MoveCard(c.Key, domain.Revisao); err != nil {
		t.Fatal(err)
	}
	mustArchive(t, s, c.Key, c.Key)
	ok, err := s.RecordIntegration(c.ID, "feat/x", time.Now(), domain.Decision{What: "integrada"})
	if err != nil || ok {
		t.Fatalf("arquivado: gravou=%v err=%v", ok, err)
	}
	got, err := s.GetCard(c.Key)
	if err != nil {
		t.Fatal(err)
	}
	ct, err := s.CardContent(c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Column != domain.Revisao || got.BranchMergedAt != nil || len(ct.Decisions) != 0 {
		t.Fatalf("card arquivado mudou: %s %v %v", got.Column, got.BranchMergedAt, ct.Decisions)
	}
	// Restaurado, a integração é registrada na passada seguinte.
	mustRestore(t, s, c.Key, c.Key)
	if ok, err := s.RecordIntegration(c.ID, "feat/x", time.Now(), domain.Decision{What: "integrada"}); err != nil || !ok {
		t.Fatalf("restaurado: gravou=%v err=%v", ok, err)
	}
}

func TestArchiveOpenSessionDead(t *testing.T) {
	s := newTestStore(t)
	c := seedCard(t, s, domain.Backlog)
	startSession(t, s, "claude:a")
	must(t, s.AttachSession("claude:a", c.Key, false))
	must(t, s.MarkPIDDead("claude:a", time.Now()))
	wantDead := func(want bool, step string) {
		t.Helper()
		var open *OpenSessionError
		if _, err := s.ArchiveCard(c.Key, time.Now()); !errors.As(err, &open) || open.Key != c.Key || open.Dead != want {
			t.Fatalf("%s: erro = %#v, quero Dead=%v", step, err, want)
		}
	}
	wantDead(true, "só a morta")
	startSession(t, s, "claude:b")
	// Direto no banco: AttachSession soltaria a sessão morta do card.
	if _, err := s.DB.Exec(`UPDATE sessions SET card_id=? WHERE id='claude:b'`, c.ID); err != nil {
		t.Fatal(err)
	}
	wantDead(false, "morta e viva no mesmo card")
}
