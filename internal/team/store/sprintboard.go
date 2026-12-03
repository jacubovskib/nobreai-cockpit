package store

import (
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/team/scrum"
)

// CostView é um custo como a tela recebe: restrito sai com USD nil (D46).
type CostView struct {
	USD        *float64 `json:"cost_usd"`
	Restricted bool     `json:"cost_restricted"`
	Partial    bool     `json:"partial,omitempty"`
}

// SprintBoardItem é o cartão de um item no board do sprint ativo.
type SprintBoardItem struct {
	Key        string       `json:"key"`
	Title      string       `json:"title"`
	Type       string       `json:"type"`
	Points     *float64     `json:"points"`
	EpicKey    string       `json:"epic_key"` // "" sem épico
	EpicTitle  string       `json:"epic_title"`
	EpicColor  string       `json:"epic_color"` // "" = automática
	AssigneeID *int64       `json:"assignee_id"`
	State      scrum.State  `json:"state"`
	Signal     scrum.Signal `json:"signal"`
	// Agent é o agente da sessão mais recente entre os cards de implementação; "" sem sessão.
	Agent string   `json:"agent"`
	Cost  CostView `json:"cost"`
	// ProductQuestions são as perguntas abertas para produto no item e nos cards dele.
	ProductQuestions int `json:"product_questions"`
}

// SprintAttention é o bloco "Precisa de atenção". No JSON, StaleMax vai em
// segundos inteiros (stale_max_s); nil sem card sem notícia com hora conhecida.
type SprintAttention struct {
	ProductQuestions int
	StaleCards       int
	StaleMax         *time.Duration
}

type sprintAttentionJSON struct {
	ProductQuestions int    `json:"product_questions"`
	StaleCards       int    `json:"stale_cards"`
	StaleMaxS        *int64 `json:"stale_max_s"`
}

func (a SprintAttention) MarshalJSON() ([]byte, error) {
	out := sprintAttentionJSON{ProductQuestions: a.ProductQuestions, StaleCards: a.StaleCards}
	if a.StaleMax != nil {
		s := int64(*a.StaleMax / time.Second)
		out.StaleMaxS = &s
	}
	return json.Marshal(out)
}

func (a *SprintAttention) UnmarshalJSON(b []byte) error {
	var in sprintAttentionJSON
	if err := json.Unmarshal(b, &in); err != nil {
		return err
	}
	a.ProductQuestions, a.StaleCards, a.StaleMax = in.ProductQuestions, in.StaleCards, nil
	if in.StaleMaxS != nil {
		d := time.Duration(*in.StaleMaxS) * time.Second
		a.StaleMax = &d
	}
	return nil
}

// SprintBoard é a Tela 1 (Sprint ativo) já calculada.
type SprintBoard struct {
	Sprint   Sprint `json:"sprint"`
	TeamName string `json:"team_name"`
	Days     int    `json:"days"`
	DaysKind string `json:"days_kind"` // faltam | ultimo_dia | passou
	Summary  struct {
		AcceptedPoints   float64  `json:"accepted_points"`
		ScopePoints      float64  `json:"scope_points"`
		ReviewPoints     float64  `json:"review_points"`
		Unestimated      int      `json:"unestimated"`
		Cost             CostView `json:"cost"` // total do sprint (CustoSprint, todos veem)
		UnsharedSessions int      `json:"unshared_sessions"`
		BudgetUSD        *float64 `json:"budget_usd"` // ai_budget_usd do sprint
	} `json:"summary"`
	Attention SprintAttention   `json:"attention"`
	Items     []SprintBoardItem `json:"items"`   // nunca nil
	Planned   *Sprint           `json:"planned"` // para "Sprint N está pronto para começar"
}

