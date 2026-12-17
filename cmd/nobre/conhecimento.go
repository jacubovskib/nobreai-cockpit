package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/term"
)

// conhecimento trata `nobre conhecimento|brain login|logout|status|atualizar|capture|briefing`.
func (c *cli) conhecimento(args []string) error {
	if len(args) == 0 {
		return usagef("uso: nobre conhecimento login | logout | status | atualizar | capture <arquivo> | briefing")
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "capture":
		if len(rest) != 1 {
			return usagef("uso: nobre conhecimento capture <arquivo>")
		}
		return c.conhecimentoCapture(rest[0])
	case "briefing":
		if len(rest) > 0 {
			return usagef("uso: nobre conhecimento briefing (sem argumentos)")
		}
		return c.conhecimentoBriefing()
	}
	if len(rest) > 0 {
		return usagef("uso: nobre conhecimento %s (sem argumentos)", sub)
	}
	switch sub {
	case "login":
		return c.conhecimentoLogin()
	case "logout":
		if err := c.client().KnowledgeLogout(ctx()); err != nil {
			return err
		}
		fmt.Fprintln(c.out, "Credencial do Confluence apagada; a curadoria fica.")
		return nil
	case "status":
		return c.conhecimentoStatus()
	case "atualizar":
		if _, err := c.client().KnowledgeSweep(ctx()); err != nil {
			return err
		}
		fmt.Fprintln(c.out, "Atualizando a curadoria; acompanhe com nobre conhecimento status.")
		return nil
	}
	return usagef("subcomando desconhecido: nobre conhecimento %s", sub)
}

func (c *cli) conhecimentoCapture(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("ler %s: %w", path, err)
	}
	doc, err := c.client().KnowledgeImportFile(ctx(), filepath.Base(path), data, nil)
	if err != nil {
		return err
	}
	fmt.Fprintf(c.out, "Capturado no Inbox (#%d · %s): %s (%d blocos)\n", doc.ID, doc.DocKind, doc.Title, doc.Blocks)
	return nil
}

func (c *cli) conhecimentoBriefing() error {
	b, err := c.client().KnowledgeBriefing(ctx(), nil)
	if err != nil {
		return err
	}
	fmt.Fprintln(c.out, b.Markdown)
	return nil
}

// stdinTerminal devolve o descritor do stdin quando ele é um terminal.
func (c *cli) stdinTerminal() (int, bool) {
	f, ok := c.in.(*os.File)
	if !ok || !term.IsTerminal(int(f.Fd())) {
		return 0, false
	}
	return int(f.Fd()), true
}

// conhecimentoLogin pergunta o site, o e-mail e o token. No terminal, o
// token é lido sem eco; fora dele (script), vêm três linhas do stdin, sem
// perguntas na saída. O token nunca é impresso.
func (c *cli) conhecimentoLogin() error {
	fd, tty := c.stdinTerminal()
	br := bufio.NewReader(c.in)
	ask := func(q string) (string, error) {
		if tty {
			fmt.Fprint(c.out, q)
		}
		line, err := br.ReadString('\n')
		if err != nil && err != io.EOF {
			return "", err
		}
		return strings.TrimSpace(line), nil
	}
	site, err := ask("Site do Confluence (ex.: exemplo.atlassian.net): ")
	if err != nil {
		return err
	}
	email, err := ask("E-mail da conta Atlassian: ")
	if err != nil {
		return err
	}
	var token string
	if tty {
		fmt.Fprint(c.out, "API token (não aparece ao digitar): ")
		raw, err := term.ReadPassword(fd)
		fmt.Fprintln(c.out)
		if err != nil {
			return fmt.Errorf("lendo o token: %w", err)
		}
		token = strings.TrimSpace(string(raw))
	} else if token, err = ask(""); err != nil {
		return err
	}
	switch {
	case site == "":
		return usagef("informe o site do Confluence")
	case email == "":
		return usagef("informe o e-mail da conta Atlassian")
	case token == "":
		return usagef("informe o API token (crie em id.atlassian.com, Segurança, Tokens de API)")
	}
	r, err := c.client().KnowledgeLogin(ctx(), site, email, token)
	if err != nil {
		return err
	}
	fmt.Fprintf(c.out, "Conectado a %s como %s.\n", r.Site, r.Account)
	return nil
}

// knowledgeStates são os estados da conexão como a tela os escreve.
var knowledgeStates = map[string]string{
	"ok":             "ok",
	"token_recusado": "token recusado",
	"sem_conexao":    "sem conexão",
	"sem_credencial": "sem credencial",
}

// sweepStates são os fins de atualização que não deram certo, como a tela os
// escreve.
var sweepStates = map[string]string{
	"parcial":        "parcial",
	"erro":           "erro",
	"sem_conexao":    "sem conexão",
	"sem_credencial": "sem credencial",
}

// conhecimentoStatus imprime uma linha:
// "Confluence · <site> · <conta> · <estado> · atualizado às HH:MM · N páginas".
// Se a última atualização não terminou ok, no lugar de "atualizado às" vem
// "atualização das HH:MM: <como terminou>".
func (c *cli) conhecimentoStatus() error {
	st, err := c.client().KnowledgeStatus(ctx())
	if err != nil {
		return err
	}
	parts := []string{"Confluence"}
	for _, p := range []string{st.Connection.Site, st.Connection.Account} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	state := knowledgeStates[st.Connection.State]
	if state == "" {
		state = st.Connection.State
	}
	parts = append(parts, state)
	switch sw := st.LastSweep; {
	case sw == nil:
		parts = append(parts, "nunca atualizado")
	case sw.Status == "rodando" || sw.FinishedAt == nil:
		parts = append(parts, "atualizando agora")
	case sw.Status == "ok":
		parts = append(parts, "atualizado às "+sw.FinishedAt.Local().Format("15:04"))
	default:
		// A última não terminou bem: diz como, em vez de "atualizado".
		how := sweepStates[sw.Status]
		if how == "" {
			how = sw.Status
		}
		parts = append(parts, "atualização das "+sw.FinishedAt.Local().Format("15:04")+": "+how)
	}
	pages := strconv.Itoa(st.Pages) + " páginas"
	if st.Pages == 1 {
		pages = "1 página"
	}
	parts = append(parts, pages)
	fmt.Fprintln(c.out, strings.Join(parts, " · "))
	return nil
}
