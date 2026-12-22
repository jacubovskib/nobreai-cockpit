package store

import (
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/nobretech/nobreai-cockpit/internal/orchestrator"
)

type Flow = orchestrator.Flow

func saveFlow(tx *sql.Tx, f Flow) (Flow, error) {
	active := f.State != orchestrator.Cancelled && f.State != orchestrator.Completed
	f.Version++
	raw, e := json.Marshal(f)
	if e != nil {
		return f, e
	}
	res, e := tx.Exec("UPDATE orch_runs SET flow=?,version=?,active=? WHERE id=? AND version=? AND active=1", string(raw), f.Version, active, f.ID, f.Version-1)
	if e != nil {
		return f, e
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return f, orchestrator.ErrTransition
	}
	if _, e = tx.Exec("INSERT INTO orch_transitions(run_id,version,state,step) VALUES(?,?,?,?)", f.ID, f.Version, f.State, f.Current().ID); e != nil {
		return f, e
	}
	// A decisão pendente sobe no retrato do card: mudou o fluxo, o card volta à fila do time.
	_, e = tx.Exec(`INSERT INTO team_outbox(card_id) SELECT r.card_id FROM orch_runs r
 WHERE r.id=? AND EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = r.card_id)
 ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1`, f.ID)
	return f, e
}
func (s *Store) StartFlow(project, card int64, key string, f Flow) (Flow, error) {
	return orchRequest(s, project, key, struct {
		Run  string
		Card int64
	}{f.Plan.Hash, card}, func(tx *sql.Tx) (Flow, error) {
		if len(f.Plan.Steps) == 0 || f.Budget <= 0 || f.Base == "" || f.State != orchestrator.Ready {
			return f, orchestrator.ErrTransition
		}
		e := tx.QueryRow(`INSERT INTO orch_runs(card_id,budget,snapshot)
 SELECT c.id,?,p.snapshot FROM cards c JOIN orch_plans p ON p.card_id=c.id
 WHERE c.id=? AND c.project_id=? AND c.key=? AND p.hash=?
 ON CONFLICT DO NOTHING RETURNING id`, f.Budget, card, project, f.Card, f.Plan.Hash).Scan(&f.ID)
		if errors.Is(e, sql.ErrNoRows) {
			return f, orchestrator.ErrTransition
		}
		if e != nil {
			return f, e
		}
		return saveFlow(tx, f)
	})
}

func (s *Store) SaveFlow(f Flow) (Flow, error) {
	tx, e := s.DB.Begin()
	if e != nil {
		return f, e
	}
	defer tx.Rollback()
	f, e = saveFlow(tx, f)
	if e != nil {
		return f, e
	}
	return f, tx.Commit()
}

func (s *Store) Flow(id int64) (Flow, error) {
	var f Flow
	var raw []byte
	e := s.DB.QueryRow("SELECT flow FROM orch_runs WHERE id=? AND flow IS NOT NULL", id).Scan(&raw)
	if errors.Is(e, sql.ErrNoRows) {
		return f, ErrNotFound
	}
	if e != nil {
		return f, e
	}
	if e = json.Unmarshal(raw, &f); e != nil {
		return f, e
	}
	e = s.DB.QueryRow(`WITH attempts AS (SELECT a.id FROM orch_attempts a JOIN orch_steps s ON a.step_id=s.id WHERE s.run_id=?)
 SELECT coalesce((SELECT sum(delta) FROM orch_cost_events WHERE attempt_id IN attempts),0),
 coalesce((SELECT sum(remaining) FROM orch_reservations WHERE attempt_id IN attempts),0)`, id).Scan(&f.Spent, &f.Reserved)
	return f, e
}

func (s *Store) LatestFlow(card int64) (Flow, error) {
	var id int64
	e := s.DB.QueryRow("SELECT id FROM orch_runs WHERE card_id=? AND flow IS NOT NULL ORDER BY id DESC LIMIT 1", card).Scan(&id)
	if errors.Is(e, sql.ErrNoRows) {
		return Flow{}, nil
	}
	if e != nil {
		return Flow{}, e
	}
	return s.Flow(id)
}
func (s *Store) FlowInput(id int64) (orchestrator.Input, error) {
	var v struct{ Input orchestrator.Input }
	var raw []byte
	e := s.DB.QueryRow("SELECT snapshot FROM orch_runs WHERE id=?", id).Scan(&raw)
	if e != nil {
		return v.Input, e
	}
	e = json.Unmarshal(raw, &v)
	return v.Input, e
}

// RecoverFlows só é chamado na partida do daemon. Nunca repete uma escrita.
func (s *Store) RecoverFlows() error {
	rows, e := s.DB.Query("SELECT id FROM orch_runs WHERE active=1 AND flow IS NOT NULL")
	if e != nil {
		return e
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if e = rows.Scan(&id); e != nil {
			return e
		}
		ids = append(ids, id)
	}
	if e = rows.Err(); e != nil {
		return e
	}
	for _, id := range ids {
		f, e := s.Flow(id)
		if e != nil {
			return e
		}
		switch f.State {
		case orchestrator.Running:
			f.Suspend("Daemon reiniciado durante uma etapa. Confira o worktree antes de cancelar.")
		case orchestrator.Ready:
			if e = f.Control("pause", "daemon"); e != nil {
				return e
			}
		default:
			continue
		}
		if _, e = s.SaveFlow(f); e != nil {
			return e
		}
	}
	return nil
}
