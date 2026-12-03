package knowledge

import (
	"context"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

// Service é o Second Brain visto pela API: o login no Confluence, o estado,
// os espaços e as páginas para escolher, e os itens da base. Tudo o que vai
// ao Confluence passa pelo Shared, o mesmo do Sweeper: um cliente só para o
// daemon, trocado no login e no logout.
//
// Sweeper nil (testes) = os itens novos e o login não pedem varredura.
// Asker nil (testes) = os campos do agente no Status ficam vazios.
type Service struct {
	St                Store
	Shared            *SharedSource
	AllowLoopbackHTTP bool // http://127.0.0.1 ou localhost (NOBRE_CONFLUENCE_INSECURE_LOOPBACK=1)
	Sweeper           *Sweeper
	Asker             *Asker
	Now               func() time.Time
	Logf              func(string, ...any)
}

// ErrLoginRejected: o Confluence recusou o e-mail ou o token no login (401
// na API). Nada foi gravado.
var ErrLoginRejected = errors.New("o Confluence recusou o e-mail ou o token")

// ErrInput é a base dos erros de entrada (400 na API); a mensagem diz o que
// corrigir. Confira com errors.Is.
var ErrInput = errors.New("entrada inválida")

type inputError string

func (e inputError) Error() string        { return string(e) }
func (e inputError) Is(target error) bool { return target == ErrInput }

// credsError é a credencial que existe mas não serve (arquivo aberto ou
// ilegível): conta como sem login (ErrNoCreds), com a mensagem do motivo.
type credsError struct{ err error }

func (e credsError) Error() string        { return e.err.Error() }
func (e credsError) Is(target error) bool { return target == ErrNoCreds }
func (e credsError) Unwrap() error        { return e.err }

// cleanError troca o texto de um erro que viria com o token (segunda trava:
// os erros do cliente já não o levam), mantendo o errors.Is do original.
type cleanError struct {
	msg string
	err error
}

func (e cleanError) Error() string { return e.msg }
func (e cleanError) Unwrap() error { return e.err }

// scrub tira o token, e o Basic dele, da mensagem do erro.
func scrub(err error, cr Creds) error {
	if err == nil || cr.Token == "" {
		return err
	}
	msg := err.Error()
	clean := scrubText(msg, cr)
	if clean == msg {
		return err
	}
	return cleanError{clean, err}
}

// scrubText troca o token, e o Basic dele, por ***.
func scrubText(s string, cr Creds) string {
	if cr.Token == "" || s == "" {
		return s
	}
	basic := base64.StdEncoding.EncodeToString([]byte(cr.Email + ":" + cr.Token))
	return strings.NewReplacer(basic, "***", cr.Token, "***").Replace(s)
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) logf(format string, args ...any) {
	if s.Logf != nil {
		s.Logf(format, args...)
	}
}

// trigger pede uma varredura (scope "" = tudo; senão o id do item). Uma
// falha aqui não desfaz o pedido de quem chamou: o laço confere no horário.
func (s *Service) trigger(scope string) {
	if s.Sweeper == nil {
		return
	}
	if _, err := s.Sweeper.Trigger(scope); err != nil {
		s.logf("conhecimento: pedindo a atualização (%s): %v", scopeName(scope), err)
	}
}

// source é a fonte do login, para o que o usuário pede (espaços, páginas,
// link curto). Sem login, ou com a credencial que não serve, dá ErrNoCreds;
// com o token recusado, ErrAuth sem ir ao Confluence (até um login novo).
func (s *Service) source() (Source, Creds, error) {
	src, cr, err := s.Shared.Get()
	if err != nil {
		if errors.Is(err, ErrNoCreds) {
			return nil, Creds{}, err
		}
		return nil, Creds{}, credsError{err}
	}
	c, err := s.St.GetKnowledgeConnection()
	if err != nil {
		return nil, Creds{}, err
	}
	if c.State == connRefused {
		return nil, Creds{}, ErrAuth
	}
	return src, cr, nil
}

// Login valida o site, o e-mail e o token com uma leitura da conta e só
// então grava confluence.json (0600), cria a fonte do site e põe a conexão
// em ok, o que também tira o token_recusado. Depois pede uma atualização de
// tudo. Site inválido dá ErrInput; e-mail ou token recusado,
// ErrLoginRejected; Confluence fora do ar, um erro com ErrTransient. Nenhum
// erro leva o token.
func (s *Service) Login(ctx context.Context, site, email, token string) (domain.KnowledgeConnection, error) {
	site, err := ValidSite(site, s.AllowLoopbackHTTP)
	if err != nil {
		return domain.KnowledgeConnection{}, inputError(err.Error())
	}
	email, token = strings.TrimSpace(email), strings.TrimSpace(token)
	if email == "" || token == "" {
		return domain.KnowledgeConnection{}, inputError("informe o e-mail e o API token")
	}
	cr := Creds{Site: site, Email: email, Token: token}
	// O cliente da validação vira o do daemon se o login passar.
	src := s.Shared.NewSource(cr)
	acc, err := src.Account(ctx)
	switch {
	case errors.Is(err, ErrAuth):
		return domain.KnowledgeConnection{}, ErrLoginRejected
	case err != nil:
		return domain.KnowledgeConnection{}, scrub(err, cr)
	}
	cr.AccountID, cr.AccountName = acc.ID, acc.Name
	now := s.now()
	conn := domain.KnowledgeConnection{Site: site, Account: acc.Name, State: connOK, Since: &now}
	err = s.Shared.Save(cr, src, func() error {
		if _, err := s.St.EnsureKnowledgeSource(site, now); err != nil {
			return err
		}
		return s.St.PutKnowledgeConnection(conn)
	})
	if err != nil {
		return domain.KnowledgeConnection{}, scrub(err, cr)
	}
	s.trigger("")
	return conn, nil
}

// Logout apaga confluence.json; a conexão fica sem_credencial e a curadoria
// fica. O site é mantido na hora, mas a próxima varredura sem login grava a
// conexão sem site: quem precisa do site depois do logout lê o da fonte
// (KnowledgeSource), como a confirmação de apagar a curadoria.
//
// A varredura rodando e a ida à fonte da pergunta param antes (Sweeper.Halt e
// Asker.Halt): nenhuma leitura sai com o token apagado.
func (s *Service) Logout() error {
	now := s.now()
	return s.halted(HaltLogout, func() error {
		return s.Shared.Delete(func() error {
			cur, err := s.St.GetKnowledgeConnection()
			if err != nil {
				return err
			}
			return s.St.PutKnowledgeConnection(domain.KnowledgeConnection{Site: cur.Site, State: connNoCreds, Since: &now})
		})
	})
}

// Wipe é o "Apagar a curadoria": para a varredura rodando e apaga tudo (o
// login fica), sem que ela grave nada depois.
func (s *Service) Wipe() error {
	return s.halted(HaltWipe, s.St.WipeKnowledge)
}

// halted roda fn com o agendador parado e com a ida à fonte da pergunta em
// andamento parada (sem Sweeper ou sem Asker, sem a parte deles).
func (s *Service) halted(reason string, fn func() error) error {
	run := fn
	if s.Asker != nil {
		run = func() error { return s.Asker.Halt(fn) }
	}
	if s.Sweeper == nil {
		return run()
	}
	return s.Sweeper.Halt(reason, run)
}

// Status é o estado do Second Brain. Agent e AgentBin são quem responderia a
// pergunta agora ("" sem agente), Installed os agentes instalados e KiroAsks
// se o Kiro pode responder. LastSweep é a varredura mais nova (pode estar
// rodando).
type Status struct {
	Agent      string                     `json:"agent"`
	AgentBin   string                     `json:"agent_bin"`
	Installed  []string                   `json:"installed"`
	KiroAsks   bool                       `json:"kiro_asks"`
	Connection domain.KnowledgeConnection `json:"connection"`
	LastSweep  *domain.KnowledgeSweep     `json:"last_sweep"`
	Pages      int                        `json:"pages"`
	ToReview   int                        `json:"to_review"`
}

// Status lê a conexão, a última varredura e as contagens. Sem
// confluence.json (apagado à mão, por exemplo), a conexão aparece
// sem_credencial mesmo que a última gravada diga outra coisa.
//
// Com o arquivo aberto ou ilegível, dá o erro dele (ErrNoCreds, com o motivo
// e o chmod), como as outras rotas: nunca um ok velho.
func (s *Service) Status() (Status, error) {
	out := Status{Installed: []string{}, KiroAsks: KiroAsks}
	if s.Asker != nil {
		out.Agent, out.AgentBin, out.Installed = s.Asker.Agents()
	}
	c, err := s.St.GetKnowledgeConnection()
	if err != nil {
		return out, err
	}
	switch _, err := LoadCreds(s.Shared.CredsPath); {
	case errors.Is(err, ErrNoCreds):
		if c.State != connNoCreds {
			c = domain.KnowledgeConnection{Site: c.Site, State: connNoCreds}
		}
	case err != nil:
		return out, credsError{err}
	}
	out.Connection = c
	if out.LastSweep, err = s.St.LastSweep(false); err != nil {
		return out, err
	}
	out.Pages, out.ToReview, err = s.St.KnowledgeCounts()
	return out, err
}

// Spaces lista os espaços que a conta pode ler, para o seletor da Base.
func (s *Service) Spaces(ctx context.Context) ([]Space, error) {
	src, cr, err := s.source()
	if err != nil {
		return nil, err
	}
	out, err := src.Spaces(ctx)
	if err != nil {
		return nil, scrub(err, cr)
	}
	if out == nil {
		out = []Space{}
	}
	return out, nil
}

// maxFoundPages é quantas páginas a busca pelo título devolve.
const maxFoundPages = 10

// FindPages busca até 10 páginas pelo título (TitleCQL), para escolher a
// "Página com as filhas". Título vazio dá ErrInput.
func (s *Service) FindPages(ctx context.Context, title string) ([]PageRef, error) {
	cql := TitleCQL(title)
	if cql == "" {
		return nil, inputError("informe o título da página")
	}
	src, cr, err := s.source()
	if err != nil {
		return nil, err
	}
	pg, err := src.Search(ctx, cql, "")
	if err != nil {
		return nil, scrub(err, cr)
	}
	out := pg.Results
	if len(out) > maxFoundPages {
		out = out[:maxFoundPages]
	}
	if out == nil {
		out = []PageRef{}
	}
	return out, nil
}

// AddInput é o item novo da base: Kind e Value (espaco, arvore, label com
// SpaceKey opcional, pagina), ou Link, um link de página do site. O link
// sozinho (ou com Kind pagina) vira o link colado; com Kind arvore, a
// página com as filhas. ProjectID nil = item global.
type AddInput struct {
	Title     string `json:"title"` // o nome que a tela mostra (o título da página da árvore)
	Kind      string `json:"kind"`
	Value     string `json:"value"`
	SpaceKey  string `json:"space_key"`
	Link      string `json:"link"`
	ProjectID *int64 `json:"project_id"`
}

// msgShortLink é a resposta quando o link curto não leva a uma página.
const msgShortLink = "não consegui abrir o link curto; cole o link longo da página"

// AddInterest grava o item na fonte do login e pede a varredura dele. O link
// precisa ser do site do login (ErrInput); o curto é aberto no Confluence.
// Item repetido dá store.ErrInterestExists.
func (s *Service) AddInterest(ctx context.Context, in AddInput) (domain.KnowledgeInterest, error) {
	src, cr, err := s.source()
	if err != nil {
		return domain.KnowledgeInterest{}, err
	}
	it := domain.KnowledgeInterest{
		Kind: strings.TrimSpace(in.Kind), Value: strings.TrimSpace(in.Value), SpaceKey: strings.TrimSpace(in.SpaceKey),
		Title: strings.TrimSpace(in.Title), ProjectID: in.ProjectID, Origin: "base",
	}
	if link := strings.TrimSpace(in.Link); link != "" {
		switch it.Kind {
		case "", "pagina":
			it.Kind, it.Origin = "pagina", "link"
		case "arvore":
		default:
			return domain.KnowledgeInterest{}, inputError("o link só serve para uma página ou uma página com as filhas")
		}
		if it.Value, err = s.pageFromLink(ctx, src, cr, link); err != nil {
			return domain.KnowledgeInterest{}, err
		}
	}
	if InterestCQL(it.Kind, it.Value, it.SpaceKey, nil) == "" {
		switch it.Kind {
		case "espaco", "label":
			return domain.KnowledgeInterest{}, inputError("o item precisa de um valor")
		case "arvore", "pagina":
			return domain.KnowledgeInterest{}, inputError("o item precisa do id da página (só números) ou do link dela")
		}
		return domain.KnowledgeInterest{}, inputError("tipo de item desconhecido; use espaco, arvore, label ou pagina")
	}
	now := s.now()
	if it.SourceID, err = s.St.EnsureKnowledgeSource(cr.Site, now); err != nil {
		return domain.KnowledgeInterest{}, err
	}
	got, err := s.St.AddInterest(it, now)
	if err != nil {
		return domain.KnowledgeInterest{}, err
	}
	s.trigger(strconv.FormatInt(got.ID, 10))
	return got, nil
}

// pageFromLink devolve o id da página do link longo, ou abre o curto.
func (s *Service) pageFromLink(ctx context.Context, src Source, cr Creds, link string) (string, error) {
	id, short, err := ParsePageLink(link, cr.Site)
	if err != nil {
		return "", inputError(err.Error())
	}
	if !short {
		return id, nil
	}
	id, err = src.ResolveShort(ctx, link)
	switch {
	case ctx.Err() != nil:
		return "", ctx.Err()
	case errors.Is(err, ErrAuth):
		return "", ErrAuth
	case err != nil || !isID(id):
		return "", inputError(msgShortLink)
	}
	return id, nil
}

// RemoveInterest conta (dry) ou tira as páginas que só esse item cobria, e
// depois o item; devolve quantas páginas saem.
func (s *Service) RemoveInterest(id int64, dry bool) (int, error) {
	return s.St.RemoveInterest(id, dry)
}

// Sweep é o "Atualizar agora": pede uma varredura de tudo e devolve a linha
// dela (ou a que já rodava). Com o token recusado dá ErrAuth.
func (s *Service) Sweep() (domain.KnowledgeSweep, error) {
	if s.Sweeper == nil {
		return domain.KnowledgeSweep{}, errors.New("o agendador da curadoria não está ligado")
	}
	return s.Sweeper.Trigger("")
}
