package scrum

import "testing"

func TestRankEnd(t *testing.T) {
	if RankEnd(nil) != 1 {
		t.Error("vazio deveria dar 1")
	}
	m := 4.0
	if RankEnd(&m) != 5 {
		t.Error("max 4 deveria dar 5")
	}
}

func TestRankBetween(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	casos := []struct {
		nome       string
		prev, next *float64
		rank       float64
		renumber   bool
	}{
		{"vazio", nil, nil, 1, false},
		{"meio", f(1), f(2), 1.5, false},
		{"início", nil, f(1), 0, false},
		{"fim", f(2), nil, 3, false},
		{"perto demais", f(1), f(1 + 5e-7), 0, true},
	}
	for _, c := range casos {
		r, ren := RankBetween(c.prev, c.next)
		if ren != c.renumber || (!ren && r != c.rank) {
			t.Errorf("%s: %v %v", c.nome, r, ren)
		}
	}
}
