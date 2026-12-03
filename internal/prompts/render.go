// Package prompts renderiza prompts salvos com variáveis {{ nome }}.
package prompts

import (
	"regexp"
	"strconv"
	"strings"
)

// Vars mapeia o nome da variável ao valor.
type Vars map[string]string

// KnownVars são as variáveis aceitas em prompts salvos.
var KnownVars = []string{
	"card.id", "card.titulo", "card.onde_parei", "card.pacote", "card.arquivos",
	"card.como_testar", "git.branch", "handoff.faltando",
}

// UnknownVarsError lista as variáveis desconhecidas, na ordem da primeira aparição.
type UnknownVarsError struct{ Names []string }

func (e *UnknownVarsError) Error() string {
	return "variáveis desconhecidas: " + strings.Join(e.Names, ", ")
}

var (
	placeholder = regexp.MustCompile(`\{\{([^{}]*)\}\}`)
	validName   = regexp.MustCompile(`^[a-z_]+(\.[a-z_]+)*$`)
	// blockVar é a referência a um bloco do Second Brain, {{bloco.N}}: nome
	// válido e conhecido à parte de validName (que segue sem dígito) e da
	// lista fechada. É o mesmo padrão do isKnownVar da web.
	blockVar = regexp.MustCompile(`^bloco\.([0-9]+)$`)
	known    = func() map[string]bool {
		m := map[string]bool{}
		for _, n := range KnownVars {
			m[n] = true
		}
		return m
	}()
)

// blockKey é a chave de {{bloco.N}} nas Vars: "bloco." mais o número sem
// zeros à esquerda ("bloco.012" e "bloco.12" são o mesmo bloco). ok é false
// quando name não é uma referência a bloco.
func blockKey(name string) (key string, ok bool) {
	m := blockVar.FindStringSubmatch(name)
	if m == nil {
		return "", false
	}
	n := strings.TrimLeft(m[1], "0")
	if n == "" {
		n = "0"
	}
	return "bloco." + n, true
}

// varKey é a chave nas Vars do nome do placeholder; ok é false quando o
// nome não é válido (o placeholder fica intacto).
func varKey(name string) (string, bool) {
	if key, ok := blockKey(name); ok {
		return key, true
	}
	return name, validName.MatchString(name)
}

// BlockNames são as chaves das referências {{bloco.N}} do corpo, na forma
// "bloco.<N sem zeros à esquerda>", sem repetir e na ordem da primeira
// aparição. Entra também um N que não cabe em int64 (que BlockRefs deixa de
// fora): quem monta as variáveis responde por ele.
func BlockNames(body string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range placeholder.FindAllStringSubmatch(body, -1) {
		if key, ok := blockKey(strings.TrimSpace(m[1])); ok && !seen[key] {
			seen[key] = true
			out = append(out, key)
		}
	}
	return out
}

// BlockRefs são os ids dos blocos citados por {{bloco.N}} no corpo, sem
// repetir e na ordem da primeira aparição. Um N que não cabe em int64 fica
// de fora (nenhum bloco tem esse id).
func BlockRefs(body string) []int64 {
	var out []int64
	for _, key := range BlockNames(body) {
		if id, err := strconv.ParseInt(strings.TrimPrefix(key, "bloco."), 10, 64); err == nil {
			out = append(out, id)
		}
	}
	return out
}

// Render substitui {{ nome }} (espaços opcionais) pelos valores de v. Chaves
// cujo conteúdo não é um nome válido ficam intactas. {{bloco.N}} é sempre
// conhecido e lê v na chave de blockKey. Se algum nome válido não é
// conhecido, devolve *UnknownVarsError sem renderizar parcialmente.
func Render(body string, v Vars) (string, error) {
	var unknown []string
	seen := map[string]bool{}
	for _, m := range placeholder.FindAllStringSubmatch(body, -1) {
		name := strings.TrimSpace(m[1])
		if _, isBlock := blockKey(name); isBlock {
			continue
		}
		if validName.MatchString(name) && !known[name] && !seen[name] {
			seen[name] = true
			unknown = append(unknown, name)
		}
	}
	if len(unknown) > 0 {
		return "", &UnknownVarsError{Names: unknown}
	}
	out := placeholder.ReplaceAllStringFunc(body, func(s string) string {
		key, ok := varKey(strings.TrimSpace(s[2 : len(s)-2]))
		if !ok {
			return s
		}
		return v[key]
	})
	return out, nil
}
