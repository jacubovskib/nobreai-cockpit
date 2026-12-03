package prompts

import (
	"errors"
	"reflect"
	"testing"
)

func allVars() Vars {
	v := Vars{}
	for _, n := range KnownVars {
		v[n] = "<" + n + ">"
	}
	return v
}

func TestRenderKnownVars(t *testing.T) {
	got, err := Render("Card {{card.id}} em {{ git.branch }}", Vars{"card.id": "NAC-42", "git.branch": "feat/oauth2"})
	if err != nil || got != "Card NAC-42 em feat/oauth2" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestRenderUnknownVars(t *testing.T) {
	got, err := Render("{{card.foo}} {{x}} {{card.foo}} {{card.id}}", Vars{"card.id": "1"})
	var ue *UnknownVarsError
	if !errors.As(err, &ue) {
		t.Fatalf("err = %v", err)
	}
	if !reflect.DeepEqual(ue.Names, []string{"card.foo", "x"}) {
		t.Fatalf("names = %v", ue.Names)
	}
	if got != "" {
		t.Fatalf("renderização parcial: %q", got)
	}
}

func TestRenderLeavesNonNamesUntouched(t *testing.T) {
	in := "{{ 1+1 }} {{Card.Id}} {{}} {{a b}} ${{x-y}}"
	got, err := Render(in, Vars{})
	if err != nil || got != in {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestRenderKnownButEmptyValue(t *testing.T) {
	got, err := Render("[{{card.id}}]", Vars{})
	if err != nil || got != "[]" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestSeedsRenderWithAllVars(t *testing.T) {
	seeds := Seeds()
	if len(seeds) != 5 {
		t.Fatalf("seeds = %d", len(seeds))
	}
	defaults := 0
	for _, p := range seeds {
		if p.IsDefaultHandoff {
			defaults++
			if p.Slug != "retomar-card" {
				t.Fatalf("default = %s", p.Slug)
			}
		}
		out, err := Render(p.Body, allVars())
		if err != nil || out == "" {
			t.Fatalf("%s: %q, %v", p.Slug, out, err)
		}
	}
	if defaults != 1 {
		t.Fatalf("defaults = %d", defaults)
	}
}

func TestRenderBlockVarAccepted(t *testing.T) {
	got, err := Render("{{bloco.12}}", Vars{"bloco.12": "x"})
	if err != nil || got != "x" {
		t.Fatalf("got %q, %v", got, err)
	}
	// Zeros à esquerda são o mesmo bloco: a chave é a forma canônica.
	got, err = Render("{{ bloco.012 }}|{{bloco.0}}", Vars{"bloco.12": "x"})
	if err != nil || got != "x|" {
		t.Fatalf("zeros: got %q, %v", got, err)
	}
	// R13: o nome válido continua sem dígito; card.x1 fica intacto, sem erro.
	got, err = Render("{{card.x1}} {{bloco.1x}}", Vars{})
	if err != nil || got != "{{card.x1}} {{bloco.1x}}" {
		t.Fatalf("card.x1: got %q, %v", got, err)
	}
	// Fora de bloco.<número>, um nome válido novo segue desconhecido.
	var ue *UnknownVarsError
	if _, err := Render("{{bloco.x}} {{bloco}}", Vars{}); !errors.As(err, &ue) || !reflect.DeepEqual(ue.Names, []string{"bloco.x", "bloco"}) {
		t.Fatalf("bloco.x: %v", err)
	}
	// Um número que não cabe em int64 também é bloco.N: a chave é o número
	// sem os zeros à esquerda, e quem monta as variáveis (BlockNames) o vê.
	got, err = Render("{{bloco.0099999999999999999999}}", Vars{"bloco.99999999999999999999": "(fora)"})
	if err != nil || got != "(fora)" {
		t.Fatalf("enorme: got %q, %v", got, err)
	}
}

func TestBlockNames(t *testing.T) {
	got := BlockNames("{{bloco.3}} {{ bloco.003 }} {{bloco.0}} {{bloco.00}} {{card.id}} {{bloco.99999999999999999999}}")
	want := []string{"bloco.3", "bloco.0", "bloco.99999999999999999999"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("names = %v", got)
	}
}

func TestBlockRefs(t *testing.T) {
	got := BlockRefs("{{bloco.3}} {{ bloco.3 }} {{bloco.10}} {{bloco.03}} {{card.id}} {{bloco.99999999999999999999}}")
	if !reflect.DeepEqual(got, []int64{3, 10}) {
		t.Fatalf("refs = %v", got)
	}
	if got := BlockRefs("sem blocos {{card.id}}"); got != nil {
		t.Fatalf("sem refs = %v", got)
	}
}
