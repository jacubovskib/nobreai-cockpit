package syncproto

import (
	"errors"
	"regexp"
	"slices"
	"unicode/utf8"
)

// Orchestration acompanha o retrato quando o nobred conhece o orquestrador.
// Ausente = versão antiga, o servidor não muda nada. Presente com Gate nil =
// o card não tem decisão pendente, e a que houver no servidor é encerrada.
type Orchestration struct {
	Gate *Gate `json:"gate,omitempty"`
}

// Gate é o que precisa de decisão humana numa execução local: só o necessário
// para decidir, sem diff, prompt ou saída bruta. A identidade é execução,
// etapa e Digest; Version e Pending mudam a cada aprovação parcial.
type Gate struct {
	RunID   int64    `json:"run_id"`
	Step    string   `json:"step"`
	Title   string   `json:"title"`
	Version int64    `json:"version"`
	Digest  string   `json:"digest"`
	Roles   []string `json:"roles"`   // papéis exigidos: negocio, produto, tecnologia
	Pending []string `json:"pending"` // os que ainda faltam
	Summary string   `json:"summary"`
}

// GateRoles é o conjunto fechado de papéis de aprovação, na ordem de exibição.
var GateRoles = []string{"negocio", "produto", "tecnologia"}

var gateDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Check diz por que o servidor recusaria o gate, ou nil. O nobred confere antes
// de enviar: um gate recusado derrubaria o envio inteiro do card.
func (g Gate) Check() error {
	if g.RunID <= 0 || g.Version <= 0 || !gateDigest.MatchString(g.Digest) {
		return errors.New("execução, versão ou hash")
	}
	if g.Step == "" || len(g.Step) > 40 || utf8.RuneCountInString(g.Title) > MaxShort || utf8.RuneCountInString(g.Summary) > MaxText {
		return errors.New("etapa, título ou resumo")
	}
	if len(g.Roles) == 0 || len(g.Pending) == 0 {
		return errors.New("sem papéis")
	}
	for _, list := range [][]string{g.Roles, g.Pending} {
		seen := map[string]bool{}
		for _, role := range list {
			if !slices.Contains(GateRoles, role) || seen[role] {
				return errors.New("papel " + role)
			}
			seen[role] = true
		}
	}
	for _, role := range g.Pending {
		if !slices.Contains(g.Roles, role) {
			return errors.New("papel pendente fora dos exigidos")
		}
	}
	return nil
}
