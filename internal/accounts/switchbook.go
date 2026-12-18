package accounts

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

// SwitchState é o estado de uma troca de conta pendente.
type SwitchState string

const (
	SwitchPending   SwitchState = "pending"
	SwitchHeld      SwitchState = "held"
	SwitchCancelled SwitchState = "cancelled"
	SwitchRunning   SwitchState = "running"
	SwitchDone      SwitchState = "done"
	SwitchFailed    SwitchState = "failed"
	// SwitchRefused: a troca falhou antes de qualquer efeito (sem conta, card
	// aberto em outra sessão, limite de terminais, Continuar recusado); fica
	// visível com o motivo em Error até Tentar de novo (volta a pendente) ou
	// Dispensar (vira cancelada).
	SwitchRefused SwitchState = "refused"
)

// ErrSwitchRunning indica que a sessão já está no meio de uma troca de conta.
var ErrSwitchRunning = errors.New("a troca já começou")

// Switch descreve a troca de conta de uma sessão.
type Switch struct {
	SessionID string `json:"session_id"`
	CardKey   string `json:"card_key"`
	From      string `json:"from"`
	To        string `json:"to"`
	FromAgent string `json:"from_agent,omitempty"`
	ToAgent   string `json:"to_agent,omitempty"`
	Window    string `json:"window"` // "five_hour" | "seven_day"
	// WindowResetsAt é o resets_at da janela que disparou a oferta (nil = a
	// leitura não trazia): a recusada ou cancelada não atravessa essa janela.
	WindowResetsAt *time.Time  `json:"window_resets_at,omitempty"`
	Pct            float64     `json:"pct"`
	Platform       bool        `json:"platform"` // sessão num terminal da plataforma
	Manual         bool        `json:"manual"`
	TerminalID     string      `json:"terminal_id"`
	Pinned         bool        `json:"pinned"`
	Notice         string      `json:"notice"`
	OverLimit      bool        `json:"-"`
	State          SwitchState `json:"state"`
	Forced         bool        `json:"forced"` // cancelada e forçada ao chegar em 100%
	OldTerminalID  string      `json:"old_terminal_id"`
	NewTerminalID  string      `json:"new_terminal_id"`
	Error          string      `json:"error"`
	CreatedAt      time.Time   `json:"created_at"`
}

// SwitchBook guarda as trocas pendentes por sessão; seguro para uso concorrente.
type SwitchBook struct {
	mu   sync.Mutex
	m    map[string]*Switch
	exec func(Switch)
}

func NewSwitchBook() *SwitchBook {
	return &SwitchBook{m: map[string]*Switch{}}
}

// SetExecutor define quem executa a troca quando ela inicia.
func (b *SwitchBook) SetExecutor(f func(Switch)) {
	b.mu.Lock()
	b.exec = f
	b.mu.Unlock()
}

// Offer cria a troca da sessão. Entradas done/failed sem Pinned são
// substituídas. done com Pinned só aceita oferta em 100% da conta escolhida
// (cur.To), virando oferta nova pending com Forced=true. Com sw.Pct >= 100,
// cancelled ou refused ainda não forçada → volta a pending com Forced=true.
func (b *SwitchBook) Offer(sw Switch) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if cur, ok := b.m[sw.SessionID]; ok {
		if cur.State == SwitchDone && cur.Pinned {
			if sw.Pct >= 100 && sw.From == cur.To {
				sw.State = SwitchPending
				sw.Forced = true
				sw.Manual = false
				sw.Pinned = false
				if sw.CreatedAt.IsZero() {
					sw.CreatedAt = time.Now()
				}
				b.m[sw.SessionID] = &sw
				return true
			}
			return false
		}
		if (cur.State == SwitchDone || cur.State == SwitchFailed) && !cur.Pinned {
			sw.State = SwitchPending
			if sw.CreatedAt.IsZero() {
				sw.CreatedAt = time.Now()
			}
			b.m[sw.SessionID] = &sw
			return true
		}
		if sw.Pct >= 100 && !cur.Forced && (cur.State == SwitchCancelled || cur.State == SwitchRefused) {
			cur.State = SwitchPending
			cur.Forced = true
			cur.Pct = sw.Pct
			cur.Error = ""
			return true
		}
		return false
	}
	// Troca de provider (ex.: agy -> claude) cria um novo session_id no mesmo
	// terminal: respeita o Pinned gravado para esse terminal_id até 100%.
	if sw.TerminalID != "" {
		for oldID, pin := range b.m {
			if pin.State == SwitchDone && pin.Pinned && pin.TerminalID == sw.TerminalID && pin.To == sw.From {
				if sw.Pct < 100 {
					return false
				}
				delete(b.m, oldID)
				sw.State = SwitchPending
				sw.Forced = true
				sw.Manual = false
				sw.Pinned = false
				if sw.CreatedAt.IsZero() {
					sw.CreatedAt = time.Now()
				}
				b.m[sw.SessionID] = &sw
				return true
			}
		}
	}
	sw.State = SwitchPending
	if sw.CreatedAt.IsZero() {
		sw.CreatedAt = time.Now()
	}
	b.m[sw.SessionID] = &sw
	return true
}

