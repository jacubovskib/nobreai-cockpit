package knowledge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/blocks"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

// KiroAsks diz se o Kiro responde perguntas; falso, a página diz "a
// pergunta precisa do Claude Code nesta versão". O portão da Tarefa 15
// (kiro-cli 3.6.2) confirmou que, sem tela, toda ferramenta não liberada é
// recusada na hora, sem rodar, e que o agente próprio (KiroAgent) tira as
// ferramentas e o MCP: verdadeiro desde então.
var KiroAsks = true

// kiroTransient é o erro passageiro do Kiro visto na Tarefa 15 ("could not
// load the available models"): a pergunta roda de novo uma vez, no mesmo
// prazo.
const kiroTransient = "ModelRegistryUnavailableError"

// Erros da pergunta; a mensagem é a que a página mostra.
var (
	ErrNoAgent    = errors.New("precisa do Claude Code ou do Kiro")
	ErrBudget     = errors.New("a pergunta passou do limite de custo (Configuração)")
	ErrTimeout    = errors.New("demorou mais de 2 minutos")
	ErrFormat     = errors.New("resposta fora do formato")
	ErrAskRunning = errors.New("já há uma pergunta em andamento") // 409 na API
)

// timeoutError é o tempo esgotado com outro limite (3 minutos com a ida à
// fonte); errors.Is com ErrTimeout.
type timeoutError struct{ minutes int }

func (e timeoutError) Error() string        { return fmt.Sprintf("demorou mais de %d minutos", e.minutes) }
func (e timeoutError) Is(target error) bool { return target == ErrTimeout }

// timeoutErr é o erro do tempo esgotado para o limite dado.
func timeoutErr(limit time.Duration) error {
	if limit == askTimeout {
		return ErrTimeout
	}
	return timeoutError{int(limit / time.Minute)}
}

const (
	// askTimeout é o tempo limite da pergunta; askSourceTimeout, com a ida à
	// fonte (Tarefa 14).
	askTimeout       = 120 * time.Second
	askSourceTimeout = 180 * time.Second
	// askMinRunes e askMaxRunes são o tamanho aceito da pergunta.
	askMinRunes = 3
	askMaxRunes = 500
	// maxErrorRunes é o tamanho máximo do erro gravado na pergunta.
	maxErrorRunes = 300
)

// Estados da pergunta (knowledge_asks.status).
const (
	askSearching = "buscando"
	askReady     = "pronta"
	askError     = "erro"
	askCanceled  = "cancelada"
)

// msgNoBlocks é a resposta quando a busca não acha bloco nenhum: o agente nem
// roda.
const msgNoBlocks = "Nenhum bloco da curadoria trata dessa pergunta."

// msgFinishFailed é o erro da pergunta cujo fim não pôde ser gravado.
const msgFinishFailed = "não consegui gravar a resposta"

// msgNoResult é a resposta sem_resultado que veio sem texto.
const msgNoResult = "Os blocos achados não bastam para responder."

// msgSourceAuth é o aviso no fim da resposta quando o Confluence recusa o
// token na ida à fonte: a pergunta segue só com a curadoria, sem erro.
const msgSourceAuth = "(O Confluence recusou o token; a resposta usou só a curadoria.)"

// Ida à fonte: ela roda (sozinha) quando a busca local acha menos de
// sourceMinHits blocos, e lê até sourceMaxPages páginas.
const (
	sourceMinHits  = 3
	sourceMaxPages = 5
)

// Causas do fim antes da hora (context.Cause).
var (
	errAskCanceled = errors.New("pergunta cancelada")
	errAskStopped  = errors.New(stoppedMessage)
	errAskClosed   = errors.New("o Cockpit está encerrando")
)

// ChooseAgent escolhe quem responde pela configuração (auto, claude ou kiro)
// e pelos binários achados ("" = não instalado). auto é o Claude Code se ele
// existe, senão o Kiro. O Kiro só responde com KiroAsks. Sem nenhum, ErrNoAgent.
func ChooseAgent(setting, claudeBin, kiroBin string) (name, bin string, err error) {
	kiroOK := KiroAsks && kiroBin != ""
	switch setting {
	case "claude":
		if claudeBin != "" {
			return "claude", claudeBin, nil
		}
	case "kiro":
		if kiroOK {
			return "kiro", kiroBin, nil
		}
	default: // auto
		if claudeBin != "" {
			return "claude", claudeBin, nil
		}
		if kiroOK {
			return "kiro", kiroBin, nil
		}
	}
	return "", "", ErrNoAgent
}

