package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/nobretech/nobreai-cockpit/internal/client"
)

const trelloUso = "uso: nobre trello status [--projeto <id|nome>] | nobre trello map [--projeto <id|nome>] [--lista <nome> --coluna <coluna|-> [--principal]] [--membro <usuário> --responsavel \"<nome>\"]"

const trelloSemVinculo = "Este projeto ainda não está ligado a um quadro do Trello. Ligue pela tela, em Configuração."

// trello trata `nobre trello status|map`. Quem fala com o Trello é o nobred; o
// CLI só lê e ajusta o vínculo do projeto.
func (c *cli) trello(args []string) error {
	if len(args) == 0 {
		return usagef(trelloUso)
	}
	switch args[0] {
	case "status":
		return c.trelloStatus(args[1:])
	case "map":
		return c.trelloMap(args[1:])
	}
	return usagef("subcomando desconhecido: nobre trello %s\n%s", args[0], trelloUso)
}

// trelloProject resolve o projeto: --projeto (id ou nome) ou, sem ele, o do
// card da sessão.
func (c *cli) trelloProject(ref string) (int64, error) {
	if ref != "" {
		p, err := c.findProjectRef(ref)
		if err != nil {
			return 0, err
		}
		return p.ID, nil
	}
	st, err := c.client().Status(ctx())
	if err != nil {
		return 0, err
	}
	if st.Card == nil {
		return 0, usagef("Esta sessão não tem card: informe --projeto <id|nome>.")
	}
	return st.Card.ProjectID, nil
}

func (c *cli) trelloStatus(args []string) error {
	fs := flag.NewFlagSet("trello status", flag.ContinueOnError)
	proj := fs.String("projeto", "", "projeto (id ou nome)")
	pos, err := c.parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 0 {
		return usagef(trelloUso)
	}
	id, err := c.trelloProject(*proj)
	if err != nil {
		return err
	}
	st, err := c.client().TrelloState(ctx(), id)
	if err != nil {
		return err
	}
	if !st.Connected || st.Board == nil {
		fmt.Fprintln(c.out, trelloSemVinculo)
		return nil
	}
	mapped, pending := 0, 0
	for _, l := range st.Lists {
		switch {
		case l.Closed:
		case l.Column == nil:
			pending++
		default:
			mapped++
		}
	}
	pl := "pendentes"
	if pending == 1 {
		pl = "pendente"
	}
	ml := "mapeadas"
	if mapped == 1 {
		ml = "mapeada"
	}
	fmt.Fprintf(c.out, "Quadro: %s · conta %d\n", st.Board.BoardName, st.Board.AccountID)
	fmt.Fprintf(c.out, "Listas: %d %s, %d %s · %d cards ligados\n", mapped, ml, pending, pl, st.Linked)
	fmt.Fprintf(c.out, "Envio: %s · Ensaio: %s\n", ligado(st.Board.SendEnabled), ligado(st.Board.DryRun))
	return nil
}

func ligado(b bool) string {
	if b {
		return "ligado"
	}
	return "desligado"
}

func (c *cli) trelloMap(args []string) error {
	fs := flag.NewFlagSet("trello map", flag.ContinueOnError)
	proj := fs.String("projeto", "", "projeto (id ou nome)")
	lista := fs.String("lista", "", "nome da lista do Trello")
	coluna := fs.String("coluna", "", "coluna do Cockpit ou - para deixar a lista pendente")
	principal := fs.Bool("principal", false, "torna a lista a principal da coluna")
	membro := fs.String("membro", "", "usuário do Trello")
	resp := fs.String("responsavel", "", "responsável no Cockpit (- para limpar)")
	pos, err := c.parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 0 {
		return usagef(trelloUso)
	}
	setList := *lista != "" || *coluna != "" || *principal
	setMember := *membro != "" || *resp != ""
	if setList && (*lista == "" || *coluna == "") {
		return usagef("informe --lista e --coluna juntas.\n%s", trelloUso)
	}
	if setMember && (*membro == "" || *resp == "") {
		return usagef("informe --membro e --responsavel juntos.\n%s", trelloUso)
	}
	id, err := c.trelloProject(*proj)
	if err != nil {
		return err
	}
	cl := c.client()
	st, err := cl.TrelloState(ctx(), id)
	if err != nil {
		return err
	}
	if !st.Connected || st.Board == nil {
		if setList || setMember {
			return fmt.Errorf("%s", trelloSemVinculo)
		}
		fmt.Fprintln(c.out, trelloSemVinculo)
		return nil
	}
	if setList || setMember {
		body := trelloBody(st)
		if setList {
			if err := trelloSetList(&st, &body, *lista, *coluna, *principal); err != nil {
				return err
			}
		}
		if setMember {
			if err := trelloSetMember(&st, &body, *membro, *resp); err != nil {
				return err
			}
		}
		if st, err = cl.TrelloSaveMap(ctx(), id, body); err != nil {
			return err
		}
	}
	c.trelloTables(st)
	return nil
}

