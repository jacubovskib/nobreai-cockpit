// Package confluence fala com a API do Confluence Cloud.
//
// O cliente HTTP fica em client.go. Este arquivo guarda a comparação de
// formas usada pela conferência ao vivo (live_test.go, com a tag
// confluence_live) e pelos testes das respostas gravadas em
// internal/knowledge/confluencetest/testdata.
package confluence

import (
	"encoding/json"
	"strings"
)

// Caminhos conferidos em cada resposta: os que o decodificador lê, mais
// poucos campos que confirmam o tipo de objeto (status, type, representation,
// limit, size). Só entram campos que a documentação dá como sempre presentes;
// os anuláveis, como displayName, a conferência ao vivo só registra. A
// notação usa ponto entre campos e [] para "cada elemento da lista". A
// conferência ao vivo e o teste das respostas gravadas usam as mesmas
// listas; quem mudar o decodificador muda aqui também. Fora das listas, de
// propósito: o displayName da conta (anulável; o cliente cai no publicName)
// e o _links.next da lista de espaços (nenhuma resposta gravada tem uma
// segunda página; o cliente lê dele só o cursor, como na busca).
var (
	// GET /wiki/api/v2/pages/{id}?body-format=atlas_doc_format
	PagePaths = []string{
		"id",
		"status",
		"title",
		"spaceId",
		"version.number",
		"version.createdAt",
		"body.atlas_doc_format.representation",
		"body.atlas_doc_format.value",
		"_links.webui",
		"_links.base",
	}
	// O ADF que vem como texto em body.atlas_doc_format.value.
	ADFPaths = []string{"type", "version", "content"}
	// GET /wiki/rest/api/content/search?cql=…&expand=version,space
	SearchPaths = []string{
		"results[].id",
		"results[].type",
		"results[].title",
		"results[].space.key",
		"results[].version.number",
		"results[].version.when",
		"limit",
		"size",
		"_links.base",
	}
	// Só quando há mais resultados que o limit.
	SearchNextPaths = []string{"_links.next"}
	// GET /wiki/rest/api/user/current
	// displayName pode vir nulo pela privacidade da conta; o nome cai no
	// publicName, que a documentação diz vir sempre.
	AccountPaths = []string{"accountId", "publicName"}
	// GET /wiki/api/v2/spaces
	SpacesPaths = []string{"results[].id", "results[].key", "results[].name", "_links.base"}
)

// ShapeDiff compara a forma de got com a de want nos caminhos pedidos: cada
// caminho precisa existir em got com o mesmo tipo JSON que tem em want. Os
// valores nunca entram na saída, só caminhos e tipos, para que a conferência
// ao vivo não mostre conteúdo de página.
//
// Devolve nil quando a forma bate, ou uma linha por problema, na ordem dos
// caminhos:
//
//	diferente: <caminho> (<tipo esperado> ≠ <tipo achado>)
//	ausente: <caminho>
//
// Uma lista vazia em got não confirma nada e conta como ausente. Um caminho
// que não existe em want é erro de quem chama e sai como
// "fora do esperado: <caminho>". Em want, o primeiro elemento de cada lista
// serve de modelo.
func ShapeDiff(want, got []byte, paths []string) []string {
	var w, g any
	if err := json.Unmarshal(want, &w); err != nil {
		return []string{"esperado não é JSON"}
	}
	if err := json.Unmarshal(got, &g); err != nil {
		return []string{"resposta não é JSON"}
	}
	var out []string
	seen := map[string]bool{}
	add := func(line string) {
		if !seen[line] {
			seen[line] = true
			out = append(out, line)
		}
	}
	for _, p := range paths {
		steps := splitPath(p)
		if !inModel(w, steps) {
			add("fora do esperado: " + p)
			continue
		}
		walkShape(w, g, steps, "", p, add)
	}
	return out
}

type step struct {
	key  string
	each bool
}

func splitPath(p string) []step {
	var steps []step
	for _, part := range strings.Split(p, ".") {
		s := step{key: part}
		if strings.HasSuffix(part, "[]") {
			s.key, s.each = strings.TrimSuffix(part, "[]"), true
		}
		steps = append(steps, s)
	}
	return steps
}

// inModel confere que o caminho existe em want, seguindo o primeiro elemento
// de cada lista.
func inModel(v any, steps []step) bool {
	for _, s := range steps {
		obj, ok := v.(map[string]any)
		if !ok {
			return false
		}
		if v, ok = obj[s.key]; !ok {
			return false
		}
		if s.each {
			list, ok := v.([]any)
			if !ok || len(list) == 0 {
				return false
			}
			v = list[0]
		}
	}
	return true
}

// walkShape desce por want e got ao mesmo tempo. at é o caminho percorrido
// até aqui (usado em "diferente"); full é o caminho pedido (usado em
// "ausente").
func walkShape(w, g any, steps []step, at, full string, add func(string)) {
	if len(steps) == 0 {
		if kw, kg := kind(w), kind(g); kw != kg {
			add("diferente: " + at + " (" + kw + " ≠ " + kg + ")")
		}
		return
	}
	s := steps[0]
	wObj := w.(map[string]any) // inModel já garantiu
	gObj, ok := g.(map[string]any)
	if !ok {
		add("diferente: " + at + " (objeto ≠ " + kind(g) + ")")
		return
	}
	next := join(at, s.key)
	gv, ok := gObj[s.key]
	if !ok {
		add("ausente: " + full)
		return
	}
	wv := wObj[s.key]
	if !s.each {
		walkShape(wv, gv, steps[1:], next, full, add)
		return
	}
	next += "[]"
	gList, ok := gv.([]any)
	if !ok {
		add("diferente: " + next + " (lista ≠ " + kind(gv) + ")")
		return
	}
	if len(gList) == 0 {
		add("ausente: " + full)
		return
	}
	model := wv.([]any)[0]
	for _, item := range gList {
		walkShape(model, item, steps[1:], next, full, add)
	}
}

func join(at, key string) string {
	if at == "" {
		return key
	}
	return at + "." + key
}

func kind(v any) string {
	switch v.(type) {
	case nil:
		return "nulo"
	case bool:
		return "booleano"
	case float64:
		return "número"
	case string:
		return "texto"
	case []any:
		return "lista"
	case map[string]any:
		return "objeto"
	}
	return "desconhecido"
}
