package main

import (
	"bufio"
	"flag"
	"fmt"
	"strings"
	"time"
)

// Intervalo e limite da espera do login; variáveis para os testes encurtarem.
var (
	teamPollEvery = 2 * time.Second
	teamPollMax   = 10 * time.Minute
	// teamPollMaxFails são as falhas seguidas de /api/team que abortam a espera.
	teamPollMaxFails = 5
)

// team trata `nobre team login|logout|link|unlink|status`. Só fala com o
// nobred local; quem conversa com o servidor do time é o daemon.
func (c *cli) team(args []string) error {
	if len(args) == 0 {
		return usagef("uso: nobre team login <url> | logout | link [path] [--sim] | unlink [path] | status")
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "login":
		return c.teamLogin(rest)
	case "logout":
		if err := c.client().TeamLogout(ctx()); err != nil {
			return err
		}
		fmt.Fprintln(c.out, "Desconectado.")
		if r, err := c.client().TeamStatus(ctx()); err == nil && r.Status.PendingLogout {
			fmt.Fprintln(c.out, "o servidor do time ainda não confirmou; o Cockpit tenta de novo sozinho.")
		}
		return nil
	case "link":
		return c.teamLink(rest)
	case "unlink":
		return c.teamUnlink(rest)
	case "status":
		return c.teamStatus()
	}
	return usagef("subcomando desconhecido: nobre team %s", sub)
}

func (c *cli) teamLogin(args []string) error {
	pos, err := c.parse(flag.NewFlagSet("team login", flag.ContinueOnError), args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usagef("uso: nobre team login <url>")
	}
	cl := c.client()
	st, err := cl.TeamLogin(ctx(), pos[0])
	if err != nil {
		return err
	}
	fmt.Fprintf(c.out, "Abra %s e confirme o código %s.\n", st.VerifyURL, st.UserCode)
	if c.opener != nil {
		_ = c.opener(st.VerifyURL) // sem navegador, o usuário abre o link impresso
	}
	deadline := time.Now().Add(teamPollMax)
	fails := 0
	for {
		time.Sleep(teamPollEvery)
		r, err := cl.TeamStatus(ctx())
		if err != nil {
			// Falha passageira não derruba a espera; só se persistir.
			if fails++; fails >= teamPollMaxFails || !time.Now().Before(deadline) {
				return err
			}
			continue
		}
		fails = 0
		if l := r.Status.Login; l != nil {
			switch l.State {
			case "vencido":
				return fmt.Errorf("o código venceu; rode de novo")
			case "erro":
				msg := "o login falhou; rode de novo"
				if r.Status.LastError != "" {
					msg = r.Status.LastError
				}
				return fmt.Errorf("%s", msg)
			}
		}
		if r.Status.Connected && (r.Status.Login == nil || r.Status.Login.State == "ok") {
			who := ""
			if m := r.Status.Member; m != nil {
				who = " como " + m.Name
			}
			fmt.Fprintf(c.out, "Conectado%s em %s.\n", who, r.Status.URL)
			return nil
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("o login demorou demais; rode de novo")
		}
	}
}

// askYN pergunta e lê uma linha; vazio vale def.
func askYN(c *cli, br *bufio.Reader, q string, def bool) bool {
	opts := "[s/N]"
	if def {
		opts = "[S/n]"
	}
	fmt.Fprintf(c.out, "%s %s ", q, opts)
	line, _ := br.ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "":
		return def
	case "s", "sim":
		return true
	}
	return false
}

// teamPath resolve o [path] do comando como `project add`: absoluto contra o
// diretório atual e, num worktree ligado, o mesmo lugar no checkout principal.
func (c *cli) teamPath(pos []string) (string, error) {
	if len(pos) > 1 {
		return "", usagef("uso: informe no máximo um caminho")
	}
	arg := ""
	if len(pos) == 1 {
		arg = pos[0]
	}
	path, _, err := c.projectPath(arg)
	return path, err
}

