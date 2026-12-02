package scrum

import (
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

func at(s string) *time.Time {
	t, err := time.Parse("2006-01-02 15:04", s)
	if err != nil {
		panic(err)
	}
	return &t
}

func i64(v int64) *int64     { return &v }
func f64(v float64) *float64 { return &v }

func TestProductState(t *testing.T) {
	c := func(col domain.Column) ImplCard { return ImplCard{Column: col} }
	tests := []struct {
		nome string
		acc  *time.Time
		impl []ImplCard
		want State
	}{
		{"aceito vence tudo", at("2026-11-21 10:00"), []ImplCard{c(domain.EmAndamento)}, "concluido"},
		{"sem cards", nil, nil, "a_fazer"},
		{"todos em revisao", nil, []ImplCard{c(domain.Revisao), c(domain.Revisao)}, "revisao"},
		{"revisao e concluido", nil, []ImplCard{c(domain.Revisao), c(domain.Concluido)}, "revisao"},
		{"todos em backlog", nil, []ImplCard{c(domain.Backlog), c(domain.Backlog)}, "a_fazer"},
		{"em andamento", nil, []ImplCard{c(domain.EmAndamento)}, "em_andamento"},
		{"pausado conta como em andamento", nil, []ImplCard{c(domain.Pausado)}, "em_andamento"},
		{"backlog com revisao", nil, []ImplCard{c(domain.Backlog), c(domain.Revisao)}, "em_andamento"},
	}
	for _, tt := range tests {
		t.Run(tt.nome, func(t *testing.T) {
			if got := ProductState(tt.acc, tt.impl); got != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}

func TestItemSignal_Ordem(t *testing.T) {
	now := *at("2026-12-02 12:00")
	stale := 30 * time.Minute
	fresh := at("2026-12-02 11:50")
	old1 := at("2026-12-02 09:00")
	old2 := at("2026-12-02 10:00")
	base := SignalInput{Now: now, StaleAfter: stale, CreatedBy: 7, CreatedLabel: "pela web"}

	tests := []struct {
		nome string
		mod  func(in *SignalInput)
		want Signal
	}{
		{"aceito vence ao vivo", func(in *SignalInput) {
			in.AcceptedAt, in.AcceptedBy = at("2026-11-21 10:00"), 3
			in.Impl = []ImplCard{{LocalKey: "NAC-1", Column: domain.EmAndamento, Live: true, LastSeen: fresh}}
		}, Signal{Kind: "aceito", Dot: "cinza", MemberID: i64(3), Since: at("2026-11-21 10:00")}},
		{"ao vivo", func(in *SignalInput) {
			in.Impl = []ImplCard{{LocalKey: "NAC-1", Column: domain.EmAndamento, Live: true, LastSeen: fresh}}
		}, Signal{Kind: "ao_vivo", Dot: "verde", LocalKey: "NAC-1", Since: fresh}},
		{"ao vivo escolhe o mais recente", func(in *SignalInput) {
			in.Impl = []ImplCard{
				{LocalKey: "NAC-1", Column: domain.EmAndamento, Live: true, LastSeen: fresh, UpdatedAt: *old1},
				{LocalKey: "NAC-2", Column: domain.EmAndamento, Live: true, LastSeen: fresh, UpdatedAt: *old2},
			}
		}, Signal{Kind: "ao_vivo", Dot: "verde", LocalKey: "NAC-2", Since: fresh}},
		{"live sem notícia recente não é ao vivo", func(in *SignalInput) {
			in.Impl = []ImplCard{{LocalKey: "NAC-1", Column: domain.EmAndamento, Live: true, LastSeen: old1}}
		}, Signal{Kind: "sem_noticia", Dot: "amarela", LocalKey: "NAC-1", Since: old1}},
		{"não live com notícia recente não é ao vivo", func(in *SignalInput) {
			in.Impl = []ImplCard{{LocalKey: "NAC-1", Column: domain.EmAndamento, LastSeen: fresh}}
		}, Signal{Kind: "aberto", Dot: "cinza", MemberID: i64(7), Origin: "pela web"}},
		{"sem notícia usa a maior idade", func(in *SignalInput) {
			in.Impl = []ImplCard{
				{LocalKey: "NAC-1", Column: domain.EmAndamento, LastSeen: old2, UpdatedAt: *old2},
				{LocalKey: "NAC-2", Column: domain.EmAndamento, LastSeen: old1, UpdatedAt: *old1},
			}
		}, Signal{Kind: "sem_noticia", Dot: "amarela", LocalKey: "NAC-1", Since: old1}},
		{"sem notícia com LastSeen nulo", func(in *SignalInput) {
			in.Impl = []ImplCard{{LocalKey: "NAC-1", Column: domain.EmAndamento}}
		}, Signal{Kind: "sem_noticia", Dot: "amarela", LocalKey: "NAC-1"}},
		{"revisão com PO", func(in *SignalInput) {
			in.State, in.POID = "revisao", i64(5)
			in.Impl = []ImplCard{
				{Column: domain.Revisao, ReviewSince: old1},
				{Column: domain.Concluido, ReviewSince: old2},
			}
		}, Signal{Kind: "aguardando_aceite", Dot: "cinza", MemberID: i64(5), Since: old2}},
		{"revisão sem PO", func(in *SignalInput) {
			in.State = "revisao"
			in.Impl = []ImplCard{{Column: domain.Revisao, ReviewSince: old1}}
		}, Signal{Kind: "aguardando_aceite", Dot: "cinza", Since: old1}},
		{"pausado com motivo", func(in *SignalInput) {
			in.Impl = []ImplCard{{LocalKey: "NAC-1", Column: domain.Pausado, PauseReason: "esperando API"}}
		}, Signal{Kind: "pausado", Dot: "cinza", LocalKey: "NAC-1", Reason: "esperando API"}},
		{"pausado sem motivo", func(in *SignalInput) {
			in.Impl = []ImplCard{{LocalKey: "NAC-1", Column: domain.Pausado}}
		}, Signal{Kind: "pausado", Dot: "cinza", LocalKey: "NAC-1", Reason: "sessão encerrada"}},
		{"pausado vence atribuída", func(in *SignalInput) {
			in.AssigneeID, in.AssignedAt = i64(9), old1
			in.Impl = []ImplCard{{LocalKey: "NAC-1", Column: domain.Pausado}}
		}, Signal{Kind: "pausado", Dot: "cinza", LocalKey: "NAC-1", Reason: "sessão encerrada"}},
		{"atribuída", func(in *SignalInput) {
			in.AssigneeID, in.AssignedAt = i64(9), old1
		}, Signal{Kind: "atribuida", Dot: "cinza", MemberID: i64(9), Since: old1}},
		{"aberto", func(in *SignalInput) {}, Signal{Kind: "aberto", Dot: "cinza", MemberID: i64(7), Origin: "pela web"}},
	}
	for _, tt := range tests {
		t.Run(tt.nome, func(t *testing.T) {
			in := base
			tt.mod(&in)
			got := ItemSignal(in)
			if got.Kind != tt.want.Kind || got.Dot != tt.want.Dot || got.LocalKey != tt.want.LocalKey ||
				got.Reason != tt.want.Reason || got.Origin != tt.want.Origin ||
				!eqI(got.MemberID, tt.want.MemberID) || !eqT(got.Since, tt.want.Since) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func eqI(a, b *int64) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}
func eqT(a, b *time.Time) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && a.Equal(*b))
}

func TestWorkdaysLeft(t *testing.T) {
	tests := []struct {
		today, end string
		n          int
		kind       string
	}{
		{"2026-11-30", "2026-12-04", 4, "faltam"},
		{"2026-12-04", "2026-12-04", 0, "ultimo_dia"},
		{"2026-12-05", "2026-12-07", 1, "faltam"},
		{"2026-12-07", "2026-12-04", 1, "passou"},
		{"2026-12-03", "2026-12-14", 7, "faltam"},
	}
	for _, tt := range tests {
		n, kind := WorkdaysLeft(tt.today, tt.end)
		if n != tt.n || kind != tt.kind {
			t.Errorf("WorkdaysLeft(%s, %s) = %d, %q; want %d, %q", tt.today, tt.end, n, kind, tt.n, tt.kind)
		}
	}
}

func TestPointsAt(t *testing.T) {
	ch := []PointChange{
		{At: *at("2026-11-20 10:00"), Old: "", New: "3"},
		{At: *at("2026-11-25 10:00"), Old: "3", New: "5"},
	}
	cur := f64(8)
	tests := []struct {
		nome string
		ch   []PointChange
		cur  *float64
		t    string
		want float64
	}{
		{"sem mudanças", nil, cur, "2026-11-22 00:00", 8},
		{"sem mudanças e nulo", nil, nil, "2026-11-22 00:00", 0},
		{"antes da primeira, old vazio", ch, cur, "2026-11-19 00:00", 0},
		{"entre mudanças", ch, cur, "2026-11-22 00:00", 3},
		{"na hora exata", ch, cur, "2026-11-25 10:00", 5},
		{"depois da última", ch, cur, "2026-12-01 00:00", 5},
		{"antes da primeira com old", []PointChange{{At: *at("2026-11-20 10:00"), Old: "2", New: "3"}}, cur, "2026-11-19 00:00", 2},
		{"fora de ordem", []PointChange{ch[1], ch[0]}, cur, "2026-11-22 00:00", 3},
		{"limpou os pontos", []PointChange{{At: *at("2026-11-20 10:00"), Old: "3", New: ""}}, cur, "2026-11-21 00:00", 0},
	}
	for _, tt := range tests {
		t.Run(tt.nome, func(t *testing.T) {
			if got := PointsAt(tt.ch, tt.cur, *at(tt.t)); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestItemCost_Parcial(t *testing.T) {
	tests := []struct {
		nome    string
		in      []CardCost
		usd     float64
		partial bool
	}{
		{"vazio", nil, 0, false},
		{"soma", []CardCost{{CostUSD: f64(1.5)}, {CostUSD: f64(2)}}, 3.5, false},
		{"parcial", []CardCost{{CostUSD: f64(1.5)}, {}}, 1.5, true},
		{"todos nulos", []CardCost{{}}, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.nome, func(t *testing.T) {
			usd, p := ItemCost(tt.in)
			if usd != tt.usd || p != tt.partial {
				t.Errorf("got %v, %v; want %v, %v", usd, p, tt.usd, tt.partial)
			}
		})
	}
}

func TestSprintCost_JanelaESemCusto(t *testing.T) {
	from, to := *at("2026-11-18 00:00"), *at("2026-12-01 23:59")
	ss := []SessionCost{
		{StartedAt: *at("2026-11-17 23:59"), CostUSD: f64(100)}, // antes
		{StartedAt: from, CostUSD: f64(1)},                      // borda
		{StartedAt: *at("2026-11-25 10:00"), CostUSD: f64(2)},
		{StartedAt: *at("2026-11-26 10:00")},                    // sem custo
		{StartedAt: to, CostUSD: f64(4)},                        // borda
		{StartedAt: *at("2026-12-02 00:00"), CostUSD: f64(100)}, // depois
		{StartedAt: *at("2026-12-02 00:00")},                    // fora, sem custo: não conta
	}
	usd, un := SprintCost(ss, from, to)
	if usd != 7 || un != 1 {
		t.Errorf("got %v, %d; want 7, 1", usd, un)
	}
}
