package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/nobretech/nobreai-cockpit/internal/agents"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

func (s *server) companyRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/companies", s.listCompanies)
	mux.HandleFunc("POST /api/companies", s.createCompany)
	mux.HandleFunc("PATCH /api/companies/{id}", s.patchCompany)
	mux.HandleFunc("DELETE /api/companies/{id}", s.deleteCompany)
}

func (s *server) listCompanies(w http.ResponseWriter, r *http.Request) {
	cs, err := s.st.ListCompanies()
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	active := s.activeCompanyAccounts()
	out := make([]companyView, 0, len(cs))
	for _, c := range cs {
		out = append(out, companyView{Company: c, ActiveClaudeAccount: active[c.ID]})
	}
	writeJSON(w, http.StatusOK, out)
}

// companyView é a empresa na listagem, com a conta do Claude ativa agora
// (vazia/ausente quando a empresa não tem lista de contas).
type companyView struct {
	domain.Company
	ActiveClaudeAccount string `json:"active_claude_account,omitempty"`
}

func validateAllowedProviders(ps []string) ([]string, string) {
	if len(ps) == 0 {
		return []string{}, ""
	}
	out := make([]string, 0, len(ps))
	seen := make(map[string]bool, len(ps))
	for _, raw := range ps {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		if !slices.Contains(agents.Known, p) && domain.RouteKind(p) != "api" {
			return nil, "provider desconhecido: " + p
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out, ""
}

func (s *server) validateCompanyClaudeAccount(name string) (int, string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, ""
	}
	accountsMu.Lock()
	reg, err := s.loadRegistry()
	accountsMu.Unlock()
	if err != nil {
		return http.StatusInternalServerError, err.Error()
	}
	if !reg.Managed() {
		return http.StatusBadRequest, "cadastre a conta do Claude em Contas do Claude antes de vinculá-la ao espaço"
	}
	if _, ok := reg.Find(name); !ok {
		return http.StatusBadRequest, "conta do Claude não encontrada: " + name
	}
	return 0, ""
}

// validateCompanyClaudeAccounts valida a lista de contas: cada nome cadastrado, sem repetição.
// Devolve a lista limpa (sem vazios).
func (s *server) validateCompanyClaudeAccounts(names []string) ([]string, int, string) {
	clean := make([]string, 0, len(names))
	seen := map[string]bool{}
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n == "" {
			continue
		}
		if seen[n] {
			return nil, http.StatusBadRequest, "conta do Claude repetida: " + n
		}
		seen[n] = true
		if code, msg := s.validateCompanyClaudeAccount(n); msg != "" {
			return nil, code, msg
		}
		clean = append(clean, n)
	}
	return clean, 0, ""
}

// dropClaudeAccountsIfNotAllowed esvazia a lista de contas do Claude da
// empresa que não permite o Claude: a lista só é editada em Contas ›
// Atribuir…, e a tela de Empresas não a envia mais. Limpa também a coluna
// legada, que o store usaria para remontar a lista.
func dropClaudeAccountsIfNotAllowed(c *domain.Company) {
	if !c.AllowsProvider("claude") {
		c.ClaudeAccounts = nil
		c.ClaudeAccount = ""
	}
}

func writeCompanyError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrCompanyName):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, store.ErrCompanyExists), errors.Is(err, store.ErrCompanyHasProjects):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "espaço não encontrado")
	default:
		writeStoreError(w, err, "espaço não encontrado")
	}
}

