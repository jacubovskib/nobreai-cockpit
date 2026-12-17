package store

import (
	"database/sql"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

// planRetention: por quanto tempo as leituras ficam.
const planRetention = 30 * 24 * time.Hour

// planVigenteOrder escolhe a leitura vigente de uma janela lida por sessão
// (Claude Code, Codex; ver planSessionSourced): a de resets_at mais novo; com
// o mesmo resets_at, a de maior used_pct; resets_at nulo só vale se nenhuma
// tiver resets_at, e aí vale a mais recente (received_at). Sessões ociosas reenviam o rate_limits cacheado
// (refreshInterval): "a última recebida" alternaria entre elas.
const planVigenteOrder = `ORDER BY resets_at IS NULL, julianday(resets_at) DESC,
	CASE WHEN resets_at IS NULL THEN NULL ELSE used_pct END DESC,
	julianday(received_at) DESC, id DESC LIMIT 1`

// planLatestOrder escolhe a leitura mais recente para providers cuja coleta é
// autoritativa (ex.: polling de `agy usage --json`), inclusive quando a cota
// reinicia para 0% com resets_at nulo.
const planLatestOrder = `ORDER BY julianday(received_at) DESC, id DESC LIMIT 1`

// planSessionSourced diz se as leituras do agente vêm de uma sessão (a status
// line do Claude, o histórico do Codex): uma sessão antiga retomada traz
// valores velhos, então vale a regra de vigência (planVigenteOrder e o
// descarte em RecordPlanLimits). Os demais (ex.: "agy") são coletas por
// consulta, autoritativas: vale a última recebida (planLatestOrder).
func planSessionSourced(agent string) bool {
	return agent == "claude" || agent == "codex"
}

func normalizePlanAgent(agent string) string {
	if agent == "" {
		return "claude"
	}
	return agent
}

// RecordPlanLimits grava as janelas presentes em r e diz se a leitura vigente
// de alguma janela mudou (used_pct ou resets_at). r.At é o "agora" de quem
// grava.
//   - Leitura por sessão (planSessionSourced: "claude", o padrão, e "codex"):
//     descarta leituras com resets_at mais antigo que a vigente não expirada
//     ou com o mesmo resets_at e used_pct menor que o máximo já visto, e
//     coalesce por minuto UTC mantendo o maior.
//   - Leitura por consulta (ex.: "agy"): aceita a leitura autoritativa mais
//     recente e coalesce por minuto UTC + resets_at.
func (s *Store) RecordPlanLimits(r domain.PlanReading) (changed bool, err error) {
	agent := normalizePlanAgent(r.Agent)
	tx, err := s.DB.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	// Retenção: leituras com mais de 30 dias saem a cada gravação.
	for _, name := range []string{domain.PlanFiveHour, domain.PlanSevenDay} {
		if _, err := tx.Exec(`DELETE FROM plan_limits WHERE window=? AND julianday(received_at) < julianday(?)`,
			name, fmtTime(r.At.Add(-planRetention))); err != nil {
			return false, err
		}
	}
	at := fmtTime(r.At)
	minute := r.At.UTC().Format("2006-01-02T15:04")
	minuteStart := fmtTime(r.At.UTC().Truncate(time.Minute))
	for _, w := range []struct {
		name string
		v    *domain.PlanWindow
	}{{domain.PlanFiveHour, r.FiveHour}, {domain.PlanSevenDay, r.SevenDay}} {
		if w.v == nil {
			continue
		}
		before, ok, err := vigentePlanFor(tx, agent, r.Account, r.Group, w.name)
		if err != nil {
			return false, err
		}
		var resets any
		if w.v.ResetsAt != nil {
			resets = fmtTime(*w.v.ResetsAt)
			if planSessionSourced(agent) {
				if ok && before.ResetsAt != nil && before.ResetsAt.After(r.At) && w.v.ResetsAt.Before(*before.ResetsAt) {
					continue // sessão parada numa janela que já passou
				}
				var max sql.NullFloat64
				if err := tx.QueryRow(`SELECT MAX(used_pct) FROM plan_limits WHERE agent=? AND account=? AND group_name=? AND window=? AND julianday(resets_at) = julianday(?)`,
					agent, r.Account, r.Group, w.name, resets).Scan(&max); err != nil {
					return false, err
				}
				if max.Valid && w.v.UsedPct < max.Float64 {
					continue // leitura cacheada de uma sessão ociosa
				}
			}
		}
		updateSQL := `UPDATE plan_limits SET used_pct=MAX(used_pct, ?), received_at=?, session_id=?
			WHERE agent=? AND account=? AND group_name=? AND window=? AND julianday(received_at) >= julianday(?) AND resets_at IS ?
			AND strftime('%Y-%m-%dT%H:%M', received_at) = ?`
		if !planSessionSourced(agent) {
			updateSQL = `UPDATE plan_limits SET used_pct=?, received_at=?, session_id=?
				WHERE agent=? AND account=? AND group_name=? AND window=? AND julianday(received_at) >= julianday(?) AND resets_at IS ?
				AND strftime('%Y-%m-%dT%H:%M', received_at) = ?`
		}
		res, err := tx.Exec(updateSQL,
			w.v.UsedPct, at, r.SessionID, agent, r.Account, r.Group, w.name, minuteStart, resets, minute)
		if err != nil {
			return false, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			if _, err := tx.Exec(`INSERT INTO plan_limits(agent, account, group_name, window, used_pct, resets_at, received_at, session_id) VALUES (?,?,?,?,?,?,?,?)`,
				agent, r.Account, r.Group, w.name, w.v.UsedPct, resets, at, r.SessionID); err != nil {
				return false, err
			}
		}
		after, _, err := vigentePlanFor(tx, agent, r.Account, r.Group, w.name)
		if err != nil {
			return false, err
		}
		if !ok || after.UsedPct != before.UsedPct || !sameTime(after.ResetsAt, before.ResetsAt) {
			changed = true
		}
	}
	return changed, tx.Commit()
}

func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

// queryRower é *sql.DB ou *sql.Tx.
type queryRower interface {
	QueryRow(query string, args ...any) *sql.Row
}

// vigentePlanFor lê a leitura vigente da janela para o agente, conta e grupo.
func vigentePlanFor(q queryRower, agent, account, group, window string) (domain.PlanWindowState, bool, error) {
	agent = normalizePlanAgent(agent)
	order := planVigenteOrder
	if !planSessionSourced(agent) {
		order = planLatestOrder
	}
	var st domain.PlanWindowState
	var resets sql.NullString
	var recv string
	err := q.QueryRow(`SELECT used_pct, resets_at, received_at FROM plan_limits WHERE agent=? AND account=? AND group_name=? AND window=? `+order,
		agent, account, group, window).Scan(&st.UsedPct, &resets, &recv)
	if err == sql.ErrNoRows {
		return st, false, nil
	}
	if err != nil {
		return st, false, err
	}
	if st.ReceivedAt, err = time.Parse(time.RFC3339Nano, recv); err != nil {
		return st, false, err
	}
	if resets.Valid {
		t, err := time.Parse(time.RFC3339Nano, resets.String)
		if err != nil {
			return st, false, err
		}
		st.ResetsAt = &t
	}
	return st, true, nil
}

// LatestPlanLimits devolve a leitura vigente de cada janela da conta do Claude
// que já teve leitura (account "" = conta padrão do ~/.claude). Expired fica a
// cargo da API (Deps.Now).
func (s *Store) LatestPlanLimits(account string) (map[string]domain.PlanWindowState, error) {
	return s.LatestPlanLimitsFor("claude", account, "")
}

// LatestPlanLimitsFor devolve a leitura vigente de cada janela de um agente,
// conta e grupo.
func (s *Store) LatestPlanLimitsFor(agent, account, group string) (map[string]domain.PlanWindowState, error) {
	out := map[string]domain.PlanWindowState{}
	for _, name := range []string{domain.PlanFiveHour, domain.PlanSevenDay} {
		st, ok, err := vigentePlanFor(s.DB, agent, account, group, name)
		if err != nil {
			return nil, err
		}
		if ok {
			out[name] = st
		}
	}
	return out, nil
}

// PlanLimitAccounts devolve as contas distintas do Claude que têm leituras gravadas.
func (s *Store) PlanLimitAccounts() ([]string, error) {
	rows, err := s.DB.Query(`SELECT DISTINCT account FROM plan_limits WHERE agent='claude' ORDER BY account`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// PlanLimitGroups devolve os grupos distintos de um agente com leituras gravadas,
// na ordem em que apareceram primeiro.
func (s *Store) PlanLimitGroups(agent string) ([]string, error) {
	agent = normalizePlanAgent(agent)
	rows, err := s.DB.Query(`SELECT group_name FROM plan_limits WHERE agent=? GROUP BY group_name ORDER BY MIN(id)`, agent)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var g string
		if err := rows.Scan(&g); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// PlanLimitsHistory devolve os pontos da janela da conta do Claude recebidos
// desde since, do mais antigo ao mais novo.
func (s *Store) PlanLimitsHistory(account, window string, since time.Time) ([]domain.PlanPoint, error) {
	return s.PlanLimitsHistoryFor("claude", account, "", window, since)
}

// PlanLimitsHistoryFor devolve os pontos da janela de um agente, conta e grupo
// recebidos desde since, do mais antigo ao mais novo.
func (s *Store) PlanLimitsHistoryFor(agent, account, group, window string, since time.Time) ([]domain.PlanPoint, error) {
	agent = normalizePlanAgent(agent)
	rows, err := s.DB.Query(`SELECT received_at, used_pct FROM plan_limits
		WHERE agent=? AND account=? AND group_name=? AND window=? AND julianday(received_at) >= julianday(?)
		ORDER BY julianday(received_at), id`, agent, account, group, window, fmtTime(since))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	pts := []domain.PlanPoint{}
	for rows.Next() {
		var p domain.PlanPoint
		var at string
		if err := rows.Scan(&at, &p.UsedPct); err != nil {
			return nil, err
		}
		if p.At, err = time.Parse(time.RFC3339Nano, at); err != nil {
			return nil, err
		}
		pts = append(pts, p)
	}
	return pts, rows.Err()
}
