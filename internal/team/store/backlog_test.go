package store

import (
	"testing"
	"time"
)

func keysOf(rows []BacklogRow) []string {
	out := []string{}
	for _, r := range rows {
		out = append(out, r.Key)
	}
	return out
}

func wantKeys(t *testing.T, got []BacklogRow, want ...string) {
	t.Helper()
	g := keysOf(got)
	if len(g) != len(want) {
		t.Fatalf("ordem = %v, quer %v", g, want)
	}
	for i := range g {
		if g[i] != want[i] {
			t.Fatalf("ordem = %v, quer %v", g, want)
		}
	}
}

func sk(s string) *string { return &s }

func TestBacklog_OrdemEProntidao(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	pts := 3.0
	pronto, err := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "P", Type: "tarefa", Goal: "fazer", Points: &pts, Criteria: []string{"ok"}}, m.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	semCrit, _ := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "S", Type: "tarefa", Goal: "fazer", Points: &pts}, m.ID, "web", t0)
	solto := item(t, s, m)
	v, err := s.Backlog("")
	if err != nil {
		t.Fatal(err)
	}
	wantKeys(t, v.Backlog, pronto.Key, semCrit.Key, solto.Key)
	if v.Summary.Count != 3 || v.Summary.Ready != 1 || v.Summary.Points != 6 {
		t.Fatalf("resumo = %+v", v.Summary)
	}
	if !v.Backlog[0].Ready.Ready || v.Backlog[0].Ready.Text != "pronta" ||
		v.Backlog[1].Ready.Text != "falta critério de aceite" || v.Backlog[2].Ready.Text != "em refinamento" {
		t.Fatalf("prontidão = %+v %+v %+v", v.Backlog[0].Ready, v.Backlog[1].Ready, v.Backlog[2].Ready)
	}
	if v.Velocity != nil || v.Planned != nil || v.Active != nil {
		t.Fatalf("view = %+v", v)
	}
}

func TestBacklog_OrigensSempreComWebDoTime(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	v, _ := s.Backlog("")
	if len(v.Origins) != 1 || v.Origins[0] != "Web do time" {
		t.Fatalf("origens = %v", v.Origins)
	}
	if _, err := s.CreateCard(NewCard{Title: "A", Type: "tarefa", CreatedVia: "Claude"}, m.ID, "mcp", t0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateCard(NewCard{Title: "B", Type: "tarefa", CreatedVia: "Gemini", Origin: "markdown"}, m.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	v, _ = s.Backlog("")
	want := map[string]bool{"Web do time": true, "Claude · MCP": true, "Gemini · markdown": true}
	if len(v.Origins) != 3 {
		t.Fatalf("origens = %v", v.Origins)
	}
	for _, o := range v.Origins {
		if !want[o] {
			t.Fatalf("origens = %v", v.Origins)
		}
	}
}

func three(t *testing.T) (*Store, Member, Card, Card, Card) {
	s := novo(t)
	m, _ := base(t, s)
	return s, m, item(t, s, m), item(t, s, m), item(t, s, m)
}

func TestMoveItem_EntreVizinhos(t *testing.T) {
	s, m, a, b, c := three(t)
	if err := s.MoveItem(Move{Key: c.Key, AfterKey: &a.Key, BeforeKey: &b.Key}, m.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	v, _ := s.Backlog("")
	wantKeys(t, v.Backlog, a.Key, c.Key, b.Key)
	// só um lado: antes do primeiro, depois do último
	if err := s.MoveItem(Move{Key: b.Key, BeforeKey: &a.Key}, m.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	if err := s.MoveItem(Move{Key: a.Key, AfterKey: &c.Key}, m.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	v, _ = s.Backlog("")
	wantKeys(t, v.Backlog, b.Key, c.Key, a.Key)
	if err := s.MoveItem(Move{Key: b.Key}, m.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	v, _ = s.Backlog("")
	wantKeys(t, v.Backlog, c.Key, a.Key, b.Key)
}

func TestMoveItem_ParaOSprintEDeVolta(t *testing.T) {
	s, m, a, b, c := three(t)
	sp := planejar(t, s, m)
	if err := s.MoveItem(Move{Key: b.Key, SprintID: &sp.ID}, m.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	if err := s.MoveItem(Move{Key: c.Key, SprintID: &sp.ID, AfterKey: &b.Key}, m.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	v, _ := s.Backlog("")
	if v.Planned == nil || v.Planned.Sprint.ID != sp.ID {
		t.Fatalf("planejado = %+v", v.Planned)
	}
	wantKeys(t, v.Planned.Items, b.Key, c.Key)
	wantKeys(t, v.Backlog, a.Key)
	if err := s.MoveItem(Move{Key: c.Key, BeforeKey: &a.Key}, m.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	v, _ = s.Backlog("")
	wantKeys(t, v.Planned.Items, b.Key)
	wantKeys(t, v.Backlog, c.Key, a.Key)
}

func TestMoveItem_RenumeraSemPerderOrdem(t *testing.T) {
	s := novo(t)
	m, _ := base(t, s)
	a, b := item(t, s, m), item(t, s, m)
	want := []string{a.Key}
	var novos []string
	for i := 0; i < 60; i++ {
		c := item(t, s, m)
		if err := s.MoveItem(Move{Key: c.Key, AfterKey: &a.Key, BeforeKey: &b.Key}, m.ID, "web", t0.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatalf("mover %d: %v", i, err)
		}
		novos = append([]string{c.Key}, novos...) // o último fica logo depois de A
	}
	want = append(append(want, novos...), b.Key)
	v, _ := s.Backlog("")
	wantKeys(t, v.Backlog, want...)
	var prev float64
	rows, err := s.DB.Query(`SELECT backlog_rank FROM cards ORDER BY backlog_rank`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var r float64
		rows.Scan(&r)
		if r <= prev {
			t.Fatalf("ranks não crescem: %v depois de %v", r, prev)
		}
		prev = r
	}
}

func TestMoveItem_RecusaSprintAtivo(t *testing.T) {
	s, m, a, b, _ := three(t)
	sp := planejar(t, s, m)
	if err := s.PutSprintItem(sp.ID, a.Key, m.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartSprint(sp.ID, t0, time.UTC, 14); err != nil {
		t.Fatal(err)
	}
	err := s.MoveItem(Move{Key: a.Key, BeforeKey: &b.Key}, m.ID, "web", t0)
	wantMsg(t, err, ErrConflict, "o item está no sprint ativo")
	nova := planejar(t, s, m)
	err = s.MoveItem(Move{Key: b.Key, SprintID: &sp.ID}, m.ID, "web", t0)
	wantMsg(t, err, ErrConflict, "só dá para arrastar para o sprint planejado")
	if err := s.MoveItem(Move{Key: b.Key, SprintID: &nova.ID}, m.ID, "web", t0); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Backlog(""); v.Active == nil || v.Active.Number != 1 {
		t.Fatalf("ativo = %+v", v.Active)
	}
}