// trelloBody monta o corpo do PUT .../map com o mapa inteiro como está: o
// servidor troca tudo de uma vez, então o que não muda tem de ir junto.
func trelloBody(st client.TrelloState) client.TrelloMapBody {
	b := client.TrelloMapBody{Conflict: map[string]json.RawMessage{}}
	for _, l := range st.Lists {
		b.Lists = append(b.Lists, client.TrelloMapList{ListID: l.ListID, Column: l.Column, Primary: l.Primary})
	}
	for _, m := range st.Members {
		b.Members = append(b.Members, client.TrelloMapMember{MemberID: m.MemberID, Assignee: m.Assignee})
	}
	bd := st.Board
	for k, v := range map[string]json.RawMessage{"default": bd.Conflict, "column": bd.ConflictColumn,
		"text": bd.ConflictText, "people": bd.ConflictPeople} {
		if len(v) > 0 {
			b.Conflict[k] = v
		}
	}
	return b
}

func trelloSetList(st *client.TrelloState, body *client.TrelloMapBody, nome, coluna string, principal bool) error {
	idx := -1
	for i, l := range st.Lists {
		if !l.Closed && (strings.EqualFold(l.Name, nome) || l.ListID == nome) {
			if idx >= 0 {
				return fmt.Errorf("mais de uma lista chamada %q no quadro; use o id da lista", nome)
			}
			idx = i
		}
	}
	if idx < 0 {
		return fmt.Errorf("lista %q não encontrada no quadro (veja nobre trello map)", nome)
	}
	if coluna == "-" {
		body.Lists[idx].Column = nil
		body.Lists[idx].Primary = false
		return nil
	}
	// O "principal" vale só para a coluna pedida: sem --principal, a lista
	// deixa de ser principal (inclusive ao manter a coluna).
	body.Lists[idx].Column = &coluna
	body.Lists[idx].Primary = principal
	return nil
}

func trelloSetMember(st *client.TrelloState, body *client.TrelloMapBody, usuario, resp string) error {
	usuario = strings.TrimPrefix(usuario, "@")
	for i, m := range st.Members {
		if strings.EqualFold(m.Username, usuario) || m.MemberID == usuario {
			if resp == "-" {
				resp = ""
			}
			body.Members[i].Assignee = resp
			return nil
		}
	}
	return fmt.Errorf("membro %q não encontrado no quadro (veja nobre trello map)", usuario)
}

// trelloTables imprime as listas abertas e os membros do quadro.
func (c *cli) trelloTables(st client.TrelloState) {
	tw := tabwriter.NewWriter(c.out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "LISTA\tCOLUNA\tPRINCIPAL")
	for _, l := range st.Lists {
		if l.Closed {
			continue
		}
		col, pri := "pendente", ""
		if l.Column != nil {
			col = *l.Column
		}
		if l.Primary {
			pri = "sim"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\n", l.Name, col, pri)
	}
	tw.Flush()
	fmt.Fprintln(c.out)
	tw = tabwriter.NewWriter(c.out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "USUÁRIO\tNOME\tRESPONSÁVEL")
	for _, m := range st.Members {
		as := m.Assignee
		if as == "" {
			as = "-"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\n", m.Username, m.FullName, as)
	}
	tw.Flush()
}
