package api

import (
	"encoding/json"
	"fmt"
	"github.com/nobretech/nobreai-cockpit/internal/agents"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/board"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/integration"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

// Overview alimenta a sala de controle.
type Overview struct {
	Active    []ActiveSession  `json:"active"`
	Today     TodayTotals      `json:"today"`
	Yesterday YesterdaySummary `json:"yesterday"`
	Alerts    []Alert          `json:"alerts"`
	// NoCard: sessões sem card não encerradas e as encerradas nas últimas 24 h
	// (ended_at preenchido), para "Criar card desta sessão".
	NoCard []SessionWithUsage `json:"no_card"`
	Events []domain.Event     `json:"events"`
}

// YesterdaySummary resume o dia civil anterior: cards concluídos/em revisão,
// cards que continuam pendentes/em andamento e o custo do dia por modelo.
type YesterdaySummary struct {
	Date         string          `json:"date"`
	Implemented  []YesterdayCard `json:"implemented"`
	ToContinue   []YesterdayCard `json:"to_continue"`
	ByModel      []ModelSpend    `json:"by_model"`
	CostUSD      float64         `json:"cost_usd"`
	Credits      float64         `json:"credits,omitempty"`
	CostUnpriced bool            `json:"cost_unpriced,omitempty"`
}

// YesterdayCard é um item do resumo do dia anterior.
type YesterdayCard struct {
	Key          string        `json:"key"`
	Title        string        `json:"title"`
	Column       domain.Column `json:"column"`
	ProjectID    int64         `json:"project_id"`
	WhereStopped string        `json:"where_stopped,omitempty"`
	TasksDone    int           `json:"tasks_done,omitempty"`
	TasksTotal   int           `json:"tasks_total,omitempty"`
	TodosOpen    int           `json:"todos_open,omitempty"`
	CostUSD      float64       `json:"cost_usd"`
	Credits      float64       `json:"credits,omitempty"`
	Unpriced     bool          `json:"unpriced,omitempty"`
}

// ModelSpend é o custo de um modelo em um dia.
type ModelSpend struct {
	Model      string  `json:"model"`
	Agent      string  `json:"agent"`
	CostUSD    float64 `json:"cost_usd"`
	Credits    float64 `json:"credits,omitempty"`
	Unpriced   bool    `json:"unpriced,omitempty"`
	Input      int64   `json:"input"`
	Output     int64   `json:"output"`
	CacheWrite int64   `json:"cache_write"`
	CacheRead  int64   `json:"cache_read"`
}

// noCardWindow é até quando uma sessão sem card encerrada aparece em NoCard.
const noCardWindow = 24 * time.Hour

// ActiveSession é uma sessão não encerrada com seu card, atividade recente e
// custos. Com pid_dead_at preenchido o processo já sumiu (carência antes de
// encerrar): aparece como "processo encerrado há N min", não como viva.
type ActiveSession struct {
	domain.Session
	Card         *domain.Card            `json:"card"`
	LastActivity string                  `json:"last_activity"`
	SessionUsage store.Total             `json:"session_usage"`
	CardTotals   store.Total             `json:"card_totals"`
	Readiness    *domain.ReadinessResult `json:"readiness"`
	// EffectiveProjectID: o projeto do card, se há; senão o da sessão.
	EffectiveProjectID *int64 `json:"effective_project_id"`
}

// AgentSpend é o gasto de hoje de um agente frente ao limite diário
// (DailyUSD 0 = sem limite). Action é a ação do limite em 100% ("pause" ou
// "warn"; vazio sem limite configurado). Credits é o gasto em créditos de
// hoje, à parte do SpentUSD (nunca somado a ele).
type AgentSpend struct {
	Agent    string  `json:"agent"`
	SpentUSD float64 `json:"spent_usd"`
	DailyUSD float64 `json:"daily_usd"`
	Pct      int     `json:"pct"`
	WarnPct  int     `json:"warn_pct"`
	Action   string  `json:"action"`
	Unpriced bool    `json:"unpriced"`
	Credits  float64 `json:"credits"`
}

// TodayTotals são os indicadores do dia local (00:00 até 00:00 seguinte).
type TodayTotals struct {
	// ActiveAgents conta agentes distintos com sessão viva (processo existindo).
	ActiveAgents int `json:"active_agents"`
	// CardsInProgress conta os cards em andamento que não são épicos. Deles,
	// CardsWithoutLive têm sessão aberta sem processo vivo (carência) e
	// CardsManual não têm sessão aberta.
	CardsInProgress  int `json:"cards_in_progress"`
	CardsWithoutLive int `json:"cards_without_live_session"`
	CardsManual      int `json:"cards_manual"`
	// CostUSD soma só o uso com preço; CostUnpriced avisa que há uso sem preço.
	CostUSD      float64 `json:"cost_usd"`
	CostUnpriced bool    `json:"cost_unpriced"`
	// Credits soma o gasto em créditos (Kiro), à parte do CostUSD.
	Credits          float64      `json:"credits"`
	DailyLimitUSD    float64      `json:"daily_limit_usd"`
	TokensInput      int64        `json:"tokens_input"`
	TokensOutput     int64        `json:"tokens_output"`
	TokensCacheWrite int64        `json:"tokens_cache_write"`
	TokensCacheRead  int64        `json:"tokens_cache_read"`
	PerAgent         []AgentSpend `json:"per_agent"`
}

// Alert é um item de "Precisa de atenção". Kind: stale, limit_warn,
// incomplete, unpriced, plan_limit, account_switch, account_switch_off ou
// integration.
type Alert struct {
	Kind    string `json:"kind"`
	CardKey string `json:"card_key"`
	Agent   string `json:"agent"`
	Account string `json:"account,omitempty"`
	Text    string `json:"text"`
	// ResetsAt (só plan_limit e account_switch_off): quando a janela reinicia;
	// a UI esconde o alerta quando o relógio do cliente passa dele.
	ResetsAt *time.Time `json:"resets_at,omitempty"`
	// Integration (só integration): o problema e a ação que o conserta.
	Integration *integration.Problem `json:"integration,omitempty"`
}

func (s *server) overviewRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/overview", s.overview)
}