// Asker faz as perguntas ao Second Brain: busca na curadoria, manda os blocos
// ao agente instalado (sem ferramentas, na pasta do conhecimento, que os
// hooks ignoram) e guarda a resposta validada. Uma pergunta por vez no daemon.
//
// Source é a fonte do login (SharedSource.Get), a mesma do Sweeper (o
// cliente é um só no daemon): a pergunta a usa na ida à fonte e para tirar o
// token das mensagens. IfCurrent é o SharedSource.IfCurrent: o token
// recusado na ida à fonte só é gravado na conexão se a credencial da
// pergunta ainda é a do arquivo; nil = grava sempre.
type Asker struct {
	St        Store
	Run       Runner
	Dir       string
	Env       func() []string
	Bins      func() (claude, kiro string)
	Source    func() (Source, Creds, error)
	IfCurrent func(cr Creds, write func()) bool
	Now       func() time.Time
	Publish   func(string)
	Logf      func(string, ...any)

	limit time.Duration // testes: troca o tempo limite (0 = askTimeout)

	mu     sync.Mutex
	cur    *askRun
	closed bool
	wg     sync.WaitGroup
}

// askRun é a pergunta em andamento.
type askRun struct {
	id      int64
	cancel  context.CancelCauseFunc
	done    chan struct{}
	decided bool   // o fim já foi decidido (com a trava): um Cancel não muda mais nada
	status  string // o estado final, escrito antes de fechar done
}

// AskRequest é a pergunta. O escopo é explícito, nunca decidido por nil:
// com ProjectID, o escopo dele (o próprio, a raiz e os globais); sem ele e
// com AllScopes (só a rota da web sem filtro de projeto), tudo; sem os dois,
// só os globais. OnlyVerified deixa de fora os Para revisar e a ida à
// fonte. ForceSource é o "Buscar também no Confluence": vai à fonte mesmo
// com 3 blocos ou mais e com knowledge_go_to_source desligado, mas nunca com
// OnlyVerified, sem login ou com o token recusado.
type AskRequest struct {
	Question     string
	ProjectID    *int64
	AllScopes    bool
	OnlyVerified bool
	ForceSource  bool
}

// askJob é o que a goroutine da pergunta precisa.
type askJob struct {
	question     string
	query        store.KnowledgeQuery
	hits         []domain.KnowledgeBlock
	agent        string
	bin          string
	model        string
	maxUSD       float64
	onlyVerified bool
	forceSource  bool
	goToSource   bool // knowledge_go_to_source
}

// Start valida a pergunta (de 3 a 500 caracteres, senão store.ErrKnowledge),
// escolhe o agente (ErrNoAgent), busca na curadoria e grava a pergunta
// buscando. Devolve na hora a pergunta e os blocos achados; o agente roda
// numa goroutine. Com outra pergunta em andamento, ErrAskRunning.
//
// ctx é o da requisição: a pergunta continua depois dela.
func (a *Asker) Start(ctx context.Context, req AskRequest) (domain.KnowledgeAsk, []domain.KnowledgeBlock, error) {
	q := strings.TrimSpace(req.Question)
	if n := utf8.RuneCountInString(q); n < askMinRunes || n > askMaxRunes {
		return domain.KnowledgeAsk{}, nil, fmt.Errorf("%w: a pergunta precisa ter de %d a %d caracteres", store.ErrKnowledge, askMinRunes, askMaxRunes)
	}
	if err := ctx.Err(); err != nil {
		return domain.KnowledgeAsk{}, nil, err
	}
	set, err := a.St.GetSettings()
	if err != nil {
		return domain.KnowledgeAsk{}, nil, err
	}
	claudeBin, kiroBin := a.bins()
	name, bin, err := ChooseAgent(set.KnowledgeAgent, claudeBin, kiroBin)
	if err != nil {
		return domain.KnowledgeAsk{}, nil, err
	}

	a.mu.Lock()
	ask, hits, err := a.startLocked(q, req, askJob{question: q, agent: name, bin: bin, model: set.KnowledgeModel,
		maxUSD: set.KnowledgeMaxUSD, onlyVerified: req.OnlyVerified, forceSource: req.ForceSource,
		goToSource: set.KnowledgeGoToSource})
	a.mu.Unlock()
	if err != nil {
		return domain.KnowledgeAsk{}, nil, err
	}
	a.publish()
	return ask, hits, nil
}

