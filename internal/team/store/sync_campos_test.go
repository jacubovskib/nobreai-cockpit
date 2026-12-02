package store

import (
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

func labelsP(l ...string) *[]string { return &l }

func pts(f float64) syncproto.OptPoints {
	return syncproto.OptPoints{Set: true, Value: &f}
}

// envia aplica um retrato do card local id e falha o teste se der erro.
func envia(t *testing.T, s *Store, d Device, m Member, id int64, snap syncproto.Snapshot, at time.Time) Card {
	t.Helper()
	c, err := s.ApplySnapshot(d, m, id, snap, at)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestRetrato_CamposEntram(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	snap := retrato(p, domain.Backlog)
	snap.Type, snap.Priority, snap.Points, snap.Labels = sp("historia"), sp("alta"), pts(2), labelsP("b", "a")
	c := envia(t, s, d, m, 1, snap, t0.Add(time.Hour))
	if c.Type != "historia" || c.Priority != "alta" || c.Points == nil || *c.Points != 2 ||
		len(c.Labels) != 2 || c.Labels[0] != "a" || c.Labels[1] != "b" {
		t.Fatalf("card = %+v", c)
	}
	snap.Points = pts(5)
	c = envia(t, s, d, m, 1, snap, t0.Add(2*time.Hour))
	ch := mudancas(t, s, c.ID)["points"]
	if ch.Old != "2" || ch.New != "5" || ch.Origin != "sync" {
		t.Fatalf("points = %+v", ch)
	}
}

func TestRetrato_NobredAntigoNaoReseta(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	epico := retrato(p, domain.Backlog)
	epico.LocalKey, epico.Type = "NAC-9", sp("epico")
	e := envia(t, s, d, m, 9, epico, t0)
	snap := retrato(p, domain.Backlog)
	snap.Type, snap.Priority, snap.Points, snap.Labels, snap.EpicKey = sp("historia"), sp("alta"), pts(5), labelsP("a"), sp(e.Key)
	envia(t, s, d, m, 1, snap, t0.Add(time.Hour))
	c := envia(t, s, d, m, 1, retrato(p, domain.Backlog), t0.Add(2*time.Hour))
	if c.Type != "historia" || c.Priority != "alta" || c.Points == nil || *c.Points != 5 ||
		len(c.Labels) != 1 || c.ParentID == nil || *c.ParentID != e.ID {
		t.Fatalf("card = %+v", c)
	}
}

func TestRetrato_ValorInvalidoMantemCampo(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	snap := retrato(p, domain.Backlog)
	snap.Type, snap.Priority, snap.Points, snap.Labels = sp("historia"), sp("alta"), pts(2), labelsP("a")
	envia(t, s, d, m, 1, snap, t0)
	snap.Title = campo("Novo", t0.Add(time.Hour))
	snap.Type, snap.Points, snap.Labels = sp("xyz"), pts(-1), labelsP("a b")
	c := envia(t, s, d, m, 1, snap, t0.Add(2*time.Hour))
	if c.Title.Value != "Novo" || c.Type != "historia" || c.Points == nil || *c.Points != 2 ||
		len(c.Labels) != 1 || c.Labels[0] != "a" {
		t.Fatalf("card = %+v", c)
	}
}

func TestRetrato_EpicKey(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	d2 := dispositivo(t, s, m, "b")
	mk := func(dev Device, id int64, typ string) Card {
		sn := retrato(p, domain.Backlog)
		sn.Type = sp(typ)
		return envia(t, s, dev, m, id, sn, t0)
	}
	epico := mk(d, 10, "epico")
	tarefa := mk(d, 11, "tarefa")
	cancelado := mk(d, 12, "epico")
	if _, err := s.DB.Exec(`UPDATE cards SET canceled_at = ? WHERE id = ?`, fmtTime(t0), cancelado.ID); err != nil {
		t.Fatal(err)
	}
	doutro := mk(d2, 13, "epico")
	web := webCard(t, s, m, p, "Épico web", "epico")

	filha := mk(d, 1, "tarefa")
	pai := func(key *string) *int64 {
		sn := retrato(p, domain.Backlog)
		sn.EpicKey = key
		return envia(t, s, d, m, 1, sn, t0.Add(time.Hour)).ParentID
	}
	if got := pai(sp(epico.Key)); got == nil || *got != epico.ID {
		t.Fatalf("épico do dispositivo = %v", got)
	}
	if ch := mudancas(t, s, filha.ID)["parent_id"]; ch.Old != "" || ch.New != epico.Key || ch.Origin != "sync" {
		t.Fatalf("histórico = %+v", ch)
	}
	if got := pai(sp("")); got != nil {
		t.Fatalf("\"\" = %v", got)
	}
	for _, k := range []string{"PRD-999", tarefa.Key, cancelado.Key, web.Key, doutro.Key} {
		pai(sp(epico.Key))
		if got := pai(sp(k)); got != nil {
			t.Fatalf("%s = %v", k, *got)
		}
	}
	// card épico ignora EpicKey
	sn := retrato(p, domain.Backlog)
	sn.LocalKey, sn.EpicKey = "NAC-10", sp(cancelado.Key)
	sn.Type = sp("epico")
	if c := envia(t, s, d, m, 10, sn, t0.Add(time.Hour)); c.ParentID != nil {
		t.Fatalf("épico com pai = %v", *c.ParentID)
	}
}

func TestRetrato_PontosNullLimpa(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	snap := retrato(p, domain.Backlog)
	snap.Points = pts(5)
	c := envia(t, s, d, m, 1, snap, t0)
	snap.Points = syncproto.OptPoints{Set: true}
	c = envia(t, s, d, m, 1, snap, t0.Add(time.Hour))
	ch := mudancas(t, s, c.ID)["points"]
	if c.Points != nil || ch.Old != "5" || ch.New != "" {
		t.Fatalf("card = %+v, change = %+v", c, ch)
	}
}

func TestRetrato_EpicoComFilhasNaoMudaDeTipo(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	d := dispositivo(t, s, m, "a")
	ep := retrato(p, domain.Backlog)
	ep.Type = sp("epico")
	e := envia(t, s, d, m, 1, ep, t0)
	fi := retrato(p, domain.Backlog)
	fi.EpicKey = sp(e.Key)
	envia(t, s, d, m, 2, fi, t0)
	ep.Type = sp("historia")
	if c := envia(t, s, d, m, 1, ep, t0.Add(time.Hour)); c.Type != "epico" {
		t.Fatalf("tipo = %s", c.Type)
	}
}
