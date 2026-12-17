// Package codex é o adaptador do Codex CLI (`codex`): o driver do núcleo de
// sessões (agentcore) que traduz os ganchos do Codex (no formato dos do
// Claude Code) e responde no mesmo JSON do Claude.
package codex

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
	"github.com/nobretech/nobreai-cockpit/internal/agentcore"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

// Adapter implementa adapter.Adapter para o Codex CLI.
type Adapter struct {
	st      *store.Store
	core    *agentcore.Core
	now     func() time.Time
	publish func(kind string)

	// usageMu protege usage: o uso de cada chamada de modelo (PostModelRequest)
	// por id da sessão no Codex, até ser consumido por takeUsage.
	usageMu sync.Mutex
	usage   map[string][]modelUsage

	// ctxMu serializa a gravação dos turnos de contexto (leitura do último
	// turno e gravação do próximo).
	ctxMu sync.Mutex

	// wg acompanha o trabalho em segundo plano (leitura do histórico). bgMu
	// protege bgClosed e o wg.Add: depois do Wait nada novo começa.
	wg       sync.WaitGroup
	bgMu     sync.Mutex
	bgClosed bool

	// planRead serializa a leitura das janelas do plano por sessão (chave: id
	// da sessão no Cockpit, valor *sync.Mutex); a entrada sai no fim da sessão.
	planRead sync.Map

	// paths são os arquivos que o instalador e a saúde usam; nobreMu os
	// protege (Paths.Nobre é re-resolvido a cada instalação).
	nobreMu sync.Mutex
	paths   Paths

	// run executa o codex (--version, login status); os testes o trocam e
	// nunca executam o binário de verdade.
	run func(ctx context.Context, bin string, args ...string) ([]byte, error)

	// seenMu protege o registro da chegada dos ganchos (hooks_trusted): seen
	// é o último horário de cada evento; saved, o último gravado no KV.
	seenMu     sync.Mutex
	seen       map[string]time.Time
	saved      map[string]time.Time
	seenLoaded bool
}

var (
	_ adapter.Adapter          = (*Adapter)(nil)
	_ adapter.Resumer          = (*Adapter)(nil)
	_ adapter.InstallPlanner   = (*Adapter)(nil)
	_ adapter.SetupInstaller   = (*Adapter)(nil)
	_ adapter.SetupUninstaller = (*Adapter)(nil)
	_ agentcore.Driver         = (*Adapter)(nil)
	_ agentcore.Guide          = (*Adapter)(nil)
)

// New cria o adaptador. deps.Now nil vira time.Now; Git e Publish podem ser
// nil. Com st nil (só nomes de processo e instalação no `nobre`) nenhum hook
// pode ser tratado.
func New(st *store.Store, deps adapter.Deps) *Adapter {
	a := &Adapter{
		st:      st,
		now:     deps.Now,
		publish: deps.Publish,
		usage:   map[string][]modelUsage{},
		paths:   DefaultPaths(),
		run:     runCLI,
		seen:    map[string]time.Time{},
		saved:   map[string]time.Time{},
	}
	if a.now == nil {
		a.now = time.Now
	}
	a.core = agentcore.New(st, deps, a)
	return a
}

func (a *Adapter) Name() string { return "codex" }

// ProcessNames: o processo do Codex CLI é `codex`, pai direto dos ganchos e
// do shell das ferramentas.
func (a *Adapter) ProcessNames() []string { return []string{"codex"} }

// SessionEnv é a variável com o id da sessão que o Codex passa ao shell do
// agente (os ganchos recebem o id no stdin).
func (a *Adapter) SessionEnv() string { return "CODEX_THREAD_ID" }

// HandleHook trata o gancho repassado pelo `nobre hook codex <Evento>`. A
// chegada fica registrada antes, qualquer que seja o resultado: é a prova de
// que o usuário aprovou os ganchos no Codex (hooks_trusted).
func (a *Adapter) HandleHook(ctx context.Context, h adapter.HookCall) (adapter.HookReply, error) {
	ev := h.Event
	if ev == "" {
		var p struct {
			HookEventName string `json:"hook_event_name"`
		}
		_ = json.Unmarshal(h.Payload, &p)
		ev = p.HookEventName
	}
	a.noteHook(ev)
	return a.core.Handle(ctx, h)
}

// GuideName: as instruções do nobre ficam no AGENTS.md global do Codex
// (agentcore.Guide).
func (a *Adapter) GuideName() string {
	return "as instruções do Cockpit no AGENTS.md do Codex"
}

// LaunchCommand abre a conversa interativa do Codex com o prompt inicial.
func (a *Adapter) LaunchCommand(bin, initialPrompt string) []string {
	if initialPrompt == "" {
		return []string{bin}
	}
	return []string{bin, initialPrompt}
}

// ResumeCommand retoma uma sessão do Codex pelo id (o session_id não muda), ou
// abre uma conversa sem prompt quando sessionID é vazio.
func (a *Adapter) ResumeCommand(bin, sessionID string) []string {
	if sessionID == "" {
		return []string{bin}
	}
	return []string{bin, "resume", sessionID}
}

// Wait impede leituras novas em segundo plano e espera as em andamento
// terminarem (antes de fechar o banco).
func (a *Adapter) Wait() {
	a.bgMu.Lock()
	a.bgClosed = true
	a.bgMu.Unlock()
	a.wg.Wait()
}

// goBackground roda f em segundo plano, a menos que o Wait já tenha
// começado (aí não roda nada).
func (a *Adapter) goBackground(f func()) {
	a.bgMu.Lock()
	if a.bgClosed {
		a.bgMu.Unlock()
		return
	}
	a.wg.Add(1)
	a.bgMu.Unlock()
	go func() {
		defer a.wg.Done()
		f()
	}()
}