// startLocked faz, com a trava, a busca, a gravação e o início da goroutine:
// duas perguntas nunca passam juntas pela conferência.
func (a *Asker) startLocked(q string, req AskRequest, job askJob) (domain.KnowledgeAsk, []domain.KnowledgeBlock, error) {
	if a.closed {
		return domain.KnowledgeAsk{}, nil, errAskClosed
	}
	if a.cur != nil {
		return domain.KnowledgeAsk{}, nil, ErrAskRunning
	}
	query, err := a.query(q, req)
	if err != nil {
		return domain.KnowledgeAsk{}, nil, err
	}
	hits, err := a.St.SearchKnowledge(query)
	if err != nil {
		return domain.KnowledgeAsk{}, nil, err
	}
	ask, err := a.St.CreateAsk(domain.KnowledgeAsk{ProjectID: req.ProjectID, Question: q, OnlyVerified: req.OnlyVerified,
		Agent: job.agent, Status: askSearching, BlockIDs: blockIDs(hits), StartedAt: a.now()})
	if err != nil {
		return domain.KnowledgeAsk{}, nil, err
	}
	job.query, job.hits = query, hits
	ctx, cancel := context.WithCancelCause(context.Background())
	run := &askRun{id: ask.ID, cancel: cancel, done: make(chan struct{})}
	a.cur = run
	a.wg.Add(1)
	go a.run(ctx, run, ask, job)
	return ask, hits, nil
}

// query é a busca da pergunta: 20 blocos, até 5 por página, os Para revisar
// só sem OnlyVerified. Com projeto, o escopo dele (KnowledgeScope); sem
// projeto e com AllScopes, tudo; sem os dois, KnowledgeScope(nil), que vale
// só os globais. Os vizinhos seguem a mesma regra.
func (a *Asker) query(q string, req AskRequest) (store.KnowledgeQuery, error) {
	kq := store.KnowledgeQuery{FTS: blocks.FTSQuery(q), IncludeReview: !req.OnlyVerified, Limit: 20, PerDoc: 5}
	if req.ProjectID == nil && req.AllScopes {
		kq.AllScopes = true
		return kq, nil
	}
	scope, err := a.St.KnowledgeScope(req.ProjectID)
	if err != nil {
		return kq, err
	}
	kq.ProjectIDs = scope
	return kq, nil
}

// run é a goroutine da pergunta: decide a ida à fonte (o tempo limite
// passa a 180 s com ela), monta a resposta, grava o fim, libera a vaga e
// publica, nesta ordem.
func (a *Asker) run(ctx context.Context, r *askRun, ask domain.KnowledgeAsk, job askJob) {
	defer a.wg.Done()
	trip := a.wantSource(job)
	base := askTimeout
	if trip {
		base = askSourceTimeout
	}
	limit := base
	if a.limit > 0 {
		limit = a.limit
	}
	ctx, stop := context.WithTimeoutCause(ctx, limit, timeoutErr(base))
	defer stop()
	refused := false
	if trip {
		refused = a.goToSource(ctx, &ask, &job)
	}
	a.answer(ctx, &ask, job)
	if refused && ask.Status == askReady && ask.Answer != "" {
		// A resposta vazia é "sem citação" (a página não a mostra): o aviso
		// não a transforma em resposta. A conexão já diz "token recusado".
		ask.Answer += "\n\n" + msgSourceAuth
	}
	// O fim é decidido com a trava. Um Cancel que chegou antes (mesmo depois
	// de o agente responder) vence; um que chega depois não muda nada e
	// devolve false.
	a.mu.Lock()
	r.decided = true
	if errors.Is(context.Cause(ctx), errAskCanceled) {
		ask.Status, ask.Answer, ask.Citations, ask.Error = askCanceled, "", nil, ""
	}
	r.status = ask.Status
	a.mu.Unlock()
	now := a.now()
	ask.FinishedAt = &now
	a.finish(ask)
	a.mu.Lock()
	a.cur = nil
	a.mu.Unlock()
	close(r.done)
	a.publish()
}

