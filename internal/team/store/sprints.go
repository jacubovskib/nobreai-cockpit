package store

import (
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/team/scrum"
)

// Sprint é um ciclo de trabalho do time. Planejado não tem data: StartDate e
// EndDate nascem no Iniciar.
type Sprint struct {
	ID                   int64      `json:"id"`
	Number               int        `json:"number"`
	Name                 string     `json:"name"`
	Goal                 string     `json:"goal"`
	State                string     `json:"state"` // planejado | ativo | encerrado
	ScrumMasterID        *int64     `json:"scrum_master_id"`
	AIBudgetUSD          *float64   `json:"ai_budget_usd"`
	StartedAt            *time.Time `json:"started_at"`
	EndedAt              *time.Time `json:"ended_at"`
	StartDate            string     `json:"start_date"` // "" antes do Iniciar
	EndDate              string     `json:"end_date"`
	CommittedPoints      *float64   `json:"committed_points"`
	CommittedUnestimated *int       `json:"committed_unestimated"`
	DeliveredPoints      *float64   `json:"delivered_points"`
	CreatedAt            time.Time  `json:"created_at"`
	CreatedBy            int64      `json:"created_by"`
}

// SprintInput são os campos de um sprint novo.
type SprintInput struct {
	Goal          string
	ScrumMasterID *int64
	AIBudgetUSD   *float64
}

// SprintPatch: nil não mexe; **T com nil interno limpa o campo.
type SprintPatch struct {
	Name, Goal    *string
	ScrumMasterID **int64
	AIBudgetUSD   **float64
}

const sprintCols = `id, number, name, goal, state, scrum_master_id, ai_budget_usd, started_at, ended_at,
 start_date, end_date, committed_points, committed_unestimated, delivered_points, created_at, created_by`

func scanSprint(sc interface{ Scan(...any) error }) (Sprint, error) {
	var sp Sprint
	var sm, unest sql.NullInt64
	var budget, committed, delivered sql.NullFloat64
	var started, ended, sd, ed sql.NullString
	var created string
	if err := sc.Scan(&sp.ID, &sp.Number, &sp.Name, &sp.Goal, &sp.State, &sm, &budget, &started, &ended,
		&sd, &ed, &committed, &unest, &delivered, &created, &sp.CreatedBy); err != nil {
		return Sprint{}, mapErr(err)
	}
	sp.ScrumMasterID = ptrInt(sm)
	if budget.Valid {
		sp.AIBudgetUSD = &budget.Float64
	}
	if committed.Valid {
		sp.CommittedPoints = &committed.Float64
	}
	if delivered.Valid {
		sp.DeliveredPoints = &delivered.Float64
	}
	if unest.Valid {
		n := int(unest.Int64)
		sp.CommittedUnestimated = &n
	}
	sp.StartedAt, sp.EndedAt = parseTimePtr(started), parseTimePtr(ended)
	sp.StartDate, sp.EndDate = sd.String, ed.String
	sp.CreatedAt = parseTime(created)
	return sp, nil
}

func sprintByID(q querier, id int64) (Sprint, error) {
	return scanSprint(q.QueryRow(`SELECT `+sprintCols+` FROM sprints WHERE id = ?`, id))
}

