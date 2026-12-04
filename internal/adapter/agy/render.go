package agy

import (
	"encoding/json"
	"strings"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
	"github.com/nobretech/nobreai-cockpit/internal/agentcore"
)

// Render escreve a resposta no contrato JSON do Antigravity CLI:
//   - PreToolUse (ToolBefore): negação em {"decision":"deny","reason":...};
//     neutro é saída VAZIA (nunca "{}", que o agy interpreta como negação).
//   - Stop (TurnEnd): segurar o turno em {"decision":"continue","reason":...}
//     (marcando heldTurn para o PreInvocation seguinte não duplicar Prompt);
//     neutro é saída vazia.
//   - PostToolUse (ToolAfter): não aceita injectSteps; guarda textos em
//     pendingCtx para entregar no próximo PreInvocation e sai vazio.
//   - SessionStart / PreInvocation (Started, Prompt, Other): entrega os textos
//     pendentes + r.Context em injectSteps[].systemMessage.systemMessage.
func (a *Adapter) Render(ev agentcore.Event, r agentcore.Reply) (adapter.HookReply, error) {
	switch ev.Kind {
	case agentcore.ToolBefore:
		if r.Block != nil {
			return jsonReply(map[string]any{
				"decision": "deny",
				"reason":   r.Block.Reason,
			})
		}
		return adapter.HookReply{}, nil

	case agentcore.TurnEnd:
		if r.HoldTurn != nil {
			a.markHeldTurn(ev.ProviderSessionID)
			return jsonReply(map[string]any{
				"decision": "continue",
				"reason":   r.HoldTurn.Reason,
			})
		}
		return adapter.HookReply{}, nil

	case agentcore.ToolAfter:
		if parts := nonEmpty(r.Context); len(parts) > 0 {
			a.enqueueContext(ev.ProviderSessionID, parts)
		}
		return adapter.HookReply{}, nil

	case agentcore.Started, agentcore.Prompt, agentcore.Other:
		var parts []string
		if pending := a.drainContext(ev.ProviderSessionID); len(pending) > 0 {
			parts = append(parts, pending...)
		}
		parts = append(parts, nonEmpty(r.Context)...)
		if len(parts) == 0 {
			return adapter.HookReply{}, nil
		}
		return jsonReply(map[string]any{
			"injectSteps": []map[string]any{
				{
					"systemMessage": map[string]any{
						"systemMessage": strings.Join(parts, "\n\n"),
					},
				},
			},
		})
	}
	return adapter.HookReply{}, nil
}

func nonEmpty(in []string) []string {
	var out []string
	for _, s := range in {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func jsonReply(v any) (adapter.HookReply, error) {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return adapter.HookReply{}, err
	}
	return adapter.HookReply{Stdout: strings.TrimSuffix(b.String(), "\n")}, nil
}