// finish grava o fim da pergunta, com uma segunda tentativa. Se as duas
// falham, a pergunta fecha com erro numa gravação à parte (FailAsk), para não
// ficar buscando até o Cockpit reiniciar. ErrNotFound é a pergunta apagada
// (ou fora da retenção) enquanto rodava: um fim normal.
func (a *Asker) finish(ask domain.KnowledgeAsk) {
	err := a.St.FinishAsk(ask)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		err = a.St.FinishAsk(ask)
	}
	if err == nil || errors.Is(err, store.ErrNotFound) {
		return
	}
	a.logf("conhecimento: gravando a pergunta %d: %v", ask.ID, err)
	if err := a.St.FailAsk(ask.ID, msgFinishFailed, a.now()); err != nil {
		a.logf("conhecimento: fechando a pergunta %d com erro: %v", ask.ID, err)
	}
}

// answer roda o agente e preenche o estado, a resposta, as citações, os
// blocos mandados, o erro e o custo.
func (a *Asker) answer(ctx context.Context, ask *domain.KnowledgeAsk, job askJob) {
	if a.stopped(ctx, ask) {
		return // cancelada ou sem tempo durante a ida à fonte: o agente nem roda
	}
	items, err := BuildItems(job.hits, func(id int64) (*domain.KnowledgeBlock, *domain.KnowledgeBlock, error) {
		return a.St.NeighborBlocks(id, job.query.Rule())
	}, maxAskChars)
	if err != nil {
		a.fail(ask, "lendo os blocos: "+err.Error())
		return
	}
	if len(items) == 0 {
		ask.Status, ask.Answer, ask.BlockIDs = askReady, msgNoBlocks, []int64{}
		return
	}
	prompt, n := buildPrompt(job.agent == "kiro", job.question, items)
	items = items[:n]
	sent := make(map[string]int64, n)
	ask.BlockIDs = make([]int64, 0, n)
	for _, it := range items {
		sent[it.LocalID] = it.Block.ID
		ask.BlockIDs = append(ask.BlockIDs, it.Block.ID)
	}
	var argv []string
	if job.agent == "kiro" {
		if err := writeKiroAgent(a.Dir); err != nil {
			a.fail(ask, "não consegui gravar o agente do Kiro: "+err.Error())
			return
		}
		argv = KiroArgv(job.bin, prompt, job.model)
	} else {
		argv = ClaudeArgv(job.bin, prompt, job.model, job.maxUSD)
	}
	stdout, stderr, exit, err := a.runAgent(ctx, ask.ID, job.agent, argv)
	if job.agent == "kiro" && err == nil && exit != 0 && ctx.Err() == nil && bytes.Contains(stderr, []byte(kiroTransient)) {
		a.logf("conhecimento: pergunta %d: o Kiro não carregou os modelos; tentando de novo", ask.ID)
		stdout, stderr, exit, err = a.runAgent(ctx, ask.ID, job.agent, argv)
	}
	if a.stopped(ctx, ask) {
		return
	}
	if err != nil {
		a.fail(ask, "não consegui rodar o "+agentName(job.agent)+": "+err.Error())
		return
	}
	var ans Answer
	if job.agent == "kiro" {
		if exit != 0 {
			msg := firstLine(string(stderr))
			if msg == "" {
				msg = fmt.Sprintf("o Kiro saiu com o código %d", exit)
			}
			a.fail(ask, msg)
			return
		}
		ans, ask.Cost, err = ParseKiro(stdout)
	} else {
		ans, ask.Cost, err = ParseClaude(stdout)
		if errors.Is(err, ErrFormat) && exit != 0 {
			if msg := firstLine(string(stderr)); msg != "" {
				err = errors.New(msg)
			}
		}
	}
	if err != nil {
		a.fail(ask, err.Error())
		return
	}
	resp, cits, dropped, noCitation := Validate(ans, sent)
	if dropped > 0 {
		a.logf("conhecimento: pergunta %d: %d citação(ões) inválida(s) descartada(s)", ask.ID, dropped)
	}
	ask.Status, ask.Citations, ask.Answer = askReady, cits, a.clean(resp)
	switch {
	case noCitation:
		// A resposta sem citação válida não é guardada: a página mostra só
		// os blocos achados.
		ask.Answer = ""
	case ans.Situacao == situacaoSemResultado && resp == "":
		ask.Answer = msgNoResult
	}
}