// SprintBoard monta o board do sprint ativo; nil sem sprint ativo. As contas
// usam os valores completos; o custo só é filtrado na saída, por can (D46).
// Item cancelado fica fora dos itens e dos pontos.
func (s *Store) SprintBoard(me scrum.Member, can scrum.Policy, now time.Time, staleAfter time.Duration) (*SprintBoard, error) {
	active, err := s.Sprints("ativo")
	if err != nil || len(active) == 0 {
		return nil, err
	}
	sp := active[0]
	b := &SprintBoard{Sprint: sp, Items: []SprintBoardItem{}}
	if b.TeamName, _, err = s.Settings(); err != nil {
		return nil, err
	}
	cfg, err := s.TeamConfig()
	if err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(cfg.Timezone)
	if err != nil {
		loc = time.UTC
	}
	b.Days, b.DaysKind = scrum.WorkdaysLeft(now.In(loc).Format("2006-01-02"), sp.EndDate)
	planned, err := s.Sprints("planejado")
	if err != nil {
		return nil, err
	}
	if len(planned) > 0 {
		b.Planned = &planned[0]
	}
	b.Summary.BudgetUSD = sp.AIBudgetUSD

	q := s.DB
	implOf := map[int64][]Card{} // cards de implementação por item, lidos uma vez
	open, err := colKeys(q, `SELECT c.key FROM sprint_items i JOIN cards c ON c.id = i.card_id
 WHERE i.sprint_id = ? AND i.removed_at IS NULL AND c.canceled_at IS NULL ORDER BY c.backlog_rank, c.id`, sp.ID)
	if err != nil {
		return nil, err
	}
	for _, key := range open {
		item, err := cardByKey(q, key)
		if err != nil {
			return nil, err
		}
		impl, err := implCardsTx(q, item)
		if err != nil {
			return nil, err
		}
		implOf[item.ID] = impl
		row, ics, err := boardItemTx(q, item, impl, me, can, cfg.POMemberID, now, staleAfter)
		if err != nil {
			return nil, err
		}
		b.Items = append(b.Items, row)

		pts := 0.0
		if item.Points != nil {
			pts = *item.Points
		} else {
			b.Summary.Unestimated++
		}
		b.Summary.ScopePoints += pts
		if row.State == scrum.StateRevisao {
			b.Summary.ReviewPoints += pts
		}
		// Aceito no sprint (M2): pontos no instante do aceite, dentro de [started_at, agora].
		if a := item.AcceptedAt; a != nil && sp.StartedAt != nil && !a.Before(*sp.StartedAt) && !a.After(now) {
			chs, err := pointChangesTx(q, item.ID)
			if err != nil {
				return nil, err
			}
			b.Summary.AcceptedPoints += scrum.PointsAt(chs, item.Points, *a)
		}

		b.Attention.ProductQuestions += row.ProductQuestions
		for _, c := range ics {
			fresh := c.LastSeen != nil && now.Sub(*c.LastSeen) <= staleAfter
			if c.Column != domain.EmAndamento || fresh {
				continue
			}
			b.Attention.StaleCards++
			if c.LastSeen != nil {
				if age := now.Sub(*c.LastSeen); b.Attention.StaleMax == nil || age > *b.Attention.StaleMax {
					b.Attention.StaleMax = &age
				}
			}
		}
	}

	if err := sprintCostTx(q, b, implOf, me, can, now); err != nil {
		return nil, err
	}
	return b, nil
}

// boardItemTx monta o cartão do item e devolve também os cards de
// implementação como a regra os vê.
func boardItemTx(q querier, item Card, impl []Card, me scrum.Member, can scrum.Policy, poID *int64, now time.Time, staleAfter time.Duration) (SprintBoardItem, []scrum.ImplCard, error) {
	row := SprintBoardItem{Key: item.Key, Title: item.Title.Value, Type: item.Type, Points: item.Points,
		AssigneeID: item.AssigneeID, EpicKey: item.ParentKey}
	if item.ParentID != nil {
		if err := q.QueryRow(`SELECT title, epic_color FROM cards WHERE id = ?`, *item.ParentID).
			Scan(&row.EpicTitle, &row.EpicColor); err != nil {
			return row, nil, err
		}
	}

	ics := make([]scrum.ImplCard, len(impl))
	ids := []int64{item.ID}
	for i, c := range impl {
		ic, err := implCardTx(q, c)
		if err != nil {
			return row, nil, err
		}
		ics[i] = ic
		if c.ID != item.ID {
			ids = append(ids, c.ID)
		}
	}
	row.Agent = lastAgent(impl...)

	row.State = scrum.ProductState(item.AcceptedAt, ics)
	var acceptedBy int64
	if item.AcceptedBy != nil {
		acceptedBy = *item.AcceptedBy
	}
	row.Signal = scrum.ItemSignal(scrum.SignalInput{
		AcceptedAt: item.AcceptedAt, AcceptedBy: acceptedBy, State: row.State, Impl: ics,
		Now: now, StaleAfter: staleAfter, POID: poID,
		AssigneeID: item.AssigneeID, AssignedAt: item.AssignedAt,
		CreatedBy: item.CreatedBy, CreatedLabel: originLabel(item.CreatedVia, item.CreatedOrigin),
	})

	row.Cost = itemCostView(impl, me, can)

	n, err := openProductQuestionsTx(q, ids)
	if err != nil {
		return row, nil, err
	}
	row.ProductQuestions = n
	return row, ics, nil
}