// Sprints lista por número; state "" traz todos.
func (s *Store) Sprints(state string) ([]Sprint, error) {
	q, args := `SELECT `+sprintCols+` FROM sprints`, []any{}
	if state != "" {
		q += ` WHERE state = ?`
		args = append(args, state)
	}
	rows, err := s.DB.Query(q+` ORDER BY number`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Sprint{}
	for rows.Next() {
		sp, err := scanSprint(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sp)
	}
	return out, rows.Err()
}

// checkScrumMaster recusa membro inexistente (ErrNotFound) ou removido (ErrInvalid).
func checkScrumMaster(q querier, id *int64) error {
	if id == nil {
		return nil
	}
	var removed sql.NullString
	if err := q.QueryRow(`SELECT removed_at FROM members WHERE id = ?`, *id).Scan(&removed); err != nil {
		return mapErr(err)
	}
	if removed.Valid {
		return fmt.Errorf("%w: esse membro foi removido e não pode ser Scrum Master", ErrInvalid)
	}
	return nil
}

func checkBudget(b *float64) error {
	if b != nil && *b < 0 {
		return fmt.Errorf("%w: o orçamento de IA não pode ser negativo", ErrInvalid)
	}
	return nil
}

// PlanSprint cria o sprint planejado: número max+1 e nome "Sprint N".
func (s *Store) PlanSprint(in SprintInput, by int64, at time.Time) (Sprint, error) {
	if err := checkBudget(in.AIBudgetUSD); err != nil {
		return Sprint{}, err
	}
	var sp Sprint
	err := s.tx(func(tx *sql.Tx) error {
		if err := checkScrumMaster(tx, in.ScrumMasterID); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM sprints WHERE state = 'planejado'`).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return fmt.Errorf("%w: já existe um sprint planejado", ErrConflict)
		}
		var err error
		sp, err = newPlannedTx(tx, in, by, at)
		return err
	})
	return sp, err
}

// newPlannedTx cria o sprint planejado com o número seguinte e o nome "Sprint N".
func newPlannedTx(tx *sql.Tx, in SprintInput, by int64, at time.Time) (Sprint, error) {
	var num int
	if err := tx.QueryRow(`SELECT COALESCE(MAX(number), 0) + 1 FROM sprints`).Scan(&num); err != nil {
		return Sprint{}, err
	}
	res, err := tx.Exec(`INSERT INTO sprints(number, name, goal, state, scrum_master_id, ai_budget_usd, created_at, created_by)
 VALUES (?,?,?,?,?,?,?,?)`, num, "Sprint "+strconv.Itoa(num), strings.TrimSpace(in.Goal), "planejado",
		in.ScrumMasterID, in.AIBudgetUSD, fmtTime(at), by)
	if err != nil {
		return Sprint{}, mapErr(err)
	}
	id, _ := res.LastInsertId()
	return sprintByID(tx, id)
}

// PatchSprint edita nome, meta, Scrum Master e orçamento de IA.
func (s *Store) PatchSprint(id int64, p SprintPatch) (Sprint, error) {
	var sp Sprint
	err := s.tx(func(tx *sql.Tx) error {
		cur, err := sprintByID(tx, id)
		if err != nil {
			return err
		}
		if p.Name != nil {
			cur.Name = strings.TrimSpace(*p.Name)
			if cur.Name == "" {
				return fmt.Errorf("%w: o nome do sprint não pode ser vazio", ErrInvalid)
			}
		}
		if p.Goal != nil {
			cur.Goal = strings.TrimSpace(*p.Goal)
		}
		if p.ScrumMasterID != nil {
			if err := checkScrumMaster(tx, *p.ScrumMasterID); err != nil {
				return err
			}
			cur.ScrumMasterID = *p.ScrumMasterID
		}
		if p.AIBudgetUSD != nil {
			if err := checkBudget(*p.AIBudgetUSD); err != nil {
				return err
			}
			cur.AIBudgetUSD = *p.AIBudgetUSD
		}
		if _, err := tx.Exec(`UPDATE sprints SET name = ?, goal = ?, scrum_master_id = ?, ai_budget_usd = ? WHERE id = ?`,
			cur.Name, cur.Goal, cur.ScrumMasterID, cur.AIBudgetUSD, id); err != nil {
			return mapErr(err)
		}
		sp = cur
		return nil
	})
	return sp, err
}

// StartSprint inicia o sprint planejado: grava as datas no fuso do time e
// congela o comprometido (soma dos pontos atuais, nulo vale 0). Item cancelado
// não conta, mesmo com a linha ainda aberta.
func (s *Store) StartSprint(id int64, at time.Time, loc *time.Location, days int) (Sprint, error) {
	var sp Sprint
	err := s.tx(func(tx *sql.Tx) error {
		cur, err := sprintByID(tx, id)
		if err != nil {
			return err
		}
		if cur.State != "planejado" {
			return fmt.Errorf("%w: só um sprint planejado pode ser iniciado", ErrConflict)
		}
		var active int
		err = tx.QueryRow(`SELECT number FROM sprints WHERE state = 'ativo'`).Scan(&active)
		switch {
		case err == nil:
			return fmt.Errorf("%w: encerre o Sprint %d antes", ErrConflict, active)
		case err != sql.ErrNoRows:
			return err
		}
		var points float64
		var unest int
		if err := tx.QueryRow(`SELECT COALESCE(SUM(COALESCE(c.points, 0)), 0), COALESCE(SUM(c.points IS NULL), 0)
 FROM sprint_items i JOIN cards c ON c.id = i.card_id
 WHERE i.sprint_id = ? AND i.removed_at IS NULL AND c.canceled_at IS NULL`, id).Scan(&points, &unest); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE sprint_items SET committed = 1 WHERE sprint_id = ? AND removed_at IS NULL
 AND card_id IN (SELECT id FROM cards WHERE canceled_at IS NULL)`, id); err != nil {
			return err
		}
		start, end := scrum.SprintDates(at, loc, days)
		if _, err := tx.Exec(`UPDATE sprints SET state = 'ativo', started_at = ?, start_date = ?, end_date = ?,
 committed_points = ?, committed_unestimated = ? WHERE id = ?`,
			fmtTime(at), start, end, points, unest, id); err != nil {
			return mapErr(err)
		}
		sp, err = sprintByID(tx, id)
		return err
	})
	return sp, err
}

