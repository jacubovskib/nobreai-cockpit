// Package agy é o adaptador do Antigravity CLI (`agy`): o driver do núcleo de
// sessões (agentcore) que traduz os hooks do `agy`, formata as respostas em
// JSON, instala o plugin global em ~/.gemini/config/plugins/nobreai-cockpit e
// lê uso e contexto do transcript_full.jsonl.
package agy

import (
	"context"
	"sync"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
	"github.com/nobretech/nobreai-cockpit/internal/agentcore"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

// Adapter implementa adapter.Adapter para o Antigravity CLI (`agy`).
type Adapter struct {
	st      *store.Store
	core    *agentcore.Core
	now     func() time.Time
	paths   Paths
	nobreMu sync.Mutex
	publish func(kind string)

	// stateMu protege heldTurn (Stop segurou o turno e o próximo PreInvocation
	// é continuação, não prompt novo) e pendingCtx (avisos de PostToolUse que
	// o agy não aceita na resposta do PostToolUse e entram no próximo
	// PreInvocation).
	stateMu    sync.Mutex
	heldTurn   map[string]bool
	pendingCtx map[string][]string

	// ingest serializa a leitura do histórico por sessão (chave: id da sessão,
	// valor: *sync.Mutex); wg acompanha as leituras em andamento.
	ingest   sync.Map
	wg       sync.WaitGroup
	retries  []time.Duration
	quit     chan struct{}
	quitOnce sync.Once

	// quotaMu serializa a coleta de cota (`agy usage --json`) e protege
	// lastQuotaAt e quotaActive; runUsage pode ser substituído nos testes.
	quotaMu     sync.Mutex
	quotaActive bool
	lastQuotaAt time.Time
	runUsage    func(ctx context.Context, bin string) ([]byte, error)
}

var (
	_ adapter.Adapter          = (*Adapter)(nil)
	_ adapter.InstallPlanner   = (*Adapter)(nil)
	_ adapter.SetupInstaller   = (*Adapter)(nil)
	_ adapter.SetupUninstaller = (*Adapter)(nil)
	_ agentcore.Driver         = (*Adapter)(nil)
	_ agentcore.Guide          = (*Adapter)(nil)
	_ agentcore.Ingester       = (*Adapter)(nil)
	_ agentcore.Observer       = (*Adapter)(nil)
)

// New cria o adaptador. deps.Now nil vira time.Now; Git e Publish podem ser
// nil. Com st nil (só nomes de processo e instalação no `nobre`) nenhum hook
// pode ser tratado.
func New(st *store.Store, deps adapter.Deps) *Adapter {
	a := &Adapter{
		st:         st,
		paths:      DefaultPaths(),
		now:        deps.Now,
		publish:    deps.Publish,
		heldTurn:   map[string]bool{},
		pendingCtx: map[string][]string{},
		retries:    []time.Duration{time.Second},
		quit:       make(chan struct{}),
	}
	if a.now == nil {
		a.now = time.Now
	}
	a.core = agentcore.New(st, deps, a)
	return a
}

func (a *Adapter) Name() string { return "agy" }

// ProcessNames: o processo principal do Antigravity CLI é `agy`.
func (a *Adapter) ProcessNames() []string { return []string{"agy"} }

// SessionEnv é a variável com o id da conversa que o agy passa aos hooks e aos
// comandos de shell do agente.
func (a *Adapter) SessionEnv() string { return "ANTIGRAVITY_CONVERSATION_ID" }

// HandleHook trata o hook repassado pelo `nobre hook agy <Evento>`.
func (a *Adapter) HandleHook(ctx context.Context, h adapter.HookCall) (adapter.HookReply, error) {
	return a.core.Handle(ctx, h)
}

// GuideName: as instruções do nobre ficam nas regras do plugin do Antigravity
// (agentcore.Guide).
func (a *Adapter) GuideName() string {
	return "as instruções do Cockpit nas regras do Antigravity"
}

// LaunchCommand abre uma sessão interativa do agy com o prompt inicial (-i).
func (a *Adapter) LaunchCommand(bin, initialPrompt string) []string {
	if initialPrompt == "" {
		return []string{bin}
	}
	return []string{bin, "-i", initialPrompt}
}

// ResumeCommand retoma uma conversa existente do agy pelo id, ou abre uma
// sessão interativa sem prompt quando sessionID é vazio.
func (a *Adapter) ResumeCommand(bin, sessionID string) []string {
	if sessionID == "" {
		return []string{bin}
	}
	return []string{bin, "--resume", sessionID}
}

func (a *Adapter) markHeldTurn(sessionID string) {
	if sessionID == "" {
		return
	}
	a.stateMu.Lock()
	a.heldTurn[sessionID] = true
	a.stateMu.Unlock()
}

func (a *Adapter) consumeHeldTurn(sessionID string) bool {
	if sessionID == "" {
		return false
	}
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	if !a.heldTurn[sessionID] {
		return false
	}
	delete(a.heldTurn, sessionID)
	return true
}

func (a *Adapter) enqueueContext(sessionID string, parts []string) {
	if sessionID == "" || len(parts) == 0 {
		return
	}
	a.stateMu.Lock()
	a.pendingCtx[sessionID] = append(a.pendingCtx[sessionID], parts...)
	a.stateMu.Unlock()
}

func (a *Adapter) drainContext(sessionID string) []string {
	if sessionID == "" {
		return nil
	}
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	got := a.pendingCtx[sessionID]
	delete(a.pendingCtx, sessionID)
	return got
}
