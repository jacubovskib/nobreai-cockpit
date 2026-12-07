package accounts

import (
	"fmt"
	"math"
	"sort"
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

// Switch descreve a troca de conta de uma sessão.
type Switch struct {
	SessionID string `json:"session_id"`
	CardKey   string `json:"card_key"`
	From      string `json:"from"`
	To        string `json:"to"`
	Window    string `json:"window"` // "five_hour" | "seven_day"
	// WindowResetsAt é o resets_at da janela que disparou a oferta (nil = a
	// leitura não trazia): a recusada ou cancelada não atravessa essa janela.
	WindowResetsAt *time.Time  `json:"window_resets_at,omitempty"`
	Pct            float64     `json:"pct"`
	Platform       bool        `json:"platform"` // sessão num terminal da plataforma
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

// Offer cria a troca da sessão. Se já existe: pending/held/running/done/failed
// → false; com sw.Pct >= 100, cancelled ou refused ainda não forçada → volta
// a pending com Forced=true (e sem o motivo da recusa). Uma cancelled ou
// refused que já foi forçada não volta: força só uma vez, sem repetir a cada
// leitura em 100% (nem depois de Dispensar a recusada forçada).
func (b *SwitchBook) Offer(sw Switch) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if cur, ok := b.m[sw.SessionID]; ok {
		if sw.Pct >= 100 && !cur.Forced && (cur.State == SwitchCancelled || cur.State == SwitchRefused) {
			cur.State = SwitchPending
			cur.Forced = true
			cur.Pct = sw.Pct
			cur.Error = ""
			return true
		}
		return false
	}
	sw.State = SwitchPending
	if sw.CreatedAt.IsZero() {
		sw.CreatedAt = time.Now()
	}
	b.m[sw.SessionID] = &sw
	return true
}

// Cancel cancela uma troca pending/held/refused.
func (b *SwitchBook) Cancel(sessionID string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	cur, ok := b.m[sessionID]
	if !ok || (cur.State != SwitchPending && cur.State != SwitchHeld && cur.State != SwitchRefused) {
		return false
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
		cur.State = SwitchCancelled
		return true
	case SwitchCancelled, SwitchFailed, SwitchDone:
		delete(b.m, sessionID)
		return true
	}
	return false
}

// DropBelowLimit tira do livro uma troca refused ou cancelled porque a conta de
// origem voltou abaixo do limite ou a janela da oferta reiniciou: a recusada
// não tem mais o que fazer e a cancelada (pelo usuário ou recusada dispensada)
// valia só pela janela; uma nova oferta volta a valer. false nos outros
// estados ou sem troca.
func (b *SwitchBook) DropBelowLimit(sessionID string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if cur, ok := b.m[sessionID]; ok && (cur.State == SwitchRefused || cur.State == SwitchCancelled) {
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
	if errMsg != "" {
		cur.State = SwitchFailed
		cur.Error = errMsg
		return
	}
	cur.State = SwitchDone
	cur.Error = ""
}

// TurnEnd decide o que fazer no fim de um turno da sessão.
func (b *SwitchBook) TurnEnd(sessionID string, stopActive, needsWhereStopped bool) (hold string, handled bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	cur, ok := b.m[sessionID]
	if !ok || !cur.Platform || (cur.State != SwitchPending && cur.State != SwitchHeld) {
		return "", false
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
