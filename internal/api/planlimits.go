package api

import (
	"fmt"
	"math"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"github.com/nobretech/nobreai-cockpit/internal/agents"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

func (s *server) planLimitsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/plan-limits", s.postPlanLimits)
	mux.HandleFunc("POST /api/plan-limits/refresh", s.refreshPlanLimits)
	mux.HandleFunc("GET /api/plan-limits", s.getPlanLimits)
}

// planWindowIn é uma janela como o Claude Code a escreve no JSON da status
// line; chaves desconhecidas (ex.: spend_limit) são ignoradas.
type planWindowIn struct {
	UsedPercentage *float64 `json:"used_percentage"`
	ResetsAt       *float64 `json:"resets_at"`
}

// valid devolve a janela do domínio, ou nil quando used_percentage falta ou
// está fora de 0–100. resets_at que não seja inteiro positivo é ignorado.
func (w *planWindowIn) valid() *domain.PlanWindow {
	if w == nil || w.UsedPercentage == nil {
		return nil
	}
	u := *w.UsedPercentage
	if math.IsNaN(u) || u < 0 || u > 100 {
		return nil
	}
	out := &domain.PlanWindow{UsedPct: u}
	if r := w.ResetsAt; r != nil && *r > 0 && *r == math.Trunc(*r) && *r < 1e12 {
		t := time.Unix(int64(*r), 0).UTC()
		out.ResetsAt = &t
	}
	return out
}

// normalizeAccountKeyWith reduz configDir à chave gravada em plan_limits.account:
// "" para a conta padrão (~/.claude) ou o caminho limpo da pasta da conta.
func (s *server) normalizeAccountKeyWith(reg accounts.Registry, configDir string) string {
	dir := strings.TrimSpace(configDir)
	if dir == "" {
		return ""
	}
	if expanded, ok := s.expandDir(dir); ok {
		dir = expanded
	} else {
		dir = filepath.Clean(dir)
	}
	defDir := s.defaultConfigDir()
	if defDir != "" && accounts.SameDir(dir, defDir) {
		return ""
	}
	if acc, ok := reg.FindByDir(dir, defDir); ok {
		if acc.ConfigDir == "" {
			return ""
		}
		return filepath.Clean(acc.ConfigDir)
	}
	return dir
}

