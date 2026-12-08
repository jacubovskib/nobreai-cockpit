package api

import (
	"net/http"
	"slices"
	"strconv"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

// putClaudeAssignments atribui a conta do Claude a empresas (posição na lista
// de troca automática) e a projetos (ligação própria) numa só chamada, tudo ou
// nada: valida tudo antes e grava empresas e cadastro numa transação.
func (s *server) putClaudeAssignments(w http.ResponseWriter, r *http.Request) {
	if s.applyClaudeAssignments(w, r) {
		// Fora da trava: a reavaliação da rotação toma o accountsMu de novo.
		s.recheckRotation()
	}
}

// applyClaudeAssignments faz o trabalho da rota segurando o accountsMu; diz se
// gravou (e respondeu 200).
func (s *server) applyClaudeAssignments(w http.ResponseWriter, r *http.Request) bool {
	var in struct {
		Companies []struct {
			ID       int64 `json:"id"`
			Position int   `json:"position"`
		} `json:"companies"`
		Projects []int64 `json:"projects"`
	}
	if !readJSON(w, r, &in) {
		return false
	}
	name := r.PathValue("name")
	accountsMu.Lock()
	defer accountsMu.Unlock()
	reg, err := s.loadRegistry()
	if err != nil {
		writeStoreError(w, err, "")
		return false
	}
	if _, ok := reg.Find(name); !ok {
		writeError(w, http.StatusNotFound, accounts.ErrNotFound.Error())
		return false
	}
	cs, err := s.st.ListCompanies()
	if err != nil {
		writeStoreError(w, err, "")
		return false
	}
	byID := make(map[int64]domain.Company, len(cs))
	for _, c := range cs {
		byID[c.ID] = c
	}
	want := make(map[int64]int, len(in.Companies))
	for _, e := range in.Companies {
		c, ok := byID[e.ID]
		if !ok {
			writeError(w, http.StatusBadRequest, "empresa não encontrada: "+strconv.FormatInt(e.ID, 10))
			return false
		}
		if !c.AllowsProvider("claude") {
			writeError(w, http.StatusBadRequest, "a empresa "+c.Name+" não permite o Claude")
			return false
		}
		want[e.ID] = e.Position
	}
	ps, err := s.st.ListProjects()
	if err != nil {
		writeStoreError(w, err, "")
		return false
	}
	exists := make(map[int64]bool, len(ps))
	for _, p := range ps {
		exists[p.ID] = true
	}
	for _, id := range in.Projects {
		if !exists[id] {
			writeError(w, http.StatusBadRequest, "projeto não encontrado: "+strconv.FormatInt(id, 10))
			return false
		}
	}

	// Novas listas: só as empresas que mudam entram no mapa a gravar.
	lists := map[int64][]string{}
	for _, c := range cs {
		list := slices.DeleteFunc(slices.Clone(c.ClaudeAccounts), func(a string) bool { return a == name })
		if pos, ok := want[c.ID]; ok {
			pos = min(max(pos, 0), len(list))
			list = slices.Insert(list, pos, name)
		}
		if !slices.Equal(list, c.ClaudeAccounts) {
			lists[c.ID] = list
		}
	}
	// Projetos: os desta conta saem; os pedidos entram; as outras contas ficam.
	for k, v := range reg.Projects {
		if v == name {
			delete(reg.Projects, k)
		}
	}
	for _, id := range in.Projects {
		if err := reg.Link(id, name); err != nil {
			writeError(w, accountErrCode(err), err.Error())
			return false
		}
	}
	if err := s.st.ApplyClaudeAssignments(lists, accounts.RegistryKey, reg); err != nil {
		writeStoreError(w, err, "")
		return false
	}
	s.rewriteAccountMap(reg)
	s.publish("accounts")
	s.publish("companies")
	ids := make([]int64, 0, len(want))
	for _, e := range in.Companies {
		ids = append(ids, e.ID)
	}
	s.logConfig(domain.LogClaudeAssignments, map[string]any{"account": name, "companies": ids, "projects": in.Projects})
	writeJSON(w, http.StatusOK, s.accountsResp(reg, false))
	return true
}
