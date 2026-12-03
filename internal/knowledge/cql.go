package knowledge

import (
	"strings"
	"time"
)

// O CQL que a base manda ao Confluence. Todo filtro termina em
// "AND type = page", com o lastmodified depois dele quando há since; o
// "order by" é posto por quem chama. O Confluence simulado
// (confluencetest) entende exatamente estas formas e recusa o resto, então
// quem mudar uma delas muda o simulado junto.

// cqlString põe o valor entre aspas, com aspas e barras invertidas
// escapadas.
func cqlString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// isID diz se s é um id de página (só dígitos). Ids vão sem aspas no CQL,
// então só passa o que não pode mudar a consulta.
func isID(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func pageOnly(filter string) string { return filter + " AND type = page" }

// InterestCQL é a busca de um item da base: espaco (value = chave), arvore
// (value = id da página; ela e todas as filhas), label (com o espaço
// opcional) ou pagina (value = id). since, quando há, entra no fim como
// lastmodified >= "yyyy-MM-dd HH:mm" em UTC. Tipo desconhecido, valor vazio
// ou id que não é número dá "".
func InterestCQL(kind, value, spaceKey string, since *time.Time) string {
	value = strings.TrimSpace(value)
	spaceKey = strings.TrimSpace(spaceKey)
	var filter string
	switch kind {
	case "espaco":
		if value == "" {
			return ""
		}
		filter = "space = " + cqlString(value)
	case "arvore":
		if !isID(value) {
			return ""
		}
		filter = "(id = " + value + " OR ancestor = " + value + ")"
	case "label":
		if value == "" {
			return ""
		}
		filter = "label = " + cqlString(value)
		if spaceKey != "" {
			filter += " AND space = " + cqlString(spaceKey)
		}
	case "pagina":
		if !isID(value) {
			return ""
		}
		filter = "id = " + value
	default:
		return ""
	}
	q := pageOnly(filter)
	if since != nil {
		q += ` AND lastmodified >= "` + since.UTC().Format("2006-01-02 15:04") + `"`
	}
	return q
}

// IDsCQL busca várias páginas pelo id (os itens pagina, em lotes). O que não
// é número fica de fora; sem nenhum id, "".
func IDsCQL(ids []string) string {
	var ok []string
	for _, id := range ids {
		if id = strings.TrimSpace(id); isID(id) {
			ok = append(ok, id)
		}
	}
	if len(ok) == 0 {
		return ""
	}
	return pageOnly("id in (" + strings.Join(ok, ",") + ")")
}

// TextCQL busca as palavras no texto das páginas do site inteiro (a ida à
// fonte de uma pergunta). Sem palavras, "".
func TextCQL(words []string) string {
	var ok []string
	for _, w := range words {
		if w = strings.TrimSpace(w); w != "" {
			ok = append(ok, w)
		}
	}
	if len(ok) == 0 {
		return ""
	}
	return pageOnly("text ~ " + cqlString(strings.Join(ok, " ")))
}

// TitleCQL busca páginas pelo título, para escolher "Página com as filhas".
// Título vazio dá "".
func TitleCQL(title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		return ""
	}
	return pageOnly("title ~ " + cqlString(title))
}
