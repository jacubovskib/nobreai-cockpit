package store

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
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
