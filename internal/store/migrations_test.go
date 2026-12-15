package store

import (
	"strings"
	"testing"
)

// Dois arquivos de migração com o mesmo número indicam branches que
// numeraram a mesma migração; o merge precisa falhar alto, não em silêncio.
func TestMigracoesSemNumeroRepetido(t *testing.T) {
	entries, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	vistos := map[string]string{}
	for _, e := range entries {
		nome := e.Name()
		numero, _, ok := strings.Cut(nome, "_")
		if !ok {
			t.Errorf("migração sem prefixo numérico: %s", nome)
			continue
		}
		if outro, dup := vistos[numero]; dup {
			t.Errorf("migrações com o mesmo número %s: %s e %s; renumere a que entrou depois", numero, outro, nome)
		}
		vistos[numero] = nome
	}
}
