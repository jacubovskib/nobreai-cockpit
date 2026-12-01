package teamsync

import (
	"errors"
	"path/filepath"
	"sort"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/store"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

// maxSessions é o teto de sessões por retrato; o servidor recusa listas maiores.
const maxSessions = 200

// ShareCost lê "compartilhar custo" (KV team_share_cost, padrão true).
func ShareCost(st *store.Store) bool {
	var v bool
	if ok, err := st.GetKV("team_share_cost", &v); err != nil || !ok {
		return true
	}
	return v
}

// BuildSnapshot monta o retrato do card campo a campo a partir dos tipos de
// syncproto; nunca serializa domain.Card ou domain.Session. Devolve também o
// estado a gravar (MarkPushed) se o envio der certo.
func BuildSnapshot(st *store.Store, cardID int64, link store.TeamLink, shareCost bool) (syncproto.Snapshot, store.TeamCardState, error) {
	var snap syncproto.Snapshot
	c, err := st.GetCardByID(cardID)
	if err != nil {
		return snap, store.TeamCardState{}, err
	}
	state, err := st.TeamCard(cardID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return snap, state, err
	}
	state.CardID = cardID

	snap = syncproto.Snapshot{
		ProjectID: link.TeamProjectID,
		LocalKey:  c.Key,
		Column:    c.Column,
		Dev: syncproto.Dev{
			WhereStopped:      c.WhereStopped,
			WhereStoppedAt:    c.WhereStoppedAt,
			HowToTest:         c.HowToTest,
			Branch:            c.Branch,
			PauseReason:       c.PauseReason,
			BlockedBy:         c.BlockedBy,
			HandoffIncomplete: c.HandoffIncomplete,
		},
	}
	// Campos de produto: só sobem quando mudaram desde o último envio.
	field := func(sent *string, cur string) *syncproto.ProductField {
		if sent != nil && *sent == cur {
			return nil
		}
		return &syncproto.ProductField{Value: cur, At: c.UpdatedAt}
	}
	snap.Title = field(state.SentTitle, c.Title)
	snap.Goal = field(state.SentGoal, c.Goal)
	snap.DoneWhen = field(state.SentDoneWhen, c.DoneWhen)
	title, goal, done := c.Title, c.Goal, c.DoneWhen
	state.SentTitle, state.SentGoal, state.SentDoneWhen = &title, &goal, &done

	if snap.Live, err = st.HasLiveSession(cardID); err != nil {
		return snap, state, err
	}

	ct, err := st.CardContent(cardID)
	if err != nil {
		return snap, state, err
	}
	snap.Dev.Decisions = []syncproto.Decision{}
	for _, d := range ct.Decisions {
		snap.Dev.Decisions = append(snap.Dev.Decisions, syncproto.Decision{What: d.What, Why: d.Why, At: d.At})
	}
	snap.Dev.Files = []syncproto.File{}
	for _, f := range ct.Files {
		// Só caminhos relativos e dentro do repositório.
		if !filepath.IsLocal(filepath.Clean(f.Path)) {
			continue
		}
		snap.Dev.Files = append(snap.Dev.Files, syncproto.File{Path: f.Path, Lines: f.Lines, Why: f.Why})
	}
	snap.Dev.Todos = []syncproto.Todo{}
	for _, t := range ct.Todos {
		snap.Dev.Todos = append(snap.Dev.Todos, syncproto.Todo{Text: t.Text, Done: t.Done})
	}
	snap.Questions = []syncproto.Question{}
	for _, q := range ct.Questions {
		snap.Questions = append(snap.Questions, syncproto.Question{LocalID: q.ID, Text: q.Text, Answer: q.Answer})
	}

	snap.Dev.Sessions, snap.Dev.CostUSD, err = buildSessions(st, cardID, shareCost)
	return snap, state, err
}

// buildSessions resume as 200 sessões mais recentes do card. O custo do card
// soma todas as sessões, mesmo as que ficaram fora da lista.
func buildSessions(st *store.Store, cardID int64, shareCost bool) ([]syncproto.Session, *float64, error) {
	sessions, err := st.SessionsForCard(cardID)
	if err != nil {
		return nil, nil, err
	}
	usage := map[string]store.Total{}
	var cost *float64
	if shareCost {
		totals, err := st.Totals(store.TotalsFilter{GroupBy: "session", CardID: &cardID})
		if err != nil {
			return nil, nil, err
		}
		sum := 0.0
		for _, t := range totals {
			usage[t.Key] = t
			sum += t.CostUSD
		}
		cost = &sum
	}
	// SessionsForCard vem da mais antiga para a mais nova: fica o fim da lista.
	sort.SliceStable(sessions, func(i, j int) bool { return sessions[i].StartedAt.Before(sessions[j].StartedAt) })
	if len(sessions) > maxSessions {
		sessions = sessions[len(sessions)-maxSessions:]
	}
	out := make([]syncproto.Session, 0, len(sessions))
	for _, s := range sessions {
		end := s.LastEventAt
		if s.EndedAt != nil {
			end = *s.EndedAt
		}
		ps := syncproto.Session{
			Agent: s.Agent, Model: s.Model, StartedAt: s.StartedAt, EndedAt: s.EndedAt,
			DurationS: max(int64(end.Sub(s.StartedAt)/time.Second), 0),
		}
		if shareCost {
			u := usage[s.ID]
			in, outT, cr, cw, usd := u.Input, u.Output, u.CacheRead, u.CacheWrite, u.CostUSD
			ps.Input, ps.Output, ps.CacheRead, ps.CacheWrite, ps.CostUSD = &in, &outT, &cr, &cw, &usd
		}
		out = append(out, ps)
	}
	return out, cost, nil
}
