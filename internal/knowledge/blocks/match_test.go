package blocks

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/memory"
)

func atual(id int64, path string, sectionN, ordinal int, text string) Current {
	return Current{ID: id, SectionPath: path, SectionN: sectionN, Ordinal: ordinal, Hash: Hash(text), Text: text}
}

func novo(path string, sectionN, ordinal int, text string) Block {
	return Block{SectionPath: path, SectionN: sectionN, Ordinal: ordinal, Text: text, Hash: Hash(text)}
}

// match roda o MatchIDs e confere as regras gerais: uma posição por bloco
// novo, nenhum id repetido e todo id vindo dos atuais.
func match(t *testing.T, cs []Current, next []Block) []int64 {
	t.Helper()
	got := MatchIDs(cs, next)
	if len(got) != len(next) {
		t.Fatalf("len = %d, quer %d", len(got), len(next))
	}
	known := map[int64]bool{}
	for _, c := range cs {
		known[c.ID] = true
	}
	seen := map[int64]bool{}
	for _, id := range got {
		if id == 0 {
			continue
		}
		if !known[id] {
			t.Errorf("id %d não é de nenhum bloco atual", id)
		}
		if seen[id] {
			t.Errorf("id %d repetido em %v", id, got)
		}
		seen[id] = true
	}
	return got
}

func want(t *testing.T, got []int64, w ...int64) {
	t.Helper()
	if !reflect.DeepEqual(got, w) {
		t.Errorf("ids = %v, quer %v", got, w)
	}
}

const (
	txtA = "O deploy roda toda terça depois da revisão do time."
	txtB = "O limite da API é de cinco requisições por segundo por conta de serviço."
	txtC = "Em caso de erro, volte a versão anterior pelo pipeline."
)

func TestMatchSameTextMovedKeepsID(t *testing.T) {
	cs := []Current{
		atual(1, "S", 1, 0, txtA),
		atual(2, "S", 1, 1, txtB),
		atual(5, "S", 1, 2, txtC),
	}
	next := []Block{
		novo("Outra", 2, 0, txtC),
		novo("S", 4, 0, txtA),
		novo("S", 4, 1, txtB),
	}
	want(t, match(t, cs, next), 5, 1, 2)
}

func TestMatchEditedBetweenNeighbors(t *testing.T) {
	cs := []Current{atual(1, "S", 1, 0, txtA), atual(2, "S", 1, 1, txtB), atual(3, "S", 1, 2, txtC)}
	edited := "O limite da API é de dez requisições por segundo por conta de serviço."
	if s := memory.Similarity(txtB, edited); s < SimilarityMin {
		t.Fatalf("Similarity = %.2f, o teste precisa de ≥ %.2f", s, SimilarityMin)
	}
	next := []Block{novo("S", 1, 0, txtA), novo("S", 1, 1, edited), novo("S", 1, 2, txtC)}
	want(t, match(t, cs, next), 1, 2, 3)
}

func TestMatchEditedTooMuchIsNew(t *testing.T) {
	cs := []Current{atual(1, "S", 1, 0, txtA), atual(2, "S", 1, 1, txtB), atual(3, "S", 1, 2, txtC)}
	edited := "A cota do serviço mudou e agora vale por minuto, não mais por segundo."
	if s := memory.Similarity(txtB, edited); s >= SimilarityMin {
		t.Fatalf("Similarity = %.2f, o teste precisa de < %.2f", s, SimilarityMin)
	}
	next := []Block{novo("S", 1, 0, txtA), novo("S", 1, 1, edited), novo("S", 1, 2, txtC)}
	got := match(t, cs, next)
	want(t, got, 1, 0, 3)
	for _, id := range got {
		if id == 2 {
			t.Error("o id 2 não deveria aparecer")
		}
	}
}

func TestMatchInsertAtStartKeepsOthers(t *testing.T) {
	cs := []Current{atual(1, "S", 1, 0, txtA), atual(2, "S", 1, 1, txtB), atual(3, "S", 1, 2, txtC)}
	next := []Block{
		novo("S", 1, 0, "Parágrafo novo sobre outro assunto qualquer."),
		novo("S", 1, 1, txtA), novo("S", 1, 2, txtB), novo("S", 1, 3, txtC),
	}
	want(t, match(t, cs, next), 0, 1, 2, 3)
}

func TestMatchDuplicateTexts(t *testing.T) {
	cs := []Current{atual(4, "S", 1, 0, txtA), atual(9, "S", 1, 1, txtA)}
	want(t, match(t, cs, []Block{novo("S", 1, 0, txtA), novo("S", 1, 1, txtA)}), 4, 9)

	// com um bloco novo antes, a ordem dos ids iguais é mantida (sem cruzar)
	next := []Block{novo("S", 1, 0, txtC), novo("S", 1, 1, txtA), novo("S", 1, 2, txtA)}
	want(t, match(t, cs, next), 0, 4, 9)

	// três iguais para dois atuais: o que sobra é novo
	next = []Block{novo("S", 1, 0, txtA), novo("S", 1, 1, txtA), novo("S", 1, 2, txtA)}
	want(t, match(t, cs, next), 4, 9, 0)
}