func (c *cli) teamLink(args []string) error {
	fs := flag.NewFlagSet("team link", flag.ContinueOnError)
	sim := fs.Bool("sim", false, "responde sim às perguntas")
	pos, err := c.parse(fs, args)
	if err != nil {
		return err
	}
	path, err := c.teamPath(pos)
	if err != nil {
		return err
	}
	cl := c.client()
	pv, err := cl.TeamLinkPreview(ctx(), path)
	if err != nil {
		return err
	}
	br := bufio.NewReader(c.in)
	if !*sim && !askYN(c, br, fmt.Sprintf("Ligar %s ao projeto do time %s?", pv.ProjectName, pv.TeamProject.Name), false) {
		fmt.Fprintln(c.out, "Nada foi ligado.")
		return nil
	}
	upload := false
	if pv.OpenCards > 0 {
		upload = *sim || askYN(c, br, fmt.Sprintf("Subir os %d cards abertos?", pv.OpenCards), true)
	}
	n, err := cl.TeamLink(ctx(), path, upload)
	if err != nil {
		return err
	}
	fmt.Fprintf(c.out, "Ligado. %d cards na fila.\n", n)
	return nil
}

func (c *cli) teamUnlink(args []string) error {
	pos, err := c.parse(flag.NewFlagSet("team unlink", flag.ContinueOnError), args)
	if err != nil {
		return err
	}
	path, err := c.teamPath(pos)
	if err != nil {
		return err
	}
	if err := c.client().TeamUnlink(ctx(), path); err != nil {
		return err
	}
	fmt.Fprintln(c.out, "Desligado.")
	return nil
}

func (c *cli) teamStatus() error {
	r, err := c.client().TeamStatus(ctx())
	if err != nil {
		return err
	}
	s := r.Status
	if s.URL == "" {
		fmt.Fprintln(c.out, "Sem servidor do time. Rode nobre team login <url>.")
		c.teamPendingLogout(s.PendingLogout)
		return nil
	}
	fmt.Fprintf(c.out, "Servidor: %s\n", s.URL)
	if s.Member != nil {
		fmt.Fprintf(c.out, "Membro: %s <%s>\n", s.Member.Name, s.Member.Email)
	}
	switch {
	case s.Revoked:
		fmt.Fprintln(c.out, "Estado: revogado (rode nobre team login de novo)")
	case s.Connected:
		fmt.Fprintln(c.out, "Estado: conectado")
	default:
		fmt.Fprintln(c.out, "Estado: desconectado")
	}
	if s.LastContact != nil {
		fmt.Fprintf(c.out, "Último contato: %s\n", s.LastContact.Local().Format("02/01/2006 15:04"))
	}
	if s.LastError != "" {
		fmt.Fprintf(c.out, "Último erro: %s\n", s.LastError)
	}
	c.teamPendingLogout(s.PendingLogout)
	fmt.Fprintf(c.out, "Fila: %d pendentes, %d com erro\n", s.Pending, s.Failing)
	if s.Rejected > 0 {
		cards := "cards recusados"
		if s.Rejected == 1 {
			cards = "card recusado"
		}
		fmt.Fprintf(c.out, "%d %s pelo servidor do time: %s\n", s.Rejected, cards, s.RejectedReason)
	}
	if len(r.Links) == 0 {
		fmt.Fprintln(c.out, "Projetos ligados: nenhum")
		return nil
	}
	fmt.Fprintln(c.out, "Projetos ligados:")
	for _, l := range r.Links {
		fmt.Fprintf(c.out, "  %s\n", l.TeamProjectName)
	}
	return nil
}

// teamPendingLogout avisa do logout que ainda não chegou ao servidor do time.
func (c *cli) teamPendingLogout(pending bool) {
	if pending {
		fmt.Fprintln(c.out, "Aviso: logout ainda não chegou ao servidor do time; tentando de novo")
	}
}
