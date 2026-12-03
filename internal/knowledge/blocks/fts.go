package blocks

import (
	"sort"
	"strings"

	"github.com/nobretech/nobreai-cockpit/internal/memory"
)

// FTSQuery monta a consulta FTS5 a partir do texto livre: as palavras de
// memory.Words (normalizadas, só letras e dígitos), em ordem alfabética, cada
// uma como prefixo entre aspas, ligadas por OR. Nenhuma sintaxe do usuário
// passa. "" quer dizer "nenhuma palavra": quem chama não deve rodar MATCH
// com ela, porque MATCH ” é erro de sintaxe no FTS5 (só sintaxe dá zero blocos).
func FTSQuery(text string) string {
	terms := Terms(text)
	for i, w := range terms {
		terms[i] = `"` + w + `"*`
	}
	return strings.Join(terms, " OR ")
}

// Terms são as palavras da busca: as de memory.Words (normalizadas, sem
// palavras vazias), em ordem alfabética. É a base do FTSQuery e da busca de
// texto da ida à fonte (knowledge.TextCQL). Nunca nil.
func Terms(text string) []string {
	words := memory.Words(text)
	terms := make([]string, 0, len(words))
	for w := range words {
		terms = append(terms, w)
	}
	sort.Strings(terms)
	return terms
}
