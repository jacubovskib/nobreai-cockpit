package api

import (
	"fmt"
	"net/http"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

func (s *server) switchRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/account-switches", s.listSwitches)
	mux.HandleFunc("POST /api/account-switches/{session}/cancel", s.cancelSwitch)
}

func (s *server) listSwitches(w http.ResponseWriter, r *http.Request) {
	out := []accounts.Switch{}
	if s.deps.Switches != nil {
		out = s.deps.Switches.List()
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) cancelSwitch(w http.ResponseWriter, r *http.Request) {
	if s.deps.Switches == nil {
		writeError(w, http.StatusNotFound, "troca não encontrada")
		return
	}
	id := r.PathValue("session")
	if s.deps.Switches.Cancel(id) {
		s.publish("switches")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	cur, ok := s.deps.Switches.Get(id)
	switch {
	case !ok:
		writeError(w, http.StatusNotFound, "troca não encontrada")
	case cur.State == accounts.SwitchRunning || cur.State == accounts.SwitchDone:
		writeError(w, http.StatusConflict, "a troca já começou")
	default:
		w.WriteHeader(http.StatusNoContent) // já cancelada (ou falhou): nada a fazer
	}
}

// offerSwitch cria a troca de conta pendente da sessão quando a leitura do
// Claude passa do limite configurado e a conta veio da lista da empresa.
func (s *server) offerSwitch(sess domain.Session, accountKey string, rd domain.PlanReading) {
	if s.deps.Switches == nil || rd.Agent != "claude" || sess.CardID == nil || sess.ProjectID == nil {
		return
	}
	set, err := s.st.GetSettings()
	if err != nil || set.AccountSwitchPct <= 0 {
		return
	}
	now := s.now()
	window, pct := "", -1.0
	for _, c := range []struct {
		name string
		w    *domain.PlanWindow
	}{{domain.PlanFiveHour, rd.FiveHour}, {domain.PlanSevenDay, rd.SevenDay}} {
		if c.w == nil || (c.w.ResetsAt != nil && !c.w.ResetsAt.After(now)) {
			continue
		}
		if c.w.UsedPct > pct {
			window, pct = c.name, c.w.UsedPct
		}
	}
	if window == "" || pct < float64(set.AccountSwitchPct) {
		return
	}
	card, err := s.st.GetCardByID(*sess.CardID)
	if err != nil {
		return
	}
	ps, err := s.st.ListProjects()
	if err != nil {
		return
	}
	refs := s.projectAccountRefs(ps)
	byID := make(map[int64]accounts.ProjectRef, len(refs))
	for _, r := range refs {
		byID[r.ID] = r
	}
	reg, _ := s.loadRegistry()
	_, fromCompany := reg.EffectiveFrom(*sess.ProjectID, byID)
	list := accounts.CompanyAccountsOf(*sess.ProjectID, byID)
	if !fromCompany || len(list) < 2 {
		return
	}
	from := ""
	for _, name := range list {
		if acc, ok := reg.Find(name); ok && s.normalizeAccountKeyWith(reg, acc.ConfigDir) == accountKey {
			from = name
			break
		}
	}
	if from == "" {
		return
	}
	to, ok := accounts.Next(list, from, s.companyUsage(list), s.loginFunc(reg), set.AccountSwitchPct, now)
	if !ok {
		return
	}
	platform := false
	if s.deps.Terminals != nil && sess.PID > 0 {
		for _, t := range s.deps.Terminals.List() {
			if t.PID == sess.PID {
				platform = true
				break
			}
		}
	}
	if s.deps.Switches.Offer(accounts.Switch{SessionID: sess.ID, CardKey: card.Key, From: from, To: to,
		Window: window, Pct: pct, Platform: platform}) {
		s.publish("switches")
	}
}

// switchAlerts são os avisos das trocas aguardando o fim do turno ou a ação do usuário.
func (s *server) switchAlerts() []Alert {
	if s.deps.Switches == nil {
		return nil
	}
	var out []Alert
	for _, sw := range s.deps.Switches.List() {
		if sw.State != accounts.SwitchPending && sw.State != accounts.SwitchHeld {
			continue
		}
		win := "5h"
		if sw.Window == domain.PlanSevenDay {
			win = "7d"
		}
		head := fmt.Sprintf("Conta %s em %.0f%% do limite de %s: ", sw.From, sw.Pct, win)
		text := head + fmt.Sprintf("reabra %s na plataforma para seguir na conta %s.", sw.CardKey, sw.To)
		if sw.Platform {
			text = head + fmt.Sprintf("%s reabre na conta %s ao fim do turno.", sw.CardKey, sw.To)
		}
		out = append(out, Alert{Kind: "account_switch", CardKey: sw.CardKey, Agent: "claude", Account: sw.From, Text: text})
	}
	return out
}