func (s *server) postPlanLimits(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SessionID  string `json:"session_id"`
		Agent      string `json:"agent"`
		Group      string `json:"group"`
		ConfigDir  string `json:"config_dir"`
		RateLimits *struct {
			FiveHour *planWindowIn `json:"five_hour"`
			SevenDay *planWindowIn `json:"seven_day"`
		} `json:"rate_limits"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.RateLimits != nil {
		agent := strings.TrimSpace(in.Agent)
		if agent == "" {
			agent = "claude"
		}
		accountKey := ""
		if agent == "claude" {
			accountsMu.Lock()
			reg, _ := s.loadRegistry()
			accountsMu.Unlock()
			accountKey = s.normalizeAccountKeyWith(reg, in.ConfigDir)
		}
		rd := domain.PlanReading{
			SessionID: in.SessionID,
			Agent:     agent,
			Account:   accountKey,
			Group:     strings.TrimSpace(in.Group),
			At:        s.now(),
			FiveHour:  in.RateLimits.FiveHour.valid(),
			SevenDay:  in.RateLimits.SevenDay.valid(),
		}
		if rd.FiveHour != nil || rd.SevenDay != nil {
			changed, err := s.st.RecordPlanLimits(rd)
			if err != nil {
				writeStoreError(w, err, "")
				return
			}
			if changed {
				s.publish("plan")
				if agent == "claude" {
					s.recheckRotation()
				}
			}
			if agent == "claude" && in.SessionID != "" && s.deps.Switches != nil {
				if sess, err := s.st.LiveSessionByProvider("claude", in.SessionID); err == nil && sess != nil {
					s.offerSwitch(*sess, accountKey, rd)
				}
			}
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) refreshPlanLimits(w http.ResponseWriter, r *http.Request) {
	if s.deps.RefreshPlan == nil {
		writeError(w, http.StatusServiceUnavailable, "coleta de cota indisponível")
		return
	}
	if err := s.deps.RefreshPlan(r.Context()); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// latestPlanFor devolve as últimas leituras da conta do Claude com Expired
// calculado pelo relógio do servidor.
func (s *server) latestPlanFor(account string) (map[string]domain.PlanWindowState, error) {
	return s.latestPlanForAgent("claude", account, "")
}

func (s *server) latestPlanForAgent(agent, account, group string) (map[string]domain.PlanWindowState, error) {
	m, err := s.st.LatestPlanLimitsFor(agent, account, group)
	if err != nil {
		return nil, err
	}
	now := s.now()
	for k, v := range m {
		v.Expired = v.ResetsAt != nil && !v.ResetsAt.After(now)
		m[k] = v
	}
	return m, nil
}

type planAccountSpec struct {
	Name    string
	Key     string
	Default bool
}

type accountPlanView struct {
	Name     string                        `json:"name"`
	Default  bool                          `json:"default"`
	FiveHour *domain.PlanWindowState       `json:"five_hour"`
	SevenDay *domain.PlanWindowState       `json:"seven_day"`
	History  map[string][]domain.PlanPoint `json:"history"`
	// ActiveFor traz as empresas (ordem alfabética) para as quais esta conta é a ativa agora.
	ActiveFor []string `json:"active_for,omitempty"`
}

type providerPlanView struct {
	Agent    string                        `json:"agent"`
	Group    string                        `json:"group"`
	FiveHour *domain.PlanWindowState       `json:"five_hour"`
	SevenDay *domain.PlanWindowState       `json:"seven_day"`
	History  map[string][]domain.PlanPoint `json:"history"`
}

// planProviders são os agentes fora do Claude com leitura das janelas do
// plano (sem contas do Cockpit; o Antigravity tem grupos de modelos, o Codex
// não): entram no medidor e nos alertas, na ordem da lista.
var planProviders = []string{"agy", "codex"}

func (s *server) scopeAllowsProvider(projectID *int64, companyFilter, agent string) bool {
	if projectID != nil {
		if p, err := s.projectByID(*projectID); err == nil && p != nil && p.CompanyID != nil {
			if c, err := s.st.GetCompany(*p.CompanyID); err == nil {
				return c.AllowsProvider(agent)
			}
		}
		return true
	}
	if companyFilter != "" && companyFilter != "none" {
		if cid, err := strconv.ParseInt(companyFilter, 10, 64); err == nil {
			if c, err := s.st.GetCompany(cid); err == nil {
				return c.AllowsProvider(agent)
			}
		}
	}
	return true
}

func (s *server) loadProviderPlans(agent string, since time.Time) ([]providerPlanView, error) {
	groups, err := s.st.PlanLimitGroups(agent)
	if err != nil {
		return nil, err
	}
	out := make([]providerPlanView, 0, len(groups))
	for _, grp := range groups {
		latest, err := s.latestPlanForAgent(agent, "", grp)
		if err != nil {
			return nil, err
		}
		hist := map[string][]domain.PlanPoint{}
		v := providerPlanView{Agent: agent, Group: grp, History: hist}
		for _, name := range []string{domain.PlanFiveHour, domain.PlanSevenDay} {
			if st, ok := latest[name]; ok {
				st := st
				if name == domain.PlanFiveHour {
					v.FiveHour = &st
				} else {
					v.SevenDay = &st
				}
			}
			if hist[name], err = s.st.PlanLimitsHistoryFor(agent, "", grp, name, since); err != nil {
				return nil, err
			}
		}
		out = append(out, v)
	}
	return out, nil
}

func cleanAccountKey(dir string) string {
	if dir == "" {
		return ""
	}
	return filepath.Clean(dir)
}

// planAccountSpecs resolve quais contas entram na consulta: uma conta pedida
// (?account=), as contas efetivas de um projeto ou sua família (?project=),
// de uma empresa (?company=, vazio se a empresa não permite Claude), ou todas
// as contas cadastradas (e extras com leitura no banco).
func (s *server) planAccountSpecs(projectID *int64, exact bool, companyFilter string, accountFilter string) ([]planAccountSpec, int, string, error) {
	accountsMu.Lock()
	reg, err := s.loadRegistry()
	accountsMu.Unlock()
	if err != nil {
		return nil, 0, "", err
	}
	if accountFilter != "" {
		acc, ok := reg.Find(accountFilter)
		if !ok {
			return nil, http.StatusNotFound, accounts.ErrNotFound.Error(), nil
		}
		return []planAccountSpec{{Name: acc.Name, Key: cleanAccountKey(acc.ConfigDir), Default: acc.Name == reg.DefaultName}}, 0, "", nil
	}
	if projectID != nil || companyFilter != "" {
		ps, err := s.st.ListProjects()
		if err != nil {
			return nil, 0, "", err
		}
		refs := s.projectAccountRefs(ps)
		byID := make(map[int64]accounts.ProjectRef, len(refs))
		pathByID := make(map[int64]string, len(ps))
		projByID := make(map[int64]domain.Project, len(ps))
		for i, p := range ps {
			byID[p.ID] = refs[i]
			pathByID[p.ID] = p.Path
			projByID[p.ID] = p
		}
		var ids []int64
		if projectID != nil {
			// Se a empresa do projeto não permite Claude, não há contas do Claude a mostrar.
			if p, ok := projByID[*projectID]; ok && p.CompanyID != nil {
				if c, err := s.st.GetCompany(*p.CompanyID); err == nil && !c.AllowsProvider("claude") {
					return []planAccountSpec{}, 0, "", nil
				}
			}
			ids = []int64{*projectID}
			if !exact {
				fam, err := s.st.FamilyIDs(*projectID)
				if err != nil {
					return nil, 0, "", err
				}
				if len(fam) > 0 {
					ids = fam
				}
			}
		} else {
			if companyFilter == "none" {
				ids, err = s.st.CompanyProjectIDs(nil)
				if err != nil {
					return nil, 0, "", err
				}
			} else {
				cid, err := strconv.ParseInt(companyFilter, 10, 64)
				if err != nil {
					return nil, http.StatusBadRequest, "empresa inválida", nil
				}
				c, err := s.st.GetCompany(cid)
				if err != nil {
					return nil, http.StatusNotFound, "empresa não encontrada", nil
				}
				if !c.AllowsProvider("claude") {
					return []planAccountSpec{}, 0, "", nil
				}
				ids, err = s.st.CompanyProjectIDs(&cid)
				if err != nil {
					return nil, 0, "", err
				}
				// Empresa sem projetos ainda: mostra a conta configurada na própria empresa.
				if len(ids) == 0 && reg.Managed() {
					accName := s.activeCompanyAccounts()[c.ID]
					if accName == "" {
						accName = c.ClaudeAccount
					}
					if accName == "" {
						accName = reg.DefaultName
					}
					acc, ok := reg.Find(accName)
					if !ok {
						acc, _ = reg.Find(reg.DefaultName)
					}
					return []planAccountSpec{{Name: acc.Name, Key: cleanAccountKey(acc.ConfigDir), Default: acc.Name == reg.DefaultName}}, 0, "", nil
				}
			}
		}
		if len(ids) == 0 {
			if reg.Managed() {
				return []planAccountSpec{{Name: reg.DefaultName, Key: "", Default: true}}, 0, "", nil
			}
			return []planAccountSpec{{Name: "", Key: "", Default: true}}, 0, "", nil
		}
		if reg.Managed() {
			seen := map[string]bool{}
			var out []planAccountSpec
			for _, pid := range ids {
				name := reg.Effective(pid, byID)
				if seen[name] {
					continue
				}
				seen[name] = true
				acc, _ := reg.Find(name)
				out = append(out, planAccountSpec{Name: acc.Name, Key: cleanAccountKey(acc.ConfigDir), Default: acc.Name == reg.DefaultName})
			}
			return out, 0, "", nil
		}
		seen := map[string]bool{}
		var out []planAccountSpec
		for _, pid := range ids {
			key := ""
			if p := pathByID[pid]; p != "" && s.deps.AccountMap != "" {
				if v, ok := accounts.EnvMap(s.deps.AccountMap, p); ok {
					key = s.normalizeAccountKeyWith(reg, v)
				}
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			name := ""
			if key != "" {
				name = filepath.Base(key)
			}
			out = append(out, planAccountSpec{Name: name, Key: key, Default: key == ""})
		}
		return out, 0, "", nil
	}
	if reg.Managed() {
		out := make([]planAccountSpec, 0, 1+len(reg.Accounts))
		out = append(out, planAccountSpec{Name: reg.DefaultName, Key: "", Default: true})
		for _, a := range reg.Accounts {
			out = append(out, planAccountSpec{Name: a.Name, Key: cleanAccountKey(a.ConfigDir)})
		}
		return out, 0, "", nil
	}
	out := []planAccountSpec{{Name: "", Key: "", Default: true}}
	dbAccs, err := s.st.PlanLimitAccounts()
	if err != nil {
		return nil, 0, "", err
	}
	for _, k := range dbAccs {
		if k != "" {
			out = append(out, planAccountSpec{Name: filepath.Base(k), Key: k})
		}
	}
	return out, 0, "", nil
}

func (s *server) loadAccountPlan(spec planAccountSpec, since time.Time) (accountPlanView, error) {
	latest, err := s.latestPlanFor(spec.Key)
	if err != nil {
		return accountPlanView{}, err
	}
	hist := map[string][]domain.PlanPoint{}
	v := accountPlanView{Name: spec.Name, Default: spec.Default, History: hist}
	for _, name := range []string{domain.PlanFiveHour, domain.PlanSevenDay} {
		if st, ok := latest[name]; ok {
			st := st
			if name == domain.PlanFiveHour {
				v.FiveHour = &st
			} else {
				v.SevenDay = &st
			}
		}
		if hist[name], err = s.st.PlanLimitsHistory(spec.Key, name, since); err != nil {
			return accountPlanView{}, err
		}
	}
	return v, nil
}

func (s *server) getPlanLimits(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	hours := 24
	if v := q.Get("hours"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 24*30 {
			writeError(w, http.StatusBadRequest, "hours inválido (1 a 720)")
			return
		}
		hours = n
	}
	var projectID *int64
	if v := q.Get("project"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "projeto inválido")
			return
		}
		projectID = &id
	}
	exact := q.Get("exact") == "1"
	companyFilter := strings.TrimSpace(q.Get("company"))
	accountFilter := strings.TrimSpace(q.Get("account"))

	specs, code, msg, err := s.planAccountSpecs(projectID, exact, companyFilter, accountFilter)
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	if code != 0 {
		writeError(w, code, msg)
		return
	}
	set, err := s.st.GetSettings()
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	since := s.now().Add(-time.Duration(hours) * time.Hour)
	entries := make([]accountPlanView, 0, len(specs))
	activeFor := s.activeForByAccount()
	for _, spec := range specs {
		v, err := s.loadAccountPlan(spec, since)
		if err != nil {
			writeStoreError(w, err, "")
			return
		}
		v.ActiveFor = activeFor[spec.Name]
		entries = append(entries, v)
	}
	providers := []providerPlanView{}
	for _, agent := range planProviders {
		if accountFilter != "" || !s.scopeAllowsProvider(projectID, companyFilter, agent) {
			continue
		}
		views, err := s.loadProviderPlans(agent, since)
		if err != nil {
			writeStoreError(w, err, "")
			return
		}
		providers = append(providers, views...)
	}
	first := accountPlanView{History: map[string][]domain.PlanPoint{}}
	if len(entries) > 0 {
		first = entries[0]
	}
	out := map[string]any{
		"five_hour":   first.FiveHour,
		"seven_day":   first.SevenDay,
		"history":     first.History,
		"warn_pct":    set.PlanWarnPct,
		"account":     first.Name,
		"accounts":    entries,
		"providers":   providers,
		"refreshable": s.deps.RefreshPlan != nil,
	}
	writeJSON(w, http.StatusOK, out)
}

var weekdaysPT = [...]string{"dom", "seg", "ter", "qua", "qui", "sex", "sáb"}

// planAlerts avisa quando uma janela passou do percentual de aviso e ainda não reiniciou.
func (s *server) planAlerts(now time.Time, projectID *int64, exact bool, companyFilter string) ([]Alert, error) {
	specs, code, _, err := s.planAccountSpecs(projectID, exact, companyFilter, "")
	if err != nil {
		return nil, err
	}
	if code != 0 {
		return nil, nil
	}
	set, err := s.st.GetSettings()
	if err != nil {
		return nil, err
	}
	var out []Alert
	warn := float64(set.PlanWarnPct)
	multi := len(specs) > 1
	for _, spec := range specs {
		latest, err := s.latestPlanFor(spec.Key)
		if err != nil {
			return nil, err
		}
		acctTag := ""
		if multi && spec.Name != "" {
			acctTag = " (" + spec.Name + ")"
		}
		add := func(name, label string, weekday bool) {
			if w, ok := latest[name]; ok && !w.Expired && w.UsedPct >= warn {
				out = append(out, Alert{Kind: "plan_limit", Agent: "claude", Account: spec.Name, ResetsAt: w.ResetsAt,
					Text: fmt.Sprintf("%s do plano%s em %s%%%s.", label, acctTag, pctText(w.UsedPct), resetText(w.ResetsAt, weekday))})
			}
		}
		add(domain.PlanFiveHour, "Sessão de 5 h", false)
		add(domain.PlanSevenDay, "Limite semanal", true)
	}
	for _, agent := range planProviders {
		if !s.scopeAllowsProvider(projectID, companyFilter, agent) {
			continue
		}
		groups, err := s.st.PlanLimitGroups(agent)
		if err != nil {
			return nil, err
		}
		for _, grp := range groups {
			latest, err := s.latestPlanForAgent(agent, "", grp)
			if err != nil {
				return nil, err
			}
			grpTag := ""
			if grp != "" {
				grpTag = " (" + grp + ")"
			}
			addProvider := func(name, label string, weekday bool) {
				if w, ok := latest[name]; ok && !w.Expired && w.UsedPct >= warn {
					out = append(out, Alert{
						Kind: "plan_limit", Agent: agent, Account: grp, ResetsAt: w.ResetsAt,
						Text: fmt.Sprintf("%s%s — %s em %s%%%s.", agents.DisplayName(agent), grpTag, label, pctText(w.UsedPct), resetText(w.ResetsAt, weekday)),
					})
				}
			}
			addProvider(domain.PlanFiveHour, "Sessão de 5 h", false)
			addProvider(domain.PlanSevenDay, "Limite semanal", true)
		}
	}
	return out, nil
}

// pctText arredonda para inteiro.
func pctText(v float64) string { return strconv.Itoa(int(math.Round(v))) }

// resetText: " (reinicia às HH:MM)" ou, com weekday, " (reinicia <dia> às HH:MM)",
// no fuso local; vazio sem resets_at.
func resetText(t *time.Time, weekday bool) string {
	if t == nil {
		return ""
	}
	l := t.Local()
	s := "às " + l.Format("15:04")
	if weekday {
		s = weekdaysPT[l.Weekday()] + " " + s
	}
	return " (reinicia " + s + ")"
}

// activeForByAccount inverte activeCompanyAccounts: conta -> nomes das empresas
// (em ordem alfabética) para as quais ela é a ativa agora.
func (s *server) activeForByAccount() map[string][]string {
	out := map[string][]string{}
	active := s.activeCompanyAccounts()
	if len(active) == 0 {
		return out
	}
	cs, err := s.st.ListCompanies()
	if err != nil {
		return out
	}
	for _, c := range cs {
		if acc, ok := active[c.ID]; ok {
			out[acc] = append(out[acc], c.Name)
		}
	}
	for _, names := range out {
		slices.Sort(names)
	}
	return out
}
