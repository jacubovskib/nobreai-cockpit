package agentcore

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

// Driver é o que cada agente implementa: o tradutor do hook e o formatador
// da resposta. As capacidades opcionais (Router, Observer, Ingester, Noter,
// Memories, Guide, SpendUnit) são descobertas por asserção de tipo.
type Driver interface {
	Name() string
	// Translate traduz o evento event com o payload bruto do agente. event
	// pode vir vazio (o driver o acha no payload, se puder).
	Translate(event string, payload []byte) (Event, error)
	// Render escreve a resposta r ao evento ev no formato do agente.
	Render(ev Event, r Reply) (adapter.HookReply, error)
}

// Router é opcional: o driver escolhe a sessão do evento (p.ex. uma conversa
// aberta em duas janelas, com uma sessão filha por processo). Com
// handled false o núcleo resolve como sempre; com true, a sessão devolvida
// (ou o erro, ErrIgnore inclusive) é a do evento.
type Router interface {
	Route(c *Core, ev Event) (domain.Session, bool, error)
}

// Observer é opcional: o driver registra o que é só dele a partir de cada
// evento (p.ex. o prompt de cada janela, ou uma leitura do histórico). Roda
// em todo hook com sessão, antes das regras do núcleo e da resposta; o que
// for demorado fica em segundo plano. Falhas são do driver (log), nunca do
// hook.
type Observer interface {
	Observe(sess domain.Session, ev Event)
}

// Ingester é opcional: lê o histórico do agente (uso, contexto) depois do fim
// de turno e do fim da sessão. Roda no caminho do hook: o que for demorado
// fica em segundo plano.
type Ingester interface {
	Ingest(sess domain.Session, ev Event)
}

// Noter é opcional: textos que só o driver conhece para o contexto do
// agente (p.ex. o aviso da sessão filha de uma conversa aberta em duas
// janelas). Vazio é nada a dizer.
type Noter interface {
	// StartNote entra no contexto do início da sessão registrada, logo
	// depois das instruções (e das memórias), antes do resto.
	StartNote(sess domain.Session) string
	// PromptNote abre o contexto da resposta ao prompt, com ou sem captura.
	// Só devolve o texto: o que o driver registra a cada evento vai no
	// Observer.
	PromptNote(sess domain.Session, ev Event) string
}

// Memories é opcional: o bloco de memórias do projeto da sessão, com no
// máximo room caracteres ("" sem memórias ou sem espaço), que entra no início
// da sessão com captura completa logo depois das instruções.
type Memories interface {
	MemoriesBlock(sess domain.Session, set domain.Settings, room int) string
}

// Guide é opcional: como o agente chama as instruções do nobre que o Cockpit
// instala nele, já com o artigo ("a <tipo> <nome>"), citadas no aviso de
// repositório não cadastrado como " (veja <GuideName>)". Sem ele, o aviso não
// cita guia.
type Guide interface {
	GuideName() string
}

// SpendUnit é opcional: o driver que mede o gasto em créditos
// (SpendsCredits true) não é bloqueado pelos limites, que são em dólares.
type SpendUnit interface {
	SpendsCredits() bool
}

// Core aplica as regras de sessão do Cockpit aos eventos de um driver.
type Core struct {
	st   *store.Store
	deps adapter.Deps
	d    Driver

	// repoRoots guarda o topo do repositório de cada diretório de projeto
	// (chave e valor: string), para traduzir caminhos de worktrees.
	repoRoots sync.Map
	// outsideSwitch marca a troca de branch vista de fora do agente (prompt,
	// fim de turno) que ainda não levou o card: chave ID da sessão, valor o
	// branch que a sessão tinha antes. Só em memória: perder a marca num
	// restart só deixa o card onde estava.
	outsideSwitch sync.Map
	// ignoredSessions marca as sessões do agente (chave ProviderSessionID)
	// que mandaram um hook de dentro de deps.IgnoreDir: os hooks seguintes
	// delas são ignorados mesmo sem cwd. A marca sai no fim da sessão.
	ignoredSessions sync.Map
}

