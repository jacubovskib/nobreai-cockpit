// Package testpath adapta caminhos de fixture escritos no formato Unix para o
// sistema onde os testes rodam. Só os testes importam este pacote.
package testpath

import (
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
)

// Abs devolve "/w/api" como está no Unix e como `C:\w\api` no Windows, onde um
// caminho sem letra de unidade não é absoluto. Caminho relativo só troca os
// separadores.
func Abs(p string) string {
	if runtime.GOOS != "windows" {
		return p
	}
	if strings.HasPrefix(p, "/") {
		return "C:" + filepath.FromSlash(p)
	}
	return filepath.FromSlash(p)
}

// Esc escapa s para entrar dentro de uma string JSON já entre aspas (um
// caminho do Windows tem "\").
func Esc(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return string(b[1 : len(b)-1])
}
