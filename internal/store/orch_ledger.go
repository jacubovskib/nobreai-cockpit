package store

import (
	"database/sql"
	"errors"
)

var ErrBudget = errors.New("orçamento insuficiente")
var ErrMeasurement = errors.New("medição inconsistente")

func (s *Store) NewOrchRun(card, budget int64) (int64, error) {
	res, e := s.DB.Exec("INSERT INTO orch_runs(card_id,budget) VALUES(?,?)", card, budget)
	if e != nil {
		return 0, e
	}
	return res.LastInsertId()
}

// ReserveStep serializa o saldo e a intenção de lançamento no BEGIN IMMEDIATE.
func (s *Store) ReserveStep(run int64, name string, maximum int64) (int64, error) {
	return s.ReserveRoute(run, name, maximum, RouteReservation{})
}

type RouteReservation struct {
	PersonaID, Limit, AccountID int64
	Provider, Model             string
}

func (s *Store) ReserveRoute(run int64, name string, maximum int64, route RouteReservation) (int64, error) {
	if maximum <= 0 || name == "" || route.Limit < 0 {
		return 0, ErrBudget
	}
	tx, e := s.DB.Begin()
	if e != nil {
		return 0, e
	}
	defer tx.Rollback()
	var available int64
	e = tx.QueryRow(`WITH attempts AS (SELECT a.id FROM orch_attempts a JOIN orch_steps s ON s.id=a.step_id WHERE s.run_id=?)
 SELECT budget-coalesce((SELECT sum(remaining) FROM orch_reservations WHERE attempt_id IN attempts),0)
 -coalesce((SELECT sum(delta) FROM orch_cost_events WHERE attempt_id IN attempts),0)
 FROM orch_runs WHERE id=? AND active=1`, run, run).Scan(&available)
	if e != nil {
		return 0, e
	}
	if maximum > available {
		return 0, ErrBudget
	}
	if route.Limit > 0 {
		var used int64
		e = tx.QueryRow(`WITH a AS (SELECT a.id FROM orch_attempts a JOIN orch_steps s ON s.id=a.step_id WHERE s.run_id=? AND a.persona_id=?)
 SELECT coalesce((SELECT sum(remaining) FROM orch_reservations WHERE attempt_id IN a),0)
 +coalesce((SELECT sum(delta) FROM orch_cost_events WHERE attempt_id IN a),0)`, run, route.PersonaID).Scan(&used)
		if e != nil {
			return 0, e
		}
		if maximum > route.Limit-used {
			return 0, ErrBudget
		}
	}
	if _, e = tx.Exec("INSERT OR IGNORE INTO orch_steps(run_id,name) VALUES(?,?)", run, name); e != nil {
		return 0, e
	}
	var id int64
	e = tx.QueryRow(`INSERT INTO orch_attempts(step_id,attempt,persona_id,provider,model,account_id)
 SELECT id,1+(SELECT count(*) FROM orch_attempts WHERE step_id=s.id),?,?,?,?
 FROM orch_steps s WHERE run_id=? AND name=? RETURNING id`, route.PersonaID, route.Provider, route.Model, route.AccountID, run, name).Scan(&id)
	if e != nil {
		return 0, e
	}
	if _, e = tx.Exec("INSERT INTO orch_reservations(attempt_id,remaining) VALUES(?,?)", id, maximum); e != nil {
		return 0, e
	}
	if _, e = tx.Exec("INSERT INTO orch_events(attempt_id,kind) VALUES(?,'reserved')", id); e != nil {
		return 0, e
	}
	return id, tx.Commit()
}

// Meter converte o acumulado de cada origem em delta. A última leitura
// encerra a reserva. Se o provedor exceder o teto, o gasto real permanece.
func (s *Store) Meter(id int64, source, key string, total int64, final bool) error {
	if total < 0 || source == "" || key == "" {
		return ErrMeasurement
	}
	tx, e := s.DB.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var prior int64
	var done bool
	e = tx.QueryRow("SELECT cumulative,final FROM orch_cost_events WHERE attempt_id=? AND source=? AND origin_id=?", id, source, key).Scan(&prior, &done)
	if e == nil {
		if prior != total || done != final {
			return ErrMeasurement
		}
		return nil
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return e
	}
	e = tx.QueryRow(`SELECT settled,coalesce((SELECT max(cumulative) FROM orch_cost_events WHERE attempt_id=? AND source=?),0) FROM orch_reservations WHERE attempt_id=?`, id, source, id).Scan(&done, &prior)
	if e != nil {
		return e
	}
	if done || total < prior {
		return ErrMeasurement
	}
	delta := total - prior
	if _, e = tx.Exec("INSERT INTO orch_cost_events(attempt_id,source,origin_id,delta,cumulative,final) VALUES(?,?,?,?,?,?)", id, source, key, delta, total, final); e != nil {
		return e
	}
	if _, e = tx.Exec("UPDATE orch_reservations SET remaining=CASE WHEN ? THEN 0 ELSE max(0,remaining-?) END,settled=? WHERE attempt_id=?", final, delta, final, id); e != nil {
		return e
	}
	return tx.Commit()
}
