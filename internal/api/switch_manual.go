package api

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/pty"
)

// AccountOption descreve um destino disponível para troca manual de um terminal:
// outra conta do Claude ou outro agente instalado e permitido pela empresa.
type AccountOption struct {
	Name             string  `json:"name"`
	Agent            string  `json:"agent"`
	Account          string  `json:"account,omitempty"`
	Label            string  `json:"label"`
	Pct              float64 `json:"pct"`
	HasPct           bool    `json:"has_pct,omitempty"`
	LoggedIn         bool    `json:"logged_in"`
	OverLimit        bool    `json:"over_limit"`
	SameConversation bool    `json:"same_conversation"`
}

// TerminalAccounts descreve o agente/conta atual e as opções de troca manual de um terminal.
type TerminalAccounts struct {
	SessionID string          `json:"session_id"`
	Agent     string          `json:"agent"`
	Current   string          `json:"current"`
	TurnOpen  bool            `json:"turn_open"`
	Options   []AccountOption `json:"options"`
}

const termSwitchPrefix = "term:"

func termSwitchID(terminalID string) string { return termSwitchPrefix + terminalID }
func isTermSwitchID(id string) bool         { return strings.HasPrefix(id, termSwitchPrefix) }

func (s *server) terminalProjectID(t pty.Info, sess *domain.Session) int64 {
	if sess != nil && sess.ProjectID != nil {
		return *sess.ProjectID
	}
	dir := t.Dir
	if dir == "" && sess != nil {
		dir = sess.Cwd
	}
	if dir != "" {
		if p, err := s.st.ProjectForPath(dir); err == nil && p != nil {
			return p.ID
		}
	}
	if t.CardKey != "" {
		if c, err := s.st.GetCard(t.CardKey); err == nil && c.ProjectID > 0 {
			return c.ProjectID
		}
	}
	return 0
}

// terminalLiveSession acha a sessão viva de um terminal da plataforma: primeiro
// pelo PID direto; se não casar (ex.: Antigravity via servidor compartilhado,
// onde os hooks nascem com outro PID), tenta casar por card ou por diretório
// único do mesmo agente (sem roubar sessão de outro terminal vivo). Pode
// devolver nil quando o terminal ainda não tem sessão registrada.
func (s *server) terminalLiveSession(t pty.Info, allLive []domain.Session, otherTermPIDs map[int]bool) *domain.Session {
	if t.PID > 0 {
		if sess, err := s.st.SessionByPID(t.PID); err == nil && sess != nil && sess.Live() {
			return sess
		}
	}
	if len(allLive) == 0 {
		return nil
	}
	if t.CardKey != "" {
		if c, err := s.st.GetCard(t.CardKey); err == nil {
			var best *domain.Session
			for i := range allLive {
				cand := &allLive[i]
				if !cand.Live() || cand.Agent != t.Agent || cand.CardID == nil || *cand.CardID != c.ID {
					continue
				}
				if cand.PID > 0 && otherTermPIDs[cand.PID] {
					continue
				}
				if best == nil || cand.LastEventAt.After(best.LastEventAt) {
					best = cand
				}
			}
			if best != nil {
				return best
			}
		}
	}
	if t.Dir != "" {
		var matched *domain.Session
		count := 0
		for i := range allLive {
			cand := &allLive[i]
			if !cand.Live() || cand.Agent != t.Agent || cand.Cwd == "" {
				continue
			}
			if cand.PID > 0 && otherTermPIDs[cand.PID] {
				continue
			}
			if accounts.SameDir(cand.Cwd, t.Dir) {
				matched = cand
				count++
			}
		}
		if count == 1 {
			return matched
		}
	}
	return nil
}

func isOverLimit(pct float64, limit int) bool {
	if limit > 0 {
		return pct >= float64(limit)
	}
	return pct >= 100
}

