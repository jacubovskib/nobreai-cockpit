package api

import (
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/pty"
)

// AccountOption descreve uma conta alternativa disponível para um terminal.
type AccountOption struct {
	Name      string  `json:"name"`
	Pct       float64 `json:"pct"`
	LoggedIn  bool    `json:"logged_in"`
	OverLimit bool    `json:"over_limit"`
}

// TerminalAccounts descreve a conta atual e as opções de troca manual de um terminal.
type TerminalAccounts struct {
	SessionID string          `json:"session_id"`
	Current   string          `json:"current"`
	TurnOpen  bool            `json:"turn_open"`
	Options   []AccountOption `json:"options"`
}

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
	return 0
}

func isOverLimit(pct float64, limit int) bool {
	if limit > 0 {
		return pct >= float64(limit)
	}
	return pct >= 100
}

// listAccountOptions: GET /api/account-options devolve, por terminal da
// plataforma elegível, as outras contas da empresa do projeto com uso e login.
func (s *server) listAccountOptions(w http.ResponseWriter, r *http.Request) {
	out := map[string]TerminalAccounts{}
	if s.deps.Terminals == nil {
		writeJSON(w, http.StatusOK, out)
		return
	}
	reg, err := s.loadRegistry()
	if err != nil || !reg.Managed() {
		writeJSON(w, http.StatusOK, out)
		return
	}
	ps, err := s.st.ListProjects()
	if err != nil {
		writeJSON(w, http.StatusOK, out)
		return
	}
	byID := map[int64]accounts.ProjectRef{}
	for _, ref := range s.projectAccountRefs(ps) {
		byID[ref.ID] = ref
	}
	set, _ := s.st.GetSettings()
	loggedIn := s.loginFunc(reg)
	now := s.now()

	for _, t := range s.deps.Terminals.List() {
		if t.EndedAt != nil || t.Agent != "claude" || t.Origin != termOriginPlatform || t.PID <= 0 {
			continue
		}
		sess, err := s.st.SessionByPID(t.PID)
		if err != nil || sess == nil || !sess.Live() {
			continue
		}
		projID := s.terminalProjectID(t, sess)
		if projID == 0 {
			continue
		}
		_, fromCompany := reg.EffectiveFrom(projID, byID)
		list := accounts.CompanyAccountsOf(projID, byID)
		if !fromCompany || len(list) < 2 {
			continue
		}
		current := t.Account
		if current == "" || s.configDirForAccount(reg, current) == "" {
			continue
		}
		opts := make([]AccountOption, 0, len(list)-1)
		for _, name := range list {
			if name == current {
				continue
			}
			pct := s.accountPct(name, now)
			opts = append(opts, AccountOption{
				Name:      name,
				Pct:       pct,
				LoggedIn:  loggedIn(name),
				OverLimit: isOverLimit(pct, set.AccountSwitchPct),
			})
		}
		if len(opts) == 0 {
			continue
		}
		turnOpen, _ := s.st.TurnOpen(sess.ID)
		out[t.ID] = TerminalAccounts{
			SessionID: sess.ID,
			Current:   current,
			TurnOpen:  turnOpen,
			Options:   opts,
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// requestSwitch: POST /api/account-switches {terminal_id, to} pede a troca
// manual da conta de um terminal da plataforma (202 Accepted).
func (s *server) requestSwitch(w http.ResponseWriter, r *http.Request) {
	if s.deps.Switches == nil || s.deps.Terminals == nil {
		writeError(w, http.StatusServiceUnavailable, "troca de conta indisponível")
		return
	}
	var in struct {
		TerminalID string `json:"terminal_id"`
		To         string `json:"to"`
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
	if t.EndedAt != nil || t.Agent != "claude" || t.Origin != termOriginPlatform || t.PID <= 0 {
		writeError(w, http.StatusConflict, "este terminal não permite trocar de conta")
		return
	}
	sess, err := s.st.SessionByPID(t.PID)
	if err != nil || sess == nil || !sess.Live() {
		writeError(w, http.StatusConflict, "este terminal não permite trocar de conta")
		return
	}
	reg, err := s.loadRegistry()
	if err != nil || !reg.Managed() {
		writeError(w, http.StatusConflict, "este terminal não permite trocar de conta")
		return
	}
	ps, err := s.st.ListProjects()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro interno: "+err.Error())
		return
	}
	byID := map[int64]accounts.ProjectRef{}
	for _, ref := range s.projectAccountRefs(ps) {
		byID[ref.ID] = ref
	}
	projID := s.terminalProjectID(t, sess)
	if projID == 0 {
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
		writeError(w, http.StatusConflict, fmt.Sprintf("a conta %s não está na lista da empresa do projeto", in.To))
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

	cardKey := ""
	if sess.CardID != nil {
		if c, err := s.st.GetCardByID(*sess.CardID); err == nil {
			cardKey = c.Key
		}
	}
	set, _ := s.st.GetSettings()
	now := s.now()
	overLimit := isOverLimit(s.accountPct(in.To, now), set.AccountSwitchPct)

	sw, err := s.deps.Switches.Request(accounts.Switch{
		SessionID:  sess.ID,
		CardKey:    cardKey,
		From:       t.Account,
		To:         in.To,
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

	if open, err := s.st.TurnOpen(sess.ID); err == nil && !open {
		s.deps.Switches.Start(sess.ID)
		if cur, ok := s.deps.Switches.Get(sess.ID); ok {
			sw = cur
		}
	}
	s.publish("switches")
	writeJSON(w, http.StatusAccepted, sw)
}
