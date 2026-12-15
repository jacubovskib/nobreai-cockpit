package trello

import (
	"regexp"
	"strings"
)

// rodape reconhece a última linha "— NAC-<n>" que o Cockpit acrescenta.
var rodape = regexp.MustCompile(`^[—–-]\s*NAC-\d+$`)

// ParseDescription lê os blocos **Objetivo** e **Pronto quando** da descrição
// de um cartão (títulos sem diferenciar maiúsculas) e tira a última linha de
// rodapé "— NAC-<n>". Sem nenhum bloco, o texto todo vira o objetivo; o texto antes do primeiro
// bloco é somado ao início do objetivo.
func ParseDescription(desc string) (goal, doneWhen string) {
	linhas := strings.Split(strings.ReplaceAll(desc, "\r\n", "\n"), "\n")
	for len(linhas) > 0 && strings.TrimSpace(linhas[len(linhas)-1]) == "" {
		linhas = linhas[:len(linhas)-1]
	}
	if n := len(linhas); n > 0 && rodape.MatchString(strings.TrimSpace(linhas[n-1])) {
		linhas = linhas[:n-1]
	}

	blocos := map[string][]string{}
	atual, achou := "", false
	var preambulo []string
	for _, l := range linhas {
		if t := titulo(l); t != "" {
			atual, achou = t, true
			continue
		}
		if achou {
			blocos[atual] = append(blocos[atual], l)
		} else {
			preambulo = append(preambulo, l)
		}
	}
	if !achou {
		return strings.TrimSpace(strings.Join(linhas, "\n")), ""
	}
	goal = strings.TrimSpace(strings.Join(blocos["objetivo"], "\n"))
	// O texto antes do primeiro título não se perde: entra no início do objetivo.
	if pre := strings.TrimSpace(strings.Join(preambulo, "\n")); pre != "" {
		if goal == "" {
			goal = pre
		} else {
			goal = pre + "\n\n" + goal
		}
	}
	return goal, strings.TrimSpace(strings.Join(blocos["pronto quando"], "\n"))
}

// titulo devolve "objetivo" ou "pronto quando" se a linha for um título de
// bloco (**Título** ou **Título:**), senão "".
func titulo(linha string) string {
	t := strings.ToLower(strings.TrimSpace(linha))
	t = strings.TrimSuffix(t, ":")
	if !strings.HasPrefix(t, "**") || !strings.HasSuffix(t, "**") || len(t) < 4 {
		return ""
	}
	t = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(t, "**"), "**"))
	t = strings.TrimSpace(strings.TrimSuffix(t, ":"))
	if t == "objetivo" || t == "pronto quando" {
		return t
	}
	return ""
}