// New cria o núcleo do driver d. deps.Now nil vira time.Now; Git e Publish
// podem ser nil.
func New(st *store.Store, deps adapter.Deps, d Driver) *Core {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	return &Core{st: st, deps: deps, d: d}
}

// Deps são as dependências do núcleo, compartilhadas com o driver: o que um
// muda (o Git, nos testes) vale para os dois. Só mude antes do primeiro hook
// (como SetAlive): hooks em andamento leem sem trava.
func (c *Core) Deps() *adapter.Deps { return &c.deps }

// Handle trata um hook: tradução, sessão, regras e resposta. Toda sessão é
// registrada; sem captura completa (projeto cadastrado com capture=true) só
// sessão e uso são gravados: nada de prompts, arquivos ou comandos. Hook que
// não pertence a nenhuma sessão (ErrIgnore) é respondido vazio.
//
// O store não recebe contexto: o trabalho de banco nunca é cancelado junto
// com a requisição (o `nobre hook` desiste em 2 s, mas o daemon termina o que
// começou).
//
// Hook vindo de deps.IgnoreDir (ou de sessão do agente já ignorada por isso)
// é respondido vazio antes de qualquer sessão: nem o Router do driver nem a
// medida do turno o veem.
func (c *Core) Handle(_ context.Context, h adapter.HookCall) (adapter.HookReply, error) {
	ev, err := c.d.Translate(h.Event, h.Payload)
	if err != nil {
		return adapter.HookReply{}, err
	}
	if ev.ProviderSessionID == "" {
		return adapter.HookReply{}, errors.New("hook sem id de sessão")
	}
	ev.Agent, ev.PID, ev.Env = c.d.Name(), h.AgentPID, h.Env
	if ev.At.IsZero() {
		ev.At = c.deps.Now()
	}
	if c.ignored(ev) {
		return adapter.HookReply{}, nil
	}
	sess, err := c.session(ev)
	if errors.Is(err, ErrIgnore) {
		return adapter.HookReply{}, nil
	}
	if err != nil {
		return adapter.HookReply{}, err
	}
	if o, ok := c.d.(Observer); ok {
		o.Observe(sess, ev)
	}
	reply, err := c.apply(sess, ev)
	c.markActivity(ev, reply)
	out, rerr := c.d.Render(ev, reply)
	if rerr != nil {
		// O erro da regra, se houve, não some atrás do da formatação.
		return adapter.HookReply{}, errors.Join(err, rerr)
	}
	return out, err
}

// markActivity grava o estado do terminal do agente (só memória, nunca rede).
// Prompt, ToolBefore e ToolAfter são trabalho em andamento (um Prompt
// barrado pela política não conta); TurnEnd conclui, menos quando o Cockpit
// segura o turno (o agente continua); Attention é aguardando, menos os
// avisos que não pedem nada de você. O fim da sessão esquece o PID. Sem PID
// ou sem gravador, nada acontece.
func (c *Core) markActivity(ev Event, r Reply) {
	rec := c.deps.Activity
	if rec == nil || ev.PID <= 0 {
		return
	}
	state := ""
	switch ev.Kind {
	case Prompt:
		if r.HoldTurn == nil && r.Block == nil {
			state = domain.ActivityWorking
		}
	case ToolBefore, ToolAfter:
		state = domain.ActivityWorking
	case TurnEnd:
		if r.HoldTurn == nil {
			state = domain.ActivityDone
		} else {
			state = domain.ActivityWorking
		}
	case Attention:
		// idle_prompt chega cerca de 60 s depois do fim do turno e auth_success
		// não pede nada de você: nenhum dos dois é "aguardando".
		if ev.Notice != "idle_prompt" && ev.Notice != "auth_success" {
			state = domain.ActivityWaiting
		}
	case Ended:
		rec.Forget(ev.PID)
		c.publish("terminals")
		return
	}
	if state != "" && rec.Mark(ev.PID, state, ev.At) {
		c.publish("terminals")
	}
}

