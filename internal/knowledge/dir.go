// Package knowledge é o centro de conhecimento do Cockpit: a base de
// documentos das fontes (Confluence), a curadoria e as perguntas ao agente.
package knowledge

import (
	"os"
	"path/filepath"
)

// Dir é a pasta do conhecimento ao lado do banco em uso (dbPath), não a do
// banco padrão: o --db e o modo de demonstração têm a sua.
func Dir(dbPath string) string {
	return filepath.Join(filepath.Dir(dbPath), "conhecimento")
}

// EnsureDir cria a pasta dir (0700) se ela não existe e devolve o caminho
// absoluto e sem symlinks, o mesmo que o agente manda como cwd nos hooks.
func EnsureDir(dir string) (resolved string, err error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(abs, 0o700); err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}