// Request registra um pedido manual de troca para a sessão, substituindo
// qualquer entrada que não esteja running.
func (b *SwitchBook) Request(sw Switch) (Switch, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if cur, ok := b.m[sw.SessionID]; ok && cur.State == SwitchRunning {
		return Switch{}, ErrSwitchRunning
	}
	sw.Manual = true
	sw.Platform = true
	sw.State = SwitchPending
	sw.Forced = false
	sw.Pinned = false
	sw.Notice = ""
	sw.Error = ""
	sw.OldTerminalID = ""
	sw.NewTerminalID = ""
	if sw.CreatedAt.IsZero() {
		sw.CreatedAt = time.Now()
	}
	b.m[sw.SessionID] = &sw
	return sw, nil
}

// Cancel cancela uma troca pending/held/refused. Entradas manuais saem do livro.
func (b *SwitchBook) Cancel(sessionID string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	cur, ok := b.m[sessionID]
	if !ok || (cur.State != SwitchPending && cur.State != SwitchHeld && cur.State != SwitchRefused) {
		return false
	}
	if cur.Manual {
		delete(b.m, sessionID)
		return true
	}
	cur.State = SwitchCancelled
	return true
}

func (b *SwitchBook) Get(sessionID string) (Switch, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	cur, ok := b.m[sessionID]
	if !ok {
		return Switch{}, false
	}
	return *cur, true
}

// List devolve as trocas ordenadas por criação.
func (b *SwitchBook) List() []Switch {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]Switch, 0, len(b.m))
	for _, s := range b.m {
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].SessionID < out[j].SessionID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out
}

// SessionEnded remove a troca se estiver pending/held/cancelled/refused.
func (b *SwitchBook) SessionEnded(sessionID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if cur, ok := b.m[sessionID]; ok {
		switch cur.State {
		case SwitchPending, SwitchHeld, SwitchCancelled, SwitchRefused:
			delete(b.m, sessionID)
		}
	}
}

// Start marca running e roda o executor numa goroutine; false se não estava pending/held.
func (b *SwitchBook) Start(sessionID string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.startLocked(sessionID)
}

func (b *SwitchBook) startLocked(sessionID string) bool {
	cur, ok := b.m[sessionID]
	if !ok || (cur.State != SwitchPending && cur.State != SwitchHeld) {
		return false
	}
	cur.State = SwitchRunning
	if b.exec != nil {
		go b.exec(*cur)
	}
	return true
}

// Claim marca running uma troca pending/held/cancelled sem rodar o executor:
// é a reabertura pedida pelo usuário (sessão num terminal do sistema), feita
// por quem chama. false se não havia troca nesses estados.
func (b *SwitchBook) Claim(sessionID string) (Switch, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	cur, ok := b.m[sessionID]
	if !ok || (cur.State != SwitchPending && cur.State != SwitchHeld && cur.State != SwitchCancelled) {
		return Switch{}, false
	}
	cur.State = SwitchRunning
	return *cur, true
}

// SetTarget grava, numa troca running, a conta de destino calculada na hora e
// o terminal da plataforma que será fechado ("" = nenhum).
func (b *SwitchBook) SetTarget(sessionID, to, oldTerminalID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if cur, ok := b.m[sessionID]; ok && cur.State == SwitchRunning {
		cur.To = to
		cur.OldTerminalID = oldTerminalID
	}
}

