package scrum

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

// State é o estado de produto do item (R2). Calculado na leitura, nunca gravado.
type State string

const (
	StateAFazer      State = "a_fazer"
	StateEmAndamento State = "em_andamento"
	StateRevisao     State = "revisao"
	StateConcluido   State = "concluido"
)

// ImplCard é um card de implementação não cancelado, visto pela regra.
type ImplCard struct {
	Key, LocalKey string
	Column        domain.Column
	Live          bool
	LastSeen      *time.Time // última notícia do dispositivo dono
	PauseReason   string
	OwnerID       int64
	ReviewSince   *time.Time // última entrada em revisao (card_changes de column)
	UpdatedAt     time.Time  // ordena "mais recente"
}

// ProductState aplica a R2; a primeira linha que vale decide.
func ProductState(acceptedAt *time.Time, impl []ImplCard) State {
	if acceptedAt != nil {
		return StateConcluido
	}
	if len(impl) == 0 {
		return StateAFazer
	}
	allReview, allBacklog := true, true
	for _, c := range impl {
		if c.Column != domain.Revisao && c.Column != domain.Concluido {
			allReview = false
		}
		if c.Column != domain.Backlog {
			allBacklog = false
		}
	}
	switch {
	case allReview:
		return StateRevisao
	case allBacklog:
		return StateAFazer
	}
	return StateEmAndamento
}

type SignalInput struct {
	AcceptedAt   *time.Time
	AcceptedBy   int64
	State        State
	Impl         []ImplCard
	Now          time.Time
	StaleAfter   time.Duration
	POID         *int64
	AssigneeID   *int64
	AssignedAt   *time.Time
	CreatedBy    int64
	CreatedLabel string // originLabel do item
}

type Signal struct {
	Kind     string     `json:"kind"` // aceito | ao_vivo | sem_noticia | aguardando_aceite | pausado | atribuida | aberto
	Dot      string     `json:"dot"`  // cinza | verde | amarela
	LocalKey string     `json:"local_key,omitempty"`
	MemberID *int64     `json:"member_id,omitempty"` // quem aceitou, PO, responsável ou criador
	Since    *time.Time `json:"since,omitempty"`
	Reason   string     `json:"reason,omitempty"` // motivo da pausa ou "sessão encerrada"
	Origin   string     `json:"origin,omitempty"` // só em "aberto"
}

// mostRecent devolve o card de UpdatedAt maior (o primeiro em caso de empate).
func mostRecent(cards []ImplCard) ImplCard {
	best := cards[0]
	for _, c := range cards[1:] {
		if c.UpdatedAt.After(best.UpdatedAt) {
			best = c
		}
	}
	return best
}

// ItemSignal monta a linha de sinal da Tela 1; a primeira regra que vale decide.
func ItemSignal(in SignalInput) Signal {
	if in.AcceptedAt != nil {
		by := in.AcceptedBy
		return Signal{Kind: "aceito", Dot: "cinza", MemberID: &by, Since: in.AcceptedAt}
	}

	var live, stale, paused []ImplCard
	var oldest *time.Time // a maior idade entre os sem notícia
	for _, c := range in.Impl {
		fresh := c.LastSeen != nil && in.Now.Sub(*c.LastSeen) <= in.StaleAfter
		if c.Live && fresh {
			live = append(live, c)
		}
		if c.Column == domain.EmAndamento && !fresh {
			stale = append(stale, c)
			if c.LastSeen != nil && (oldest == nil || c.LastSeen.Before(*oldest)) {
				oldest = c.LastSeen
			}
		}
		if c.Column == domain.Pausado {
			paused = append(paused, c)
		}
	}
	if len(live) > 0 {
		c := mostRecent(live)
		return Signal{Kind: "ao_vivo", Dot: "verde", LocalKey: c.LocalKey, Since: c.LastSeen}
	}
	if len(stale) > 0 {
		c := mostRecent(stale)
		return Signal{Kind: "sem_noticia", Dot: "amarela", LocalKey: c.LocalKey, Since: oldest}
	}
	if in.State == StateRevisao {
		var since *time.Time
		for _, c := range in.Impl {
			if c.ReviewSince != nil && (since == nil || c.ReviewSince.After(*since)) {
				since = c.ReviewSince
			}
		}
		return Signal{Kind: "aguardando_aceite", Dot: "cinza", MemberID: in.POID, Since: since}
	}
	if len(paused) > 0 {
		c := mostRecent(paused)
		reason := c.PauseReason
		if strings.TrimSpace(reason) == "" {
			reason = "sessão encerrada"
		}
		return Signal{Kind: "pausado", Dot: "cinza", LocalKey: c.LocalKey, Reason: reason}
	}
	if in.AssigneeID != nil {
		return Signal{Kind: "atribuida", Dot: "cinza", MemberID: in.AssigneeID, Since: in.AssignedAt}
	}
	by := in.CreatedBy
	return Signal{Kind: "aberto", Dot: "cinza", MemberID: &by, Origin: in.CreatedLabel}
}