// implCardTx monta o card de implementação como a regra (scrum) o vê.
func implCardTx(q querier, c Card) (scrum.ImplCard, error) {
	upd, err := lastTouchTx(q, c)
	if err != nil {
		return scrum.ImplCard{}, err
	}
	rev, err := reviewSinceTx(q, c.ID)
	if err != nil {
		return scrum.ImplCard{}, err
	}
	var owner int64
	if c.OwnerMemberID != nil {
		owner = *c.OwnerMemberID
	}
	return scrum.ImplCard{Key: c.Key, LocalKey: c.LocalKey, Column: c.Column,
		Live: c.Live && c.Synced, LastSeen: c.Dev.LastSeen, PauseReason: c.Dev.PauseReason,
		OwnerID: owner, ReviewSince: rev, UpdatedAt: upd}, nil
}

// lastAgent é o agente da sessão de started_at mais novo entre os cards; "" sem sessão.
// Dev.Sessions é a sombra (SessionView), a única que o scan preenche.
func lastAgent(cards ...Card) string {
	var agent string
	var last time.Time
	found := false
	for _, c := range cards {
		for _, x := range c.Dev.Sessions {
			if !found || x.StartedAt.After(last) {
				agent, last, found = x.Agent, x.StartedAt, true
			}
		}
	}
	return agent
}

// itemCostView é o custo do item (M5) como a tela recebe. Sem card de
// implementação é 0, sem filtro (P8); senão Can(me, ver_custo, CustoItem com
// os donos dos cards) decide (D51). impl tem de vir sem FilterCost.
func itemCostView(impl []Card, me scrum.Member, can scrum.Policy) CostView {
	zero := 0.0
	if len(impl) == 0 {
		return CostView{USD: &zero}
	}
	var costs []scrum.CardCost
	var owners []int64
	for _, c := range impl {
		costs = append(costs, scrum.CardCost{OwnerID: c.OwnerMemberID, CostUSD: c.Dev.CostUSD})
		if c.OwnerMemberID != nil {
			owners = append(owners, *c.OwnerMemberID)
		}
	}
	if can(me, scrum.VerCusto, scrum.Alvo{Owners: owners, Cost: scrum.CustoItem}) != nil {
		return CostView{Restricted: true}
	}
	usd, partial := scrum.ItemCost(costs)
	return CostView{USD: &usd, Partial: partial}
}

// sprintCostTx soma o custo do sprint (M5): sessões dos cards de implementação
// dos itens que estão ou estiveram no sprint, com started_at em [started_at, agora].
func sprintCostTx(q querier, b *SprintBoard, implOf map[int64][]Card, me scrum.Member, can scrum.Policy, now time.Time) error {
	zero := 0.0
	b.Summary.Cost = CostView{USD: &zero}
	if b.Sprint.StartedAt == nil {
		return nil
	}
	keys, err := colKeys(q, `SELECT c.key FROM cards c
 WHERE c.id IN (SELECT card_id FROM sprint_items WHERE sprint_id = ?) ORDER BY c.id`, b.Sprint.ID)
	if err != nil {
		return err
	}
	seen := map[int64]bool{}
	var sessions []scrum.SessionCost
	for _, key := range keys {
		item, err := cardByKey(q, key)
		if err != nil {
			return err
		}
		impl, ok := implOf[item.ID]
		if !ok {
			if impl, err = implCardsTx(q, item); err != nil {
				return err
			}
		}
		for _, c := range impl {
			if seen[c.ID] {
				continue
			}
			seen[c.ID] = true
			for _, x := range c.Dev.Sessions {
				sessions = append(sessions, scrum.SessionCost{StartedAt: x.StartedAt, CostUSD: x.CostUSD})
			}
		}
	}
	usd, unshared := scrum.SprintCost(sessions, *b.Sprint.StartedAt, now)
	b.Summary.UnsharedSessions = unshared
	if can(me, scrum.VerCusto, scrum.Alvo{Cost: scrum.CustoSprint}) != nil {
		b.Summary.Cost = CostView{Restricted: true}
		return nil
	}
	b.Summary.Cost = CostView{USD: &usd}
	return nil
}

// colKeys lê uma coluna de chaves e fecha as linhas antes de devolver.
func colKeys(q querier, query string, args ...any) ([]string, error) {
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// reviewSinceTx é a última entrada do card em revisao (card_changes de column).
func reviewSinceTx(q querier, cardID int64) (*time.Time, error) {
	var at sql.NullString
	if err := q.QueryRow(`SELECT MAX(at) FROM card_changes WHERE card_id = ? AND field = 'column' AND new = ?`,
		cardID, string(domain.Revisao)).Scan(&at); err != nil {
		return nil, err
	}
	return parseTimePtr(at), nil
}

// openProductQuestionsTx conta as perguntas abertas para produto nos cards ids.
func openProductQuestionsTx(q querier, ids []int64) (int, error) {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	var n int
	err := q.QueryRow(`SELECT COUNT(*) FROM questions WHERE answered_at IS NULL AND addressed_to = 'product'
 AND card_id IN (?`+strings.Repeat(",?", len(ids)-1)+`)`, args...).Scan(&n)
	return n, err
}