// runAgent roda o agente na pasta do conhecimento e manda o stderr ao log,
// sem o token.
func (a *Asker) runAgent(ctx context.Context, askID int64, agent string, argv []string) (stdout, stderr []byte, exit int, err error) {
	stdout, stderr, exit, err = a.Run.Run(ctx, argv, a.Dir, a.env())
	if len(stderr) > 0 {
		a.logf("conhecimento: pergunta %d, stderr do %s: %s", askID, agent, a.clean(string(stderr)))
	}
	return stdout, stderr, exit, err
}

// wantSource diz se a pergunta vai à fonte: nunca com OnlyVerified nem sem
// login (Source dá erro); com ForceSource, sempre que o token não está
// recusado; sozinha, com knowledge_go_to_source, a conexão ok e menos de 3
// blocos na busca local.
func (a *Asker) wantSource(job askJob) bool {
	if job.onlyVerified || a.Source == nil || (!job.forceSource && (!job.goToSource || len(job.hits) >= sourceMinHits)) {
		return false
	}
	if TextCQL(blocks.Terms(job.question)) == "" {
		return false // só símbolos: não há o que buscar no Confluence
	}
	c, err := a.St.GetKnowledgeConnection()
	if err != nil {
		a.logf("conhecimento: lendo a conexão: %v", err)
		return false
	}
	if c.State == connRefused || (!job.forceSource && c.State != connOK) {
		return false
	}
	if _, _, err := a.Source(); err != nil {
		return false
	}
	return true
}

// goToSource é a ida à fonte: marca a pergunta (went_to_source), lê no
// Confluence até 5 páginas que a curadoria ainda não tem (readSource) e
// refaz a busca local em job.hits. Qualquer falha deixa a pergunta seguir só
// com a curadoria; refused diz que o Confluence recusou o token, e aí a
// conexão fica token_recusado (se a credencial ainda é a do arquivo).
func (a *Asker) goToSource(ctx context.Context, ask *domain.KnowledgeAsk, job *askJob) (refused bool) {
	src, cr, err := a.Source()
	if err != nil {
		a.logf("conhecimento: pergunta %d, ida à fonte: %s", ask.ID, a.clean(err.Error()))
		return false
	}
	if err := a.St.SetAskSource(ask.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
		a.logf("conhecimento: marcando a ida à fonte da pergunta %d: %v", ask.ID, err)
	}
	ask.WentToSource = true
	a.publish() // a página troca para "Buscando no Confluence…"
	applied, err := a.readSource(ctx, ask.ID, src, cr, job.question)
	if applied > 0 {
		a.publish() // a curadoria mudou
	}
	if ctx.Err() != nil {
		return false // answer fecha pela causa
	}
	switch {
	case errors.Is(err, ErrAuth):
		refused = true
		a.refuseConn(cr)
		a.logf("conhecimento: pergunta %d: o Confluence recusou o token na ida à fonte; a resposta usa só a curadoria", ask.ID)
	case err != nil:
		a.logf("conhecimento: pergunta %d, ida à fonte: %s", ask.ID, scrubText(err.Error(), cr))
	}
	hits, err := a.St.SearchKnowledge(job.query)
	if err != nil {
		a.logf("conhecimento: pergunta %d, busca depois da ida à fonte: %v", ask.ID, err)
		return refused
	}
	job.hits = hits
	return refused
}