var errSoItemAberto = fmt.Errorf("%w: só itens abertos entram num sprint", ErrInvalid)

// PutSprintItem põe o item aberto (não aceito, não cancelado) no sprint.
func (s *Store) PutSprintItem(sprintID int64, key string, by int64, origin string, at time.Time) error {
	return s.tx(func(tx *sql.Tx) error {
		c, err := cardByKey(tx, key)
		if err != nil {
			return err
		}
		if !c.IsItem || c.AcceptedAt != nil || c.CanceledAt != nil {
			return errSoItemAberto
		}
		return putSprintItemTx(tx, sprintID, c.ID, by, origin, at)
	})
}

// RemoveSprintItem tira o item do sprint e o devolve ao topo do backlog.
func (s *Store) RemoveSprintItem(sprintID int64, key string, by int64, origin string, at time.Time) error {
	return s.tx(func(tx *sql.Tx) error {
		c, err := cardByKey(tx, key)
		if err != nil {
			return err
		}
		sp, err := leaveSprintTx(tx, sprintID, c.ID, by, at)
		if err != nil {
			return err
		}
		if err := backlogTopTx(tx, c.ID); err != nil {
			return err
		}
		_, err = addChange(tx, c.ID, by, "sprint", strconv.Itoa(sp.Number), "", origin, at)
		return err
	})
}

// backlogTopTx põe o item no topo do backlog (rank abaixo do menor).
func backlogTopTx(tx *sql.Tx, cardID int64) error {
	var min sql.NullFloat64
	if err := tx.QueryRow(`SELECT MIN(backlog_rank) FROM cards
 WHERE backlog_at IS NOT NULL AND story_id IS NULL AND accepted_at IS NULL AND canceled_at IS NULL AND id <> ?`, cardID).Scan(&min); err != nil {
		return err
	}
	rank := 1.0
	if min.Valid {
		rank = min.Float64 - 1
	}
	_, err := tx.Exec(`UPDATE cards SET backlog_rank = ? WHERE id = ?`, rank, cardID)
	return err
}

// CloseChoice é o destino de um item não aceito no Encerrar.
type CloseChoice string

const (
	CloseNext    CloseChoice = "next"    // vai para o sprint planejado
	CloseBacklog CloseChoice = "backlog" // volta ao topo do backlog
)

var errSoAtivoEncerra = fmt.Errorf("%w: só o sprint ativo pode ser encerrado", ErrConflict)

type linhaAberta struct {
	lineID, cardID int64
	key            string
	points         *float64
	acceptedAt     *time.Time
	canceled       bool
}

