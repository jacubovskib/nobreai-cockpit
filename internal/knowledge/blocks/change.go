package blocks

import (
	"math"
	"unicode/utf8"
)

const (
	// ChangeRatio é a fração da referência que, passada, faz a página mudar muito.
	ChangeRatio = 0.30
	// ChangeMinChars é o mínimo de caracteres mudados para a página mudar muito.
	ChangeMinChars = 600
)

// RefBlock é um bloco da versão de referência: só o que a comparação usa.
type RefBlock struct {
	Hash  string `json:"hash"`
	Chars int    `json:"chars"`
}

// Refs resume os blocos de uma versão para guardar como referência.
func Refs(bs []Block) []RefBlock {
	out := make([]RefBlock, len(bs))
	for i, b := range bs {
		out[i] = RefBlock{Hash: b.Hash, Chars: utf8.RuneCountInString(b.Text)}
	}
	return out
}

// ChangedALot compara a versão nova com a referência, bloco a bloco pelo hash
// (multiconjunto: dois parágrafos iguais contam duas vezes). "Saiu" é o texto
// da referência sem igual na nova, e "entrou" o da nova sem igual na
// referência. A página muda muito se o título mudou, ou se o maior dos dois
// passa de ChangeRatio do tamanho da referência e de ChangeMinChars.
//
// pct é esse maior em % do tamanho da referência, arredondado e sem teto
// (uma página que triplicou dá 200). Com referência vazia, pct é 100 se
// entrou texto e 0 se não.
func ChangedALot(refTitle string, ref []RefBlock, newTitle string, next []Block) (big bool, pct int) {
	total := 0
	remaining := map[string]int{} // hash → blocos da referência ainda sem par
	for _, r := range ref {
		total += r.Chars
		remaining[r.Hash]++
	}
	added := 0
	for _, b := range next {
		if remaining[b.Hash] > 0 {
			remaining[b.Hash]--
			continue
		}
		added += utf8.RuneCountInString(b.Text)
	}
	removed := 0
	for _, r := range ref {
		if remaining[r.Hash] > 0 {
			remaining[r.Hash]--
			removed += r.Chars
		}
	}
	changed := max(removed, added)
	switch {
	case total > 0:
		pct = int(math.Round(float64(changed) * 100 / float64(total)))
	case changed > 0:
		pct = 100
	}
	big = refTitle != newTitle ||
		(float64(changed) > ChangeRatio*float64(total) && changed > ChangeMinChars)
	return big, pct
}
