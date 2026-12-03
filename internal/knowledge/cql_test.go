package knowledge

import (
	"testing"
	"time"
)

func TestInterestCQL(t *testing.T) {
	cases := []struct {
		kind, value, space string
		want               string
	}{
		{"espaco", "ENG", "", `space = "ENG" AND type = page`},
		{"arvore", "12", "", `(id = 12 OR ancestor = 12) AND type = page`},
		{"label", "adr", "ENG", `label = "adr" AND space = "ENG" AND type = page`},
		{"label", "adr", "", `label = "adr" AND type = page`},
		{"pagina", "12", "", `id = 12 AND type = page`},
	}
	for _, c := range cases {
		if got := InterestCQL(c.kind, c.value, c.space, nil); got != c.want {
			t.Errorf("InterestCQL(%s, %s, %s) = %q, quer %q", c.kind, c.value, c.space, got, c.want)
		}
	}

	// since em UTC, sempre no fim.
	since := time.Date(2026, 11, 30, 6, 0, 0, 0, time.FixedZone("BRT", -3*3600))
	if got, want := InterestCQL("espaco", "ENG", "", &since), `space = "ENG" AND type = page AND lastmodified >= "2026-11-30 09:00"`; got != want {
		t.Errorf("com since = %q, quer %q", got, want)
	}
	if got, want := InterestCQL("arvore", "12", "", &since), `(id = 12 OR ancestor = 12) AND type = page AND lastmodified >= "2026-11-30 09:00"`; got != want {
		t.Errorf("árvore com since = %q, quer %q", got, want)
	}
	if got, want := InterestCQL("label", "adr", "ENG", &since), `label = "adr" AND space = "ENG" AND type = page AND lastmodified >= "2026-11-30 09:00"`; got != want {
		t.Errorf("label com since = %q, quer %q", got, want)
	}

	// Tipo desconhecido ou id que não é número não viram CQL.
	for _, c := range [][2]string{{"outro", "x"}, {"arvore", "12 OR 1=1"}, {"pagina", ""}, {"espaco", ""}, {"label", ""}} {
		if got := InterestCQL(c[0], c[1], "", nil); got != "" {
			t.Errorf("InterestCQL(%q, %q) = %q, quer vazio", c[0], c[1], got)
		}
	}
}

func TestIDsCQL(t *testing.T) {
	if got, want := IDsCQL([]string{"12", "13", "14"}), `id in (12,13,14) AND type = page`; got != want {
		t.Errorf("IDsCQL = %q, quer %q", got, want)
	}
	if got, want := IDsCQL([]string{"12", "x)", " 13 "}), `id in (12,13) AND type = page`; got != want {
		t.Errorf("IDsCQL ignora o que não é número: %q, quer %q", got, want)
	}
	if got := IDsCQL(nil); got != "" {
		t.Errorf("IDsCQL vazio = %q", got)
	}
}

func TestTextAndTitleCQL(t *testing.T) {
	if got, want := TextCQL([]string{"deploy", "volta"}), `text ~ "deploy volta" AND type = page`; got != want {
		t.Errorf("TextCQL = %q, quer %q", got, want)
	}
	if got := TextCQL([]string{" ", ""}); got != "" {
		t.Errorf("TextCQL sem palavras = %q", got)
	}
	if got, want := TitleCQL("Guia de deploy"), `title ~ "Guia de deploy" AND type = page`; got != want {
		t.Errorf("TitleCQL = %q, quer %q", got, want)
	}
	if got := TitleCQL("  "); got != "" {
		t.Errorf("TitleCQL vazio = %q", got)
	}
}

func TestCQLEscapes(t *testing.T) {
	if got, want := InterestCQL("label", `a"b`, "", nil), `label = "a\"b" AND type = page`; got != want {
		t.Errorf("label com aspas = %q, quer %q", got, want)
	}
	if got, want := InterestCQL("espaco", `E\N"G`, "", nil), `space = "E\\N\"G" AND type = page`; got != want {
		t.Errorf("espaço com barra e aspas = %q, quer %q", got, want)
	}
	if got, want := TitleCQL(`O "guia" \ novo`), `title ~ "O \"guia\" \\ novo" AND type = page`; got != want {
		t.Errorf("título = %q, quer %q", got, want)
	}
	if got, want := TextCQL([]string{`a"`, `b\`}), `text ~ "a\" b\\" AND type = page`; got != want {
		t.Errorf("texto = %q, quer %q", got, want)
	}
}
