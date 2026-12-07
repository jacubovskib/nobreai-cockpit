// Package pathx compara caminhos com limite de diretório nos separadores do
// sistema (no Windows, "\" e "/" valem o mesmo).
package pathx

import (
	"path/filepath"
	"strings"
)

// Rel devolve path relativo a base, com "/", se path fica estritamente abaixo
// de base. base vazia não contém nada.
func Rel(base, path string) (string, bool) {
	if base == "" {
		return "", false
	}
	b := strings.TrimRight(filepath.ToSlash(base), "/") + "/"
	p := strings.TrimRight(filepath.ToSlash(path), "/")
	if len(p) <= len(b) || !strings.HasPrefix(p, b) {
		return "", false
	}
	return p[len(b):], true
}

// Inside diz se path fica estritamente abaixo de root.
func Inside(root, path string) bool {
	_, ok := Rel(root, path)
	return ok
}

// Within diz se path é root ou fica abaixo dele.
func Within(root, path string) bool {
	if root == "" {
		return false
	}
	return Trim(root) == Trim(path) || Inside(root, path)
}

// Trim tira o separador final, sem esvaziar a raiz ("/" ou `C:\`).
func Trim(p string) string {
	t := strings.TrimRight(p, "/"+string(filepath.Separator))
	if t == "" || t == filepath.VolumeName(p) {
		return p
	}
	return t
}

// Prefix é root com um separador final do sistema, para comparar por prefixo
// (por exemplo no SQL) caminhos gravados no formato nativo.
func Prefix(root string) string {
	return strings.TrimRight(root, "/"+string(filepath.Separator)) + string(filepath.Separator)
}
