package store

import (
	"database/sql"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

// cena: Ana (admin, produto) cria o card e atribui a Beto (eng); Cris é outra admin.
type cena struct {
	s               *Store
	ana, beto, cris Member
	proj            Project
	card            Card
}

func novaCena(t *testing.T) cena {
	t.Helper()
	s := novo(t)
	ana, p := base(t, s)
	beto, err := s.CreateMember("beto@x.com", "Beto", "membro", "hash", t0)
	if err != nil {
		t.Fatal(err)
	}
	cris, err := s.CreateMember("cris@x.com", "Cris", "admin", "hash", t0)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "Card A", AssigneeID: &beto.ID}, ana.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	// o aviso da criação não interessa aos testes de evento
	if err := s.InboxMarkAllRead(beto.ID, t0); err != nil {
		t.Fatal(err)
	}
	return cena{s, ana, beto, cris, p, c}
}

func (c cena) change(t *testing.T, actor int64, field, old, new string, at time.Time) {
	t.Helper()
	if err := c.s.tx(func(tx *sql.Tx) error { return notifyChange(tx, c.card.ID, actor, field, old, new, at) }); err != nil {
		t.Fatal(err)
	}
}

func (c cena) naoLidos(t *testing.T, m Member) []InboxItem {
	t.Helper()
	items, _, err := c.s.InboxList(m.ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	var out []InboxItem
	for _, it := range items {
		if it.ReadAt == nil {
			out = append(out, it)
		}
	}
	return out
}

func (c cena) kinds(t *testing.T, m Member) []string {
	var out []string
	for _, it := range c.naoLidos(t, m) {
		out = append(out, it.Kind)
	}
	return out
}

func esperaKinds(t *testing.T, quem string, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: kinds = %v, quero %v", quem, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s: kinds = %v, quero %v", quem, got, want)
		}
	}
}

