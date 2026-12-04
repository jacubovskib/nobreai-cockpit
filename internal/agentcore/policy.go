package agentcore

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

// companyPolicyViolation verifica se o provider ou a conta do Claude usados
// nesta sessão violam a política da empresa/projeto. Devolve o motivo legível
// para aviso/bloqueio ou "" quando está tudo dentro da regra.
func (c *Core) companyPolicyViolation(sess domain.Session, ev Event) string {
	if sess.ProjectID == nil {
		return ""
	}
	ps, err := c.st.ListProjects()
	if err != nil {
		return ""
	}
	var proj *domain.Project
	for i := range ps {
		if ps[i].ID == *sess.ProjectID {
			proj = &ps[i]
			break
		}
	}
	if proj == nil {
		return ""
	}
	var comp *domain.Company
	if proj.CompanyID != nil {
		got, err := c.st.GetCompany(*proj.CompanyID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return ""
		}
		if err == nil {
			comp = &got
		}
	}

	// 1) Provider não permitido pela empresa.
	if comp != nil && !comp.AllowsProvider(c.d.Name()) {
		return "NobreAI Cockpit: a empresa " + comp.Name + " não permite o provider " + c.d.Name() +
			" (permitidos: " + strings.Join(comp.AllowedProviders, ", ") +
			"). Encerre esta sessão e use um provider autorizado pela empresa."
	}

	// 2) Conta do Claude diferente da conta efetiva do projeto/empresa.
	if c.d.Name() != "claude" {
		return ""
	}
	var reg accounts.Registry
	if ok, err := c.st.GetKV(accounts.RegistryKey, &reg); err != nil || !ok || !reg.Managed() {
		return ""
	}
	companyAcc := map[int64]string{}
	if cs, err := c.st.ListCompanies(); err == nil {
		for _, co := range cs {
			if co.ClaudeAccount != "" {
				companyAcc[co.ID] = co.ClaudeAccount
			}
		}
	}
	byID := make(map[int64]accounts.ProjectRef, len(ps))
	for _, p := range ps {
		acc := ""
		if p.CompanyID != nil {
			acc = companyAcc[*p.CompanyID]
		}
		byID[p.ID] = accounts.ProjectRef{ID: p.ID, ParentID: p.ParentID, Path: p.Path, CompanyAccount: acc}
	}
	expectedName := reg.Effective(proj.ID, byID)
	expectedAcc, ok := reg.Find(expectedName)
	if !ok {
		return ""
	}
	actualDir := strings.TrimSpace(ev.Env[accounts.EnvVar])
	defaultDir := ""
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		defaultDir = filepath.Join(home, ".claude")
	}
	matched := false
	if expectedAcc.ConfigDir == "" {
		matched = actualDir == "" || (defaultDir != "" && accounts.SameDir(actualDir, defaultDir))
	} else {
		matched = actualDir != "" && accounts.SameDir(actualDir, expectedAcc.ConfigDir)
	}
	if matched {
		return ""
	}
	return "NobreAI Cockpit: o projeto " + proj.Name + " usa a conta do Claude \"" + expectedName +
		"\", mas esta sessão abriu com outra conta. Saia e abra o claude novamente nesta pasta (com o gancho do zsh a conta troca sozinha) ou ajuste a conta em Configuração."
}
