package api

import (
	"maps"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

// Rotação de contas (NAC-162): cada empresa tem uma lista ordenada de contas do
// Claude; a conta ativa é a primeira abaixo do limite de troca e logada.

// loginFunc devolve se a conta (pelo nome) tem login: a padrão usa o ~/.claude,
// as outras a pasta cadastrada.
func (s *server) loginFunc(reg accounts.Registry) func(name string) bool {
	return func(name string) bool {
		acc, ok := reg.Find(name)
		if !ok {
			return false
		}
		dir := acc.ConfigDir
		if dir == "" {
			dir = s.defaultConfigDir()
		}
		return accounts.LoggedIn(dir)
	}
}

// companyUsage devolve as últimas leituras de cada conta da lista (conta fora
// do cadastro fica sem entrada; sem leitura, com o mapa vazio).
func (s *server) companyUsage(list []string) map[string]accounts.Usage {
	reg, _ := s.loadRegistry()
	out := make(map[string]accounts.Usage, len(list))
	for _, name := range list {
		acc, ok := reg.Find(name)
		if !ok {
			continue
		}
		m, err := s.st.LatestPlanLimitsFor("claude", cleanAccountKey(acc.ConfigDir), "")
		if err != nil {
			continue
		}
		out[name] = accounts.Usage(m)
	}
	return out
}

// accountUsage é a última leitura da conta pelo nome e se há leitura (alguma
// janela não vencida); fora do cadastro = sem leitura.
func (s *server) accountUsage(name string, now time.Time) (accounts.Usage, bool) {
	u := s.companyUsage([]string{name})[name]
	return u, u.HasReading(now)
}

// accountPct é o uso atual da conta pelo nome (maior janela não vencida); sem
// leitura ou fora do cadastro = 0.
func (s *server) accountPct(name string, now time.Time) float64 {
	u, _ := s.accountUsage(name, now)
	return u.UsedPct(now)
}

// activeCompanyAccounts mapeia o id de cada empresa com contas do Claude para a
// conta ativa dela. Com a troca desligada (AccountSwitchPct == 0) vale sempre a
// principal.
func (s *server) activeCompanyAccounts() map[int64]string {
	cs, err := s.st.ListCompanies()
	if err != nil {
		return map[int64]string{}
	}
	return s.activeAccountsOf(cs)
}

// activeAccountsOf é o activeCompanyAccounts sobre empresas já lidas.
func (s *server) activeAccountsOf(cs []domain.Company) map[int64]string {
	out := map[int64]string{}
	set, _ := s.st.GetSettings()
	reg, _ := s.loadRegistry()
	loggedIn := s.loginFunc(reg)
	now := s.now()
	for _, c := range cs {
		// Sem lista ou sem permissão para o Claude: a empresa não tem conta ativa.
		if len(c.ClaudeAccounts) == 0 || !c.AllowsProvider("claude") {
			continue
		}
		if set.AccountSwitchPct == 0 {
			out[c.ID] = c.ClaudeAccounts[0]
			continue
		}
		out[c.ID] = accounts.Active(c.ClaudeAccounts, s.companyUsage(c.ClaudeAccounts), loggedIn, set.AccountSwitchPct, now)
	}
	return out
}

// recheckRotation recalcula a conta ativa de cada empresa; se mudou desde o
// último cálculo, regera o contas.map e avisa a tela.
func (s *server) recheckRotation() {
	cur := s.activeCompanyAccounts()
	s.rotMu.Lock()
	changed := !maps.Equal(cur, s.lastActive)
	s.lastActive = cur
	s.rotMu.Unlock()
	if !changed {
		return
	}
	s.RefreshAccountMap()
	s.publish("plan")
}