// ignored diz se o hook ev é de deps.IgnoreDir: o cwd é a pasta ou fica
// dentro dela (depois de limpo e, quando existe, sem symlinks), ou a sessão
// do agente já foi ignorada por isso. Marca a sessão ignorada e, no fim
// dela, apaga a marca.
func (c *Core) ignored(ev Event) bool {
	dir := c.deps.IgnoreDir
	if dir == "" {
		return false
	}
	_, hit := c.ignoredSessions.Load(ev.ProviderSessionID)
	if !hit && ev.Cwd != "" {
		hit = insideDir(ev.Cwd, filepath.Clean(dir))
	}
	if !hit {
		return false
	}
	if ev.Kind == Ended {
		c.ignoredSessions.Delete(ev.ProviderSessionID)
	} else {
		c.ignoredSessions.Store(ev.ProviderSessionID, struct{}{})
	}
	return true
}

// insideDir diz se path é dir ou fica dentro dele. path é limpo e, se
// existe, resolvido (symlinks); dir já vem assim. O prefixo exige o
// separador: "<dir>-outro" não é dir.
func insideDir(path, dir string) bool {
	p := filepath.Clean(path)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return p == dir || strings.HasPrefix(p, dir+string(filepath.Separator))
}

// apply roda as regras do evento e monta a resposta. Started grava o início
// antes da resposta; Prompt e ToolAfter gravam depois dela (os avisos olham o
// estado de antes). TurnEnd lê o histórico mesmo quando a resposta falha.
func (c *Core) apply(sess domain.Session, ev Event) (Reply, error) {
	switch ev.Kind {
	case Started:
		c.Event(sess.ID, domain.EvSessionStart, map[string]any{"source": ev.Source}, ev.At)
		r, err := c.sessionStart(sess, ev)
		if v := c.companyPolicyViolation(sess, ev); v != "" {
			r.Context = append([]string{v}, r.Context...)
		}
		return r, err
	case Prompt:
		// O prompt abre o turno do agente, com ou sem captura completa.
		if err := c.st.TurnStart(sess.ID, ev.At); err != nil {
			log.Printf("sessão %s: abrir turno: %v", sess.ID, err)
		}
		if v := c.companyPolicyViolation(sess, ev); v != "" {
			if c.d.Name() == "claude" {
				return Reply{HoldTurn: &Decision{Reason: v}}, nil
			}
			r := Reply{Context: []string{v, c.promptNote(sess, ev), c.noticeText(sess, ev), c.ContextWarning(sess, ev)}}
			if sess.FullCapture {
				c.Event(sess.ID, domain.EvPrompt, map[string]any{"text": ev.Prompt}, ev.At)
			} else {
				c.publish("sessions")
			}
			return r, nil
		}
		r := Reply{Context: []string{c.promptNote(sess, ev), c.noticeText(sess, ev), c.ContextWarning(sess, ev)}}
		if sess.FullCapture {
			c.Event(sess.ID, domain.EvPrompt, map[string]any{"text": ev.Prompt}, ev.At)
		} else {
			c.publish("sessions") // última atividade mudou
		}
		return r, nil
	case ToolBefore:
		return c.toolBefore(sess, ev)
	case ToolAfter:
		r := Reply{Context: []string{c.noticeText(sess, ev), c.bigOutputWarning(sess, ev)}}
		var err error
		if sess.FullCapture {
			err = c.recordTool(sess, ev)
		}
		return r, err
	case TurnEnd:
		if r, handled := c.accountSwitch(sess, ev); handled {
			if r.HoldTurn == nil {
				c.closeTurn(sess.ID, ev.At)
			}
			c.ingest(sess, ev)
			return r, nil
		}
		r, err := c.turnEnd(sess, ev)
		// Turno segurado pelo Cockpit: o agente continua e o turno segue aberto.
		if r.HoldTurn == nil {
			c.closeTurn(sess.ID, ev.At)
		}
		c.ingest(sess, ev)
		return r, err
	case Ended:
		c.outsideSwitch.Delete(sess.ID)
		if c.deps.AccountSwitch != nil {
			c.deps.AccountSwitch.SessionEnded(sess.ID)
		}
		return Reply{}, c.end(sess, ev)
	}
	return Reply{}, nil
}

