// Package adapter define a interface dos adaptadores de agente (Claude Code,
// Codex, Kiro): hooks, detecção, instalação e comando de lançamento.
package adapter

import (
	"context"
	"encoding/json"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/gitinfo"
)

// Adapter traduz um agente de IA para o Cockpit.
type Adapter interface {
	Name() string
	// ProcessNames são os nomes de processo usados para achar o PID do agente.
	ProcessNames() []string
	HandleHook(ctx context.Context, h HookCall) (HookReply, error)
	Detect() Detection
	Install() (InstallReport, error)
	// Binary é o caminho absoluto do CLI do agente, sem resolver symlinks (o
	// nome do processo tem de bater com ProcessNames); "" = não encontrado.
	Binary() string
	// LaunchCommand devolve o argv que inicia o agente bin (vindo de Binary)
	// com o prompt inicial.
	LaunchCommand(bin, initialPrompt string) []string
}

// Resumer é opcional: adaptador que sabe reabrir uma conversa anterior pelo
// id de sessão do provedor (ou abrir sem prompt quando sessionID é vazio).
type Resumer interface {
	ResumeCommand(bin, sessionID string) []string
}

// ResumeCommand devolve o argv para reabrir uma sessão do agente (usando
// Resumer quando implementado, ou só bin como fallback).
func ResumeCommand(ad Adapter, bin, sessionID string) []string {
	if r, ok := ad.(Resumer); ok {
		return r.ResumeCommand(bin, sessionID)
	}
	return []string{bin}
}

// StatusLiner é opcional: adaptador cuja status line o Cockpit integra. Fica
// fora de Install() porque mexe num comando do usuário: só com pedido explícito.
type StatusLiner interface {
	InstallStatusLine() (InstallReport, error)
	UninstallStatusLine() (InstallReport, error)
}

// InstallPlanner é opcional: calcula o que Install mudaria, sem escrever.
type InstallPlanner interface {
	PlanInstall() (InstallReport, error)
}

// SetupInstaller é opcional: o adaptador cuja integração o `nobre setup`
// instala sozinho, no passo de cada agente (sem ele, o setup não mexe no
// agente). nobre é o caminho do nobre que roda, gravado nos hooks; com dry
// só informa. Cada mensagem vira uma linha do checklist; o agente ausente na
// máquina não é erro: uma mensagem dizendo que pulou.
type SetupInstaller interface {
	SetupInstall(nobre string, dry bool) (InstallReport, error)
}

// SetupUninstaller é opcional: desfaz no `nobre setup --remover` o que
// SetupInstall instalou. dry só informa.
type SetupUninstaller interface {
	SetupUninstall(dry bool) (InstallReport, error)
}

// HookCall é a chamada de hook repassada pelo `nobre hook`.
type HookCall struct {
	Event    string            `json:"event"`
	Payload  json.RawMessage   `json:"payload"`
	AgentPID int               `json:"agent_pid"`
	Env      map[string]string `json:"env"`
}

// HookReply é o que o `nobre hook` imprime (Stdout no stdout, Stderr no
// stderr) e o código com que sai.
type HookReply struct {
	Stdout string `json:"stdout"`
	Stderr string `json:"stderr,omitempty"`
	Exit   int    `json:"exit"`
}

// Deps são as dependências injetadas nos adaptadores.
type Deps struct {
	Now     func() time.Time
	Git     gitinfo.GitInfo
	Publish func(kind string)
	// IgnoreDir é a pasta (absoluta e sem symlinks) cujos hooks o núcleo
	// ignora: os da própria pasta e das subpastas, e todos os da sessão do
	// agente que já mandou um de lá. São as perguntas do centro de
	// conhecimento, que nunca viram sessão. Vazio = nenhuma.
	IgnoreDir string
	// AccountSwitch decide, no fim de turno do Claude, a troca de conta
	// pendente da sessão. nil = desligado.
	AccountSwitch AccountSwitcher
	// Activity guarda o estado de cada agente (implementando, aguardando,
	// concluido) por PID. nil = desligado.
	Activity ActivityRecorder
}

// ActivityRecorder é o que os hooks usam para marcar o estado do agente. Só
// memória: nunca espera rede.
type ActivityRecorder interface {
	// Mark grava o estado do PID e diz se mudou.
	Mark(pid int, state string, at time.Time) bool
	// Forget esquece o PID.
	Forget(pid int)
}

// AccountSwitcher é o livro de trocas de conta pendentes, visto pelo núcleo
// dos ganchos. TurnEnd devolve o texto que segura o turno (para registrar
// "Onde parei") e se tratou o fim de turno; SessionEnded limpa a sessão.
type AccountSwitcher interface {
	TurnEnd(sessionID string, stopActive, needsWhereStopped bool) (hold string, handled bool)
	SessionEnded(sessionID string)
}

// Detection descreve o agente encontrado na máquina.
type Detection struct {
	Found   bool    `json:"found"`
	Path    string  `json:"path"`
	Version string  `json:"version"`
	Checks  []Check `json:"checks"`
}

// Check é um item do checklist de saúde do agente.
type Check struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
	OK     bool   `json:"ok"`
	// Code explica a falha: "missing", "outdated", "dead_binary", "unreadable",
	// "no_settings" (o arquivo de configuração não existe), "not_found",
	// "pending" (falta uma ação do usuário no agente, como aprovar os ganchos)
	// ou "logged_out" (o agente está sem login). Vazio quando OK.
	Code string `json:"code,omitempty"`
	// State resume o estado do próprio item (o comando da status line, a data
	// e o tamanho da skill...): entra na impressão de "Ignorar", para que só
	// uma mudança nele traga o alerta de volta.
	State string `json:"-"`
}

// InstallReport resume o que Install alterou.
type InstallReport struct {
	Changed  []string `json:"changed"`
	Backup   string   `json:"backup"`
	Messages []string `json:"messages"`
}
