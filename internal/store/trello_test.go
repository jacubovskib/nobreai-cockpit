package store

import (
	"errors"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

// trelloFixture cria projeto e conta do Trello para os testes do vínculo.
func trelloFixture(t *testing.T, s *Store) (domain.Project, domain.PlatformAccount) {
	t.Helper()
	p, err := s.CreateProject("api", "/w/api")
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.CreatePlatformAccount(domain.PlatformAccount{Provider: "trello", Name: "pessoal", Storage: "keychain"})
	if err != nil {
		t.Fatal(err)
	}
	return p, a
}

func colPtr(c domain.Column) *domain.Column { return &c }

func connect(t *testing.T, s *Store, p domain.Project, a domain.PlatformAccount, boardID string, lists []domain.TrelloList, members []domain.TrelloMember) {
	t.Helper()
	b := domain.TrelloBoard{ProjectID: p.ID, AccountID: a.ID, BoardID: boardID, BoardName: "Quadro " + boardID}
	if err := s.ConnectTrelloBoard(b, lists, members); err != nil {
		t.Fatalf("conectar quadro: %v", err)
	}
}

func TestConnectTrelloBoardGravaPadroes(t *testing.T) {
	s := newTestStore(t)
	p, a := trelloFixture(t, s)
	connect(t, s, p, a, "b1",
		[]domain.TrelloList{{ProjectID: p.ID, ListID: "l1", Name: "A fazer"}, {ProjectID: p.ID, ListID: "l2", Name: "Feito", Closed: true}},
		[]domain.TrelloMember{{ProjectID: p.ID, MemberID: "m1", Username: "ana", FullName: "Ana"}})
	b, err := s.GetTrelloBoard(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if b.SendEnabled || !b.DryRun {
		t.Errorf("envio=%v ensaio=%v, queria envio desligado e ensaio ligado", b.SendEnabled, b.DryRun)
	}
	if b.Conflict != domain.ConflictCockpit {
		t.Errorf("conflito = %q, queria cockpit", b.Conflict)
	}
	if b.ConflictColumn != "" || b.ConflictText != "" || b.ConflictPeople != "" {
		t.Errorf("grupos deviam ficar vazios: %q %q %q", b.ConflictColumn, b.ConflictText, b.ConflictPeople)
	}
	if b.ImportedAt != nil || b.BoardID != "b1" || b.BoardName != "Quadro b1" || b.AccountID != a.ID || b.CreatedAt.IsZero() {
		t.Errorf("quadro inesperado: %+v", b)
	}
	ls, _ := s.ListTrelloLists(p.ID)
	if len(ls) != 2 || ls[0].ListID != "l1" || ls[0].Column != nil || ls[1].ListID != "l2" || !ls[1].Closed {
		t.Errorf("listas = %+v", ls)
	}
	ms, _ := s.ListTrelloMembers(p.ID)
	if len(ms) != 1 || ms[0].Username != "ana" || ms[0].Assignee != "" {
		t.Errorf("membros = %+v", ms)
	}
	if _, err := s.GetTrelloBoard(9999); !errors.Is(err, ErrNotFound) {
		t.Errorf("projeto sem vínculo: err = %v, queria ErrNotFound", err)
	}
}

func TestConnectTrelloBoardTrocaDeQuadroLimpaMapasEMantemCards(t *testing.T) {
	s := newTestStore(t)
	p, a := trelloFixture(t, s)
	connect(t, s, p, a, "b1", []domain.TrelloList{{ProjectID: p.ID, ListID: "l1", Name: "A fazer"}},
		[]domain.TrelloMember{{ProjectID: p.ID, MemberID: "m1", Username: "ana"}})
	n, err := s.ImportTrelloCards(p.ID, []TrelloImportItem{{Card: domain.Card{ProjectID: p.ID, Title: "x"}, TrelloCardID: "c1", ListID: "l1", ShortLink: "abc", Snapshot: "{}"}})
	if err != nil || n != 1 {
		t.Fatalf("importar: n=%d err=%v", n, err)
	}
	connect(t, s, p, a, "b2", []domain.TrelloList{{ProjectID: p.ID, ListID: "l9", Name: "Outra"}}, nil)
	ls, _ := s.ListTrelloLists(p.ID)
	if len(ls) != 1 || ls[0].ListID != "l9" {
		t.Errorf("listas antigas deviam sumir: %+v", ls)
	}
	if ms, _ := s.ListTrelloMembers(p.ID); len(ms) != 0 {
		t.Errorf("membros antigos deviam sumir: %+v", ms)
	}
	if m, _ := s.TrelloLinkedCards(p.ID); len(m) != 0 {
		t.Errorf("vínculo de cartão devia sumir: %+v", m)
	}
	cards, err := s.ListCards(CardFilter{ProjectID: p.ID})
	if err != nil || len(cards) != 1 {
		t.Errorf("o card devia continuar: %d, err=%v", len(cards), err)
	}
}

func TestSaveTrelloMapsRejeitaDuasPrincipaisNaMesmaColuna(t *testing.T) {
	s := newTestStore(t)
	p, a := trelloFixture(t, s)
	connect(t, s, p, a, "b1", []domain.TrelloList{{ProjectID: p.ID, ListID: "l1", Name: "A"}, {ProjectID: p.ID, ListID: "l2", Name: "B"}}, nil)
	err := s.SaveTrelloMaps(p.ID, []domain.TrelloList{
		{ListID: "l1", Column: colPtr(domain.Backlog), Primary: true},
		{ListID: "l2", Column: colPtr(domain.Backlog), Primary: true},
	}, nil, domain.TrelloBoard{Conflict: domain.ConflictCockpit})
	if err == nil {
		t.Fatal("queria erro com duas principais na mesma coluna")
	}
	ls, _ := s.ListTrelloLists(p.ID)
	if ls[0].Column != nil || ls[0].Primary {
		t.Errorf("nada devia ser gravado: %+v", ls)
	}
}

func TestSaveTrelloMapsRejeitaPrincipalSemColuna(t *testing.T) {
	s := newTestStore(t)
	p, a := trelloFixture(t, s)
	connect(t, s, p, a, "b1", []domain.TrelloList{{ProjectID: p.ID, ListID: "l1", Name: "A"}}, nil)
	if err := s.SaveTrelloMaps(p.ID, []domain.TrelloList{{ListID: "l1", Primary: true}}, nil, domain.TrelloBoard{Conflict: domain.ConflictCockpit}); err == nil {
		t.Error("queria erro: principal sem coluna")
	}
	if err := s.SaveTrelloMaps(p.ID, []domain.TrelloList{{ListID: "l1", Column: colPtr("inexistente")}}, nil, domain.TrelloBoard{Conflict: domain.ConflictCockpit}); err == nil {
		t.Error("queria erro: coluna inválida")
	}
	if err := s.SaveTrelloMaps(p.ID, nil, nil, domain.TrelloBoard{Conflict: "talvez"}); err == nil {
		t.Error("queria erro: regra inválida")
	}
	if err := s.SaveTrelloMaps(p.ID, nil, nil, domain.TrelloBoard{Conflict: domain.ConflictCockpit, ConflictText: "xx"}); err == nil {
		t.Error("queria erro: regra de grupo inválida")
	}
}

func TestSaveTrelloMapsGravaMapaERegras(t *testing.T) {
	s := newTestStore(t)
	p, a := trelloFixture(t, s)
	connect(t, s, p, a, "b1", []domain.TrelloList{{ProjectID: p.ID, ListID: "l1", Name: "A"}},
		[]domain.TrelloMember{{ProjectID: p.ID, MemberID: "m1", Username: "ana"}})
	err := s.SaveTrelloMaps(p.ID,
		[]domain.TrelloList{{ListID: "l1", Column: colPtr(domain.EmAndamento), Primary: true}},
		[]domain.TrelloMember{{MemberID: "m1", Assignee: "ana@x"}},
		domain.TrelloBoard{Conflict: domain.ConflictTrello, ConflictText: domain.ConflictRecent})
	if err != nil {
		t.Fatal(err)
	}
	ls, _ := s.ListTrelloLists(p.ID)
	if ls[0].Column == nil || *ls[0].Column != domain.EmAndamento || !ls[0].Primary {
		t.Errorf("lista = %+v", ls[0])
	}
	ms, _ := s.ListTrelloMembers(p.ID)
	if ms[0].Assignee != "ana@x" {
		t.Errorf("membro = %+v", ms[0])
	}
	b, _ := s.GetTrelloBoard(p.ID)
	if b.Conflict != domain.ConflictTrello || b.ConflictText != domain.ConflictRecent || b.ConflictColumn != "" {
		t.Errorf("regras = %+v", b)
	}
}

func TestSyncTrelloListsPreservaMapaEAcrescentaPendentes(t *testing.T) {
	s := newTestStore(t)
	p, a := trelloFixture(t, s)
	connect(t, s, p, a, "b1", []domain.TrelloList{{ProjectID: p.ID, ListID: "l1", Name: "A"}, {ProjectID: p.ID, ListID: "l3", Name: "Sumiu"}},
		[]domain.TrelloMember{{ProjectID: p.ID, MemberID: "m1", Username: "ana"}})
	if err := s.SaveTrelloMaps(p.ID, []domain.TrelloList{{ListID: "l1", Column: colPtr(domain.Revisao), Primary: true}},
		[]domain.TrelloMember{{MemberID: "m1", Assignee: "ana@x"}}, domain.TrelloBoard{Conflict: domain.ConflictCockpit}); err != nil {
		t.Fatal(err)
	}
	err := s.SyncTrelloLists(p.ID,
		[]domain.TrelloList{{ListID: "l1", Name: "A renomeada", Closed: true}, {ListID: "l2", Name: "Nova"}},
		[]domain.TrelloMember{{MemberID: "m1", Username: "ana2", FullName: "Ana B"}, {MemberID: "m2", Username: "bia"}})
	if err != nil {
		t.Fatal(err)
	}
	ls, _ := s.ListTrelloLists(p.ID)
	if len(ls) != 3 {
		t.Fatalf("listas = %+v", ls)
	}
	by := map[string]domain.TrelloList{}
	for _, l := range ls {
		by[l.ListID] = l
	}
	if l := by["l1"]; l.Name != "A renomeada" || !l.Closed || l.Column == nil || *l.Column != domain.Revisao || !l.Primary {
		t.Errorf("l1 = %+v", l)
	}
	if l := by["l2"]; l.Name != "Nova" || l.Column != nil || l.Primary || l.Closed {
		t.Errorf("l2 = %+v", l)
	}
	if _, ok := by["l3"]; !ok {
		t.Error("l3 não devia ser apagada")
	}
	ms, _ := s.ListTrelloMembers(p.ID)
	if len(ms) != 2 || ms[0].MemberID != "m1" || ms[0].Username != "ana2" || ms[0].Assignee != "ana@x" || ms[1].Assignee != "" {
		t.Errorf("membros = %+v", ms)
	}
}

func TestImportTrelloCardsEhIdempotente(t *testing.T) {
	s := newTestStore(t)
	p, a := trelloFixture(t, s)
	connect(t, s, p, a, "b1", []domain.TrelloList{{ProjectID: p.ID, ListID: "l1", Name: "A"}}, nil)
	items := []TrelloImportItem{
		{Card: domain.Card{ProjectID: p.ID, Title: "um", Labels: []string{"x"}}, TrelloCardID: "c1", ListID: "l1", ShortLink: "s1", Snapshot: "{}"},
		{Card: domain.Card{ProjectID: p.ID, Title: "dois"}, TrelloCardID: "c2", ListID: "l1", ShortLink: "s2", Snapshot: "{}"},
	}
	n, err := s.ImportTrelloCards(p.ID, items)
	if err != nil || n != 2 {
		t.Fatalf("1ª: n=%d err=%v", n, err)
	}
	b, _ := s.GetTrelloBoard(p.ID)
	if b.ImportedAt == nil || b.SendEnabled || !b.DryRun {
		t.Errorf("depois de importar: %+v", b)
	}
	// O usuário liga o envio; reimportar volta a desligar.
	if _, err := s.DB.Exec(`UPDATE trello_boards SET send_enabled=1, dry_run=0 WHERE project_id=?`, p.ID); err != nil {
		t.Fatal(err)
	}
	n, err = s.ImportTrelloCards(p.ID, items)
	if err != nil || n != 0 {
		t.Fatalf("2ª: n=%d err=%v", n, err)
	}
	b, _ = s.GetTrelloBoard(p.ID)
	if b.SendEnabled || !b.DryRun {
		t.Errorf("reimportar devia desligar envio e ligar ensaio: %+v", b)
	}
	m, err := s.TrelloLinkedCards(p.ID)
	if err != nil || len(m) != 2 || m["c1"] == 0 || m["c1"] == m["c2"] {
		t.Errorf("vínculos = %+v err=%v", m, err)
	}
	cards, _ := s.ListCards(CardFilter{ProjectID: p.ID})
	if len(cards) != 2 {
		t.Errorf("cards = %d, queria 2", len(cards))
	}
}

func TestImportTrelloCardsDesfazTudoSeUmFalha(t *testing.T) {
	s := newTestStore(t)
	p, a := trelloFixture(t, s)
	connect(t, s, p, a, "b1", []domain.TrelloList{{ProjectID: p.ID, ListID: "l1", Name: "A"}}, nil)
	// Cartão repetido no mesmo lote: o segundo é pulado, mas um card de
	// projeto inexistente falha e desfaz também o primeiro.
	items := []TrelloImportItem{
		{Card: domain.Card{ProjectID: p.ID, Title: "bom"}, TrelloCardID: "c1", ListID: "l1", ShortLink: "s1", Snapshot: "{}"},
		{Card: domain.Card{ProjectID: 9999, Title: "ruim"}, TrelloCardID: "c2", ListID: "l1", ShortLink: "s2", Snapshot: "{}"},
	}
	if n, err := s.ImportTrelloCards(p.ID, items); err == nil || n != 0 {
		t.Fatalf("queria erro e created=0, veio n=%d err=%v", n, err)
	}
	if cards, _ := s.ListCards(CardFilter{ProjectID: p.ID}); len(cards) != 0 {
		t.Errorf("nenhum card devia ficar: %d", len(cards))
	}
	if m, _ := s.TrelloLinkedCards(p.ID); len(m) != 0 {
		t.Errorf("nenhum vínculo devia ficar: %+v", m)
	}
	if b, _ := s.GetTrelloBoard(p.ID); b.ImportedAt != nil {
		t.Error("imported_at não devia ser marcado")
	}
}

func TestDisconnectTrelloBoardMantemOsCards(t *testing.T) {
	s := newTestStore(t)
	p, a := trelloFixture(t, s)
	connect(t, s, p, a, "b1", []domain.TrelloList{{ProjectID: p.ID, ListID: "l1", Name: "A"}},
		[]domain.TrelloMember{{ProjectID: p.ID, MemberID: "m1", Username: "ana"}})
	if _, err := s.ImportTrelloCards(p.ID, []TrelloImportItem{{Card: domain.Card{ProjectID: p.ID, Title: "x"}, TrelloCardID: "c1", ListID: "l1", ShortLink: "s", Snapshot: "{}"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.DisconnectTrelloBoard(p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetTrelloBoard(p.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, queria ErrNotFound", err)
	}
	if ls, _ := s.ListTrelloLists(p.ID); len(ls) != 0 {
		t.Errorf("listas = %+v", ls)
	}
	if ms, _ := s.ListTrelloMembers(p.ID); len(ms) != 0 {
		t.Errorf("membros = %+v", ms)
	}
	if m, _ := s.TrelloLinkedCards(p.ID); len(m) != 0 {
		t.Errorf("vínculos = %+v", m)
	}
	if cards, _ := s.ListCards(CardFilter{ProjectID: p.ID}); len(cards) != 1 {
		t.Errorf("cards = %d, queria 1", len(cards))
	}
}

func TestConnectTrelloBoardUmQuadroPorProjeto(t *testing.T) {
	s := newTestStore(t)
	p, a := trelloFixture(t, s)
	p2, err := s.CreateProject("web", "/w/web")
	if err != nil {
		t.Fatal(err)
	}
	connect(t, s, p, a, "b1", nil, nil)
	b := domain.TrelloBoard{ProjectID: p2.ID, AccountID: a.ID, BoardID: "b1", BoardName: "x"}
	if err := s.ConnectTrelloBoard(b, nil, nil); err == nil {
		t.Error("queria erro: o quadro já está ligado a outro projeto")
	}
}
