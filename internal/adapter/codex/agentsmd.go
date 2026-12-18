package codex

import (
	"bytes"
	_ "embed"
	"errors"
	"os"
	"strings"
)

// instructionsContent são as instruções do nobre para o Codex, gravadas
// entre os marcadores no AGENTS.md global.
//
//go:embed instructions.md
var instructionsContent string

// instructionsBlock é o bloco do Cockpit inteiro, marcadores inclusive.
func instructionsBlock() string { return markStart + "\n" + instructionsContent + markEnd + "\n" }

var errBrokenBlock = errors.New("o bloco do Cockpit tem o marcador de início sem o de fim; nada foi alterado")

// activeAgentsFile é o arquivo global de instruções que o Codex lê:
// AGENTS.override.md se existe e não é vazio (só espaços conta como vazio),
// senão AGENTS.md.
func activeAgentsFile(p Paths) (string, error) {
	b, err := os.ReadFile(p.AgentsOverride)
	switch {
	case err == nil && len(bytes.TrimSpace(b)) > 0:
		return p.AgentsOverride, nil
	case err == nil || errors.Is(err, os.ErrNotExist):
		return p.AgentsFile, nil
	default:
		return "", err
	}
}

// blockEnd é o fim do bloco que começa em i (o marcador de fim e a quebra de
// linha seguinte); -1 = sem marcador de fim.
func blockEnd(s string, i int) int {
	j := strings.Index(s[i:], markEnd)
	if j < 0 {
		return -1
	}
	end := i + j + len(markEnd)
	if strings.HasPrefix(s[end:], "\r\n") {
		end += 2
	} else if strings.HasPrefix(s[end:], "\n") {
		end++
	}
	return end
}

// stripBlocks tira todos os blocos do Cockpit de s; pos é onde estava o
// primeiro (-1 = nenhum). Início sem fim é erro: nunca corta até o fim do
// arquivo.
func stripBlocks(s string) (string, int, error) {
	pos := -1
	for {
		i := strings.Index(s, markStart)
		if i < 0 {
			return s, pos, nil
		}
		end := blockEnd(s, i)
		if end < 0 {
			return "", -1, errBrokenBlock
		}
		s = s[:i] + s[end:]
		if pos < 0 {
			pos = i
		}
	}
}

// currentBlock devolve o primeiro bloco do Cockpit em s, marcadores inclusive.
func currentBlock(s string) (string, bool, error) {
	i := strings.Index(s, markStart)
	if i < 0 {
		return "", false, nil
	}
	end := blockEnd(s, i)
	if end < 0 {
		return "", false, errBrokenBlock
	}
	return s[i:end], true, nil
}

// withBlock põe o bloco atual em s: no lugar do antigo, se havia, ou no fim,
// separado do texto do usuário por uma linha em branco.
func withBlock(s string) (string, error) {
	stripped, pos, err := stripBlocks(s)
	if err != nil {
		return "", err
	}
	if pos >= 0 {
		return stripped[:pos] + instructionsBlock() + stripped[pos:], nil
	}
	if stripped == "" {
		return instructionsBlock(), nil
	}
	if !strings.HasSuffix(stripped, "\n") {
		stripped += "\n"
	}
	return stripped + "\n" + instructionsBlock(), nil
}

// withoutBlock tira os blocos do Cockpit de s e, se o bloco estava no fim, a
// linha em branco que withBlock pôs antes dele.
func withoutBlock(s string) (string, bool, error) {
	stripped, pos, err := stripBlocks(s)
	if err != nil || pos < 0 {
		return s, false, err
	}
	if pos == len(stripped) && strings.HasSuffix(stripped, "\n\n") {
		stripped = stripped[:len(stripped)-1]
	}
	return stripped, true, nil
}
