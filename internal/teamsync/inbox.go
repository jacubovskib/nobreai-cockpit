package teamsync

import (
	"context"
	"errors"
	"net/http"
)

// pullInbox busca os avisos novos (ou alterados) da caixa de entrada do membro
// a partir do último seq gravado e grava em team_notifications. Buscar duas
// vezes não duplica: o upsert é por id do servidor. Triagens ficam de fora (o
// nobred já as tem pelo pullTriages).
func (s *Syncer) pullInbox(ctx context.Context, cl *Client, cfg *Config) {
	after, err := s.St.InboxCursor()
	if err != nil {
		s.logf("time: ler cursor da caixa de entrada: %v", err)
		return
	}
	items, err := cl.PullInbox(ctx, after)
	if err != nil {
		var he *HTTPError
		if errors.As(err, &he) && he.Status == http.StatusNotFound {
			return // servidor antigo sem a caixa de entrada
		}
		s.fail(cfg, err)
		return
	}
	changed := false
	for _, it := range items {
		if it.Kind == "triage_done" || it.Kind == "triage_error" {
			continue
		}
		ch, err := s.St.UpsertInboxNotification(it, "", "", s.now())
		if err != nil {
			s.logf("time: gravar aviso %d da caixa de entrada: %v", it.ID, err)
			continue
		}
		changed = changed || ch
	}
	if changed {
		s.changed("team", "notifications")
	}
}

// pushInboxReads avisa o servidor dos avisos lidos aqui. Falha (rede, 5xx)
// deixa o resto pendente para o próximo ciclo; 404 (aviso apagado ou servidor
// antigo) conta como resolvido, para não repetir para sempre.
func (s *Syncer) pushInboxReads(ctx context.Context, cl *Client) {
	pending, err := s.St.PendingInboxReads()
	if err != nil {
		s.logf("time: ler leituras pendentes: %v", err)
		return
	}
	for _, id := range pending {
		if err := cl.MarkInboxRead(ctx, id); err != nil {
			var he *HTTPError
			if !errors.As(err, &he) || he.Status != http.StatusNotFound {
				s.logf("time: enviar leitura do aviso %d (fica pendente): %v", id, err)
				return
			}
		}
		if err := s.St.MarkInboxReadPushed(id); err != nil {
			s.logf("time: marcar leitura do aviso %d como enviada: %v", id, err)
			return
		}
	}
}
