package store

import (
	"github.com/nobretech/nobreai-cockpit/internal/team/scrum"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

// SessionView é a sessão como a API devolve: com a marca de custo restrito.
type SessionView struct {
	syncproto.Session
	CostRestricted bool `json:"cost_restricted"`
}

// FilterCost aplica Can(me, ver_custo, {Owners: [dono], Cost: card}) a cada card.
// Recusado: Dev.CostUSD = nil e Dev.CostRestricted = true; em cada sessão, os quatro
// tokens e CostUSD = nil e CostRestricted = true. Card sem dono e sem custo nem
// sessões (card da web) fica como está.
func FilterCost(me scrum.Member, can scrum.Policy, cards ...*Card) {
	for _, c := range cards {
		if c.OwnerMemberID == nil && c.Dev.CostUSD == nil && len(c.Dev.Sessions) == 0 {
			continue // card da web: não há custo a esconder
		}
		alvo := scrum.Alvo{Cost: scrum.CustoCard}
		if c.OwnerMemberID != nil {
			alvo.Owners = []int64{*c.OwnerMemberID}
		}
		if can(me, scrum.VerCusto, alvo) == nil {
			continue
		}
		c.Dev.CostUSD = nil
		c.Dev.CostRestricted = true
		for i := range c.Dev.Sessions {
			x := &c.Dev.Sessions[i]
			x.Input, x.Output, x.CacheRead, x.CacheWrite, x.CostUSD = nil, nil, nil, nil, nil
			x.CostRestricted = true
		}
	}
}