func isWorkday(d time.Time) bool {
	w := d.Weekday()
	return w != time.Saturday && w != time.Sunday
}

// workdaysAfter conta os dias de segunda a sexta em (from, to].
func workdaysAfter(from, to time.Time) int {
	n := 0
	for d := from.AddDate(0, 0, 1); !d.After(to); d = d.AddDate(0, 0, 1) {
		if isWorkday(d) {
			n++
		}
	}
	return n
}

// WorkdaysLeft conta os dias de segunda a sexta depois de today até end (AAAA-MM-DD).
// kind: "faltam" (n ≥ 1), "ultimo_dia" (nada a contar) ou "passou" (dias úteis depois de end até today).
// Data inválida devolve 0, "ultimo_dia".
func WorkdaysLeft(today, end string) (n int, kind string) {
	t, err1 := time.Parse("2006-01-02", today)
	e, err2 := time.Parse("2006-01-02", end)
	if err1 != nil || err2 != nil {
		return 0, "ultimo_dia"
	}
	if t.After(e) {
		return workdaysAfter(e, t), "passou"
	}
	if n = workdaysAfter(t, e); n == 0 {
		return 0, "ultimo_dia"
	}
	return n, "faltam"
}

// PointChange é uma mudança de pontos; valores como em card_changes ("" = sem pontos).
type PointChange struct {
	At       time.Time
	Old, New string
}

func parsePoints(s string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0
	}
	return v
}

// PointsAt dá os pontos do item no instante t (M1): o new da última mudança com At ≤ t;
// sem nenhuma até t, o old da primeira; sem mudanças, current. Nulo vale 0.
func PointsAt(changes []PointChange, current *float64, t time.Time) float64 {
	if len(changes) == 0 {
		if current == nil {
			return 0
		}
		return *current
	}
	sorted := append([]PointChange(nil), changes...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].At.Before(sorted[j].At) })
	val := sorted[0].Old
	for _, c := range sorted {
		if c.At.After(t) {
			break
		}
		val = c.New
	}
	return parsePoints(val)
}

type CardCost struct {
	OwnerID *int64
	CostUSD *float64
}

// ItemCost soma o custo dos cards de implementação (M5); algum nil deixa o custo parcial.
func ItemCost(impl []CardCost) (usd float64, partial bool) {
	for _, c := range impl {
		if c.CostUSD == nil {
			partial = true
			continue
		}
		usd += *c.CostUSD
	}
	return usd, partial
}

type SessionCost struct {
	StartedAt time.Time
	CostUSD   *float64
}

// SprintCost soma as sessões com started_at em [from, to] (M5); sem custo conta em unshared.
func SprintCost(sessions []SessionCost, from, to time.Time) (usd float64, unshared int) {
	for _, s := range sessions {
		if s.StartedAt.Before(from) || s.StartedAt.After(to) {
			continue
		}
		if s.CostUSD == nil {
			unshared++
			continue
		}
		usd += *s.CostUSD
	}
	return usd, unshared
}
