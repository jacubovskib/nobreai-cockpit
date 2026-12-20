package store

import (
	"database/sql"

	"github.com/nobretech/nobreai-cockpit/internal/orchestrator"
)

func (s *Store) SavePreview(key string, project, card int64, p orchestrator.Plan) (orchestrator.Plan, error) {
	return orchRequest(s, project, key, struct {
		Card int64
		Hash string
	}{card, p.Hash}, func(tx *sql.Tx) (orchestrator.Plan, error) {
		_, err := tx.Exec("INSERT INTO orch_plans(card_id,hash,snapshot) VALUES(?,?,?) ON CONFLICT DO NOTHING", card, p.Hash, string(p.Snapshot))
		return p, err
	})
}