type overviewScope struct {
	ProjectID     *int64
	Exact         bool
	CompanyFilter string
	Company       *domain.Company
	ProjectIDs    []int64 // nil quando sem filtro; [-1] quando empresa sem projetos
}

func (s *server) parseOverviewScope(w http.ResponseWriter, r *http.Request) (overviewScope, bool) {
	var sc overviewScope
	q := r.URL.Query()
	if v := q.Get("project"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "projeto inválido")
			return sc, false
		}
		sc.ProjectID = &id
		sc.Exact = q.Get("exact") == "1"
	}
	sc.CompanyFilter = strings.TrimSpace(q.Get("company"))
	_, _, ids, ok := s.parseScope(w, r)
	if !ok {
		return sc, false
	}
	sc.ProjectIDs = ids
	if sc.ProjectID != nil {
		if p, err := s.projectByID(*sc.ProjectID); err == nil && p != nil && p.CompanyID != nil {
			if c, err := s.st.GetCompany(*p.CompanyID); err == nil {
				sc.Company = &c
			}
		}
	} else if sc.CompanyFilter != "" && sc.CompanyFilter != "none" {
		if cid, err := strconv.ParseInt(sc.CompanyFilter, 10, 64); err == nil {
			if c, err := s.st.GetCompany(cid); err == nil {
				sc.Company = &c
			}
		}
	}
	return sc, true
}

func (s *server) overview(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.parseOverviewScope(w, r)
	if !ok {
		return
	}
	o, err := s.buildOverview(sc)
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, o)
}

func agentName(id string) string { return agents.DisplayName(id) }

// usd formata em pt-BR: "US$ 8,20".
func usd(v float64) string {
	return "US$ " + strings.Replace(fmt.Sprintf("%.2f", v), ".", ",", 1)
}