func TestMatchDuplicateNearestPosition(t *testing.T) {
	// dois atuais iguais (ids 4 e 9) longe um do outro; um só novo igual
	// perto do segundo fica com o id 9
	cs := []Current{
		atual(4, "S", 1, 0, txtA), atual(5, "S", 1, 1, txtB),
		atual(6, "S", 1, 2, txtC), atual(9, "S", 1, 3, txtA),
	}
	next := []Block{novo("S", 1, 0, txtB), novo("S", 1, 1, txtC), novo("S", 1, 2, txtA)}
	want(t, match(t, cs, next), 5, 6, 9)
}

func TestMatchSeveralEditedInOneGap(t *testing.T) {
	const (
		txtD = "A documentação de cada serviço fica no repositório dele, na pasta docs."
		bEd  = "O limite da API é de dez requisições por segundo por conta de serviço."
		cEd  = "Em caso de erro, volte a versão anterior pelo pipeline de deploy."
	)
	for _, p := range [][2]string{{txtB, bEd}, {txtC, cEd}} {
		if s := memory.Similarity(p[0], p[1]); s < SimilarityMin {
			t.Fatalf("Similarity(%q, %q) = %.2f, o teste precisa de ≥ %.2f", p[0], p[1], s, SimilarityMin)
		}
	}
	if s := memory.Similarity(txtB, cEd); s >= SimilarityMin {
		t.Fatalf("Similarity(B, C') = %.2f, o teste precisa de < %.2f", s, SimilarityMin)
	}
	if s := memory.Similarity(txtC, bEd); s >= SimilarityMin {
		t.Fatalf("Similarity(C, B') = %.2f, o teste precisa de < %.2f", s, SimilarityMin)
	}
	cs := []Current{atual(1, "S", 1, 0, txtA), atual(2, "S", 1, 1, txtB),
		atual(3, "S", 1, 2, txtC), atual(4, "S", 1, 3, txtD)}
	blk := func(texts ...string) []Block {
		out := make([]Block, len(texts))
		for i, s := range texts {
			out[i] = novo("S", 1, i, s)
		}
		return out
	}
	// dois editados no mesmo trecho
	want(t, match(t, cs, blk(txtA, bEd, cEd, txtD)), 1, 2, 3, 4)
	// os dois editados trocaram de lugar entre os mesmos vizinhos
	want(t, match(t, cs, blk(txtA, cEd, bEd, txtD)), 1, 3, 2, 4)
	// um novo sem semelhança antes de um editado
	csABC := cs[:3]
	want(t, match(t, csABC, blk(txtA, "Parágrafo novo sobre outro assunto qualquer.", bEd, txtC)), 1, 0, 2, 3)
}

func TestMatchNeighborFromOtherSectionIsEdge(t *testing.T) {
	// A veio da seção T para o começo de S. O par dele é de outra seção, então
	// para o trecho [B'] ele conta como a beira de S, e B' herda o id 2.
	edited := "O limite da API é de dez requisições por segundo por conta de serviço."
	cs := []Current{atual(2, "S", 1, 0, txtB), atual(3, "S", 1, 1, txtC), atual(1, "T", 2, 0, txtA)}
	next := []Block{novo("S", 1, 0, txtA), novo("S", 1, 1, edited)}
	want(t, match(t, cs, next), 1, 2)
}

func TestMatchEditedTakesMostSimilar(t *testing.T) {
	// dois candidatos passam de 0,5; fica o mais parecido, mesmo vindo depois
	const (
		b1 = "O limite da API é de cinco requisições por segundo por conta."
		b2 = "O limite da API é de cinco requisições por segundo por conta de serviço interno."
		ed = "O limite da API é de cinco requisições por segundo por conta de serviço externo."
	)
	s1, s2 := memory.Similarity(b1, ed), memory.Similarity(b2, ed)
	if s1 < SimilarityMin || s2 <= s1 {
		t.Fatalf("Similarity = %.2f e %.2f; o teste precisa de %.2f ≤ a primeira < a segunda", s1, s2, SimilarityMin)
	}
	cs := []Current{atual(1, "S", 1, 0, txtA), atual(2, "S", 1, 1, b1), atual(3, "S", 1, 2, b2), atual(4, "S", 1, 3, txtC)}
	next := []Block{novo("S", 1, 0, txtA), novo("S", 1, 1, ed), novo("S", 1, 2, txtC)}
	want(t, match(t, cs, next), 1, 3, 4)

	// empate: as mesmas palavras em outra ordem (hash diferente, mesma
	// Similarity); fica o de posição menor
	const b2r = "Interno serviço de conta por segundo por requisições cinco de é API da limite O."
	if memory.Similarity(b2r, ed) != s2 || Hash(b2r) == Hash(b2) {
		t.Fatal("b2r precisa ter a mesma Similarity e outro hash")
	}
	cs = []Current{atual(1, "S", 1, 0, txtA), atual(2, "S", 1, 1, b2r), atual(3, "S", 1, 2, b2), atual(4, "S", 1, 3, txtC)}
	want(t, match(t, cs, next), 1, 2, 4)
}

