// Package codex é o adaptador do Codex CLI (`codex`): o driver do núcleo de
// sessões (agentcore) que traduz os ganchos do Codex (no formato dos do
// Claude Code) e responde no mesmo JSON do Claude.
package codex

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
	"github.com/nobretech/nobreai-cockpit/internal/agentcore"
	"github.com/nobretech/nobreai-cockpit/internal/launch"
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

	// wg acompanha o trabalho em segundo plano (leitura do histórico); quit
	// fecha no Wait e impede leituras novas.
	wg       sync.WaitGroup
	quit     chan struct{}
	quitOnce sync.Once

	// planRead serializa a leitura das janelas do plano por sessão (chave: id
	// da sessão no Cockpit, valor *sync.Mutex).
	planRead sync.Map
}

var (
	_ adapter.Adapter  = (*Adapter)(nil)
	_ adapter.Resumer  = (*Adapter)(nil)
	_ agentcore.Driver = (*Adapter)(nil)
	_ agentcore.Guide  = (*Adapter)(nil)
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
		quit:    make(chan struct{}),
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

// HandleHook trata o gancho repassado pelo `nobre hook codex <Evento>`.
func (a *Adapter) HandleHook(ctx context.Context, h adapter.HookCall) (adapter.HookReply, error) {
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
	a.quitOnce.Do(func() { close(a.quit) })
	a.wg.Wait()
}

// Binary acha o `codex` no PATH ou em ~/.local/bin. Provisório: a Tarefa 5
// (instalação e saúde) o completa.
func (a *Adapter) Binary() string {
	if lp := launch.LookPathIn("codex", os.Getenv("PATH")); lp != "" {
		if abs, err := filepath.Abs(lp); err == nil {
			return abs
		}
	}
	home, _ := os.UserHomeDir()
	if home == "" {
		return ""
	}
	lb := filepath.Join(home, ".local", "bin", adapter.ExeName("codex"))
	if adapter.IsExecutableFile(lb) {
		return lb
	}
	return ""
}

// Detect diz só se o `codex` existe. Provisório: a Tarefa 5 traz a versão e o
// checklist de saúde.
func (a *Adapter) Detect() adapter.Detection {
	bin := a.Binary()
	return adapter.Detection{Found: bin != "", Path: bin, Checks: []adapter.Check{}}
}

// Install ainda não instala nada. Provisório: a Tarefa 5 grava os ganchos, a
// regra de liberação e as instruções.
func (a *Adapter) Install() (adapter.InstallReport, error) {
	return adapter.InstallReport{Changed: []string{}, Messages: []string{}}, errors.New("instalação do Codex ainda não disponível")
}
