package blocks

import (
	"sort"
	"strings"

	"github.com/nobretech/nobreai-cockpit/internal/memory"
)

// FTSQuery monta a consulta FTS5 a partir do texto livre: as palavras de
// memory.Words (normalizadas, só letras e dígitos), em ordem alfabética, cada
// uma como prefixo entre aspas, ligadas por OR. Nenhuma sintaxe do usuário
// passa; sem palavra, devolve "".
func FTSQuery(text string) string {
	words := memory.Words(text)
	terms := make([]string, 0, len(words))
	for w := range words {
		terms = append(terms, w)
	}
	sort.Strings(terms)
	for i, w := range terms {
		terms[i] = `"` + w + `"*`
	}
	return strings.Join(terms, " OR ")
}