// readSource busca as palavras da pergunta no site inteiro (TextCQL), escolhe
// até 5 páginas que a curadoria ainda não tem, primeiro as cobertas por um
// item ativo da base, e as aplica. Devolve quantas aplicou. Página que não
// abre ou não se lê fica de fora; o token recusado, a falta de rede e o
// pedido de espera encerram a leitura (o erro volta).
func (a *Asker) readSource(ctx context.Context, askID int64, src Source, cr Creds, question string) (applied int, err error) {
	cql := TextCQL(blocks.Terms(question))
	if cql == "" {
		return 0, nil
	}
	res, err := src.Search(ctx, cql, "")
	if err != nil {
		return 0, err
	}
	sourceID, err := a.St.EnsureKnowledgeSource(cr.Site, a.now())
	if err != nil {
		return 0, err
	}
	interests, err := a.St.ListInterests()
	if err != nil {
		return 0, err
	}
	ids := make([]string, len(res.Results))
	for i, ref := range res.Results {
		ids[i] = ref.ID
	}
	known, err := a.St.DocStates(ids)
	if err != nil {
		return 0, err
	}
	var covered, other []PageRef
	seen := map[string]bool{}
	for _, ref := range res.Results {
		if _, ok := known[ref.ID]; ok || seen[ref.ID] {
			continue
		}
		seen[ref.ID] = true
		if ins, _ := coveredBy(interests, sourceID, ref.ID, ref.SpaceKey); len(ins) > 0 {
			covered = append(covered, ref)
		} else {
			other = append(other, ref)
		}
	}
	picks := append(covered, other...)
	if len(picks) > sourceMaxPages {
		picks = picks[:sourceMaxPages]
	}
	for _, ref := range picks {
		p, err := src.Page(ctx, ref.ID)
		var gone GoneError
		var rq RequestError
		var rl RateLimitError
		switch {
		case ctx.Err() != nil:
			return applied, ctx.Err()
		case errors.Is(err, ErrAuth), errors.Is(err, ErrTransient), errors.As(err, &rl):
			return applied, err
		case errors.As(err, &gone), errors.As(err, &rq):
			a.logf("conhecimento: pergunta %d, página %s: %s", askID, ref.ID, scrubText(err.Error(), cr))
			continue
		case err != nil:
			return applied, err
		}
		bs, truncated, err := blocks.Split(p.Body)
		if err != nil {
			a.logf("conhecimento: pergunta %d, página %s: o conteúdo veio num formato que o Cockpit não lê", askID, ref.ID)
			continue
		}
		space := p.SpaceKey
		if space == "" {
			space = ref.SpaceKey
		}
		ins, origin := coveredBy(interests, sourceID, ref.ID, space)
		if _, _, err := a.St.ApplyPage(store.PageInput{
			SourceID: sourceID, ExternalID: ref.ID, Title: p.Title, SpaceKey: p.SpaceKey, URL: p.URL,
			Version: p.Version, ModifiedAt: p.ModifiedAt, Blocks: bs, Truncated: truncated,
			InterestIDs: ins, Origin: origin,
		}, a.now()); err != nil {
			a.logf("conhecimento: pergunta %d, gravando a página %s: %v", askID, ref.ID, err)
			continue
		}
		applied++
	}
	return applied, nil
}

// coveredBy são os itens ativos da fonte que cobrem a página sem precisar
// do Confluence (R16): o espaco da mesma chave ou a pagina do mesmo id. A
// origem é link se algum deles é um link colado, base se há algum, e busca
// sem nenhum. Página de arvore ou label entra como busca, e a varredura
// seguinte a promove.
func coveredBy(interests []domain.KnowledgeInterest, sourceID int64, pageID, spaceKey string) (ids []int64, origin string) {
	origin = "busca"
	for _, in := range interests {
		if in.SourceID != sourceID || in.Status != "ativo" {
			continue
		}
		if (in.Kind == "espaco" && spaceKey != "" && in.Value == spaceKey) || (in.Kind == "pagina" && in.Value == pageID) {
			ids = append(ids, in.ID)
			if in.Origin == "link" {
				origin = "link"
			} else if origin == "busca" {
				origin = "base"
			}
		}
	}
	return ids, origin
}

// refuseConn grava token_recusado na conexão, só se cr ainda é o login do
// arquivo: um login feito durante a pergunta vale mais.
func (a *Asker) refuseConn(cr Creds) {
	write := func() { writeConn(a.St, a.logf, connRefused, cr, a.now()) }
	if a.IfCurrent == nil {
		write()
		return
	}
	if !a.IfCurrent(cr, write) {
		a.logf("conhecimento: o login mudou durante a pergunta; a conexão fica como o login novo deixou")
	}
}

