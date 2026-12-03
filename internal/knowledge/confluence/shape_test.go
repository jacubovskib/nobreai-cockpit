package confluence

import (
	"reflect"
	"strings"
	"testing"
)

func TestShapeDiff(t *testing.T) {
	want := `{
		"id": "12",
		"title": "Guia",
		"version": {"number": 2, "createdAt": "2026-11-20T10:00:00.000Z"},
		"displayName": "Pessoa Exemplo",
		"results": [
			{"id": "12", "space": {"key": "ENG"}},
			{"id": "13", "space": {"key": "ENG"}}
		]
	}`
	cases := []struct {
		name  string
		got   string
		paths []string
		want  []string
	}{
		{
			name: "mesma forma com outros valores e campos a mais",
			got: `{"id": "99", "title": "Outro", "extra": true,
				"version": {"number": 7, "createdAt": "2025-01-01T00:00:00.000Z", "message": ""},
				"displayName": "Outra Pessoa",
				"results": [{"id": "1", "space": {"key": "OPS", "name": "Ops"}}]}`,
			paths: []string{"id", "title", "version.number", "version.createdAt", "displayName", "results[].id", "results[].space.key"},
			want:  nil,
		},
		{
			name:  "tipo trocado",
			got:   `{"version": {"number": "2"}}`,
			paths: []string{"version.number"},
			want:  []string{"diferente: version.number (número ≠ texto)"},
		},
		{
			name:  "campo que falta",
			got:   `{"id": "12"}`,
			paths: []string{"id", "title"},
			want:  []string{"ausente: title"},
		},
		{
			name:  "objeto do meio que falta dá o caminho inteiro",
			got:   `{"id": "12"}`,
			paths: []string{"version.number"},
			want:  []string{"ausente: version.number"},
		},
		{
			name:  "nulo no lugar de texto",
			got:   `{"displayName": null}`,
			paths: []string{"displayName"},
			want:  []string{"diferente: displayName (texto ≠ nulo)"},
		},
		{
			name:  "objeto do meio com outro tipo",
			got:   `{"version": 3}`,
			paths: []string{"version.number"},
			want:  []string{"diferente: version (objeto ≠ número)"},
		},
		{
			name:  "um elemento da lista sem o campo aparece uma vez só",
			got:   `{"results": [{"id": "1", "space": {"key": "A"}}, {"id": "2", "space": {}}, {"id": "3"}]}`,
			paths: []string{"results[].id", "results[].space.key"},
			want:  []string{"ausente: results[].space.key"},
		},
		{
			name:  "lista vazia não confirma nada",
			got:   `{"results": []}`,
			paths: []string{"results[].id"},
			want:  []string{"ausente: results[].id"},
		},
		{
			name:  "lista com outro tipo",
			got:   `{"results": {"id": "1"}}`,
			paths: []string{"results[].id"},
			want:  []string{"diferente: results[] (lista ≠ objeto)"},
		},
		{
			name:  "caminho que não está no esperado é erro de quem chama",
			got:   `{"id": "12"}`,
			paths: []string{"id", "titulo"},
			want:  []string{"fora do esperado: titulo"},
		},
		{
			name:  "resposta que não é JSON",
			got:   `<html>login</html>`,
			paths: []string{"id"},
			want:  []string{"resposta não é JSON"},
		},
		{
			name:  "várias diferenças na ordem dos caminhos",
			got:   `{"id": 12, "version": {"number": 2}}`,
			paths: []string{"title", "id", "version.createdAt"},
			want:  []string{"ausente: title", "diferente: id (texto ≠ número)", "ausente: version.createdAt"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ShapeDiff([]byte(want), []byte(c.got), c.paths)
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("ShapeDiff:\n got  %q\n want %q", got, c.want)
			}
		})
	}
}

func TestShapeDiffNeverPrintsValues(t *testing.T) {
	want := `{"title": "Guia", "n": 1}`
	got := `{"title": 12345, "n": "segredo-do-corpo"}`
	for _, line := range ShapeDiff([]byte(want), []byte(got), []string{"title", "n"}) {
		for _, v := range []string{"Guia", "12345", "segredo-do-corpo"} {
			if strings.Contains(line, v) {
				t.Fatalf("a linha %q mostra o valor %q", line, v)
			}
		}
	}
}
