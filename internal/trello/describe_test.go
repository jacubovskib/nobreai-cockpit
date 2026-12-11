package trello

import "testing"

func TestParseDescriptionComBlocos(t *testing.T) {
	desc := "**Objetivo**\nEntregar o relatório\ncom gráficos\n\n**Pronto quando**\nO cliente aprovar\n\n— NAC-12"
	g, d := ParseDescription(desc)
	if g != "Entregar o relatório\ncom gráficos" || d != "O cliente aprovar" {
		t.Errorf("goal=%q done=%q", g, d)
	}
	g, d = ParseDescription("**PRONTO QUANDO**\nfeito\n**objetivo**\nfazer")
	if g != "fazer" || d != "feito" {
		t.Errorf("sem diferenciar maiúsculas: goal=%q done=%q", g, d)
	}
}

func TestParseDescriptionSemBlocosVaiParaObjetivo(t *testing.T) {
	g, d := ParseDescription("  Texto solto da descrição.\nSegunda linha.  \n")
	if g != "Texto solto da descrição.\nSegunda linha." || d != "" {
		t.Errorf("goal=%q done=%q", g, d)
	}
}

func TestParseDescriptionVazia(t *testing.T) {
	for _, in := range []string{"", "  \n ", "— NAC-3"} {
		if g, d := ParseDescription(in); g != "" || d != "" {
			t.Errorf("%q: goal=%q done=%q", in, g, d)
		}
	}
}

func TestParseDescriptionTiraRodape(t *testing.T) {
	g, _ := ParseDescription("Algo a fazer\n\n— NAC-170")
	if g != "Algo a fazer" {
		t.Errorf("goal=%q", g)
	}
	_, d := ParseDescription("**Pronto quando**\nok\n— NAC-9\n")
	if d != "ok" {
		t.Errorf("done=%q", d)
	}
	// rodapé só vale na última linha
	g, _ = ParseDescription("— NAC-1\ncontinua")
	if g != "— NAC-1\ncontinua" {
		t.Errorf("goal=%q", g)
	}
}

func TestParseDescriptionPreambuloVaiParaOInicioDoObjetivo(t *testing.T) {
	g, d := ParseDescription("Contexto da tarefa\n\n**Pronto quando**\nX")
	if g != "Contexto da tarefa" || d != "X" {
		t.Errorf("goal=%q done=%q", g, d)
	}
	g, d = ParseDescription("Contexto\n\n**Objetivo**\nFazer\n\n**Pronto quando**\nX")
	if g != "Contexto\n\nFazer" || d != "X" {
		t.Errorf("com objetivo: goal=%q done=%q", g, d)
	}
}