// stopped diz se a pergunta acabou antes da hora (cancelada, sem tempo ou
// com o daemon parando) e, se sim, preenche o estado pela causa.
func (a *Asker) stopped(ctx context.Context, ask *domain.KnowledgeAsk) bool {
	if ctx.Err() == nil {
		return false
	}
	switch cause := context.Cause(ctx); {
	case errors.Is(cause, errAskCanceled):
		ask.Status = askCanceled
	case errors.Is(cause, ErrTimeout):
		a.fail(ask, cause.Error())
	default:
		a.fail(ask, stoppedMessage)
	}
	return true
}

// fail fecha a pergunta com erro; a mensagem é a primeira linha, sem o token
// e com até 300 caracteres.
func (a *Asker) fail(ask *domain.KnowledgeAsk, msg string) {
	ask.Status = askError
	ask.Error = cutRunes(firstLine(a.clean(msg)), maxErrorRunes)
}

// clean tira o token do login (e o Basic dele) de um texto que vai para o
// banco ou o log. O agente nunca recebe o token; aqui é a segunda trava.
func (a *Asker) clean(s string) string {
	if a.Source == nil || s == "" {
		return s
	}
	_, cr, err := a.Source()
	if err != nil {
		return s
	}
	return scrubText(s, cr)
}

// agentName é o nome do agente na mensagem.
func agentName(agent string) string {
	if agent == "kiro" {
		return "Kiro"
	}
	return "Claude Code"
}

// Cancel cancela a pergunta id se é a que está em andamento e espera o fim
// dela, com o processo morto. Devolve true só se ela terminou cancelada:
// false se não estava rodando, se o fim já estava decidido, ou se ela
// terminou por outro motivo (o tempo esgotou antes, por exemplo).
func (a *Asker) Cancel(id int64) bool {
	a.mu.Lock()
	r := a.cur
	if r == nil || r.id != id || r.decided {
		a.mu.Unlock()
		return false
	}
	r.cancel(errAskCanceled)
	a.mu.Unlock()
	<-r.done
	return r.status == askCanceled
}

// Close é o desligamento: recusa perguntas novas, para a que está em
// andamento (erro "o Cockpit parou antes do fim") e espera o fim dela.
func (a *Asker) Close() {
	a.mu.Lock()
	a.closed = true
	if a.cur != nil {
		a.cur.cancel(errAskStopped)
	}
	a.mu.Unlock()
	a.wg.Wait()
}

// Agents diz quem responderia agora (pela configuração e pelos binários), o
// caminho do binário e quais agentes estão instalados, para o Status. Sem
// agente que responda, agent e bin vêm vazios.
func (a *Asker) Agents() (agent, bin string, installed []string) {
	claudeBin, kiroBin := a.bins()
	installed = []string{}
	if claudeBin != "" {
		installed = append(installed, "claude")
	}
	if kiroBin != "" {
		installed = append(installed, "kiro")
	}
	setting := "auto"
	if set, err := a.St.GetSettings(); err == nil {
		setting = set.KnowledgeAgent
	}
	agent, bin, _ = ChooseAgent(setting, claudeBin, kiroBin)
	return agent, bin, installed
}

func (a *Asker) bins() (string, string) {
	if a.Bins == nil {
		return "", ""
	}
	return a.Bins()
}

// env é o ambiente do agente. Sem Env, o do daemon já filtrado (AgentEnv),
// nunca o cru, que levaria NOBRE_AGENT_PID e NOBRE_RESUME.
func (a *Asker) env() []string {
	if a.Env == nil {
		return AgentEnv(os.Environ(), os.Getenv("PATH"))
	}
	return a.Env()
}

func (a *Asker) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func (a *Asker) publish() {
	if a.Publish != nil {
		a.Publish("knowledge")
	}
}

func (a *Asker) logf(format string, args ...any) {
	if a.Logf != nil {
		a.Logf(format, args...)
	}
}

func blockIDs(bs []domain.KnowledgeBlock) []int64 {
	ids := make([]int64, 0, len(bs))
	for _, b := range bs {
		ids = append(ids, b.ID)
	}
	return ids
}