// listAccountOptions: GET /api/account-options devolve, por terminal da
// plataforma elegível, as outras contas do Claude e os outros agentes
// instalados permitidos pela empresa do projeto.
func (s *server) listAccountOptions(w http.ResponseWriter, r *http.Request) {
	out := map[string]TerminalAccounts{}
	if s.deps.Terminals == nil {
		writeJSON(w, http.StatusOK, out)
		return
	}
	reg, _ := s.loadRegistry()
	ps, err := s.st.ListProjects()
	if err != nil {
		writeJSON(w, http.StatusOK, out)
		return
	}
	cs, err := s.st.ListCompanies()
	if err != nil {
		writeJSON(w, http.StatusOK, out)
		return
	}
	byID := map[int64]accounts.ProjectRef{}
	for _, ref := range s.projectAccountRefsWith(ps, cs) {
		byID[ref.ID] = ref
	}
	set, _ := s.st.GetSettings()
	loggedIn := s.loginFunc(reg)
	now := s.now()

	claudeInstalled := false
	if s.deps.Agents != nil {
		if ad, ok := s.deps.Agents.Get("claude"); ok && ad.Binary() != "" {
			claudeInstalled = true
		}
	}

	allTerms := s.deps.Terminals.List()
	allLive, _ := s.st.LiveSessions()
	livePIDs := map[int]string{}
	for _, lt := range allTerms {
		if lt.EndedAt == nil && lt.Origin == termOriginPlatform && lt.PID > 0 {
			livePIDs[lt.PID] = lt.ID
		}
	}

	for _, t := range allTerms {
		if t.EndedAt != nil || t.Origin != termOriginPlatform || t.PID <= 0 || t.Agent == "" {
			continue
		}
		otherPIDs := map[int]bool{}
		for pid, tid := range livePIDs {
			if tid != t.ID {
				otherPIDs[pid] = true
			}
		}
		sess := s.terminalLiveSession(t, allLive, otherPIDs)
		projID := s.terminalProjectID(t, sess)
		comp := companyOfProject(projID, ps, cs)
		allows := func(agent string) bool {
			return comp == nil || comp.AllowsProvider(agent)
		}

		var opts []AccountOption

		// 1. Opções de contas do Claude.
		if allows("claude") && (claudeInstalled || t.Agent == "claude") {
			if t.Agent == "claude" {
				if sess != nil && reg.Managed() && projID > 0 && t.Account != "" && s.configDirForAccount(reg, t.Account) != "" {
					_, fromCompany := reg.EffectiveFrom(projID, byID)
					list := accounts.CompanyAccountsOf(projID, byID)
					if fromCompany && len(list) >= 2 {
						for _, name := range list {
							if name == t.Account {
								continue
							}
							u, hasReading := s.accountUsage(name, now)
							pct := u.UsedPct(now)
							opts = append(opts, AccountOption{
								Name:             name,
								Agent:            "claude",
								Account:          name,
								Label:            name,
								Pct:              pct,
								HasPct:           hasReading,
								LoggedIn:         loggedIn(name),
								OverLimit:        isOverLimit(pct, set.AccountSwitchPct),
								SameConversation: true,
							})
						}
					}
				}
			} else if claudeInstalled {
				if reg.Managed() {
					for _, name := range claudeTargetsForProject(projID, reg, byID) {
						u, hasReading := s.accountUsage(name, now)
						pct := u.UsedPct(now)
						opts = append(opts, AccountOption{
							Name:             name,
							Agent:            "claude",
							Account:          name,
							Label:            providerTargetLabel("claude", name),
							Pct:              pct,
							HasPct:           hasReading,
							LoggedIn:         loggedIn(name),
							OverLimit:        isOverLimit(pct, set.AccountSwitchPct),
							SameConversation: false,
						})
					}
				} else {
					opts = append(opts, AccountOption{
						Name:             "claude",
						Agent:            "claude",
						Label:            "Claude",
						LoggedIn:         true,
						SameConversation: false,
					})
				}
			}
		}

		// 2. Outros agentes instalados e permitidos pela empresa.
		if s.deps.Agents != nil {
			for _, ad := range s.deps.Agents.All() {
				name := ad.Name()
				if name == "claude" || name == t.Agent || ad.Binary() == "" || !allows(name) {
					continue
				}
				pct, hasPct := s.agentPct(name, now)
				opts = append(opts, AccountOption{
					Name:             name,
					Agent:            name,
					Label:            providerTargetLabel(name, ""),
					Pct:              pct,
					HasPct:           hasPct,
					LoggedIn:         true,
					OverLimit:        hasPct && pct >= 100,
					SameConversation: false,
				})
			}
		}

		if len(opts) == 0 {
			continue
		}
		sessionID := ""
		turnOpen := false
		if sess != nil {
			sessionID = sess.ID
			turnOpen, _ = s.st.TurnOpen(sess.ID)
		}
		out[t.ID] = TerminalAccounts{
			SessionID: sessionID,
			Agent:     t.Agent,
			Current:   t.Account,
			TurnOpen:  turnOpen,
			Options:   opts,
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// requestSwitch: POST /api/account-switches {terminal_id, to, to_agent} pede a
// troca manual da conta (Claude -> Claude) ou do agente/provider de um terminal
// da plataforma (202 Accepted).
func (s *server) requestSwitch(w http.ResponseWriter, r *http.Request) {
	if s.deps.Switches == nil || s.deps.Terminals == nil {
		writeError(w, http.StatusServiceUnavailable, "troca de conta indisponível")
		return
	}
	var in struct {
		TerminalID string `json:"terminal_id"`
		To         string `json:"to"`
		ToAgent    string `json:"to_agent"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	tm, ok := s.deps.Terminals.Get(in.TerminalID)
	if !ok {
		writeError(w, http.StatusNotFound, "terminal não encontrado")
		return
	}
	t := tm.Info()
	if t.EndedAt != nil || t.Origin != termOriginPlatform || t.PID <= 0 || t.Agent == "" {
		writeError(w, http.StatusConflict, "este terminal não permite trocar de conta")
		return
	}
	allLive, _ := s.st.LiveSessions()
	otherPIDs := map[int]bool{}
	for _, lt := range s.deps.Terminals.List() {
		if lt.EndedAt == nil && lt.Origin == termOriginPlatform && lt.PID > 0 && lt.ID != t.ID {
			otherPIDs[lt.PID] = true
		}
	}
	sess := s.terminalLiveSession(t, allLive, otherPIDs)

	toAgent := strings.TrimSpace(in.ToAgent)
	if toAgent == "" {
		toAgent = "claude"
	}

	if t.Agent == "claude" && toAgent == "claude" && sess == nil {
		writeError(w, http.StatusConflict, "este terminal não permite trocar de conta")
		return
	}

	ps, err := s.st.ListProjects()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro interno: "+err.Error())
		return
	}
	cs, err := s.st.ListCompanies()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro interno: "+err.Error())
		return
	}
	byID := map[int64]accounts.ProjectRef{}
	for _, ref := range s.projectAccountRefsWith(ps, cs) {
		byID[ref.ID] = ref
	}
	projID := s.terminalProjectID(t, sess)
	comp := companyOfProject(projID, ps, cs)
	if comp != nil && !comp.AllowsProvider(toAgent) {
		writeError(w, http.StatusConflict, fmt.Sprintf("o agente %s não está liberado para o espaço do projeto", providerTargetLabel(toAgent, "")))
		return
	}

	reg, _ := s.loadRegistry()
	set, _ := s.st.GetSettings()
	now := s.now()
	overLimit := false

	if t.Agent == "claude" && toAgent == "claude" {
		if !reg.Managed() || projID == 0 {
			writeError(w, http.StatusConflict, "este terminal não permite trocar de conta")
			return
		}
		_, fromCompany := reg.EffectiveFrom(projID, byID)
		list := accounts.CompanyAccountsOf(projID, byID)
		if !fromCompany || len(list) < 2 {
			writeError(w, http.StatusConflict, "este terminal não permite trocar de conta")
			return
		}
		srcCfg := s.configDirForAccount(reg, t.Account)
		if t.Account == "" || srcCfg == "" {
			writeError(w, http.StatusConflict, "este terminal não permite trocar de conta")
			return
		}
		if in.To == t.Account {
			writeError(w, http.StatusConflict, fmt.Sprintf("este terminal já está na conta %s", in.To))
			return
		}
		if in.To == "" || !slices.Contains(list, in.To) {
			writeError(w, http.StatusConflict, fmt.Sprintf("a conta %s não está na lista do espaço do projeto", in.To))
			return
		}
		if !s.loginFunc(reg)(in.To) {
			writeError(w, http.StatusConflict, fmt.Sprintf("a conta %s está sem login", in.To))
			return
		}
		if s.sharedConversation(*sess) {
			writeError(w, http.StatusConflict, "esta conversa está aberta em outra janela")
			return
		}
		if sess.ProviderSessionID == "" {
			writeError(w, http.StatusConflict, accounts.ErrNoConversation.Error())
			return
		}
		_, found, err := accounts.FindConversation(srcCfg, sess.ProviderSessionID)
		if err != nil {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		if !found {
			writeError(w, http.StatusConflict, accounts.ErrNoConversation.Error())
			return
		}
		overLimit = isOverLimit(s.accountPct(in.To, now), set.AccountSwitchPct)
	} else {
		// Troca de agente/provider.
		if t.Agent == toAgent {
			writeError(w, http.StatusConflict, fmt.Sprintf("este terminal já está em %s", providerTargetLabel(toAgent, "")))
			return
		}
		if s.deps.Agents == nil {
			writeError(w, http.StatusConflict, msgAgentUnavailable)
			return
		}
		ad, ok := s.deps.Agents.Get(toAgent)
		if !ok {
			writeError(w, http.StatusConflict, msgAgentUnavailable)
			return
		}
		if ad.Binary() == "" {
			writeError(w, http.StatusConflict, noAgentBinMsg(ad))
			return
		}
		if toAgent == "claude" {
			if reg.Managed() {
				targets := claudeTargetsForProject(projID, reg, byID)
				if in.To == "" && len(targets) > 0 {
					in.To = targets[0]
				}
				if in.To == "" {
					writeError(w, http.StatusConflict, "nenhuma conta do Claude liberada para este projeto")
					return
				}
				if !slices.Contains(targets, in.To) {
					writeError(w, http.StatusConflict, fmt.Sprintf("a conta %s não está liberada para este projeto", in.To))
					return
				}
				if !s.loginFunc(reg)(in.To) {
					writeError(w, http.StatusConflict, fmt.Sprintf("a conta %s está sem login", in.To))
					return
				}
				overLimit = isOverLimit(s.accountPct(in.To, now), set.AccountSwitchPct)
			} else {
				in.To = ""
			}
		} else {
			in.To = ""
		}
	}

	cardKey := t.CardKey
	if sess != nil && sess.CardID != nil {
		if c, err := s.st.GetCardByID(*sess.CardID); err == nil {
			cardKey = c.Key
		}
	}
	switchSessionID := termSwitchID(t.ID)
	if sess != nil {
		switchSessionID = sess.ID
	}

	sw, err := s.deps.Switches.Request(accounts.Switch{
		SessionID:  switchSessionID,
		CardKey:    cardKey,
		From:       t.Account,
		To:         in.To,
		FromAgent:  t.Agent,
		ToAgent:    toAgent,
		TerminalID: t.ID,
		OverLimit:  overLimit,
		CreatedAt:  now,
	})
	if err != nil {
		if errors.Is(err, accounts.ErrSwitchRunning) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if sess == nil {
		s.deps.Switches.Start(sw.SessionID)
		if cur, ok := s.deps.Switches.Get(sw.SessionID); ok {
			sw = cur
		}
	} else if open, err := s.st.TurnOpen(sess.ID); err == nil && !open {
		s.deps.Switches.Start(sess.ID)
		if cur, ok := s.deps.Switches.Get(sess.ID); ok {
			sw = cur
		}
	}
	s.publish("switches")
	writeJSON(w, http.StatusAccepted, sw)
}