// lastActivityText resume o evento em texto curto pt-BR. Mapeamento:
// file_edit → "Edit <path>", file_read → "Read <path>", command → "Bash <comando>",
// note → "nota: <texto>"; os demais tipos viram uma frase fixa (kinds
// desconhecidos aparecem como estão). Textos longos são cortados em 80 caracteres.
func lastActivityText(e domain.Event) string {
	var d struct {
		Path    string `json:"path"`
		Command string `json:"command"`
		Text    string `json:"text"`
	}
	_ = json.Unmarshal(e.Data, &d)
	var t string
	switch e.Kind {
	case domain.EvFileEdit:
		t = strings.TrimSpace("Edit " + d.Path)
	case domain.EvFileRead:
		t = strings.TrimSpace("Read " + d.Path)
	case domain.EvCommand:
		t = strings.TrimSpace("Bash " + d.Command)
	case domain.EvNote:
		t = "nota: " + d.Text
	case domain.EvPrompt:
		t = "prompt enviado"
	case domain.EvDecision:
		t = "decisão registrada"
	case domain.EvEssentialFile:
		t = "arquivo essencial registrado"
	case domain.EvTodo, domain.EvTask:
		t = "tarefa atualizada"
	case domain.EvPlan:
		t = "plano registrado"
	case domain.EvQuestion:
		t = "pergunta registrada"
	case domain.EvSessionStart:
		t = "sessão iniciada"
	case domain.EvSessionEnd:
		t = "sessão encerrada"
	case domain.EvDone:
		t = "marcado como pronto para revisão"
	case domain.EvHowToTest:
		t = "“como testar” registrado"
	case domain.EvLimitPause:
		t = "pausado por limite de custo"
	default:
		t = e.Kind
	}
	if r := []rune(t); len(r) > 80 {
		t = string(r[:79]) + "…"
	}
	return t
}

