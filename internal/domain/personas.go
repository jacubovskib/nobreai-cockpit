package domain

import "fmt"

type PersonaRoute struct {
	AllowPaidFallback bool     `json:"allow_paid_fallback,omitempty"`
	Provider          string   `json:"provider"`
	Model             string   `json:"model"`
	AccountID         int64    `json:"account_id"`
	Capabilities      []string `json:"capabilities,omitempty"`
}
type PersonaProfile struct {
	BudgetCents  int64                     `json:"budget_cents,omitempty"`
	Name         string                    `json:"name"`
	Role         string                    `json:"role"`
	Portrait     string                    `json:"portrait,omitempty"`
	Mission      string                    `json:"mission,omitempty"`
	Instructions string                    `json:"instructions,omitempty"`
	Sources      []string                  `json:"sources,omitempty"`
	Routes       map[string][]PersonaRoute `json:"routes,omitempty"`
}
type Persona struct {
	PersonaProfile
	ID       int64 `json:"id"`
	Revision int   `json:"revision"`
	Active   bool  `json:"active"`
}

// RouteKind é a única classificação usada para decidir se a troca exige autorização.
func RouteKind(provider string) string {
	switch provider {
	case "codex", "claude", "agy", "kiro":
		return "cli"
	case "openai", "anthropic", "gemini", "azure", "ollama", "compatible", "litellm":
		return "api"
	default:
		return ""
	}
}

// Key separa contas e modelos do mesmo provedor na prévia.
func (r PersonaRoute) Key() string { return fmt.Sprintf("%s/%d/%s", r.Provider, r.AccountID, r.Model) }