// SetStarted registra o terminal antigo e o novo numa troca running e atualiza
// TerminalID para o novo terminal.
func (b *SwitchBook) SetStarted(sessionID, oldTerminalID, newTerminalID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if cur, ok := b.m[sessionID]; ok && cur.State == SwitchRunning {
		cur.OldTerminalID = oldTerminalID
		cur.NewTerminalID = newTerminalID
		if newTerminalID != "" {
			cur.TerminalID = newTerminalID
		}
	}
}

// SetNotice registra um aviso informativo na troca (ex.: memória ou reserva).
// Se já houver aviso diferente, junta os dois para não perder informação.
func (b *SwitchBook) SetNotice(sessionID, notice string) {
	if notice == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if cur, ok := b.m[sessionID]; ok {
		if cur.Notice == "" {
			cur.Notice = notice
		} else if !strings.Contains(cur.Notice, notice) {
			cur.Notice = cur.Notice + " " + notice
		}
	}
}

// ClearOverLimit remove a marca de conta acima do limite numa troca running
// (usado quando a reserva devolve um terminal sem card para a conta original).
func (b *SwitchBook) ClearOverLimit(sessionID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if cur, ok := b.m[sessionID]; ok && cur.State == SwitchRunning {
		cur.OverLimit = false
	}
}

// Drop tira do livro, sem aviso, uma troca running que deixou de fazer sentido
// antes de qualquer efeito (a conta de origem voltou abaixo do limite): a
// sessão segue como estava e uma nova oferta volta a valer. As outras falhas
// sem efeito usam Refuse. Outros estados não mudam.
func (b *SwitchBook) Drop(sessionID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if cur, ok := b.m[sessionID]; ok && cur.State == SwitchRunning {
		delete(b.m, sessionID)
	}
}

// Refuse marca recusada, com o motivo, uma troca running que falhou antes de
// qualquer efeito: a sessão segue como estava e o terminal antigo não foi
// fechado (sai OldTerminalID). Outros estados não mudam.
func (b *SwitchBook) Refuse(sessionID, reason string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if cur, ok := b.m[sessionID]; ok && cur.State == SwitchRunning {
		cur.State = SwitchRefused
		cur.Error = reason
		cur.OldTerminalID = ""
	}
}

// Retry devolve uma troca refused a pending, sem o motivo, e não a inicia:
// quem chama decide (da plataforma, só sem turno aberto; com turno, o fim
// dele volta a segurar uma vez, porque a retenção feita era o estado held).
// false se não estava refused.
func (b *SwitchBook) Retry(sessionID string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	cur, ok := b.m[sessionID]
	if !ok || cur.State != SwitchRefused {
		return false
	}
	cur.State = SwitchPending
	cur.Error = ""
	return true
}

// Dismiss esconde uma troca refused, que vira cancelled e segue no livro (sem
// nova oferta abaixo de 100% na janela; a varredura a tira quando a origem
// volta abaixo do limite, quando a janela da oferta reinicia ou quando a
// origem sai do cadastro ou da lista da empresa), e tira do livro uma
// cancelled, failed ou done;
// false nos outros estados (pending/held/running) ou sem troca.
func (b *SwitchBook) Dismiss(sessionID string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	cur, ok := b.m[sessionID]
	if !ok {
		return false
	}
	switch cur.State {
	case SwitchRefused:
		if cur.Manual {
			delete(b.m, sessionID)
			return true
		}
		cur.State = SwitchCancelled
		return true
	case SwitchDone:
		if cur.Pinned {
			cur.Notice = ""
			return true
		}
		delete(b.m, sessionID)
		return true
	case SwitchCancelled, SwitchFailed:
		delete(b.m, sessionID)
		return true
	}
	return false
}

// DropBelowLimit tira do livro uma troca refused, cancelled ou done Pinned
// porque a conta voltou abaixo do limite ou a janela reiniciou.
func (b *SwitchBook) DropBelowLimit(sessionID string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if cur, ok := b.m[sessionID]; ok && (cur.State == SwitchRefused || cur.State == SwitchCancelled || (cur.State == SwitchDone && cur.Pinned)) {
		delete(b.m, sessionID)
		return true
	}
	return false
}

