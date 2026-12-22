package teamsync

import (
	"errors"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/store"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

// maxSessions é o teto de sessões por retrato; o servidor recusa listas maiores.
const maxSessions = syncproto.MaxListItems

// clip corta o texto em max caracteres, com "…" no fim quando corta: o
// servidor do time recusa o que passar dos limites de syncproto.
func clip(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max-1]) + "…"
}

// oneLine troca as quebras de linha por espaço (o título tem uma linha só).
func oneLine(s string) string {
	return strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(s)
}

// lastN fica com os n itens do fim (os mais recentes: as listas vêm por id).
func lastN[T any](v []T, n int) []T {
	if len(v) > n {
		return v[len(v)-n:]
	}
	return v
}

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
		TeamKey:   state.TeamKey,
		Column:    c.Column,
		ColumnAt:  c.ColumnAt,
		// Sempre presente: diz ao servidor que este nobred confirma movimentos.
		ServerMoveSeen: &state.ServerMoveSeen,
		Dev: syncproto.Dev{
			WhereStopped:      clip(c.WhereStopped, syncproto.MaxText),
			WhereStoppedAt:    c.WhereStoppedAt,
			HowToTest:         clip(c.HowToTest, syncproto.MaxText),
			Branch:            clip(c.Branch, syncproto.MaxShort),
			PauseReason:       clip(c.PauseReason, syncproto.MaxShort),
			BlockedBy:         clip(c.BlockedBy, syncproto.MaxShort),
			HandoffIncomplete: c.HandoffIncomplete,
		},
	}
	// Classe do card: sobe inteira a cada envio. Sem pai, ou com pai ainda sem
	// chave do time, EpicKey vai vazio (o pai suja a filha ao ganhar a chave).
	epic := ""
	if c.ParentID != nil {
		ps, err := st.TeamCard(*c.ParentID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return snap, state, err
		}
		epic = ps.TeamKey
	}
	typ, prio := string(c.Type), string(c.Priority)
	labels := append([]string{}, c.Labels...)
	snap.Type, snap.EpicKey, snap.Priority, snap.Labels = &typ, &epic, &prio, &labels
	snap.Points = syncproto.OptPoints{Set: true, Value: c.Points}

	// Campos de produto: só sobem quando mudaram desde o último envio (sem
	// envio confirmado para este dispositivo, sent é nil e todos sobem). A
	// data é a da mudança do campo; sem registro, a do card.
	field := func(sent *string, cur string, at *time.Time) *syncproto.ProductField {
		if sent != nil && *sent == cur {
			return nil
		}
		if at == nil {
			at = &c.UpdatedAt
		}
		return &syncproto.ProductField{Value: cur, At: *at}
	}
	title := clip(oneLine(c.Title), syncproto.MaxTitle)
	goal, done := clip(c.Goal, syncproto.MaxText), clip(c.DoneWhen, syncproto.MaxText)
	snap.Title = field(state.SentTitle, title, state.TitleAt)
	snap.Goal = field(state.SentGoal, goal, state.GoalAt)
	snap.DoneWhen = field(state.SentDoneWhen, done, state.DoneWhenAt)
	state.SentTitle, state.SentGoal, state.SentDoneWhen = &title, &goal, &done

	if snap.Live, err = st.HasLiveSession(cardID); err != nil {
		return snap, state, err
	}

	ct, err := st.CardContent(cardID)
	if err != nil {
		return snap, state, err
	}
	// Listas: textos cortados nos limites e só os itens mais recentes.
	snap.Dev.Decisions = []syncproto.Decision{}
	for _, d := range lastN(ct.Decisions, syncproto.MaxListItems) {
		snap.Dev.Decisions = append(snap.Dev.Decisions, syncproto.Decision{
			What: clip(d.What, syncproto.MaxText), Why: clip(d.Why, syncproto.MaxText), At: d.At})
	}
	snap.Dev.Files = []syncproto.File{}
	for _, f := range ct.Files {
		// Só caminhos relativos e dentro do repositório, já limpos. Caminho
		// além do limite não sobe: cortado, apontaria para outro arquivo.
		p := filepath.Clean(f.Path)
		if !filepath.IsLocal(p) || utf8.RuneCountInString(p) > syncproto.MaxPath {
			continue
		}
		snap.Dev.Files = append(snap.Dev.Files, syncproto.File{Path: filepath.ToSlash(p),
			Lines: clip(f.Lines, syncproto.MaxLines), Why: clip(f.Why, syncproto.MaxText)})
	}
	snap.Dev.Files = lastN(snap.Dev.Files, syncproto.MaxListItems)
	snap.Dev.Todos = []syncproto.Todo{}
	for _, t := range lastN(ct.Todos, syncproto.MaxListItems) {
		snap.Dev.Todos = append(snap.Dev.Todos, syncproto.Todo{Text: clip(t.Text, syncproto.MaxText), Done: t.Done})
	}
	// Plano: só existe com tarefas. Done e Total contam todas; a lista sobe
	// cortada nas primeiras MaxPlanTasks, em ordem de n.
	if ct.Plan != nil && len(ct.Plan.Tasks) > 0 {
		plan := &syncproto.Plan{Total: len(ct.Plan.Tasks), Risk: ct.Plan.Risk, Tasks: []syncproto.PlanTask{}}
		for i, t := range ct.Plan.Tasks {
			if t.Status == domain.TaskDone {
				plan.Done++
			}
			if i < syncproto.MaxPlanTasks {
				plan.Tasks = append(plan.Tasks, syncproto.PlanTask{N: t.N,
					Title: clip(oneLine(t.Title), syncproto.MaxTitle), Status: string(t.Status)})
			}
		}
		snap.Dev.Plan = plan
	}
	snap.Questions = []syncproto.Question{}
	for _, q := range ct.Questions {
		if strings.TrimSpace(q.Text) == "" {
			continue // o servidor recusa pergunta vazia
		}
		sq := syncproto.Question{LocalID: q.ID, ServerID: q.ServerQuestionID,
			Text: clip(q.Text, syncproto.MaxQuestion), Answer: clip(q.Answer, syncproto.MaxQuestion),
			AnsweredAt: q.AnsweredAt}
		if q.AddressedTo == "product" {
			sq.AddressedTo = "product" // "dev" é o padrão e vai vazio
		}
		if !q.AskedAt.IsZero() { // pergunta anterior à migração: sem hora
			at := q.AskedAt
			sq.AskedAt = &at
		}
		snap.Questions = append(snap.Questions, sq)
	}
	snap.Questions = lastN(snap.Questions, syncproto.MaxListItems)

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
			Agent: clip(s.Agent, syncproto.MaxLabel), Model: clip(s.Model, syncproto.MaxLabel), StartedAt: s.StartedAt, EndedAt: s.EndedAt,
			DurationS: max(int64(end.Sub(s.StartedAt)/time.Second), 0),
		}
		if s.ActiveS != nil { // nunca passa da duração
			a := min(max(*s.ActiveS, 0), ps.DurationS)
			ps.ActiveS = &a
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