func TestMatchDifferentSectionNotPaired(t *testing.T) {
	cs := []Current{atual(1, "S", 1, 0, txtA), atual(2, "S", 1, 1, txtB)}
	edited := "O limite da API é de dez requisições por segundo por conta de serviço."
	next := []Block{novo("S", 1, 0, txtA), novo("Outra", 2, 0, edited)}
	want(t, match(t, cs, next), 1, 0)
}

func TestMatchCrossedNeighborsNotPaired(t *testing.T) {
	// A e C trocaram de lugar; o B editado entre eles não tem vizinhos em
	// ordem, então é bloco novo.
	cs := []Current{atual(1, "S", 1, 0, txtA), atual(2, "S", 1, 1, txtB), atual(3, "S", 1, 2, txtC)}
	edited := "O limite da API é de dez requisições por segundo por conta de serviço."
	next := []Block{novo("S", 1, 0, txtC), novo("S", 1, 1, edited), novo("S", 1, 2, txtA)}
	want(t, match(t, cs, next), 3, 0, 1)
}

func TestMatchEditedAtSectionEnd(t *testing.T) {
	cs := []Current{atual(1, "S", 1, 0, txtA), atual(2, "S", 1, 1, txtB), atual(3, "T", 2, 0, txtC)}
	edited := "O limite da API é de dez requisições por segundo por conta de serviço."
	next := []Block{novo("S", 1, 0, txtA), novo("S", 1, 1, edited), novo("T", 2, 0, txtC)}
	want(t, match(t, cs, next), 1, 2, 3)
}

func TestMatchUnsortedCurrentAndSparseSections(t *testing.T) {
	// a numeração das seções tem buracos e os atuais chegam fora de ordem
	cs := []Current{atual(3, "S", 7, 2, txtC), atual(1, "S", 7, 0, txtA), atual(2, "S", 7, 1, txtB)}
	edited := "O limite da API é de dez requisições por segundo por conta de serviço."
	next := []Block{novo("S", 3, 0, txtA), novo("S", 3, 1, edited), novo("S", 3, 2, txtC)}
	want(t, match(t, cs, next), 1, 2, 3)
}

func TestMatchEmptyTextNotPairedByHash(t *testing.T) {
	// "!!!" e "???" têm o mesmo hash (texto normalizado vazio), mas o passo 1
	// não casa por esse hash: em outra seção, o bloco é novo.
	cs := []Current{atual(1, "S", 1, 0, "!!!"), atual(2, "S", 1, 1, txtA)}
	next := []Block{novo("T", 2, 0, txtB), novo("T", 2, 1, "???")}
	want(t, match(t, cs, next), 0, 0)

	// o mesmo texto vazio casa pelo passo 1
	next = []Block{novo("T", 2, 0, "!!!")}
	want(t, match(t, cs, next), 1)
}

func TestMatchEmptyTextReplacedInPlace(t *testing.T) {
	// Decisão: "???" no lugar de "!!!", entre os mesmos vizinhos e na mesma
	// seção, mantém o id pelo passo 2 (Similarity de dois textos sem palavras é 1).
	cs := []Current{atual(1, "S", 1, 0, txtA), atual(2, "S", 1, 1, "!!!"), atual(3, "S", 1, 2, txtC)}
	next := []Block{novo("S", 1, 0, txtA), novo("S", 1, 1, "???"), novo("S", 1, 2, txtC)}
	want(t, match(t, cs, next), 1, 2, 3)
}

func TestMatchEmpty(t *testing.T) {
	want(t, match(t, nil, []Block{novo("S", 1, 0, txtA)}), 0)
	if got := MatchIDs([]Current{atual(1, "S", 1, 0, txtA)}, nil); len(got) != 0 {
		t.Errorf("sem novos = %v", got)
	}
}

// recordedBlocks divide o ADF de uma página gravada em confluencetest, lida do
// disco para não importar outro pacote do projeto.
func recordedBlocks(t *testing.T, name string) []Block {
	t.Helper()
	raw, err := os.ReadFile("../confluencetest/testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Body struct {
			ADF struct {
				Value string `json:"value"`
			} `json:"atlas_doc_format"`
		} `json:"body"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatal(err)
	}
	bs, _ := split(t, []byte(page.Body.ADF.Value))
	return bs
}

func TestMatchRecordedPair(t *testing.T) {
	v2, v3 := recordedBlocks(t, "page.json"), recordedBlocks(t, "page_v2.json")
	if len(v2) != 3 || len(v3) != 4 {
		t.Fatalf("blocos = %d e %d", len(v2), len(v3))
	}
	cs := make([]Current, len(v2))
	for i, b := range v2 {
		cs[i] = Current{ID: int64(10 + i), SectionPath: b.SectionPath, SectionN: b.SectionN,
			Ordinal: b.Ordinal, Hash: b.Hash, Text: b.Text}
	}
	want(t, match(t, cs, v3), 10, 11, 12, 0)
	if big, _ := ChangedALot("Guia de deploy", Refs(v2), "Guia de deploy", v3); big {
		t.Error("uma seção curta a mais não deveria mudar muito")
	}
}