// DropWaiting tira do livro a troca que ainda não rodou: pending, held,
// refused ou cancelled. Serve à troca desligada (limite 0) e à conta de origem
// que saiu do cadastro ou da lista da empresa. A running segue até o fim e as
// terminadas ficam. false nos outros estados ou sem troca.
func (b *SwitchBook) DropWaiting(sessionID string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if cur, ok := b.m[sessionID]; ok {
		switch cur.State {
		case SwitchPending, SwitchHeld, SwitchRefused, SwitchCancelled:
			delete(b.m, sessionID)
			return true
		}
	}
	return false
}

// Finish encerra a troca: failed se errMsg != "", senão done.
func (b *SwitchBook) Finish(sessionID, newTerminalID, errMsg string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	cur, ok := b.m[sessionID]
	if !ok {
		return
	}
	cur.NewTerminalID = newTerminalID
	if newTerminalID != "" {
		cur.TerminalID = newTerminalID
	}
	if errMsg != "" {
		cur.State = SwitchFailed
		cur.Error = errMsg
		return
	}
	cur.State = SwitchDone
	cur.Error = ""
	if cur.OverLimit {
		cur.Pinned = true
	}
}

// EffectiveFromAgent devolve o agente de origem (vazio = "claude").
func (s Switch) EffectiveFromAgent() string {
	if s.FromAgent != "" {
		return s.FromAgent
	}
	return "claude"
}

// EffectiveToAgent devolve o agente de destino (vazio = "claude").
func (s Switch) EffectiveToAgent() string {
	if s.ToAgent != "" {
		return s.ToAgent
	}
	return "claude"
}

// IsProviderChange diz se a troca muda o agente/provider do terminal.
func (s Switch) IsProviderChange() bool {
	return s.EffectiveFromAgent() != s.EffectiveToAgent()
}

// TurnEnd decide o que fazer no fim de um turno da sessão.
func (b *SwitchBook) TurnEnd(sessionID string, stopActive, needsWhereStopped bool) (hold string, handled bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	cur, ok := b.m[sessionID]
	if !ok || !cur.Platform || (cur.State != SwitchPending && cur.State != SwitchHeld) {
		return "", false
	}
	if cur.Manual {
		if cur.IsProviderChange() && cur.State == SwitchPending && !stopActive && needsWhereStopped && cur.CardKey != "" {
			cur.State = SwitchHeld
			return HoldProviderText(*cur), true
		}
		b.startLocked(sessionID)
		return "", true
	}
	if cur.State == SwitchPending && !stopActive && needsWhereStopped {
		cur.State = SwitchHeld
		return HoldText(*cur), true
	}
	b.startLocked(sessionID)
	return "", true
}

// HoldText é a instrução dada à sessão antes de trocar de conta.
func HoldText(sw Switch) string {
	win := "de 5h"
	if sw.Window == "seven_day" {
		win = "semanal"
	}
	return fmt.Sprintf(`NobreAI Cockpit: a conta do Claude "%s" chegou a %d%% do limite %s. Ao fim deste turno o card %s reabre na conta "%s". Registre agora onde parou com nobre note "<onde parei>" e encerre o turno sem começar outra tarefa.`,
		sw.From, int(math.Round(sw.Pct)), win, sw.CardKey, sw.To)
}

// HoldProviderText é a instrução dada à sessão antes de trocar para outro agente.
func HoldProviderText(sw Switch) string {
	target := sw.EffectiveToAgent()
	switch target {
	case "claude":
		if sw.To != "" {
			target = fmt.Sprintf(`Claude (%s)`, sw.To)
		} else {
			target = "Claude"
		}
	case "agy":
		target = "Antigravity"
	case "kiro":
		target = "Kiro"
	case "codex":
		target = "Codex"
	}
	return fmt.Sprintf(`NobreAI Cockpit: a troca deste terminal para %s foi pedida. Ao fim deste turno o card %s reabre no novo agente. Registre agora onde parou com nobre note "<onde parei>" e encerre o turno sem começar outra tarefa.`,
		target, sw.CardKey)
}
