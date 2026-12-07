package domain

import "strings"

// CompanyPolicy resume a política efetiva de uma empresa para um projeto:
// quais providers são permitidos (AllowedProviders vazio = todos) e qual conta
// padrão do Claude ela usa ("" = conta padrão ~/.claude).
type CompanyPolicy struct {
	Company          *Company
	AllowedProviders []string
	ClaudeAccount    string
}

// Allows diz se o provider/agente é permitido por esta política.
func (p CompanyPolicy) Allows(agent string) bool {
	if len(p.AllowedProviders) == 0 {
		return true
	}
	for _, a := range p.AllowedProviders {
		if a == agent {
			return true
		}
	}
	return false
}

// ProviderBlockReason devolve o motivo legível quando o provider não é
// permitido pela empresa, ou "" se permitido.
func (p CompanyPolicy) ProviderBlockReason(agent string) string {
	if p.Allows(agent) || p.Company == nil {
		return ""
	}
	return "A empresa " + p.Company.Name + " não permite o provider " + agent +
		" (permitidos: " + strings.Join(p.AllowedProviders, ", ") + ")."
}

// ResolveCompanyPolicy devolve a política efetiva da empresa do projeto
// (ou política aberta se o projeto for nil ou não tiver empresa).
func ResolveCompanyPolicy(project *Project, companies []Company) CompanyPolicy {
	if project == nil || project.CompanyID == nil {
		return CompanyPolicy{}
	}
	for i := range companies {
		if companies[i].ID == *project.CompanyID {
			c := companies[i]
			return CompanyPolicy{
				Company:          &c,
				AllowedProviders: c.AllowedProviders,
				ClaudeAccount:    c.ClaudeAccount,
			}
		}
	}
	return CompanyPolicy{}
}