func TestProductOf_AssignedByDepoisCreatedBy(t *testing.T) {
	c := novaCena(t)
	// atribuído por Ana
	if m, ok := productOf(c.s.DB, c.card.ID); !ok || m != c.ana.ID {
		t.Fatalf("productOf = %d %v", m, ok)
	}
	// reatribuído por Cris: assigned_by passa a ser ela
	novo := &c.beto.ID
	if _, _, err := c.s.PatchCard(c.card.Key, CardPatch{AssigneeID: &novo}, c.cris.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	// mesmo responsável: nada muda; reatribui a Ana para forçar a mudança
	ana := &c.ana.ID
	if _, _, err := c.s.PatchCard(c.card.Key, CardPatch{AssigneeID: &ana}, c.cris.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	if m, ok := productOf(c.s.DB, c.card.ID); !ok || m != c.cris.ID {
		t.Fatalf("productOf = %d %v", m, ok)
	}
	// sem atribuição: vale quem criou
	var nilp *int64
	if _, _, err := c.s.PatchCard(c.card.Key, CardPatch{AssigneeID: &nilp}, c.cris.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	if m, ok := productOf(c.s.DB, c.card.ID); !ok || m != c.ana.ID {
		t.Fatalf("productOf = %d %v", m, ok)
	}
	// produto removido: sem produto
	if err := c.s.RemoveMember(c.ana.ID, c.cris.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	if _, ok := productOf(c.s.DB, c.card.ID); ok {
		t.Fatal("membro removido não pode ser o produto")
	}
}

func TestNotifyChange_ScopeVaiParaOEngESoAgrupa(t *testing.T) {
	c := novaCena(t)
	for i := 0; i < 10; i++ {
		c.change(t, c.ana.ID, "title", "a", "b", t0.Add(time.Duration(i)*time.Minute))
	}
	c.change(t, c.ana.ID, "criteria", "1 critério", "2 critérios", t0.Add(11*time.Minute))
	items := c.naoLidos(t, c.beto)
	if len(items) != 1 || items[0].Kind != "scope_changed" {
		t.Fatalf("itens = %+v", items)
	}
	// o autor e os demais não recebem
	if len(c.naoLidos(t, c.ana)) != 0 || len(c.naoLidos(t, c.cris)) != 0 {
		t.Fatal("só o eng responsável recebe")
	}
	// campo fora da tabela não grava
	c.change(t, c.ana.ID, "priority", "media", "alta", t0)
	if n := len(c.naoLidos(t, c.beto)); n != 1 {
		t.Fatalf("itens = %d", n)
	}
}

func TestNotifyChange_AutorNaoRecebe(t *testing.T) {
	c := novaCena(t)
	// o próprio eng edita o escopo (ex.: pelo sync): ninguém é avisado
	c.change(t, c.beto.ID, "title", "a", "b", t0)
	c.change(t, c.beto.ID, "canceled", "", "true", t0)
	if len(c.naoLidos(t, c.beto)) != 0 {
		t.Fatal("o autor não recebe o que ele mesmo fez")
	}
}

func TestNotifyChange_ReatribuirAvisaNovoEAnterior(t *testing.T) {
	c := novaCena(t)
	d, err := c.s.CreateMember("dani@x.com", "Dani", "membro", "hash", t0)
	if err != nil {
		t.Fatal(err)
	}
	novo := &d.ID
	if _, _, err := c.s.PatchCard(c.card.Key, CardPatch{AssigneeID: &novo}, c.ana.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	esperaKinds(t, "Dani", c.kinds(t, d), "card_assigned")
	esperaKinds(t, "Beto", c.kinds(t, c.beto), "card_unassigned")
	esperaKinds(t, "Ana", c.kinds(t, c.ana))
}

func TestNotifyChange_CancelarAvisaOEng(t *testing.T) {
	c := novaCena(t)
	if _, err := c.s.Cancel(c.card.Key, c.ana.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	esperaKinds(t, "Beto", c.kinds(t, c.beto), "card_canceled")
}

func TestNotifyChange_ColunaRevisaoAvisaProdutoSoNaEntrada(t *testing.T) {
	c := novaCena(t)
	c.change(t, c.beto.ID, "column", "backlog", "em_andamento", t0)
	c.change(t, c.beto.ID, "column", "em_andamento", string(domain.Revisao), t0.Add(time.Minute))
	esperaKinds(t, "Ana", c.kinds(t, c.ana), "ready_for_review")
	c.change(t, c.beto.ID, "column", string(domain.Revisao), "em_andamento", t0.Add(2*time.Minute))
	esperaKinds(t, "Ana", c.kinds(t, c.ana), "ready_for_review")
	c.change(t, c.beto.ID, "column", "em_andamento", string(domain.Revisao), t0.Add(3*time.Minute))
	esperaKinds(t, "Ana", c.kinds(t, c.ana), "ready_for_review", "ready_for_review")
	if len(c.naoLidos(t, c.beto)) != 0 {
		t.Fatal("o eng não recebe")
	}
}

func TestNotifyChange_CardSemProdutoNaoGravaParaProduto(t *testing.T) {
	s := novo(t)
	_, p := base(t, s)
	beto, _ := s.CreateMember("beto@x.com", "Beto", "membro", "hash", t0)
	// o próprio eng criou e é o responsável: não há produto
	card, err := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "Meu", AssigneeID: &beto.ID}, beto.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	err = s.tx(func(tx *sql.Tx) error {
		return notifyChange(tx, card.ID, beto.ID, "column", "em_andamento", string(domain.Revisao), t0)
	})
	if err != nil {
		t.Fatal(err)
	}
	// nem quando outro (sem ser o produto) mexe: o eng não é "produto" de si mesmo
	ana, _ := s.MemberByEmail("ana@x.com")
	err = s.tx(func(tx *sql.Tx) error {
		return notifyChange(tx, card.ID, ana.ID, "column", "em_andamento", string(domain.Revisao), t0)
	})
	if err != nil {
		t.Fatal(err)
	}
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM inbox`).Scan(&n)
	if n != 0 {
		t.Fatalf("linhas = %d, quero 0", n)
	}
}

func TestNotifyChange_AutoatribuicaoNaoAvisaNinguem(t *testing.T) {
	c := novaCena(t)
	ana := &c.ana.ID
	if _, _, err := c.s.PatchCard(c.card.Key, CardPatch{AssigneeID: &ana}, c.ana.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	// Ana é produto e eng: nenhum aviso para ela; Beto só perde o card
	esperaKinds(t, "Ana", c.kinds(t, c.ana))
	esperaKinds(t, "Beto", c.kinds(t, c.beto), "card_unassigned")
	c.change(t, c.ana.ID, "column", "em_andamento", string(domain.Revisao), t0)
	esperaKinds(t, "Ana", c.kinds(t, c.ana))
}

func (c cena) pergunta(t *testing.T, autor Member, side, to string, at time.Time) Question {
	t.Helper()
	q, err := c.s.AddQuestion(c.card.ID, autor.ID, "Qual é a regra?", "web", side, to, at)
	if err != nil {
		t.Fatal(err)
	}
	return q
}

func TestNotifyQuestion_ParaODevEParaOProduto(t *testing.T) {
	c := novaCena(t)
	c.pergunta(t, c.ana, "product", "dev", t0)
	esperaKinds(t, "Beto", c.kinds(t, c.beto), "question_to_dev")
	c.pergunta(t, c.beto, "dev", "product", t0)
	esperaKinds(t, "Ana", c.kinds(t, c.ana), "question_to_product")
	esperaKinds(t, "Cris", c.kinds(t, c.cris))
}

func TestNotifyQuestion_ProdutoAusenteAvisaAdmins(t *testing.T) {
	s := novo(t)
	ana, p := base(t, s)
	beto, _ := s.CreateMember("beto@x.com", "Beto", "membro", "hash", t0)
	cris, _ := s.CreateMember("cris@x.com", "Cris", "admin", "hash", t0)
	// criado pelo próprio eng, sem atribuição por outra pessoa
	card, err := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "Meu", AssigneeID: &beto.ID}, beto.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddQuestion(card.ID, beto.ID, "Posso?", "agent", "dev", "product", t0); err != nil {
		t.Fatal(err)
	}
	for _, m := range []Member{ana, cris} {
		items, _, _ := s.InboxList(m.ID, 10)
		if len(items) != 1 || items[0].Kind != "question_to_product" {
			t.Fatalf("%s: itens = %+v", m.Name, items)
		}
	}
	if items, _, _ := s.InboxList(beto.ID, 10); len(items) != 0 {
		t.Fatalf("o autor não recebe a própria pergunta: %+v", items)
	}
}

func TestNotifyAnswer_VaiParaQuemPerguntouDosDoisLados(t *testing.T) {
	c := novaCena(t)
	q := c.pergunta(t, c.ana, "product", "dev", t0)
	if _, err := c.s.AnswerQuestion(q.ID, c.beto.ID, "A", "web", t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	esperaKinds(t, "Ana", c.kinds(t, c.ana), "question_answered")
	q = c.pergunta(t, c.beto, "dev", "product", t0)
	if _, err := c.s.AnswerQuestion(q.ID, c.cris.ID, "B", "web", t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	esperaKinds(t, "Beto", c.kinds(t, c.beto), "question_answered", "question_to_dev")
	// quem responde a própria pergunta não é avisado
	q = c.pergunta(t, c.ana, "product", "dev", t0)
	c.s.AnswerQuestion(q.ID, c.ana.ID, "eu mesma", "web", t0)
	esperaKinds(t, "Ana", c.kinds(t, c.ana), "question_answered", "question_to_product")
}

func TestNotifyBlocked_SoNaTransicaoVazioParaPreenchido(t *testing.T) {
	c := novaCena(t)
	nb := func(prev, cur string) {
		t.Helper()
		err := c.s.tx(func(tx *sql.Tx) error { return notifyBlocked(tx, c.card.ID, c.beto.ID, prev, cur, t0) })
		if err != nil {
			t.Fatal(err)
		}
	}
	nb("", "")
	nb("espera API", "")
	nb("espera API", "espera outra")
	esperaKinds(t, "Ana", c.kinds(t, c.ana))
	nb("", "espera API")
	esperaKinds(t, "Ana", c.kinds(t, c.ana), "blocked")
}

func TestNotifyBlocked_ViaSnapshotDoDispositivo(t *testing.T) {
	c := novaCena(t)
	d := dispositivo(t, c.s, c.beto, "a")
	snap := retrato(c.proj, domain.EmAndamento)
	card, err := c.s.ApplySnapshot(d, c.beto, 7, snap, t0)
	if err != nil {
		t.Fatal(err)
	}
	// Ana passa a ser o produto do card: atribui a Cris e devolve a Beto
	for _, m := range []Member{c.cris, c.beto} {
		id := &m.ID
		if _, _, err := c.s.PatchCard(card.Key, CardPatch{AssigneeID: &id}, c.ana.ID, "web", t0); err != nil {
			t.Fatal(err)
		}
	}
	snap.Dev.BlockedBy = "espera o time de dados"
	if _, err := c.s.ApplySnapshot(d, c.beto, 7, snap, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	esperaKinds(t, "Ana", c.kinds(t, c.ana), "blocked")
	// reenvio igual não avisa de novo
	if _, err := c.s.ApplySnapshot(d, c.beto, 7, snap, t0.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	esperaKinds(t, "Ana", c.kinds(t, c.ana), "blocked")
}

func TestNotifyTriage_AvisaQuemPediu(t *testing.T) {
	c := novaCena(t)
	tr, err := c.s.CreateTriage(c.card.ID, c.beto.ID, c.ana.ID, t0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.s.UpdateTriageStatus(tr.ID, c.beto.ID, "summarizing", "", "", t0); err != nil {
		t.Fatal(err)
	}
	esperaKinds(t, "Ana", c.kinds(t, c.ana))
	if _, err := c.s.UpdateTriageStatus(tr.ID, c.beto.ID, "done", "resumo", "", t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	esperaKinds(t, "Ana", c.kinds(t, c.ana), "triage_done")
	if _, err := c.s.UpdateTriageStatus(tr.ID, c.beto.ID, "error", "", "falhou", t0.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	esperaKinds(t, "Ana", c.kinds(t, c.ana), "triage_error", "triage_done")
	items := c.naoLidos(t, c.ana)
	if items[0].Ref != tr.ID {
		t.Fatalf("ref = %d, quero %d", items[0].Ref, tr.ID)
	}
}

func TestMarkTriageSeen_MarcaLinhaDaInbox(t *testing.T) {
	c := novaCena(t)
	tr, _ := c.s.CreateTriage(c.card.ID, c.beto.ID, c.ana.ID, t0)
	c.s.UpdateTriageStatus(tr.ID, c.beto.ID, "done", "resumo", "", t0)
	if err := c.s.MarkTriageSeen(tr.ID, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	esperaKinds(t, "Ana", c.kinds(t, c.ana))
}

func TestAddQuestion_EventoEAvisoNaMesmaTransacao(t *testing.T) {
	c := novaCena(t)
	if _, err := c.s.DB.Exec(`DROP TABLE inbox`); err != nil {
		t.Fatal(err)
	}
	if _, err := c.s.AddQuestion(c.card.ID, c.ana.ID, "Qual?", "web", "product", "dev", t0); err == nil {
		t.Fatal("o aviso falhou: a pergunta deveria falhar junto")
	}
	qs, _ := c.s.Questions(c.card.ID)
	if len(qs) != 0 {
		t.Fatalf("a pergunta ficou sem aviso: %+v", qs)
	}
}

func TestCreateCard_AtribuidoAvisaOEng(t *testing.T) {
	s := novo(t)
	ana, p := base(t, s)
	beto, _ := s.CreateMember("beto@x.com", "Beto", "membro", "hash", t0)
	if _, err := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "X", AssigneeID: &beto.ID}, ana.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	items, _, _ := s.InboxList(beto.ID, 10)
	if len(items) != 1 || items[0].Kind != "card_assigned" {
		t.Fatalf("itens = %+v", items)
	}
}