func (s *server) buildOverview(sc overviewScope) (Overview, error) {
	now := s.now()
	o := Overview{}
	scoped := len(sc.ProjectIDs) > 0
	allowed := map[int64]bool{}
	for _, id := range sc.ProjectIDs {
		if id > 0 {
			allowed[id] = true
		}
	}
	inScope := func(pid *int64) bool {
		if !scoped {
			return true
		}
		return pid != nil && allowed[*pid]
	}

	live, err := s.st.LiveSessions()
	if err != nil {
		return o, err
	}
	var cardFilter store.CardFilter
	if scoped {
		cardFilter.ProjectIDs = sc.ProjectIDs
	}
	cards, err := s.st.ListCards(cardFilter)
	if err != nil {
		return o, err
	}
	byID := make(map[int64]domain.Card, len(cards))
	for _, c := range cards {
		byID[c.ID] = c
	}
	// Para sessões vivas ligadas a um card fora do filtro, precisamos saber o projeto do card.
	allCardsByID := byID
	if scoped {
		if allCards, err := s.st.ListCards(store.CardFilter{}); err == nil {
			allCardsByID = make(map[int64]domain.Card, len(allCards))
			for _, c := range allCards {
				allCardsByID[c.ID] = c
			}
		}
	}
	bySession, err := s.totalsBy("session")
	if err != nil {
		return o, err
	}
	byCard, err := s.totalsBy("card")
	if err != nil {
		return o, err
	}

	// Sessões não encerradas: ativas, sem card, e quais cards têm sessão aberta
	// e dono vivo.
	// Só conta como viva a sessão cujo processo existe (Session.Live).
	o.Active, o.NoCard = []ActiveSession{}, []SessionWithUsage{}
	liveCards, openCards := map[int64]bool{}, map[int64]bool{}
	agents := map[string]bool{}
	scopedSessions := map[string]bool{}
	for _, x := range live {
		effPID := x.ProjectID
		var cardPtr *domain.Card
		if x.CardID != nil {
			if c, ok := allCardsByID[*x.CardID]; ok {
				cCopy := c
				cardPtr = &cCopy
				id := c.ProjectID
				effPID = &id
			}
		}
		if !inScope(effPID) {
			continue
		}
		scopedSessions[x.ID] = true
		if x.Live() {
			agents[x.Agent] = true
		}
		if x.CardID == nil {
			o.NoCard = append(o.NoCard, SessionWithUsage{Session: x, Usage: bySession[x.ID], Unpriced: bySession[x.ID].Unpriced, EffectiveProjectID: x.ProjectID})
		}
		a := ActiveSession{Session: x, SessionUsage: bySession[x.ID], EffectiveProjectID: effPID}
		if ev, err := s.st.LastSessionEvent(x.ID); err != nil {
			return o, err
		} else if ev != nil {
			a.LastActivity = lastActivityText(*ev)
		}
		if x.CardID != nil {
			openCards[*x.CardID] = true
			if x.Live() {
				liveCards[*x.CardID] = true
			}
			if cardPtr != nil {
				c := *cardPtr
				a.Card = &c
				a.CardTotals = byCard[c.Key]
				ct, err := s.st.CardContent(c.ID)
				if err != nil {
					return o, err
				}
				rd, err := s.readiness(c, ct, x.Live())
				if err != nil {
					return o, err
				}
				a.Readiness = &rd
			}
		}
		o.Active = append(o.Active, a)
	}
	ended, err := s.st.EndedWithoutCardSince(now.Add(-noCardWindow))
	if err != nil {
		return o, err
	}
	for _, x := range withUsage(ended, bySession, nil) {
		if inScope(x.EffectiveProjectID) {
			scopedSessions[x.ID] = true
			o.NoCard = append(o.NoCard, x)
		}
	}

	// Alertas, na ordem stale, limit_warn, incomplete, unpriced.
	o.Alerts = []Alert{}
	staleSeen := map[int64]bool{}
	for _, x := range live {
		if x.CardID == nil || x.PIDDeadAt == nil || staleSeen[*x.CardID] {
			continue
		}
		c, ok := byID[*x.CardID]
		// Épico em andamento é só reflexo das filhas: não fica "sem sessão viva".
		if !ok || c.Column != domain.EmAndamento || c.Type == domain.TypeEpico {
			continue
		}
		staleSeen[c.ID] = true
		// Minutos desde que o PID sumiu (pid_dead_at), não desde o último evento.
		min := max(int(now.Sub(*x.PIDDeadAt)/time.Minute), 0)
		o.Alerts = append(o.Alerts, Alert{Kind: "stale", CardKey: c.Key, Agent: x.Agent,
			Text: fmt.Sprintf("%s está em “Em andamento” sem sessão viva há %d min.", c.Key, min)})
	}

	// Hoje.
	from, to := board.DayBounds(now)
	todayAgents, err := s.st.Totals(store.TotalsFilter{From: from, To: to, GroupBy: "agent", ProjectIDs: sc.ProjectIDs})
	if err != nil {
		return o, err
	}
	limits, err := s.st.ListLimits()
	if err != nil {
		return o, err
	}
	t := &o.Today
	t.ActiveAgents = len(agents)
	spent := map[string]store.Total{}
	for _, ta := range todayAgents {
		spent[ta.Key] = ta
		t.CostUSD += ta.CostUSD
		t.CostUnpriced = t.CostUnpriced || ta.Unpriced
		t.Credits += ta.Credits
		t.TokensInput += ta.Input
		t.TokensOutput += ta.Output
		t.TokensCacheWrite += ta.CacheWrite
		t.TokensCacheRead += ta.CacheRead
	}
	t.PerAgent = []AgentSpend{}
	seen := map[string]bool{}
	for _, l := range limits {
		if sc.Company != nil && !sc.Company.AllowsProvider(l.Agent) && spent[l.Agent].CostUSD == 0 && spent[l.Agent].Credits == 0 {
			continue
		}
		t.DailyLimitUSD += l.DailyUSD
		seen[l.Agent] = true
		if scoped {
			sUSD := spent[l.Agent].CostUSD
			pct := 0
			if l.DailyUSD > 0 {
				pct = int((sUSD / l.DailyUSD) * 100)
			}
			t.PerAgent = append(t.PerAgent, AgentSpend{Agent: l.Agent, SpentUSD: sUSD, DailyUSD: l.DailyUSD,
				Pct: pct, WarnPct: l.WarnPct, Action: l.Action, Unpriced: spent[l.Agent].Unpriced, Credits: spent[l.Agent].Credits})
		} else {
			ls, err := board.LimitStatus(s.st, l.Agent, nil, now)
			if err != nil {
				return o, err
			}
			t.PerAgent = append(t.PerAgent, AgentSpend{Agent: l.Agent, SpentUSD: ls.AgentSpentUSD, DailyUSD: l.DailyUSD,
				Pct: ls.Pct, WarnPct: l.WarnPct, Action: l.Action, Unpriced: spent[l.Agent].Unpriced, Credits: spent[l.Agent].Credits})
			if ls.Warn || ls.Over {
				o.Alerts = append(o.Alerts, Alert{Kind: "limit_warn", Agent: l.Agent,
					Text: fmt.Sprintf("%s usou %d%% do limite diário (%s de %s).", agentName(l.Agent), ls.Pct, usd(ls.AgentSpentUSD), usd(l.DailyUSD))})
			}
		}
	}
	for _, ta := range todayAgents {
		if !seen[ta.Key] {
			t.PerAgent = append(t.PerAgent, AgentSpend{Agent: ta.Key, SpentUSD: ta.CostUSD, Unpriced: ta.Unpriced, Credits: ta.Credits})
		}
	}
	sort.Slice(t.PerAgent, func(i, j int) bool { return t.PerAgent[i].Agent < t.PerAgent[j].Agent })

	set, err := s.st.GetSettings()
	if err != nil {
		return o, err
	}
	for _, c := range cards {
		switch c.Column {
		case domain.EmAndamento:
			// A coluna do épico só reflete as filhas, que já são contadas.
			if c.Type == domain.TypeEpico {
				continue
			}
			t.CardsInProgress++
			switch {
			case domain.IsManual(c, openCards[c.ID]):
				t.CardsManual++
			case !liveCards[c.ID]:
				t.CardsWithoutLive++
			}
		case domain.Pausado:
			ct, err := s.st.CardContent(c.ID)
			if err != nil {
				return o, err
			}
			rd, err := s.readiness(c, ct, liveCards[c.ID])
			if err != nil {
				return o, err
			}
			if set.IncompleteAction == "mark" && c.HandoffIncomplete && !rd.Ready {
				o.Alerts = append(o.Alerts, Alert{Kind: "incomplete", CardKey: c.Key,
					Text: fmt.Sprintf("%s foi pausado com handoff incompleto.", c.Key)})
			}
		}
	}

	models, err := s.st.Totals(store.TotalsFilter{GroupBy: "model", ProjectIDs: sc.ProjectIDs})
	if err != nil {
		return o, err
	}
	var unpriced []string
	for _, m := range models {
		if m.Unpriced {
			unpriced = append(unpriced, m.Key)
		}
	}
	if len(unpriced) > 0 {
		o.Alerts = append(o.Alerts, Alert{Kind: "unpriced",
			Text: "Há uso de modelos sem preço configurado: " + strings.Join(unpriced, ", ") + "."})
	}

	planAlerts, err := s.planAlerts(now, sc.ProjectID, sc.Exact, sc.CompanyFilter)
	if err != nil {
		return o, err
	}
	o.Alerts = append(o.Alerts, planAlerts...)
	o.Alerts = append(o.Alerts, s.switchAlerts()...)
	o.Alerts = append(o.Alerts, s.switchOffAlerts(now)...)
	if s.deps.Integration != nil && (sc.Company == nil || sc.Company.AllowsProvider("claude")) {
		for _, p := range s.deps.Integration.Problems() {
			p := p
			o.Alerts = append(o.Alerts, Alert{Kind: "integration", Agent: "claude", Text: p.Text, Integration: &p})
		}
	}

	rawEvents, err := s.st.RecentEvents(30)
	if err != nil {
		return o, err
	}
	if scoped {
		o.Events = []domain.Event{}
		for _, ev := range rawEvents {
			if (ev.CardID != nil && byID[*ev.CardID].ID != 0) || scopedSessions[ev.SessionID] {
				o.Events = append(o.Events, ev)
			}
		}
	} else {
		o.Events = nonNil(rawEvents)
	}

	// Resumo do dia anterior (ontem local: [00:00 ontem, 00:00 hoje)).
	yFrom, yTo := board.DayBounds(now.AddDate(0, 0, -1))
	ySummary, err := s.buildYesterday(yFrom, yTo, cards, sc.ProjectIDs)
	if err != nil {
		return o, err
	}
	o.Yesterday = ySummary
	return o, nil
}

