package blocks

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

// texto devolve um texto único de exatamente n caracteres (com acento, para
// que a conta seja em caracteres e não em bytes).
func texto(id string, n int) string {
	s := "Parágrafo " + id + " "
	for utf8.RuneCountInString(s) < n {
		s += "ção "
	}
	return string([]rune(s)[:n])
}

func blocos(texts ...string) []Block {
	out := make([]Block, len(texts))
	for i, s := range texts {
		out[i] = Block{SectionPath: StartSection, Ordinal: i, Text: s, Hash: Hash(s)}
	}
	return out
}

// refTexts são os 10 blocos de 300 caracteres da referência (3.000 no total).
func refTexts() []string {
	var out []string
	for i := 0; i < 10; i++ {
		out = append(out, texto(fmt.Sprintf("ref%d", i), 300))
	}
	return out
}

func trocar(n int) func() []Block {
	return func() []Block {
		ts := refTexts()
		for i := 0; i < n; i++ {
			ts[i] = texto(fmt.Sprintf("novo%d", i), 300)
		}
		return blocos(ts...)
	}
}

func acrescentar(n int) func() []Block {
	return func() []Block {
		ts := refTexts()
		for i := 0; i < n; i++ {
			ts = append(ts, texto(fmt.Sprintf("extra%d", i), 300))
		}
		return blocos(ts...)
	}
}

func inserirNoInicio(n int) func() []Block {
	return func() []Block {
		var ts []string
		for i := 0; i < n; i++ {
			ts = append(ts, texto(fmt.Sprintf("inicio%d", i), 300))
		}
		return blocos(append(ts, refTexts()...)...)
	}
}

func TestChangedALot(t *testing.T) {
	ref := Refs(blocos(refTexts()...))
	cases := []struct {
		name  string
		next  func() []Block
		title string
		want  bool
		pct   int
	}{
		{"um bloco trocado (10%)", trocar(1), "T", false, 10},
		{"quatro trocados contra a referência (40%)", trocar(4), "T", true, 40},
		{"dobrou sem mudar nada (entrou 100%)", acrescentar(10), "T", true, 100},
		{"parágrafo inserido no começo de seção longa", inserirNoInicio(1), "T", false, 10},
		{"título trocado", trocar(0), "Outro", true, 0},
		{"exatamente 30% não passa", trocar(3), "T", false, 30},
		{"triplicou (200%)", acrescentar(20), "T", true, 200},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			big, pct := ChangedALot("T", ref, c.title, c.next())
			if big != c.want || pct != c.pct {
				t.Errorf("ChangedALot = (%v, %d), quer (%v, %d)", big, pct, c.want, c.pct)
			}
		})
	}
}

func TestRefsCountsCharacters(t *testing.T) {
	refs := Refs(blocos("ação", "abc"))
	if len(refs) != 2 || refs[0].Chars != 4 || refs[1].Chars != 3 || refs[0].Hash != Hash("ação") {
		t.Errorf("Refs = %+v", refs)
	}
}

func TestChangedALotSmallPage(t *testing.T) {
	// referência de 1.000 caracteres, 500 trocados (50%) mas < 600 → false
	a, b := texto("a", 500), texto("b", 500)
	ref := Refs(blocos(a, b))
	big, pct := ChangedALot("T", ref, "T", blocos(a, texto("c", 500)))
	if big || pct != 50 {
		t.Errorf("ChangedALot = (%v, %d), quer (false, 50)", big, pct)
	}
	// 600 exatos (60%) também não passa de 600
	c, d := texto("c", 600), texto("d", 400)
	ref = Refs(blocos(c, d))
	if big, pct := ChangedALot("T", ref, "T", blocos(texto("e", 600), d)); big || pct != 60 {
		t.Errorf("600 exatos = (%v, %d), quer (false, 60)", big, pct)
	}
	// 601 passa
	if big, _ := ChangedALot("T", ref, "T", blocos(texto("e", 601), d)); !big {
		t.Error("601 caracteres entrando deveria dar true")
	}
}

func TestChangedALotSumsAgainstReference(t *testing.T) {
	ref := Refs(blocos(refTexts()...))
	v2 := trocar(1)()
	if big, _ := ChangedALot("T", ref, "T", v2); big {
		t.Fatal("v2 com um bloco trocado não deveria mudar muito")
	}
	// v3 = v2 com mais 3 trocados; comparada com a v2 seria 30% (não passa),
	// mas contra a referência são 40%.
	v3 := append([]Block(nil), v2...)
	for i := 1; i < 4; i++ {
		s := texto(fmt.Sprintf("v3-%d", i), 300)
		v3[i] = Block{SectionPath: StartSection, Ordinal: i, Text: s, Hash: Hash(s)}
	}
	if big, _ := ChangedALot("T", Refs(v2), "T", v3); big {
		t.Fatal("v3 contra a v2 (30%) não deveria mudar muito")
	}
	if big, pct := ChangedALot("T", ref, "T", v3); !big || pct != 40 {
		t.Errorf("v3 contra a referência = (%v, %d), quer (true, 40)", big, pct)
	}
}

func TestChangedALotMultiset(t *testing.T) {
	// dois parágrafos iguais contam duas vezes: tirar um deles é mudança
	a, b := texto("a", 700), texto("b", 700)
	ref := Refs(blocos(a, a, b))
	big, pct := ChangedALot("T", ref, "T", blocos(a, b))
	if !big || pct != 33 {
		t.Errorf("ChangedALot = (%v, %d), quer (true, 33)", big, pct)
	}
	// só a ordem mudou: nada saiu nem entrou
	if big, pct := ChangedALot("T", ref, "T", blocos(b, a, a)); big || pct != 0 {
		t.Errorf("reordenado = (%v, %d)", big, pct)
	}
}

func TestChangedALotEmptyReference(t *testing.T) {
	if big, pct := ChangedALot("T", nil, "T", nil); big || pct != 0 {
		t.Errorf("vazia → vazia = (%v, %d)", big, pct)
	}
	if big, pct := ChangedALot("T", nil, "T", blocos(texto("a", 700))); !big || pct != 100 {
		t.Errorf("vazia → 700 = (%v, %d)", big, pct)
	}
	if big, _ := ChangedALot("T", nil, "T", blocos(strings.Repeat("a", 10))); big {
		t.Error("vazia → 10 caracteres não deveria mudar muito")
	}
}
