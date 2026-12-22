package api

import (
	"context"
	"errors"
	"fmt"

	o "github.com/nobretech/nobreai-cockpit/internal/orchestrator"
	"github.com/nobretech/nobreai-cockpit/internal/store"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

const (
	decisionApplied = "applied"
	decisionStale   = "stale"
)

var teamRoles = map[string]string{"negocio": "Negócio", "produto": "Produto", "tecnologia": "Tecnologia"}

// applyTeamDecision aplica na execução local uma decisão tomada na web do
// time. Devolve applied, stale (a execução já não espera essa decisão) ou ""
// quando não dá para concluir agora e o servidor deve entregar de novo.
// O servidor já conferiu o papel de quem decidiu; aqui valem a execução, a
// etapa e o hash da entrega, com a versão local atual.
func (s *server) applyTeamDecision(_ context.Context, d syncproto.GateDecision) string {
	card, e := s.st.GetCardByID(d.LocalID)
	if errors.Is(e, store.ErrNotFound) {
		return decisionStale
	}
	if e != nil {
		return ""
	}
	f, e := s.st.Flow(d.RunID)
	if errors.Is(e, store.ErrNotFound) {
		return decisionStale
	}
	if e != nil {
		return ""
	}
	if f.Card != card.Key {
		return decisionStale
	}
	outcome, changed := decideFromTeam(&f, d)
	if !changed {
		return outcome
	}
	// A entrega aprovada precisa ser a que está no worktree, como na decisão local.
	in, e := s.st.FlowInput(f.ID)
	if e != nil {
		return ""
	}
	cfg, _, e := s.stagePolicy(in)
	if e != nil {
		return ""
	}
	if _, hash, err := cfg.Files.Read(f.Worktree); err != nil || hash != f.Tree || s.deps.Git == nil || s.deps.Git.Head(f.Worktree) != f.Base {
		if current, err := s.st.Flow(f.ID); err == nil {
			current.Suspend("O conteúdo mudou após a entrega. Aprovação invalidada.")
			if _, err = s.st.SaveFlow(current); err == nil {
				s.hub.Publish("orchestration")
				return decisionStale
			}
		}
		return ""
	}
	if f, e = s.st.SaveFlow(f); e != nil {
		return "" // o card mudou no meio; a próxima entrega reavalia
	}
	s.hub.Publish("orchestration")
	if f.State == o.Ready {
		s.dispatch(f.ID)
	}
	return outcome
}

// decideFromTeam decide sobre o fluxo em memória. changed diz se há o que salvar.
func decideFromTeam(f *o.Flow, d syncproto.GateDecision) (outcome string, changed bool) {
	source := fmt.Sprintf("time:%d", d.ID)
	for _, h := range f.History {
		if h.Source == source {
			return decisionApplied, false
		}
	}
	role := teamRoles[d.Role]
	if role == "" || f.State != o.Waiting || f.Question || f.Digest != d.Digest || f.Index >= len(f.Plan.Steps) || f.Current().ID != d.Step {
		return decisionStale, false
	}
	actor := fmt.Sprintf("%s (time #%d)", d.MemberName, d.MemberID)
	if _, e := f.DecideFrom(source, actor, role, d.Action, d.Comment); e != nil {
		return decisionStale, false
	}
	return decisionApplied, true
}