func (s *server) createCompany(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name             string   `json:"name"`
		Color            string   `json:"color"`
		AllowedProviders []string `json:"allowed_providers"`
		ClaudeAccount    string   `json:"claude_account"`
		ClaudeAccounts   []string `json:"claude_accounts"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	providers, msg := validateAllowedProviders(in.AllowedProviders)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	accounts := in.ClaudeAccounts
	if in.ClaudeAccounts == nil && strings.TrimSpace(in.ClaudeAccount) != "" {
		accounts = []string{in.ClaudeAccount}
	}
	accounts, code, msg := s.validateCompanyClaudeAccounts(accounts)
	if msg != "" {
		writeError(w, code, msg)
		return
	}
	c := domain.Company{Name: in.Name, Color: in.Color, AllowedProviders: providers, ClaudeAccounts: accounts}
	dropClaudeAccountsIfNotAllowed(&c)
	c, err := s.st.CreateCompany(c)
	if err != nil {
		writeCompanyError(w, err)
		return
	}
	s.publish("companies", "config")
	writeJSON(w, http.StatusCreated, c)
}

func (s *server) patchCompany(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	cur, err := s.st.GetCompany(id)
	if err != nil {
		writeCompanyError(w, err)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		writeError(w, http.StatusBadRequest, "JSON inválido: "+err.Error())
		return
	}
	fields := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(body)) > 0 {
		if err := json.Unmarshal(body, &fields); err != nil {
			writeError(w, http.StatusBadRequest, "JSON inválido: "+err.Error())
			return
		}
	}
	oldAccounts := slices.Clone(cur.ClaudeAccounts)
	if raw, has := fields["name"]; has {
		if err := json.Unmarshal(raw, &cur.Name); err != nil {
			writeError(w, http.StatusBadRequest, "name inválido")
			return
		}
	}
	if raw, has := fields["color"]; has {
		if err := json.Unmarshal(raw, &cur.Color); err != nil {
			writeError(w, http.StatusBadRequest, "color inválido")
			return
		}
	}
	if raw, has := fields["allowed_providers"]; has {
		var ps []string
		if err := json.Unmarshal(raw, &ps); err != nil {
			writeError(w, http.StatusBadRequest, "allowed_providers inválido")
			return
		}
		clean, msg := validateAllowedProviders(ps)
		if msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		cur.AllowedProviders = clean
	}
	if raw, has := fields["claude_accounts"]; has {
		var list []string
		if err := json.Unmarshal(raw, &list); err != nil {
			writeError(w, http.StatusBadRequest, "claude_accounts inválido")
			return
		}
		clean, code, msg := s.validateCompanyClaudeAccounts(list)
		if msg != "" {
			writeError(w, code, msg)
			return
		}
		cur.ClaudeAccounts = clean
		cur.ClaudeAccount = ""
	} else if raw, has := fields["claude_account"]; has {
		var acc string
		if err := json.Unmarshal(raw, &acc); err != nil {
			writeError(w, http.StatusBadRequest, "claude_account inválido")
			return
		}
		clean, code, msg := s.validateCompanyClaudeAccounts([]string{acc})
		if msg != "" {
			writeError(w, code, msg)
			return
		}
		cur.ClaudeAccounts = clean
		cur.ClaudeAccount = ""
	}
	_, hasProviders := fields["allowed_providers"]
	_, hasList := fields["claude_accounts"]
	_, hasLegacy := fields["claude_account"]
	if hasProviders || hasList || hasLegacy {
		dropClaudeAccountsIfNotAllowed(&cur)
	}
	upd, err := s.st.UpdateCompany(cur)
	if err != nil {
		writeCompanyError(w, err)
		return
	}
	if !slices.Equal(upd.ClaudeAccounts, oldAccounts) {
		s.RefreshAccountMap()
		s.publish("companies", "config", "accounts")
	} else {
		s.publish("companies", "config")
	}
	writeJSON(w, http.StatusOK, upd)
}

func (s *server) deleteCompany(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	detach := q.Get("detach") == "true" || q.Get("detach") == "1"
	moveRaw := strings.TrimSpace(q.Get("move_to"))
	switch {
	case moveRaw != "":
		targetID, err := strconv.ParseInt(moveRaw, 10, 64)
		if err != nil || targetID <= 0 {
			writeError(w, http.StatusBadRequest, "move_to inválido")
			return
		}
		if targetID == id {
			writeError(w, http.StatusBadRequest, "não é possível mover os projetos para o mesmo espaço")
			return
		}
		if err := s.st.DeleteCompanyWithProjects(id, &targetID); err != nil {
			writeCompanyError(w, err)
			return
		}
		s.RefreshAccountMap()
		s.publish("companies", "config", "accounts")
	case detach:
		if err := s.st.DeleteCompanyWithProjects(id, nil); err != nil {
			writeCompanyError(w, err)
			return
		}
		s.RefreshAccountMap()
		s.publish("companies", "config", "accounts")
	default:
		if err := s.st.DeleteCompany(id); err != nil {
			writeCompanyError(w, err)
			return
		}
		s.RefreshAccountMap()
		s.publish("companies", "config", "accounts")
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// checkProjectProvider devolve o motivo de recusa se a empresa do projeto p
// não permite o provider agent, ou "" se permitido (ou se não há empresa).
func (s *server) checkProjectProvider(p *domain.Project, agent string) (string, error) {
	if p == nil || p.CompanyID == nil || agent == "" {
		return "", nil
	}
	c, err := s.st.GetCompany(*p.CompanyID)
	if errors.Is(err, store.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return domain.CompanyPolicy{Company: &c, AllowedProviders: c.AllowedProviders, ClaudeAccount: c.ClaudeAccount}.ProviderBlockReason(agent), nil
}