func (s *server) buildYesterday(from, to time.Time, cards []domain.Card, projectIDs []int64) (YesterdaySummary, error) {
	ys := YesterdaySummary{
		Date:        from.Format("2006-01-02"),
		Implemented: []YesterdayCard{},
		ToContinue:  []YesterdayCard{},
		ByModel:     []ModelSpend{},
	}
	activeIDs, err := s.st.CardIDsActiveBetween(from, to)
	if err != nil {
		return ys, err
	}
	yCardTotals, err := s.st.Totals(store.TotalsFilter{From: from, To: to, GroupBy: "card", ProjectIDs: projectIDs})
	if err != nil {
		return ys, err
	}
	yByCard := make(map[string]store.Total, len(yCardTotals))
	for _, ct := range yCardTotals {
		yByCard[ct.Key] = ct
	}
	yModels, err := s.st.Totals(store.TotalsFilter{From: from, To: to, GroupBy: "model", ProjectIDs: projectIDs})
	if err != nil {
		return ys, err
	}
	for _, m := range yModels {
		ys.CostUSD += m.CostUSD
		ys.Credits += m.Credits
		ys.CostUnpriced = ys.CostUnpriced || m.Unpriced
		ys.ByModel = append(ys.ByModel, ModelSpend{
			Model:      m.Key,
			Agent:      m.Agent,
			CostUSD:    m.CostUSD,
			Credits:    m.Credits,
			Unpriced:   m.Unpriced,
			Input:      m.Input,
			Output:     m.Output,
			CacheWrite: m.CacheWrite,
			CacheRead:  m.CacheRead,
		})
	}
	sort.Slice(ys.ByModel, func(i, j int) bool {
		if ys.ByModel[i].CostUSD != ys.ByModel[j].CostUSD {
			return ys.ByModel[i].CostUSD > ys.ByModel[j].CostUSD
		}
		if ys.ByModel[i].Credits != ys.ByModel[j].Credits {
			return ys.ByModel[i].Credits > ys.ByModel[j].Credits
		}
		return ys.ByModel[i].Model < ys.ByModel[j].Model
	})

	type cardEntry struct {
		yc      YesterdayCard
		updated time.Time
	}
	var impl, cont []cardEntry
	for _, c := range cards {
		if c.Type == domain.TypeEpico || !activeIDs[c.ID] {
			continue
		}
		switch c.Column {
		case domain.Revisao, domain.Concluido, domain.EmAndamento, domain.Pausado:
		default:
			continue
		}
		ct, err := s.st.CardContent(c.ID)
		if err != nil {
			return ys, err
		}
		tasksDone, tasksTotal := 0, 0
		if ct.Plan != nil {
			tasksTotal = len(ct.Plan.Tasks)
			for _, tk := range ct.Plan.Tasks {
				if tk.Status == domain.TaskDone {
					tasksDone++
				}
			}
		}
		todosOpen := 0
		for _, td := range ct.Todos {
			if !td.Done {
				todosOpen++
			}
		}
		usage := yByCard[c.Key]
		entry := cardEntry{
			yc: YesterdayCard{
				Key:          c.Key,
				Title:        c.Title,
				Column:       c.Column,
				ProjectID:    c.ProjectID,
				WhereStopped: c.WhereStopped,
				TasksDone:    tasksDone,
				TasksTotal:   tasksTotal,
				TodosOpen:    todosOpen,
				CostUSD:      usage.CostUSD,
				Credits:      usage.Credits,
				Unpriced:     usage.Unpriced,
			},
			updated: c.UpdatedAt,
		}
		if c.Column == domain.Revisao || c.Column == domain.Concluido {
			impl = append(impl, entry)
		} else {
			cont = append(cont, entry)
		}
	}
	sort.Slice(impl, func(i, j int) bool { return impl[i].updated.After(impl[j].updated) })
	sort.Slice(cont, func(i, j int) bool {
		if cont[i].yc.Column != cont[j].yc.Column {
			return cont[i].yc.Column == domain.EmAndamento
		}
		return cont[i].updated.After(cont[j].updated)
	})
	for _, e := range impl {
		ys.Implemented = append(ys.Implemented, e.yc)
	}
	for _, e := range cont {
		ys.ToContinue = append(ys.ToContinue, e.yc)
	}
	return ys, nil
}
