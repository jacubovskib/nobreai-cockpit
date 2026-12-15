package teamsync

import (
	"context"
	"errors"
	"net/http"
	"sort"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

// pullCards busca no servidor os cards atribuídos ao membro (ou já
// sincronizados por este dispositivo) nos projetos ligados localmente e aplica
// novidades no banco local sem disparar reenvio em loop.
func (s *Syncer) pullCards(ctx context.Context, cl *Client, cfg *Config) {
	links, err := s.St.TeamLinks()
	if err != nil {
		s.logf("time: ler projetos ligados para descida: %v", err)
		return
	}
	if len(links) == 0 {
		return
	}
	teamToLocal := make(map[int64]int64, len(links))
	projectIDs := make([]int64, 0, len(links))
	for _, l := range links {
		if _, dup := teamToLocal[l.TeamProjectID]; !dup {
			teamToLocal[l.TeamProjectID] = l.ProjectID
			projectIDs = append(projectIDs, l.TeamProjectID)
		}
	}
	cards, err := cl.PullCards(ctx, projectIDs)
	if err != nil {
		var he *HTTPError
		if errors.As(err, &he) && he.Status == http.StatusNotFound {
			return // servidor antigo sem rota de descida de cards
		}
		s.fail(cfg, err)
		return
	}
	if len(cards) == 0 {
		return
	}
	// Épicos primeiro para resolver parent_id das filhas na mesma passagem.
	sort.SliceStable(cards, func(i, j int) bool {
		return cards[i].Type == string(domain.TypeEpico) && cards[j].Type != string(domain.TypeEpico)
	})
	now := s.now()
	anyChanged := false
	for _, rc := range cards {
		localProjID, ok := teamToLocal[rc.ProjectID]
		if !ok {
			continue
		}
		ch, _, err := s.St.ApplyRemoteCard(localProjID, rc, cfg.Member.ID, cfg.DeviceID, now)
		if err != nil {
			s.logf("time: aplicar card remoto %s: %v", rc.Key, err)
			continue
		}
		if ch {
			anyChanged = true
		}
	}
	if anyChanged {
		s.changed("cards")
	}
}
