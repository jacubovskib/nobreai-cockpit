// Package gitinfo consulta o estado do git de um diretório.
package gitinfo

import (
	"fmt"
	"os/exec"
	"regexp"
	"strings"
)

var hexSHA = regexp.MustCompile(`^[0-9a-fA-F]{4,64}$`)

// GitInfo consulta e altera o estado do git de um diretório. As consultas
// devolvem "" (ou false) quando o diretório não é um repositório.
type GitInfo interface {
	Branch(dir string) string
	Head(dir string) string
	DiffStat(dir, since string) string
	Clean(dir string) bool
	Checkout(dir, branch string) error
}

// Exec implementa GitInfo executando o binário git.
type Exec struct{}

var _ GitInfo = Exec{}

// noFsmonitor vai em todo git que o Cockpit roda: o core.fsmonitor do
// repositório é um programa que o git executa ao ler o índice (diff, status),
// e o repositório pode ter sido preparado por um agente dentro da área
// restrita dele. Com isto o daemon nunca executa esse programa.
var noFsmonitor = []string{"-c", "core.fsmonitor=false"}

// gitArgs monta os argumentos de um git seguro: noFsmonitor, opções globais
// extras, -C <dir> e o comando.
func gitArgs(dir string, global []string, args ...string) []string {
	full := append([]string{}, noFsmonitor...)
	full = append(full, global...)
	full = append(full, "-C", dir)
	return append(full, args...)
}

func git(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", gitArgs(dir, nil, args...)...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

// Branch devolve o branch atual (só leitura: roda a cada comando do agente).
func (Exec) Branch(dir string) string {
	out, _ := gitRO(dir, "rev-parse", "--abbrev-ref", "HEAD")
	return strings.TrimSpace(out)
}

// Head devolve o hash do commit atual.
func (Exec) Head(dir string) string {
	out, _ := gitRO(dir, "rev-parse", "HEAD")
	return strings.TrimSpace(out)
}

// DiffStat resume as mudanças da árvore de trabalho desde o commit since
// (HEAD se vazio). since precisa ser um hash hexadecimal; outro valor
// (inclusive opção ou nome de branch) devolve "".
func (Exec) DiffStat(dir, since string) string {
	if since == "" {
		since = "HEAD"
	} else if !hexSHA.MatchString(since) {
		return ""
	}
	out, _ := git(dir, "diff", "--stat", since, "--")
	return out
}

// Clean diz se a árvore de trabalho não tem mudanças (nem arquivos novos).
func (Exec) Clean(dir string) bool {
	out, err := git(dir, "status", "--porcelain")
	return err == nil && out == ""
}

// Checkout troca para o branch. O nome precisa ser um branch válido para o
// git e não pode começar com "-" (seria lido como opção).
func (Exec) Checkout(dir, branch string) error {
	if branch == "" || strings.HasPrefix(branch, "-") || strings.HasPrefix(branch, "@") {
		return fmt.Errorf("nome de branch inválido: %q", branch)
	}
	if _, err := git(dir, "check-ref-format", "--branch", branch); err != nil {
		return fmt.Errorf("nome de branch inválido: %q", branch)
	}
	_, err := git(dir, "checkout", "-q", branch, "--")
	return err
}
