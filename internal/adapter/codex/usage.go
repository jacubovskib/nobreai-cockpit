package codex

import (
	"errors"
	"log"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/agentcore"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/usage"
)

var _ agentcore.Observer = (*Adapter)(nil)

// usageRow é a linha de uso de uma chamada de modelo. O Codex informa
// input_tokens já com os de cache dentro: a entrada nova é o que sobra depois
// da leitura e da escrita de cache (nunca negativa). O raciocínio já está em
// Output. ok é false para chamada que não completou, sem response_id (a chave
// da linha) ou sem nenhum token.
func usageRow(sessID string, u modelUsage, at time.Time) (domain.UsageRow, bool) {
	if (u.Status != "" && u.Status != "completed") || u.ResponseID == "" {
		return domain.UsageRow{}, false
	}
	if u.Input+u.Output+u.Cached+u.CacheWrite <= 0 {
		return domain.UsageRow{}, false
	}
	return domain.UsageRow{
		SessionID: sessID,
		MessageID: u.ResponseID,
		Model:     u.Model,
		Input:     max(u.Input-u.Cached-u.CacheWrite, 0),
		CacheRead: u.Cached, CacheWrite: u.CacheWrite,
		Output: u.Output,
		At:     at,
	}, true
}

// countsForContext diz se a chamada mede o contexto da sessão: só as do
// agente principal (as de subagente e de compactação contam no uso, mas não
// mexem na leitura de contexto).
func (u modelUsage) countsForContext() bool {
	return (u.Kind == "" || u.Kind == "sampling") && u.AgentID == ""
}

// Observe grava o histórico da sessão (quando chega ou muda), dispara no
// Prompt a leitura das janelas do plano (pega o turno anterior se o Stop não
// a fez) e consome o uso das chamadas de modelo guardadas pelo Translate: uma
// linha de uso por response_id e um turno de contexto por chamada do agente
// principal. Erro vai para o log, nunca para o gancho.
func (a *Adapter) Observe(sess domain.Session, ev agentcore.Event) {
	if a.st == nil {
		return
	}
	path := sess.TranscriptPath
	if ev.TranscriptPath != "" && ev.SubagentID == "" {
		path = ev.TranscriptPath
		if path != sess.TranscriptPath {
			if err := a.st.SetTranscriptPath(sess.ID, path); err != nil {
				log.Printf("hook codex: guardar histórico da sessão %s: %v", sess.ID, err)
			}
		}
	}
	if ev.Kind == agentcore.Prompt {
		a.readPlanAsync(sess, path, false)
	}
	if ev.ProviderSessionID == "" {
		return
	}
	us := a.takeUsage(ev.ProviderSessionID)
	if len(us) == 0 {
		return
	}
	at := ev.At
	if at.IsZero() {
		at = a.now()
	}
	a.ctxMu.Lock()
	defer a.ctxMu.Unlock()
	saved, err := a.recordUsage(sess, path, us, at)
	if !saved {
		// A gravação do uso falhou: o lote volta para a fila e o próximo
		// gancho da sessão tenta de novo.
		a.requeueUsage(ev.ProviderSessionID, us)
	}
	if err != nil {
		log.Printf("hook codex: uso da sessão %s: %v", sess.ID, err)
	}
}

// recordUsage grava o lote. saved é false só quando o próprio uso não foi
// gravado (o lote deve voltar para a fila); erro no modelo da sessão ou nos
// turnos de contexto vem com saved true.
func (a *Adapter) recordUsage(sess domain.Session, path string, us []modelUsage, at time.Time) (saved bool, err error) {
	var rows []domain.UsageRow
	var main []modelUsage
	var model string
	for _, u := range us {
		row, ok := usageRow(sess.ID, u, at)
		if !ok {
			continue
		}
		rows = append(rows, row)
		if u.AgentID == "" && u.Model != "" {
			model = u.Model
		}
		if u.countsForContext() {
			main = append(main, u)
		}
	}
	if len(rows) == 0 {
		return true, nil
	}
	if err := a.st.UpsertUsage(rows); err != nil {
		return false, err
	}
	// Se o SaveContext falhar, o uso já está salvo e os turnos deste lote se
	// perdem (o erro vai para o log).
	var errs []error
	if model != "" {
		errs = append(errs, a.st.SetSessionModel(sess.ID, model))
	}
	if path != "" && len(main) > 0 {
		errs = append(errs, a.saveTurns(sess.ID, path, main, at))
	}
	if a.publish != nil {
		a.publish("usage")
	}
	return true, errors.Join(errs...)
}

// saveTurns grava um turno de contexto por chamada do agente principal que
// ainda não tem turno. O offset do arquivo não avança aqui (ele é da leitura
// do histórico), e por isso o ContextCursor, que com offset 0 devolve sempre
// o estado zerado, não serve para numerar: o último turno gravado é lido
// direto do banco.
func (a *Adapter) saveTurns(sessID, path string, calls []modelUsage, at time.Time) error {
	// Só o offset do cursor serve: com offset 0 ele devolve o estado zerado,
	// então o estado é refeito a partir do último turno gravado.
	off, _, err := a.st.ContextCursor(sessID, path)
	if err != nil {
		return err
	}
	known, err := a.st.ContextTurnsOf(sessID, path)
	if err != nil {
		return err
	}
	have := make(map[string]bool, len(known))
	for _, t := range known {
		have[t.MessageID] = true
	}
	var prev int64
	st := usage.ContextState{LastTurn: -1}
	last, ok, err := a.st.LastContextTurn(sessID, path)
	if err != nil {
		return err
	}
	if ok {
		st.LastTurn, st.LastMessageID, st.Segment, prev = last.Turn, last.MessageID, last.Segment, last.Tokens
	}
	var turns []usage.ContextTurn
	for _, u := range calls {
		if _, ok := usageRow(sessID, u, at); !ok || have[u.ResponseID] {
			continue
		}
		have[u.ResponseID] = true
		tokens := u.Input
		t := usage.ContextTurn{Turn: st.LastTurn + 1, Segment: st.Segment, MessageID: u.ResponseID, At: at,
			Tokens: tokens, Input: max(u.Input-u.Cached-u.CacheWrite, 0), CacheRead: u.Cached, CacheWrite: u.CacheWrite}
		// Queda para menos da metade do turno anterior: o contexto foi compactado.
		if st.LastTurn >= 0 && prev > 0 && tokens > 0 && tokens < prev/2 {
			t.Segment++
		}
		turns = append(turns, t)
		st.LastTurn, st.LastMessageID, st.Segment, prev = t.Turn, t.MessageID, t.Segment, tokens
	}
	if len(turns) == 0 {
		return nil
	}
	return a.st.SaveContext(sessID, path, false, nil, turns, off, st)
}