// CloseSprint encerra o sprint ativo (R6, M2). O aceito sai como "entregue"; o
// não aceito vai para o sprint planejado ("levado", padrão de quem falta em
// items) ou para o topo do backlog ("backlog"). O planejado nasce se não houver.
// A linha aberta de um cancelado (dado antigo) fecha como "cancelado".
func (s *Store) CloseSprint(id int64, items map[string]CloseChoice, by int64, origin string, at time.Time) (closed Sprint, next Sprint, err error) {
	err = s.tx(func(tx *sql.Tx) error {
		cur, err := sprintByID(tx, id)
		if err != nil {
			return err
		}
		if cur.State != "ativo" {
			return errSoAtivoEncerra
		}
		lines, err := openLinesTx(tx, id)
		if err != nil {
			return err
		}
		abertos := map[string]bool{}
		for _, l := range lines {
			if l.acceptedAt == nil && !l.canceled {
				abertos[l.key] = true
			}
		}
		for key, ch := range items {
			if !abertos[key] {
				return fmt.Errorf("%w: %s não é item aberto do sprint", ErrInvalid, key)
			}
			if ch != CloseNext && ch != CloseBacklog {
				return fmt.Errorf("%w: destino inválido para %s", ErrInvalid, key)
			}
		}
		delivered := 0.0
		for _, l := range lines {
			if l.canceled || l.acceptedAt == nil || cur.StartedAt == nil ||
				l.acceptedAt.Before(*cur.StartedAt) || l.acceptedAt.After(at) {
				continue
			}
			chs, err := pointChangesTx(tx, l.cardID)
			if err != nil {
				return err
			}
			delivered += scrum.PointsAt(chs, l.points, *l.acceptedAt)
		}
		var nxt Sprint
		err = tx.QueryRow(`SELECT id FROM sprints WHERE state = 'planejado'`).Scan(&nxt.ID)
		switch {
		case err == sql.ErrNoRows:
			if nxt, err = newPlannedTx(tx, SprintInput{}, by, at); err != nil {
				return err
			}
		case err != nil:
			return err
		default:
			if nxt, err = sprintByID(tx, nxt.ID); err != nil {
				return err
			}
		}
		number, nextNumber := strconv.Itoa(cur.Number), strconv.Itoa(nxt.Number)
		var voltam []int64 // em ordem de rank; vão ao topo de trás para frente
		for _, l := range lines {
			reason := "levado"
			switch {
			case l.canceled:
				reason = "cancelado"
			case l.acceptedAt != nil:
				reason = "entregue"
			case items[l.key] == CloseBacklog:
				reason = "backlog"
			}
			if _, err := tx.Exec(`UPDATE sprint_items SET removed_at = ?, removed_by = ?, removed_reason = ? WHERE id = ?`,
				fmtTime(at), by, reason, l.lineID); err != nil {
				return err
			}
			switch reason {
			case "levado":
				if _, err := tx.Exec(`INSERT INTO sprint_items(sprint_id, card_id, added_at, added_by, carried_from) VALUES (?,?,?,?,?)`,
					nxt.ID, l.cardID, fmtTime(at), by, id); err != nil {
					return mapErr(err)
				}
				if _, err := addChange(tx, l.cardID, by, "sprint", number, nextNumber, origin, at); err != nil {
					return err
				}
			case "backlog":
				voltam = append(voltam, l.cardID)
				if _, err := addChange(tx, l.cardID, by, "sprint", number, "", origin, at); err != nil {
					return err
				}
			}
		}
		for i := len(voltam) - 1; i >= 0; i-- {
			if err := backlogTopTx(tx, voltam[i]); err != nil {
				return err
			}
		}
		res, err := tx.Exec(`UPDATE sprints SET state = 'encerrado', ended_at = ?, delivered_points = ? WHERE id = ? AND state = 'ativo'`,
			fmtTime(at), delivered, id)
		if err != nil {
			return mapErr(err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return errSoAtivoEncerra
		}
		if closed, err = sprintByID(tx, id); err != nil {
			return err
		}
		next, err = sprintByID(tx, nxt.ID)
		return err
	})
	if err != nil {
		return Sprint{}, Sprint{}, err
	}
	return closed, next, nil
}

// openLinesTx lê as linhas abertas do sprint, na ordem do backlog.
func openLinesTx(tx *sql.Tx, sprintID int64) ([]linhaAberta, error) {
	rows, err := tx.Query(`SELECT i.id, c.id, c.key, c.points, c.accepted_at, c.canceled_at IS NOT NULL
 FROM sprint_items i JOIN cards c ON c.id = i.card_id
 WHERE i.sprint_id = ? AND i.removed_at IS NULL ORDER BY c.backlog_rank, c.id`, sprintID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []linhaAberta
	for rows.Next() {
		var l linhaAberta
		var pts sql.NullFloat64
		var acc sql.NullString
		if err := rows.Scan(&l.lineID, &l.cardID, &l.key, &pts, &acc, &l.canceled); err != nil {
			return nil, err
		}
		if pts.Valid {
			l.points = &pts.Float64
		}
		l.acceptedAt = parseTimePtr(acc)
		out = append(out, l)
	}
	return out, rows.Err()
}

// pointChangesTx lê as mudanças de pontos do card, para o PointsAt.
func pointChangesTx(tx *sql.Tx, cardID int64) ([]scrum.PointChange, error) {
	rows, err := tx.Query(`SELECT old, new, at FROM card_changes WHERE card_id = ? AND field = 'points' ORDER BY id`, cardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []scrum.PointChange
	for rows.Next() {
		var c scrum.PointChange
		var at string
		if err := rows.Scan(&c.Old, &c.New, &at); err != nil {
			return nil, err
		}
		c.At = parseTime(at)
		out = append(out, c)
	}
	return out, rows.Err()
}

// leaveSprintTx fecha a linha aberta do item no sprint (motivo "backlog") sem
// mexer no rank: sprint encerrado é ErrConflict; item fora do sprint, ErrNotFound.
func leaveSprintTx(tx *sql.Tx, sprintID, cardID, by int64, at time.Time) (Sprint, error) {
	return closeSprintRowTx(tx, sprintID, cardID, by, "backlog", at)
}

// closeSprintRowTx fecha a linha aberta do item no sprint com o motivo dado.
func closeSprintRowTx(tx *sql.Tx, sprintID, cardID, by int64, reason string, at time.Time) (Sprint, error) {
	sp, err := sprintByID(tx, sprintID)
	if err != nil {
		return Sprint{}, err
	}
	if sp.State == "encerrado" {
		return Sprint{}, fmt.Errorf("%w: o sprint já foi encerrado", ErrConflict)
	}
	res, err := tx.Exec(`UPDATE sprint_items SET removed_at = ?, removed_by = ?, removed_reason = ?
 WHERE sprint_id = ? AND card_id = ? AND removed_at IS NULL`, fmtTime(at), by, reason, sprintID, cardID)
	if err != nil {
		return Sprint{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Sprint{}, ErrNotFound
	}
	return sp, nil
}
