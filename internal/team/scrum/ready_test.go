package scrum

import "testing"

func TestIsUserStory(t *testing.T) {
	for _, s := range []string{"Como dev, quero X, para Y", "como dev quero x para y", "COMO DEV QUERO X PARA Y"} {
		if !IsUserStory(s) {
			t.Errorf("%q deveria ser história", s)
		}
	}
	for _, s := range []string{"Quero X", "Como dev quero X", ""} {
		if IsUserStory(s) {
			t.Errorf("%q não deveria ser história", s)
		}
	}
}

func TestReady_PrimeiraQueFalhaDecide(t *testing.T) {
	pts := 3.0
	ok := ReadyInput{Type: "tarefa", Goal: "Corrigir login", Criteria: 1, Points: &pts, HasProject: true, ForecastMode: "pontos"}
	casos := []struct {
		nome   string
		mexe   func(in *ReadyInput)
		pronto bool
		texto  string
		tom    string
	}{
		{"história fora do formato", func(in *ReadyInput) { in.Type = "historia"; in.Goal = "Login"; in.Criteria = 0 }, false, "em refinamento", "cinza"},
		{"sem critério", func(in *ReadyInput) { in.Criteria = 0 }, false, "falta critério de aceite", "amarela"},
		{"sem pontos", func(in *ReadyInput) { in.Points = nil; in.ForecastMode = "nenhuma" }, false, "falta estimativa", "amarela"},
		{"sem pontos no ai_first", func(in *ReadyInput) { in.Points = nil; in.ForecastMode = "ai_first" }, true, "pronta", "verde"},
		{"sem projeto", func(in *ReadyInput) { in.HasProject = false }, false, "falta escolher o projeto", "amarela"},
		{"objetivo vazio", func(in *ReadyInput) { in.Goal = "  " }, false, "em refinamento", "cinza"},
		{"tudo certo", func(in *ReadyInput) {}, true, "pronta", "verde"},
	}
	for _, c := range casos {
		in := ok
		c.mexe(&in)
		r := Ready(in)
		if r.Ready != c.pronto || r.Text != c.texto || r.Tone != c.tom {
			t.Errorf("%s: %+v", c.nome, r)
		}
	}
	r := Ready(ok)
	for i, ch := range r.Checks {
		if !ch.OK {
			t.Errorf("check %d falhou: %+v", i, ch)
		}
	}
	h := ok
	h.Type, h.Goal = "historia", "Como dev, quero X, para Y"
	if got := Ready(h).Checks[0].Label; got != "Objetivo no formato como… quero… para…" {
		t.Errorf("rótulo: %q", got)
	}
	if got := r.Checks[0].Label; got != "Objetivo preenchido" {
		t.Errorf("rótulo: %q", got)
	}
}