// accountSwitch consulta o livro de trocas no fim de turno de qualquer agente.
// handled=true: o turno é segurado com o texto do livro ou, sem texto, a troca
// já foi disparada e as demais retenções não rodam.
func (c *Core) accountSwitch(sess domain.Session, ev Event) (Reply, bool) {
	sw := c.deps.AccountSwitch
	if sw == nil {
		return Reply{}, false
	}
	needs := false
	if !ev.StopActive && sess.CardID != nil {
		card, err := c.st.GetCardByID(*sess.CardID)
		if err != nil {
			log.Printf("sessão %s: card da troca de conta: %v", sess.ID, err)
		} else if needs, err = c.st.SessionEditedAfter(sess.ID, card.ID, card.WhereStoppedAt); err != nil {
			log.Printf("sessão %s: edição depois do Onde parei: %v", sess.ID, err)
			needs = false
		}
	}
	hold, handled := sw.TurnEnd(sess.ID, ev.StopActive, needs)
	if !handled {
		return Reply{}, false
	}
	if hold != "" {
		return Reply{HoldTurn: &Decision{Reason: hold}}, true
	}
	return Reply{}, true
}

func (c *Core) promptNote(sess domain.Session, ev Event) string {
	if n, ok := c.d.(Noter); ok {
		return n.PromptNote(sess, ev)
	}
	return ""
}

func (c *Core) ingest(sess domain.Session, ev Event) {
	if in, ok := c.d.(Ingester); ok {
		in.Ingest(sess, ev)
	}
}

// recordTool grava a leitura, a edição ou o comando de um ToolAfter. O
// comando também faz a sessão e o card acompanharem uma troca de branch.
func (c *Core) recordTool(sess domain.Session, ev Event) error {
	switch t := ev.Tool; t.Kind {
	case ToolRead, ToolEdit:
		kind := domain.EvFileEdit
		if t.Kind == ToolRead {
			kind = domain.EvFileRead
		}
		// Um registro por arquivo: o Path e os ExtraPaths do mesmo evento. Um
		// caminho que falha não faz os seguintes se perderem: o primeiro erro
		// volta depois do laço.
		var first error
		for _, p := range append([]string{t.Path}, t.ExtraPaths...) {
			if p == "" {
				continue
			}
			path, err := c.projectRelative(sess, p)
			if err != nil {
				if first == nil {
					first = err
				}
				continue
			}
			c.Event(sess.ID, kind, map[string]any{"path": path}, ev.At)
		}
		return first
	case ToolCommand:
		data := map[string]any{"command": t.Command}
		if t.ExitCode != nil {
			data["exit_code"] = *t.ExitCode
		}
		c.Event(sess.ID, domain.EvCommand, data, ev.At)
		c.followBranch(sess, true)
	}
	return nil
}

// Event grava um evento da sessão e avisa o stream. Falha só vai para o log:
// o hook nunca quebra o agente por causa de um evento.
func (c *Core) Event(sessionID, kind string, data map[string]any, at time.Time) {
	b, err := json.Marshal(data)
	if err == nil {
		err = c.st.AddEvent(domain.Event{SessionID: sessionID, Kind: kind, Data: b, At: at})
	}
	if err != nil {
		c.logf("evento %s da sessão %s: %v", kind, sessionID, err)
		return
	}
	c.publish("sessions")
}

func (c *Core) publish(kinds ...string) {
	if c.deps.Publish == nil {
		return
	}
	for _, k := range kinds {
		c.deps.Publish(k)
	}
}

// logf registra uma falha do hook com o nome do agente.
func (c *Core) logf(format string, args ...any) {
	log.Printf("hook "+c.d.Name()+": "+format, args...)
}
