package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/team/scrum"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

// avulso empurra um retrato do card local id e devolve o card avulso.
func avulso(t *testing.T, s *Store, d Device, m Member, p Project, id int64) Card {
	t.Helper()
	snap := retrato(p, domain.EmAndamento)
	snap.Type, snap.Priority, snap.Points = sp("tarefa"), sp("baixa"), pts(2)
	return envia(t, s, d, m, id, snap, t0.Add(time.Hour))
}

func querErro(t *testing.T, err error, alvo error, trecho string) {
	t.Helper()
	if !errors.Is(err, alvo) || !strings.Contains(err.Error(), trecho) {
		t.Fatalf("erro = %v, quer %v com %q", err, alvo, trecho)
	}
}

func TestBringToBacklog_ViraItemNoFim(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	primeiro := item(t, s, m)
	c := avulso(t, s, d, m, p, 1)
	if c.IsItem || c.BacklogAt != nil {
		t.Fatalf("avulso = %+v", c)
	}
	at := t0.Add(2 * time.Hour)
	got, err := s.BringToBacklog(c.Key, m.ID, "web", at)
	if err != nil {
		t.Fatal(err)
	}
	if !got.IsItem || got.BacklogAt == nil || !got.BacklogAt.Equal(at) || got.BacklogBy == nil || *got.BacklogBy != m.ID {
		t.Fatalf("item = %+v", got)
	}
	if got.BacklogRank == nil || *got.BacklogRank <= *primeiro.BacklogRank {
		t.Fatalf("rank = %v, primeiro = %v", got.BacklogRank, *primeiro.BacklogRank)
	}
	if got.DoneWhen.Value != "" {
		t.Fatalf("done_when = %+v", got.DoneWhen)
	}
	cs, err := s.Criteria(got.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 1 || cs[0].Text != "Entra" {
		t.Fatalf("critérios = %+v", cs)
	}
	chs := mudancas(t, s, got.ID)
	if b := chs["backlog"]; b.New != "backlog" || b.Origin != "web" || b.MemberID != m.ID {
		t.Fatalf("backlog = %+v", b)
	}
	if dw := chs["done_when"]; dw.Old != "Entra" || dw.New != "" {
		t.Fatalf("done_when = %+v", dw)
	}
	// Trazer de novo recusa e não duplica o critério.
	if _, err := s.BringToBacklog(c.Key, m.ID, "web", at); !errors.Is(err, ErrInvalid) {
		t.Fatalf("segunda vez: %v", err)
	}
	if cs, _ := s.Criteria(got.ID); len(cs) != 1 {
		t.Fatalf("critérios depois = %+v", cs)
	}
}

func TestBringToBacklog_Recusas(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	at := t0.Add(2 * time.Hour)

	// Item: já trazido.
	it := avulso(t, s, d, m, p, 1)
	if _, err := s.BringToBacklog(it.Key, m.ID, "web", at); err != nil {
		t.Fatal(err)
	}
	_, err := s.BringToBacklog(it.Key, m.ID, "web", at)
	querErro(t, err, ErrInvalid, "já é um item")

	// Alvo de história: um card avulso que já tem card de implementação.
	alvo := avulso(t, s, d, m, p, 2)
	impl := avulso(t, s, d, m, p, 3)
	if _, err := s.DB.Exec(`UPDATE cards SET story_id = ? WHERE id = ?`, alvo.ID, impl.ID); err != nil {
		t.Fatal(err)
	}
	_, err = s.BringToBacklog(alvo.Key, m.ID, "web", at)
	querErro(t, err, ErrInvalid, "cards de implementação")
	// Card de implementação também não vem.
	_, err = s.BringToBacklog(impl.Key, m.ID, "web", at)
	querErro(t, err, ErrInvalid, "card de implementação")

	// Épico do dispositivo.
	ep := retrato(p, domain.Backlog)
	ep.Type = sp("epico")
	e := envia(t, s, d, m, 4, ep, t0.Add(time.Hour))
	_, err = s.BringToBacklog(e.Key, m.ID, "web", at)
	querErro(t, err, ErrInvalid, "épico")

	// Cancelado.
	cc := avulso(t, s, d, m, p, 5)
	if _, err := s.Cancel(cc.Key, m.ID, "web", at); err != nil {
		t.Fatal(err)
	}
	_, err = s.BringToBacklog(cc.Key, m.ID, "web", at)
	querErro(t, err, ErrInvalid, "cancelado")

	// Card da web.
	w := item(t, s, m)
	_, err = s.BringToBacklog(w.Key, m.ID, "web", at)
	querErro(t, err, ErrInvalid, "dispositivo")

	// Inexistente.
	if _, err := s.BringToBacklog("PRD-99", m.ID, "web", at); !errors.Is(err, ErrNotFound) {
		t.Fatalf("inexistente: %v", err)
	}
}

func TestLinkStory_Regras(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	at := t0.Add(2 * time.Hour)
	hist := item(t, s, m)
	c := avulso(t, s, d, m, p, 1)

	// Liga.
	got, err := s.LinkStory(c.Key, hist.Key, m.ID, "web", at)
	if err != nil {
		t.Fatal(err)
	}
	if got.StoryID == nil || *got.StoryID != hist.ID || got.StoryKey != hist.Key || got.IsItem {
		t.Fatalf("ligado = %+v", got)
	}
	if ch := mudancas(t, s, c.ID)["story_id"]; ch.Old != "" || ch.New != hist.Key || ch.Origin != "web" {
		t.Fatalf("mudança = %+v", ch)
	}
	// A mesma ligação não grava nada.
	n := len(mudancasTodas(t, s, c.ID))
	if _, err := s.LinkStory(c.Key, hist.Key, m.ID, "web", at); err != nil {
		t.Fatal(err)
	}
	if len(mudancasTodas(t, s, c.ID)) != n {
		t.Fatal("ligação repetida gravou mudança")
	}
	// Desliga.
	got, err = s.LinkStory(c.Key, "", m.ID, "web", at)
	if err != nil {
		t.Fatal(err)
	}
	if got.StoryID != nil || got.StoryKey != "" {
		t.Fatalf("desligado = %+v", got)
	}
	if ch := mudancas(t, s, c.ID)["story_id"]; ch.Old != hist.Key || ch.New != "" {
		t.Fatalf("mudança = %+v", ch)
	}

	// R1: um item não recebe story_id.
	outro := item(t, s, m)
	_, err = s.LinkStory(outro.Key, hist.Key, m.ID, "web", at)
	querErro(t, err, ErrInvalid, "um item não pode")

	// R1: card que já é alvo de story_id não vira card de implementação.
	alvo := avulso(t, s, d, m, p, 2)
	impl := avulso(t, s, d, m, p, 3)
	if _, err := s.DB.Exec(`UPDATE cards SET story_id = ? WHERE id = ?`, alvo.ID, impl.ID); err != nil {
		t.Fatal(err)
	}
	_, err = s.LinkStory(alvo.Key, hist.Key, m.ID, "web", at)
	querErro(t, err, ErrInvalid, "cards de implementação")

	// R1: épico não é card de implementação.
	ep := retrato(p, domain.Backlog)
	ep.Type = sp("epico")
	e := envia(t, s, d, m, 4, ep, t0.Add(time.Hour))
	_, err = s.LinkStory(e.Key, hist.Key, m.ID, "web", at)
	querErro(t, err, ErrInvalid, "épico")

	// R3: item inexistente ou cancelado.
	_, err = s.LinkStory(c.Key, "PRD-99", m.ID, "web", at)
	querErro(t, err, ErrConflict, "o item PRD-99 não existe no servidor do time")
	cancelado := item(t, s, m)
	if _, err := s.Cancel(cancelado.Key, m.ID, "web", at); err != nil {
		t.Fatal(err)
	}
	_, err = s.LinkStory(c.Key, cancelado.Key, m.ID, "web", at)
	querErro(t, err, ErrConflict, "o item "+cancelado.Key+" não existe no servidor do time")

	// Alvo que não é item (outro avulso).
	_, err = s.LinkStory(c.Key, impl.Key, m.ID, "web", at)
	querErro(t, err, ErrInvalid, "não é um item")
}

func TestLinkStory_PeloPatch(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	hist := item(t, s, m)
	c := avulso(t, s, d, m, p, 1)
	got, chs, err := s.PatchCard(c.Key, CardPatch{StoryKey: &hist.Key}, m.ID, "web", t0.Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if got.StoryKey != hist.Key || len(chs) != 1 || chs[0].Field != "story_id" || chs[0].New != hist.Key {
		t.Fatalf("card = %+v, mudanças = %+v", got, chs)
	}
	vazio := ""
	got, _, err = s.PatchCard(c.Key, CardPatch{StoryKey: &vazio}, m.ID, "web", t0.Add(3*time.Hour))
	if err != nil || got.StoryID != nil {
		t.Fatalf("desligar: %+v %v", got, err)
	}
}

func mudancasTodas(t *testing.T, s *Store, id int64) []Change {
	t.Helper()
	all, err := s.Changes(id)
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func TestApplySnapshot_ItemTrazidoMantemProduto(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	epA := retrato(p, domain.Backlog)
	epA.LocalKey, epA.Type = "NAC-8", sp("epico")
	a := envia(t, s, d, m, 8, epA, t0.Add(time.Hour))
	epB := retrato(p, domain.Backlog)
	epB.LocalKey, epB.Type = "NAC-9", sp("epico")
	b := envia(t, s, d, m, 9, epB, t0.Add(time.Hour))

	snap := retrato(p, domain.EmAndamento)
	snap.Type, snap.Priority, snap.Points, snap.Labels, snap.EpicKey = sp("tarefa"), sp("baixa"), pts(2), labelsP("x"), sp(a.Key)
	c := envia(t, s, d, m, 1, snap, t0.Add(time.Hour))
	bring := t0.Add(2 * time.Hour)
	if _, err := s.BringToBacklog(c.Key, m.ID, "web", bring); err != nil {
		t.Fatal(err)
	}
	antes := len(mudancasTodas(t, s, c.ID))

	// O dono manda tudo diferente, com datas depois de trazer.
	depois := bring.Add(time.Hour)
	snap.Type, snap.Priority, snap.Points, snap.Labels, snap.EpicKey = sp("bug"), sp("alta"), pts(8), labelsP("y"), sp(b.Key)
	snap.DoneWhen = campo("Novo pronto", depois)
	snap.Title = campo("Login novo", depois)
	snap.Column = domain.Revisao
	snap.Dev.WhereStopped = "no teste"
	got := envia(t, s, d, m, 1, snap, depois.Add(time.Minute))

	if got.Type != "tarefa" || got.Priority != "baixa" || got.Points == nil || *got.Points != 2 ||
		len(got.Labels) != 1 || got.Labels[0] != "x" || got.ParentID == nil || *got.ParentID != a.ID {
		t.Fatalf("produto mudou: %+v", got)
	}
	if got.DoneWhen.Value != "" {
		t.Fatalf("done_when voltou: %+v", got.DoneWhen)
	}
	if cs, _ := s.Criteria(got.ID); len(cs) != 1 || cs[0].Text != "Entra" {
		t.Fatalf("critérios = %+v", cs)
	}
	// O resto do retrato continua valendo.
	if got.Title.Value != "Login novo" || got.Column != domain.Revisao || got.Dev.WhereStopped != "no teste" || !got.IsItem {
		t.Fatalf("retrato não aplicou o resto: %+v", got)
	}
	for _, ch := range mudancasTodas(t, s, c.ID)[antes:] {
		switch ch.Field {
		case "type", "priority", "points", "labels", "parent_id", "done_when", "criteria":
			t.Fatalf("mudança de produto pelo retrato: %+v", ch)
		}
	}
}

func TestPatchCard_ItemTrazidoEditaProdutoPelaWeb(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	c := avulso(t, s, d, m, p, 1)
	at := t0.Add(2 * time.Hour)

	// Antes de trazer, o card do dispositivo recusa.
	if _, _, err := s.PatchCard(c.Key, CardPatch{Priority: sp("alta")}, m.ID, "web", at); !errors.Is(err, ErrDoDev) {
		t.Fatalf("avulso: %v", err)
	}
	if _, err := s.BringToBacklog(c.Key, m.ID, "web", at); err != nil {
		t.Fatal(err)
	}
	oito := 8.0
	pp := &oito
	got, chs, err := s.PatchCard(c.Key, CardPatch{Priority: sp("alta"), Points: &pp, Labels: labelsP("z", "a")}, m.ID, "web", at.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if got.Priority != "alta" || got.Points == nil || *got.Points != 8 || len(got.Labels) != 2 || got.Labels[0] != "a" {
		t.Fatalf("card = %+v", got)
	}
	campos := map[string]Change{}
	for _, ch := range chs {
		campos[ch.Field] = ch
	}
	for _, f := range []string{"priority", "points", "labels"} {
		if ch, ok := campos[f]; !ok || ch.Origin != "web" || ch.MemberID != m.ID {
			t.Fatalf("%s: mudanças = %+v", f, chs)
		}
	}
	// Troca de tipo também vale no item.
	got, _, err = s.PatchCard(c.Key, CardPatch{Type: sp("bug")}, m.ID, "web", at.Add(2*time.Minute))
	if err != nil || got.Type != "bug" || !got.IsItem {
		t.Fatalf("tipo: %+v %v", got, err)
	}
	// Mas não vira épico: a troca recusa e o card fica no backlog.
	_, _, err = s.PatchCard(c.Key, CardPatch{Type: sp("epico")}, m.ID, "web", at.Add(3*time.Minute))
	querErro(t, err, ErrConflict, "um card do dev não vira épico")
	if got, _ := s.Card(c.Key); got.Type != "bug" || !got.IsItem || got.BacklogAt == nil || got.BacklogRank == nil {
		t.Fatalf("depois do épico recusado: %+v", got)
	}
	// E o próximo retrato não desfaz.
	snap := retrato(p, domain.EmAndamento)
	snap.Type, snap.Priority, snap.Points = sp("tarefa"), sp("baixa"), pts(2)
	got = envia(t, s, d, m, 1, snap, at.Add(time.Hour))
	if got.Type != "bug" || got.Priority != "alta" || *got.Points != 8 {
		t.Fatalf("retrato desfez: %+v", got)
	}
}

// implDe cria um card do dispositivo, liga ao item hist em at e põe na coluna col.
func implDe(t *testing.T, s *Store, d Device, m Member, p Project, hist Card, id int64, col domain.Column, at time.Time) Card {
	t.Helper()
	c := avulso(t, s, d, m, p, id)
	if _, err := s.LinkStory(c.Key, hist.Key, m.ID, "web", at); err != nil {
		t.Fatal(err)
	}
	colunaSQL(t, s, c.ID, col)
	return c
}

// marcaTodos marca por SQL todos os critérios do card.
func marcaTodos(t *testing.T, s *Store, cardID, by int64) {
	t.Helper()
	if _, err := s.DB.Exec(`UPDATE criteria SET checked_at = ?, checked_by = ?, checked_origin = 'web' WHERE card_id = ?`,
		fmtTime(t0), by, cardID); err != nil {
		t.Fatal(err)
	}
}

func TestAccept_ExigeCriterios(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	hist := item(t, s, m, "a", "b", "c")
	if _, err := s.DB.Exec(`UPDATE criteria SET checked_at = ?, checked_by = ? WHERE card_id = ? AND text = 'a'`, fmtTime(t0), m.ID, hist.ID); err != nil {
		t.Fatal(err)
	}
	at := t0.Add(time.Hour)
	_, err := s.Accept(hist.Key, m.ID, "web", at)
	querErro(t, err, ErrConflict, "marque os 2 critérios que faltam antes de aceitar")
	if c, _ := s.Card(hist.Key); c.AcceptedAt != nil {
		t.Fatalf("aceitou com critério desmarcado: %+v", c)
	}
	// Falta um só: a frase no singular.
	if _, err := s.DB.Exec(`UPDATE criteria SET checked_at = ?, checked_by = ? WHERE card_id = ? AND text = 'b'`, fmtTime(t0), m.ID, hist.ID); err != nil {
		t.Fatal(err)
	}
	_, err = s.Accept(hist.Key, m.ID, "web", at)
	querErro(t, err, ErrConflict, "marque o critério que falta antes de aceitar")
	marcaTodos(t, s, hist.ID, m.ID)
	got, err := s.Accept(hist.Key, m.ID, "web", at)
	if err != nil {
		t.Fatal(err)
	}
	if got.AcceptedAt == nil || !got.AcceptedAt.Equal(at) || got.AcceptedBy == nil || *got.AcceptedBy != m.ID {
		t.Fatalf("item = %+v", got)
	}
	if ch := mudancas(t, s, hist.ID)["accepted"]; ch.Old != "" || ch.New == "" || ch.Origin != "web" || ch.MemberID != m.ID || !ch.At.Equal(at) {
		t.Fatalf("mudança = %+v", ch)
	}
	// Sem critério nenhum, aceita (N = 0).
	vazio := item(t, s, m)
	if got, err := s.Accept(vazio.Key, m.ID, "web", at); err != nil || got.AcceptedAt == nil {
		t.Fatalf("sem critérios: %+v %v", got, err)
	}
}

func TestAccept_AprovaCardsEmRevisao(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	hist := item(t, s, m)
	a := implDe(t, s, d, m, p, hist, 1, domain.Revisao, t0.Add(2*time.Hour))
	b := implDe(t, s, d, m, p, hist, 2, domain.Revisao, t0.Add(2*time.Hour))
	c := implDe(t, s, d, m, p, hist, 3, domain.EmAndamento, t0.Add(2*time.Hour))
	x := implDe(t, s, d, m, p, hist, 4, domain.Revisao, t0.Add(2*time.Hour))
	if _, err := s.Cancel(x.Key, m.ID, "web", t0.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	at := t0.Add(3 * time.Hour)
	if _, err := s.Accept(hist.Key, m.ID, "web", at); err != nil {
		t.Fatal(err)
	}
	for _, k := range []Card{a, b} {
		if col := colunaDe(t, s, k.Key); col != domain.Concluido {
			t.Fatalf("%s: coluna = %s", k.Key, col)
		}
		if mv := moveFrom(t, s, k.ID); mv != "revisao" {
			t.Fatalf("%s: server_move_from = %q", k.Key, mv)
		}
		if ch := mudancas(t, s, k.ID)["column"]; ch.Old != "revisao" || ch.New != "concluido" || ch.Origin != "web" || !ch.At.Equal(at) {
			t.Fatalf("%s: mudança = %+v", k.Key, ch)
		}
	}
	if col := colunaDe(t, s, c.Key); col != domain.EmAndamento {
		t.Fatalf("em andamento mudou: %s", col)
	}
	if col := colunaDe(t, s, x.Key); col != domain.Revisao {
		t.Fatalf("cancelado mudou: %s", col)
	}

	// P2: o item trazido do avulso é o próprio card de implementação.
	tr := avulso(t, s, d, m, p, 5)
	if _, err := s.BringToBacklog(tr.Key, m.ID, "web", at); err != nil {
		t.Fatal(err)
	}
	colunaSQL(t, s, tr.ID, domain.Revisao)
	marcaTodos(t, s, tr.ID, m.ID)
	got, err := s.Accept(tr.Key, m.ID, "web", at)
	if err != nil {
		t.Fatal(err)
	}
	if got.Column != domain.Concluido || got.AcceptedAt == nil {
		t.Fatalf("trazido = %+v", got)
	}
}

func TestAccept_ItemAceitoOuCancelado409(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	at := t0.Add(time.Hour)
	hist := item(t, s, m)
	if _, err := s.Accept(hist.Key, m.ID, "web", at); err != nil {
		t.Fatal(err)
	}
	_, err := s.Accept(hist.Key, m.ID, "web", at)
	querErro(t, err, ErrConflict, "só dá para aceitar item aberto")

	cc := item(t, s, m)
	if _, err := s.Cancel(cc.Key, m.ID, "web", at); err != nil {
		t.Fatal(err)
	}
	_, err = s.Accept(cc.Key, m.ID, "web", at)
	querErro(t, err, ErrConflict, "só dá para aceitar item aberto")

	// Card que não é item.
	outro := item(t, s, m)
	impl := implDe(t, s, d, m, p, outro, 1, domain.Revisao, at)
	_, err = s.Accept(impl.Key, m.ID, "web", at)
	querErro(t, err, ErrConflict, "só dá para aceitar item aberto")

	if _, err := s.Accept("PRD-99", m.ID, "web", at); !errors.Is(err, ErrNotFound) {
		t.Fatalf("inexistente: %v", err)
	}
}

func TestReopen_SoNoSprintAtivo(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	at := t0.Add(time.Hour)
	const msg = "só dá para reabrir item aceito no sprint ativo"

	// Aceito fora de sprint.
	solto := item(t, s, m)
	if _, err := s.Accept(solto.Key, m.ID, "web", at); err != nil {
		t.Fatal(err)
	}
	_, err := s.Reopen(solto.Key, m.ID, "web", at)
	querErro(t, err, ErrConflict, msg)

	// Aceito num sprint planejado.
	sp := planejar(t, s, m)
	hist := item(t, s, m)
	if err := s.PutSprintItem(sp.ID, hist.Key, m.ID, "web", at); err != nil {
		t.Fatal(err)
	}
	// Ainda não aceito.
	_, err = s.Reopen(hist.Key, m.ID, "web", at)
	querErro(t, err, ErrConflict, msg)
	if _, err := s.Accept(hist.Key, m.ID, "web", at); err != nil {
		t.Fatal(err)
	}
	_, err = s.Reopen(hist.Key, m.ID, "web", at)
	querErro(t, err, ErrConflict, msg)

	// Com o sprint ativo, reabre.
	if _, err := s.StartSprint(sp.ID, at, time.UTC, 10); err != nil {
		t.Fatal(err)
	}
	reab := at.Add(time.Hour)
	got, err := s.Reopen(hist.Key, m.ID, "web", reab)
	if err != nil {
		t.Fatal(err)
	}
	if got.AcceptedAt != nil || got.AcceptedBy != nil {
		t.Fatalf("item = %+v", got)
	}
	if ch := mudancas(t, s, hist.ID)["accepted"]; ch.Old == "" || ch.New != "" || ch.Origin != "web" || !ch.At.Equal(reab) {
		t.Fatalf("mudança = %+v", ch)
	}
	// Reabrir de novo: já não está aceito.
	_, err = s.Reopen(hist.Key, m.ID, "web", reab)
	querErro(t, err, ErrConflict, msg)
}

func TestReturnItem_PerguntaNoMaisRecenteEDevolveTodos(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	hist := item(t, s, m)
	// a tem id menor, mas a última mudança mais nova: é o mais recente.
	a := avulso(t, s, d, m, p, 1)
	b := avulso(t, s, d, m, p, 2)
	if _, err := s.LinkStory(b.Key, hist.Key, m.ID, "web", t0.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LinkStory(a.Key, hist.Key, m.ID, "web", t0.Add(3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	colunaSQL(t, s, a.ID, domain.Revisao)
	colunaSQL(t, s, b.ID, domain.Revisao)
	c := implDe(t, s, d, m, p, hist, 3, domain.Concluido, t0.Add(time.Hour))

	at := t0.Add(4 * time.Hour)
	if _, _, err := s.ReturnItem(hist.Key, "  ", m.ID, "web", at); !errors.Is(err, ErrInvalid) {
		t.Fatalf("motivo vazio: %v", err)
	}
	got, q, err := s.ReturnItem(hist.Key, "  falta o teste  ", m.ID, "web", at)
	if err != nil {
		t.Fatal(err)
	}
	if got.Key != hist.Key {
		t.Fatalf("card = %+v", got)
	}
	if q.CardID != a.ID || q.Text != "falta o teste" || q.AddressedTo != "dev" || q.AskedBySide != "product" || q.Origin != "web" {
		t.Fatalf("pergunta = %+v", q)
	}
	if qs, _ := s.Questions(b.ID); len(qs) != 0 {
		t.Fatalf("perguntas em b = %+v", qs)
	}
	for _, k := range []Card{a, b} {
		if col := colunaDe(t, s, k.Key); col != domain.Pausado {
			t.Fatalf("%s: coluna = %s", k.Key, col)
		}
		if mv := moveFrom(t, s, k.ID); mv != "revisao" {
			t.Fatalf("%s: server_move_from = %q", k.Key, mv)
		}
		if ch := mudancas(t, s, k.ID)["column"]; ch.Old != "revisao" || ch.New != "pausado" || ch.Origin != "web" {
			t.Fatalf("%s: mudança = %+v", k.Key, ch)
		}
	}
	if col := colunaDe(t, s, c.Key); col != domain.Concluido {
		t.Fatalf("concluído mudou: %s", col)
	}

	// Fora de revisão (agora há cards pausados): recusa.
	const msg = "só dá para devolver item em revisão"
	_, _, err = s.ReturnItem(hist.Key, "de novo", m.ID, "web", at)
	querErro(t, err, ErrConflict, msg)

	// Estado revisao só com cards concluídos: nada a devolver, frase própria.
	so := item(t, s, m)
	implDe(t, s, d, m, p, so, 4, domain.Concluido, at)
	_, _, err = s.ReturnItem(so.Key, "motivo", m.ID, "web", at)
	querErro(t, err, ErrConflict, "nenhum card de implementação em Revisão para devolver")

	// Card que não é item.
	_, _, err = s.ReturnItem(a.Key, "motivo", m.ID, "web", at)
	querErro(t, err, ErrConflict, msg)
}

// implHist sobe o card local id (chave local lk) na coluna col, com as sessões
// dadas, e o liga ao item hist. mexe ajusta o retrato antes do envio.
func implHist(t *testing.T, s *Store, d Device, m Member, p Project, hist Card, id int64, lk string, col domain.Column, at time.Time, mexe func(*syncproto.Snapshot)) Card {
	t.Helper()
	snap := retrato(p, col)
	snap.LocalKey = lk
	if mexe != nil {
		mexe(&snap)
	}
	c := envia(t, s, d, m, id, snap, at)
	if _, err := s.LinkStory(c.Key, hist.Key, m.ID, "web", at); err != nil {
		t.Fatal(err)
	}
	return c
}

func historia(t *testing.T, s *Store, key string, me scrum.Member, now time.Time) StoryView {
	t.Helper()
	v, err := s.Story(key, me, scrum.Can, now, staleTeste)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func i64(v int64) *int64 { return &v }

func TestStory_MontaTudo(t *testing.T) {
	s := novo(t)
	ana, p := base(t, s)
	da, db := dispositivo(t, s, ana, "a"), dispositivo(t, s, ana, "b")
	hist := item(t, s, ana, "abre a tela", "salva")
	sp := planejar(t, s, ana)
	if err := s.PutSprintItem(sp.ID, hist.Key, ana.ID, "web", t0); err != nil {
		t.Fatal(err)
	}

	// Pergunta antiga, de produto ao dev, no item; respondida.
	q1, err := s.AddQuestion(hist.ID, ana.ID, "Qual o separador?", "web", "product", "dev", t0.Add(10*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AnswerQuestion(q1.ID, ana.ID, "Ponto e vírgula", "web", t0.Add(20*time.Minute)); err != nil {
		t.Fatal(err)
	}

	h1 := t0.Add(time.Hour)
	vivo := implHist(t, s, da, ana, p, hist, 1, "NAC-61", domain.EmAndamento, h1, func(sn *syncproto.Snapshot) {
		sn.Live = true
		sn.Dev.Sessions = []syncproto.Session{sessao("claude", h1, fp(1))}
	})
	plano := func(sn *syncproto.Snapshot) {
		sn.Dev.Plan = &syncproto.Plan{Done: 2, Total: 4, Tasks: []syncproto.PlanTask{
			{N: 1, Title: "a", Status: "concluida"}, {N: 2, Title: "b", Status: "concluida"},
			{N: 3, Title: "c", Status: "a_fazer"}, {N: 4, Title: "d", Status: "a_fazer"}}}
		sn.Dev.PauseReason = "esperando o PO"
		sn.Dev.Sessions = []syncproto.Session{sessao("codex", h1, fp(2)), sessao("codex", h1.Add(time.Minute), fp(1))}
	}
	pausado := implHist(t, s, db, ana, p, hist, 2, "NAC-62", domain.Pausado, h1, plano)
	// Segundo retrato do pausado: onde parei muda (atividade de origem sync).
	h2 := t0.Add(2 * time.Hour)
	sn := retrato(p, domain.Pausado)
	sn.LocalKey = "NAC-62"
	plano(&sn)
	sn.Dev.WhereStopped = "no handler de exportação"
	envia(t, s, db, ana, 2, sn, h2)

	// Mudança de pontos no item.
	h3 := t0.Add(3 * time.Hour)
	cinco := fp(5)
	if _, _, err := s.PatchCard(hist.Key, CardPatch{Points: &cinco}, ana.ID, "web", h3); err != nil {
		t.Fatal(err)
	}
	// Pergunta do agente para produto, aberta, no card ao vivo.
	h4 := t0.Add(4 * time.Hour)
	q2, err := s.AddQuestion(vivo.ID, ana.ID, "Inclui cancelados?", "agent", "dev", "product", h4)
	if err != nil {
		t.Fatal(err)
	}
	now := h4.Add(time.Minute)
	vistoEm(t, s, da, now.Add(-time.Minute))
	vistoEm(t, s, db, now.Add(-time.Minute))

	v := historia(t, s, hist.Key, adminDe(ana), now)
	if v.Item.Key != hist.Key || v.State != scrum.StateEmAndamento {
		t.Fatalf("item = %s, estado %s", v.Item.Key, v.State)
	}
	if v.Sprint == nil || v.Sprint.ID != sp.ID {
		t.Fatalf("sprint = %+v", v.Sprint)
	}
	if len(v.Criteria) != 2 || v.Criteria[0].Text != "abre a tela" {
		t.Fatalf("critérios = %+v", v.Criteria)
	}

	// Cards: o mais recente primeiro (o pausado teve retrato depois).
	if len(v.Impl) != 2 || v.Impl[0].Key != pausado.Key || v.Impl[1].Key != vivo.Key {
		t.Fatalf("impl = %+v", v.Impl)
	}
	if ic := v.Impl[0]; ic.Status != "pausado" || ic.Plan == nil || ic.Plan.Done != 2 || ic.Plan.Total != 4 || ic.Sessions != 2 {
		t.Fatalf("pausado = status %s plano %+v sessões %d", ic.Status, ic.Plan, ic.Sessions)
	}
	if ic := v.Impl[1]; ic.Status != "ao_vivo" || ic.Plan != nil || ic.Sessions != 1 {
		t.Fatalf("ao vivo = status %s plano %+v sessões %d", ic.Status, ic.Plan, ic.Sessions)
	}

	// Perguntas do item e dos cards, mais recente primeiro.
	if len(v.Questions) != 2 || v.Questions[0].ID != q2.ID || v.Questions[1].ID != q1.ID {
		t.Fatalf("perguntas = %+v", v.Questions)
	}

	// Atividade em ordem de hora.
	for i := 1; i < len(v.Activity); i++ {
		if v.Activity[i].At.Before(v.Activity[i-1].At) {
			t.Fatalf("fora de ordem em %d: %+v", i, v.Activity)
		}
	}
	idx := func(ok func(ActivityEvent) bool) int {
		for i, ev := range v.Activity {
			if ok(ev) {
				return i
			}
		}
		t.Fatalf("evento não achado em %+v", v.Activity)
		return -1
	}
	pergunta1 := idx(func(e ActivityEvent) bool { return e.Kind == "question" && e.Text == "Qual o separador?" })
	resposta1 := idx(func(e ActivityEvent) bool { return e.Kind == "answer" && e.Text == "Ponto e vírgula" })
	criado := idx(func(e ActivityEvent) bool { return e.Kind == "impl_created" && e.CardKey == vivo.Key })
	onde := idx(func(e ActivityEvent) bool { return e.Kind == "change" && e.Field == "where_stopped" })
	pontos := idx(func(e ActivityEvent) bool { return e.Kind == "change" && e.Field == "points" })
	pergunta2 := idx(func(e ActivityEvent) bool { return e.Kind == "question" && e.CardKey == vivo.Key })
	if !(pergunta1 < resposta1 && resposta1 < criado && criado < onde && onde < pontos && pontos < pergunta2) {
		t.Fatalf("ordem = %d %d %d %d %d %d: %+v", pergunta1, resposta1, criado, onde, pontos, pergunta2, v.Activity)
	}
	if e := v.Activity[criado]; !e.At.Equal(vivo.CreatedAt) || e.LocalKey != "NAC-61" || e.MemberID == nil || *e.MemberID != ana.ID {
		t.Fatalf("criação = %+v", e)
	}
	if e := v.Activity[onde]; e.Origin != "sync" || e.Agent != "codex" || e.New != "no handler de exportação" || e.CardKey != pausado.Key || e.LocalKey != "NAC-62" {
		t.Fatalf("onde parei = %+v", e)
	}
	if e := v.Activity[pontos]; e.Origin != "web" || e.Agent != "" || e.New != "5" || e.CardKey != hist.Key || e.MemberID == nil || *e.MemberID != ana.ID {
		t.Fatalf("pontos = %+v", e)
	}
	if e := v.Activity[pergunta2]; e.Agent != "claude" || !e.At.Equal(h4) || e.LocalKey != "NAC-61" {
		t.Fatalf("pergunta do agente = %+v", e)
	}
	if e := v.Activity[pergunta1]; e.Agent != "" || !e.At.Equal(t0.Add(10*time.Minute)) || e.AddressedTo != "dev" {
		t.Fatalf("pergunta da web = %+v", e)
	}
	if e := v.Activity[pergunta2]; e.AddressedTo != "product" {
		t.Fatalf("destino da pergunta do agente = %+v", e)
	}
	if e := v.Activity[resposta1]; e.AddressedTo != "" {
		t.Fatalf("resposta não leva destino: %+v", e)
	}
	// O dono do card de implementação sai no JSON (o Board dos agentes já mostra a todos).
	if v.Impl[1].OwnerMemberID == nil || *v.Impl[1].OwnerMemberID != ana.ID {
		t.Fatalf("dono = %v", v.Impl[1].OwnerMemberID)
	}
	raw, err := json.Marshal(v.Impl[1])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), fmt.Sprintf(`"owner_member_id":%d`, ana.ID)) {
		t.Fatalf("JSON sem owner_member_id: %s", raw)
	}
	if raw, _ := json.Marshal(v.Item); strings.Contains(string(raw), "owner_member_id") {
		t.Fatalf("card da web não leva owner_member_id: %s", raw)
	}
	for _, e := range v.Activity {
		if e.Kind == "impl_created" && e.CardKey == hist.Key {
			t.Fatalf("item não é criado como card de implementação: %+v", e)
		}
	}
	// O markdown é montado na API (o cardmd depende do store).
	if v.Markdown != "" || v.Package != "" {
		t.Fatalf("markdown no store = %q %q", v.Markdown, v.Package)
	}
}

func TestStory_StatusDosCards(t *testing.T) {
	s := novo(t)
	ana, p := base(t, s)
	d := dispositivo(t, s, ana, "a")
	hist := item(t, s, ana)
	h1 := t0.Add(time.Hour)
	cols := []domain.Column{domain.EmAndamento, domain.Revisao, domain.Concluido, domain.Backlog, domain.EmAndamento}
	var keys []string
	for i, col := range cols {
		c := implHist(t, s, d, ana, p, hist, int64(i+1), "NAC-"+string(rune('1'+i)), col, h1.Add(time.Duration(i)*time.Minute), nil)
		keys = append(keys, c.Key)
	}
	now := h1.Add(time.Hour)
	vistoEm(t, s, d, now.Add(-time.Minute))
	v := historia(t, s, hist.Key, adminDe(ana), now)
	got := map[string]string{}
	for _, ic := range v.Impl {
		got[ic.Key] = ic.Status
	}
	want := []string{"em_andamento", "revisao", "concluido", "backlog_do_dev", "em_andamento"}
	for i, k := range keys {
		if got[k] != want[i] {
			t.Fatalf("%s = %s, quer %s (%v)", k, got[k], want[i], got)
		}
	}
	// Sem notícia: em andamento vira sem_noticia, mesmo ao vivo no último retrato.
	if _, err := s.DB.Exec(`UPDATE cards SET live = 1 WHERE key = ?`, keys[4]); err != nil {
		t.Fatal(err)
	}
	vistoEm(t, s, d, now.Add(-time.Hour))
	v = historia(t, s, hist.Key, adminDe(ana), now)
	for _, ic := range v.Impl {
		if ic.Key == keys[4] && ic.Status != "sem_noticia" || ic.Key == keys[0] && ic.Status != "sem_noticia" {
			t.Fatalf("%s = %s, quer sem_noticia", ic.Key, ic.Status)
		}
	}
	if _, err := s.DB.Exec(`UPDATE cards SET live = 1 WHERE key = ?`, keys[1]); err != nil {
		t.Fatal(err)
	}
	vistoEm(t, s, d, now.Add(-time.Minute))
	v = historia(t, s, hist.Key, adminDe(ana), now)
	for _, ic := range v.Impl {
		if ic.Key == keys[1] && ic.Status != "ao_vivo" {
			t.Fatalf("revisão ao vivo = %s", ic.Status)
		}
	}
}

func sessaoT(agent string, at time.Time, dur int64, active *int64, tok int64) syncproto.Session {
	x := sessao(agent, at, fp(1))
	x.DurationS, x.ActiveS = dur, active
	x.Input, x.Output, x.CacheRead, x.CacheWrite = i64(tok), i64(tok), i64(tok), i64(tok)
	return x
}

func TestStory_EsforcoComActiveS(t *testing.T) {
	s := novo(t)
	ana, p := base(t, s)
	da, db := dispositivo(t, s, ana, "a"), dispositivo(t, s, ana, "b")
	hist := item(t, s, ana)
	h1 := t0.Add(time.Hour)

	v := historia(t, s, hist.Key, adminDe(ana), h1)
	if e := v.Effort; e.Cost.USD == nil || *e.Cost.USD != 0 || e.Cost.Restricted || e.DurationS != 0 || e.ActiveS != nil ||
		e.Tokens == nil || *e.Tokens != 0 || e.TokensRestricted {
		t.Fatalf("sem cards = %+v", e)
	}

	implHist(t, s, da, ana, p, hist, 1, "NAC-1", domain.EmAndamento, h1, func(sn *syncproto.Snapshot) {
		sn.Dev.CostUSD = fp(2)
		sn.Dev.Sessions = []syncproto.Session{sessaoT("claude", h1, 600, i64(400), 10), sessaoT("claude", h1, 300, i64(100), 1)}
	})
	semActive := func(sn *syncproto.Snapshot) {
		sn.LocalKey = "NAC-2"
		sn.Dev.CostUSD = fp(1)
		sn.Dev.Sessions = []syncproto.Session{sessaoT("codex", h1, 100, i64(50), 5)}
	}
	implHist(t, s, db, ana, p, hist, 2, "NAC-2", domain.Pausado, h1, semActive)

	v = historia(t, s, hist.Key, adminDe(ana), h1)
	if e := v.Effort; e.DurationS != 1000 || e.ActiveS == nil || *e.ActiveS != 550 ||
		e.Tokens == nil || *e.Tokens != 64 || e.Cost.USD == nil || *e.Cost.USD != 3 || e.Cost.Partial {
		t.Fatalf("esforço = %+v (active %v tokens %v)", e, e.ActiveS, e.Tokens)
	}

	if v.Effort.TokensPartial {
		t.Fatalf("todas compartilham, não é parcial: %+v", v.Effort)
	}

	// Uma sessão sem active_s (nobred antigo) e sem tokens: ActiveS nil, e os
	// tokens somam só as sessões que compartilham, marcados como parciais.
	sn := retrato(p, domain.Pausado)
	semActive(&sn)
	velha := sessao("codex", h1.Add(time.Minute), nil)
	velha.DurationS = 50
	sn.Dev.Sessions = append(sn.Dev.Sessions, velha)
	envia(t, s, db, ana, 2, sn, h1.Add(time.Minute))
	v = historia(t, s, hist.Key, adminDe(ana), h1.Add(time.Minute))
	if e := v.Effort; e.DurationS != 1050 || e.ActiveS != nil || e.Tokens == nil || *e.Tokens != 64 || !e.TokensPartial || e.TokensRestricted {
		t.Fatalf("com sessão sem active_s = %+v (tokens %v)", e, e.Tokens)
	}

	// Sessão que só compartilha parte dos tokens não entra na soma.
	meia := sessaoT("codex", h1.Add(2*time.Minute), 10, i64(5), 1000)
	meia.CacheWrite = nil
	sn.Dev.Sessions = append(sn.Dev.Sessions, meia)
	envia(t, s, db, ana, 2, sn, h1.Add(2*time.Minute))
	v = historia(t, s, hist.Key, adminDe(ana), h1.Add(2*time.Minute))
	if e := v.Effort; e.Tokens == nil || *e.Tokens != 64 || !e.TokensPartial {
		t.Fatalf("com sessão de tokens incompletos = %+v (tokens %v)", e, e.Tokens)
	}
}

func TestStory_TokensNenhumaCompartilha(t *testing.T) {
	s := novo(t)
	ana, p := base(t, s)
	d := dispositivo(t, s, ana, "a")
	hist := item(t, s, ana)
	h1 := t0.Add(time.Hour)
	implHist(t, s, d, ana, p, hist, 1, "NAC-1", domain.EmAndamento, h1, func(sn *syncproto.Snapshot) {
		sn.Dev.Sessions = []syncproto.Session{sessao("claude", h1, nil), sessao("claude", h1, nil)}
	})
	v := historia(t, s, hist.Key, adminDe(ana), h1)
	if e := v.Effort; e.Tokens != nil || e.TokensPartial || e.TokensRestricted {
		t.Fatalf("nenhuma compartilha = %+v", e)
	}
}

func TestStory_CustoETokensRestritos(t *testing.T) {
	s := novo(t)
	ana, p := base(t, s)
	beto, err := s.CreateMember("beto@x.com", "Beto", "membro", "hash", t0)
	if err != nil {
		t.Fatal(err)
	}
	da, db := dispositivo(t, s, ana, "a"), dispositivo(t, s, beto, "b")
	hist := item(t, s, ana)
	h1 := t0.Add(time.Hour)
	daAna := implHist(t, s, da, ana, p, hist, 1, "NAC-1", domain.EmAndamento, h1, func(sn *syncproto.Snapshot) {
		sn.Dev.CostUSD = fp(2)
		sn.Dev.Sessions = []syncproto.Session{sessaoT("claude", h1, 60, nil, 10)}
	})
	doBeto := implHist(t, s, db, beto, p, hist, 1, "NAC-7", domain.EmAndamento, h1.Add(time.Minute), func(sn *syncproto.Snapshot) {
		sn.Dev.CostUSD = fp(3)
		sn.Dev.Sessions = []syncproto.Session{sessaoT("codex", h1, 60, nil, 1)}
	})

	v := historia(t, s, hist.Key, membroDe(beto), h1.Add(time.Hour))
	if e := v.Effort; e.Cost.USD != nil || !e.Cost.Restricted || e.Tokens != nil || !e.TokensRestricted || e.DurationS != 120 {
		t.Fatalf("esforço para o Beto = %+v", e)
	}
	for _, ic := range v.Impl {
		switch ic.Key {
		case daAna.Key:
			if ic.Dev.CostUSD != nil || !ic.Dev.CostRestricted || len(ic.Dev.Sessions) != 1 ||
				ic.Dev.Sessions[0].Input != nil || ic.Dev.Sessions[0].CostUSD != nil || !ic.Dev.Sessions[0].CostRestricted {
				t.Fatalf("card da Ana para o Beto = %+v", ic.Dev)
			}
		case doBeto.Key:
			if ic.Dev.CostUSD == nil || *ic.Dev.CostUSD != 3 || ic.Dev.CostRestricted || ic.Dev.Sessions[0].Input == nil {
				t.Fatalf("card do Beto para ele = %+v", ic.Dev)
			}
		default:
			t.Fatalf("card inesperado %s", ic.Key)
		}
	}

	// O admin vê tudo; o filtro do Beto não mexeu nos valores lidos de novo.
	v = historia(t, s, hist.Key, adminDe(ana), h1.Add(time.Hour))
	if e := v.Effort; e.Cost.USD == nil || *e.Cost.USD != 5 || e.Cost.Restricted || e.Tokens == nil || *e.Tokens != 44 || e.TokensRestricted {
		t.Fatalf("esforço para o admin = %+v", e)
	}
	for _, ic := range v.Impl {
		if ic.Dev.CostUSD == nil || ic.Dev.CostRestricted || ic.Dev.Sessions[0].Input == nil {
			t.Fatalf("card para o admin = %+v", ic.Dev)
		}
	}
}

func TestStory_ItemQueEOProprioCard(t *testing.T) {
	s := novo(t)
	ana, p := base(t, s)
	beto, err := s.CreateMember("beto@x.com", "Beto", "membro", "hash", t0)
	if err != nil {
		t.Fatal(err)
	}
	db := dispositivo(t, s, beto, "b")
	snap := retrato(p, domain.EmAndamento)
	snap.Dev.CostUSD = fp(4)
	snap.Dev.Sessions = []syncproto.Session{sessaoT("claude", t0, 60, i64(30), 2)}
	c := envia(t, s, db, beto, 1, snap, t0.Add(time.Hour))
	if _, err := s.BringToBacklog(c.Key, ana.ID, "web", t0.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddQuestion(c.ID, beto.ID, "Pode?", "agent", "dev", "product", t0.Add(3*time.Hour)); err != nil {
		t.Fatal(err)
	}

	v := historia(t, s, c.Key, membroDe(ana), t0.Add(4*time.Hour))
	if len(v.Impl) != 1 || v.Impl[0].Key != c.Key || len(v.Questions) != 1 {
		t.Fatalf("impl = %d, perguntas = %d", len(v.Impl), len(v.Questions))
	}
	if v.Item.Dev.CostUSD != nil || !v.Item.Dev.CostRestricted || v.Item.Dev.Sessions[0].Input != nil {
		t.Fatalf("custo do item vazou = %+v", v.Item.Dev)
	}
	if v.Impl[0].Dev.CostUSD != nil || !v.Impl[0].Dev.CostRestricted {
		t.Fatalf("custo do card vazou = %+v", v.Impl[0].Dev)
	}
	if !v.Effort.Cost.Restricted || v.Effort.Tokens != nil || !v.Effort.TokensRestricted || v.Effort.ActiveS == nil || *v.Effort.ActiveS != 30 {
		t.Fatalf("esforço = %+v", v.Effort)
	}
	n := 0
	for _, e := range v.Activity {
		if e.Kind == "impl_created" {
			t.Fatalf("o item não é criado como card: %+v", e)
		}
		if e.Kind == "question" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("pergunta repetida: %+v", v.Activity)
	}
}

func TestStory_NaoItem404(t *testing.T) {
	s := novo(t)
	ana, p := base(t, s)
	d := dispositivo(t, s, ana, "a")
	solto := avulso(t, s, d, ana, p, 1)
	ep := webCard(t, s, ana, p, "Épico", "epico")
	hist := item(t, s, ana)
	impl := implHist(t, s, d, ana, p, hist, 2, "NAC-2", domain.EmAndamento, t0.Add(time.Hour), nil)
	for _, k := range []string{solto.Key, ep.Key, impl.Key} {
		if _, err := s.Story(k, adminDe(ana), scrum.Can, t0, staleTeste); !errors.Is(err, ErrNotStory) {
			t.Fatalf("%s: erro = %v", k, err)
		}
	}
	if _, err := s.Story("PRD-999", adminDe(ana), scrum.Can, t0, staleTeste); !errors.Is(err, ErrNotFound) || errors.Is(err, ErrNotStory) {
		t.Fatalf("inexistente: %v", err)
	}
	v := historia(t, s, hist.Key, adminDe(ana), t0.Add(time.Hour))
	if v.Sprint != nil || v.Criteria == nil || v.Questions == nil || v.Activity == nil {
		t.Fatalf("listas = %+v", v)
	}
	sem := historia(t, s, item(t, s, ana).Key, adminDe(ana), t0)
	if sem.Impl == nil || len(sem.Impl) != 0 || sem.State != scrum.StateAFazer {
		t.Fatalf("sem cards = %+v", sem)
	}
}

func TestStory_HoraLocalEmpateECorteDoTexto(t *testing.T) {
	s := novo(t)
	ana, p := base(t, s)
	d := dispositivo(t, s, ana, "a")
	hist := item(t, s, ana)
	h1 := t0.Add(time.Hour)
	longa := strings.Repeat("é", 250)
	local := h1.Add(-30 * time.Minute)
	c := implHist(t, s, d, ana, p, hist, 1, "NAC-1", domain.EmAndamento, h1, func(sn *syncproto.Snapshot) {
		sn.Dev.Sessions = []syncproto.Session{sessao("claude", h1, nil)}
		sn.Questions = []syncproto.Question{{LocalID: 1, Text: longa, AddressedTo: "product", AskedAt: &local}}
	})
	// Chegou antes da do dispositivo, mas foi feita depois da hora local dela.
	web, err := s.AddQuestion(hist.ID, ana.ID, "E o layout?", "web", "product", "dev", h1.Add(-10*time.Minute))
	if err != nil {
		t.Fatal(err)
	}

	v := historia(t, s, hist.Key, adminDe(ana), h1)
	if len(v.Questions) != 2 || v.Questions[0].ID != web.ID || v.Questions[1].CardID != c.ID {
		t.Fatalf("perguntas = %+v", v.Questions)
	}
	criado, ligado := -1, -1
	for i, e := range v.Activity {
		switch {
		case e.Kind == "question" && e.CardKey == c.Key:
			if !e.At.Equal(local) || e.Agent != "claude" || e.Origin != "agent" || len([]rune(e.Text)) != 200 || e.Text != strings.Repeat("é", 200) {
				t.Fatalf("pergunta do dispositivo = %+v", e)
			}
		case e.Kind == "impl_created" && e.CardKey == c.Key:
			criado = i
		case e.Kind == "change" && e.Field == "story_id" && e.CardKey == c.Key:
			ligado = i
		}
	}
	// Mesma hora: o card nasce antes de mudar.
	if criado < 0 || ligado < 0 || !v.Activity[criado].At.Equal(v.Activity[ligado].At) || criado > ligado {
		t.Fatalf("criado %d, ligado %d: %+v", criado, ligado, v.Activity)
	}
}
