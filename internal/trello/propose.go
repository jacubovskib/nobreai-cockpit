package trello

import (
	"strings"
	"unicode"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

// semAcento troca as letras acentuadas do português (e vizinhas) pela base.
var semAcento = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a",
	"é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i",
	"ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u",
	"ç", "c", "ñ", "n",
)

// normalizar põe em minúsculas, tira acentos e corta o que não é letra nem
// número nas pontas (pontuação, emojis, espaços); espaços repetidos viram um.
func normalizar(s string) string {
	s = semAcento.Replace(strings.ToLower(s))
	s = strings.TrimFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	return strings.Join(strings.Fields(s), " ")
}

// tabelaColunas mapeia o nome normalizado da lista para a coluna do Cockpit.
var tabelaColunas = map[string]domain.Column{
	"backlog": domain.Backlog, "a fazer": domain.Backlog, "to do": domain.Backlog,
	"todo": domain.Backlog, "ideias": domain.Backlog, "icebox": domain.Backlog,

	"doing": domain.EmAndamento, "fazendo": domain.EmAndamento, "em andamento": domain.EmAndamento,
	"in progress": domain.EmAndamento, "wip": domain.EmAndamento, "desenvolvimento": domain.EmAndamento,

	"pausado": domain.Pausado, "bloqueado": domain.Pausado, "blocked": domain.Pausado,
	"on hold": domain.Pausado, "aguardando": domain.Pausado, "waiting": domain.Pausado,

	"review": domain.Revisao, "revisao": domain.Revisao, "em revisao": domain.Revisao,
	"in review": domain.Revisao, "testing": domain.Revisao, "teste": domain.Revisao,
	"qa": domain.Revisao, "homologacao": domain.Revisao,

	"done": domain.Concluido, "feito": domain.Concluido, "concluido": domain.Concluido,
	"pronto": domain.Concluido, "finalizado": domain.Concluido, "complete": domain.Concluido,
	"completed": domain.Concluido,
}

// ProposeColumn sugere a coluna do Cockpit para o nome de uma lista do Trello.
// Nome fora da tabela devolve false (a lista fica pendente).
func ProposeColumn(listName string) (domain.Column, bool) {
	c, ok := tabelaColunas[normalizar(listName)]
	return c, ok
}

// ProposeLists preenche Column pela tabela (listas fechadas ficam pendentes) e
// marca como principal a primeira lista, na ordem do quadro, de cada coluna.
// Devolve uma cópia; a entrada não é alterada.
func ProposeLists(lists []domain.TrelloList) []domain.TrelloList {
	out := make([]domain.TrelloList, len(lists))
	vistas := map[domain.Column]bool{}
	for i, l := range lists {
		l.Column, l.Primary = nil, false
		if !l.Closed {
			if c, ok := ProposeColumn(l.Name); ok {
				l.Column = &c
				if !vistas[c] {
					vistas[c] = true
					l.Primary = true
				}
			}
		}
		out[i] = l
	}
	return out
}

// ProposeMembers casa o Assignee de cada membro quando o nome completo ou o
// usuário, normalizados, são iguais a um responsável já usado nos cards. Sem
// casamento, Assignee fica vazio. Devolve uma cópia.
func ProposeMembers(members []domain.TrelloMember, assignees []string) []domain.TrelloMember {
	out := make([]domain.TrelloMember, len(members))
	for i, m := range members {
		m.Assignee = ""
		nome, user := normalizar(m.FullName), normalizar(m.Username)
		for _, a := range assignees {
			n := normalizar(a)
			if n != "" && (n == nome || n == user) {
				m.Assignee = a
				break
			}
		}
		out[i] = m
	}
	return out
}
