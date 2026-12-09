package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

// CardTriage é o estado da triagem/resumo técnico de um card pelo agente do eng.
type CardTriage struct {
	ID              int64      `json:"id"`
	CardID          int64      `json:"card_id"`
	CardKey         string     `json:"card_key"`
	CardTitle       string     `json:"card_title"`
	ProjectID       *int64     `json:"project_id"`
	ProjectName     string     `json:"project_name"`
	AssigneeID      int64      `json:"assignee_id"`
	AssigneeName    string     `json:"assignee_name"`
	Status          string     `json:"status"` // pending | summarizing | done | error
	Summary         string     `json:"summary"`
	Error           string     `json:"error"`
	RequestedBy     int64      `json:"requested_by"`
	RequestedByName string     `json:"requested_by_name"`
	RequestedAt     time.Time  `json:"requested_at"`
	StartedAt       *time.Time `json:"started_at"`
	CompletedAt     *time.Time `json:"completed_at"`
	SeenByProductAt *time.Time `json:"seen_by_product_at"`
}

// CreateTriage enfileira a triagem do card para o engenheiro informado.
// Se já existir triagem para o card, reinicia para pending.
func (s *Store) CreateTriage(cardID, assigneeID, requestedBy int64, now time.Time) (CardTriage, error) {
	ts := now.UTC().Format(time.RFC3339Nano)
	_, err := s.DB.Exec(`
		INSERT INTO card_triages (card_id, assignee_id, status, summary, error, requested_by, requested_at)
		VALUES (?, ?, 'pending', '', '', ?, ?)
		ON CONFLICT(card_id) DO UPDATE SET
			assignee_id = excluded.assignee_id,
			status = 'pending',
			summary = '',
			error = '',
			requested_by = excluded.requested_by,
			requested_at = excluded.requested_at,
			started_at = NULL,
			completed_at = NULL,
			seen_by_product_at = NULL`,
		cardID, assigneeID, requestedBy, ts)
	if err != nil {
		return CardTriage{}, err
	}
	return s.triageByCardID(cardID)
}

const triageSelect = `
	SELECT t.id, t.card_id, c.key, c.title, c.project_id, COALESCE(p.name, ''),
	       t.assignee_id, a.name, t.status, t.summary, t.error,
	       t.requested_by, r.name, t.requested_at, t.started_at, t.completed_at, t.seen_by_product_at
	  FROM card_triages t
	  JOIN cards c ON c.id = t.card_id
	  LEFT JOIN projects p ON p.id = c.project_id
	  JOIN members a ON a.id = t.assignee_id
	  JOIN members r ON r.id = t.requested_by`

func scanTriage(sc interface{ Scan(...any) error }) (CardTriage, error) {
	var t CardTriage
	var projID sql.NullInt64
	var reqAt string
	var startAt, compAt, seenAt sql.NullString
	err := sc.Scan(
		&t.ID, &t.CardID, &t.CardKey, &t.CardTitle, &projID, &t.ProjectName,
		&t.AssigneeID, &t.AssigneeName, &t.Status, &t.Summary, &t.Error,
		&t.RequestedBy, &t.RequestedByName, &reqAt, &startAt, &compAt, &seenAt,
	)
	if err != nil {
		return CardTriage{}, err
	}
	if projID.Valid {
		v := projID.Int64
		t.ProjectID = &v
	}
	t.RequestedAt, _ = time.Parse(time.RFC3339Nano, reqAt)
	if startAt.Valid && startAt.String != "" {
		if parsed, err := time.Parse(time.RFC3339Nano, startAt.String); err == nil {
			t.StartedAt = &parsed
		}
	}
	if compAt.Valid && compAt.String != "" {
		if parsed, err := time.Parse(time.RFC3339Nano, compAt.String); err == nil {
			t.CompletedAt = &parsed
		}
	}
	if seenAt.Valid && seenAt.String != "" {
		if parsed, err := time.Parse(time.RFC3339Nano, seenAt.String); err == nil {
			t.SeenByProductAt = &parsed
		}
	}
	return t, nil
}

func (s *Store) triageByCardID(cardID int64) (CardTriage, error) {
	t, err := scanTriage(s.DB.QueryRow(triageSelect+` WHERE t.card_id = ?`, cardID))
	if errors.Is(err, sql.ErrNoRows) {
		return CardTriage{}, ErrNotFound
	}
	return t, err
}

func (s *Store) TriageByID(id int64) (CardTriage, error) {
	t, err := scanTriage(s.DB.QueryRow(triageSelect+` WHERE t.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return CardTriage{}, ErrNotFound
	}
	return t, err
}

// ListTriages devolve as triagens mais recentes (mais novas primeiro).
func (s *Store) ListTriages(limit int) ([]CardTriage, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.DB.Query(triageSelect+` ORDER BY t.requested_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]CardTriage, 0)
	for rows.Next() {
		t, err := scanTriage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// PendingTriagesForMember lista as triagens pendentes para o engenheiro informado.
func (s *Store) PendingTriagesForMember(memberID int64) ([]syncproto.TriageTask, error) {
	rows, err := s.DB.Query(`
		SELECT t.id, c.id, c.key, COALESCE(c.project_id, 0), COALESCE(p.name, ''), COALESCE(p.repo_url, ''),
		       c.title, c.goal, c.done_when, r.name, t.requested_at
		  FROM card_triages t
		  JOIN cards c ON c.id = t.card_id
		  LEFT JOIN projects p ON p.id = c.project_id
		  JOIN members r ON r.id = t.requested_by
		 WHERE t.assignee_id = ? AND t.status = 'pending' AND c.canceled_at IS NULL
		 ORDER BY t.requested_at ASC`, memberID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type item struct {
		cardID int64
		task   syncproto.TriageTask
	}
	var items []item
	for rows.Next() {
		var it item
		var reqAt string
		if err := rows.Scan(
			&it.task.TriageID, &it.cardID, &it.task.CardKey, &it.task.ProjectID, &it.task.ProjectName,
			&it.task.RepoURL, &it.task.Title, &it.task.Goal, &it.task.DoneWhen,
			&it.task.RequestedByName, &reqAt,
		); err != nil {
			return nil, err
		}
		it.task.RequestedAt, _ = time.Parse(time.RFC3339Nano, reqAt)
		it.task.Criteria = []string{}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]syncproto.TriageTask, 0, len(items))
	for _, it := range items {
		crows, err := s.DB.Query(`SELECT text FROM criteria WHERE card_id = ? AND removed_at IS NULL ORDER BY pos ASC, id ASC`, it.cardID)
		if err == nil {
			for crows.Next() {
				var txt string
				if crows.Scan(&txt) == nil && strings.TrimSpace(txt) != "" {
					it.task.Criteria = append(it.task.Criteria, txt)
				}
			}
			crows.Close()
		}
		out = append(out, it.task)
	}
	return out, nil
}

// UpdateTriageStatus atualiza o estado da triagem reportado pelo dispositivo do eng.
func (s *Store) UpdateTriageStatus(triageID, assigneeID int64, status, summary, errMsg string, now time.Time) (CardTriage, error) {
	switch status {
	case "summarizing", "done", "error":
	default:
		return CardTriage{}, fmt.Errorf("%w: status de triagem inválido", ErrInvalid)
	}
	cur, err := s.TriageByID(triageID)
	if err != nil {
		return CardTriage{}, err
	}
	if cur.AssigneeID != assigneeID {
		return CardTriage{}, fmt.Errorf("%w: triagem pertence a outro membro", ErrConflict)
	}
	ts := now.UTC().Format(time.RFC3339Nano)
	err = s.tx(func(tx *sql.Tx) error {
		switch status {
		case "summarizing":
			_, err := tx.Exec(`UPDATE card_triages SET status = 'summarizing', started_at = COALESCE(started_at, ?) WHERE id = ?`, ts, triageID)
			return err
		case "done":
			if _, err := tx.Exec(`UPDATE card_triages SET status = 'done', summary = ?, error = '', completed_at = ?, seen_by_product_at = NULL WHERE id = ?`,
				strings.TrimSpace(summary), ts, triageID); err != nil {
				return err
			}
		case "error":
			if _, err := tx.Exec(`UPDATE card_triages SET status = 'error', error = ?, completed_at = ?, seen_by_product_at = NULL WHERE id = ?`,
				strings.TrimSpace(errMsg), ts, triageID); err != nil {
				return err
			}
		}
		cur.Status = status
		return notifyTriage(tx, cur, now)
	})
	if err != nil {
		return CardTriage{}, err
	}
	return s.TriageByID(triageID)
}

// MarkTriageSeen marca a triagem como vista na UI de produto.
func (s *Store) MarkTriageSeen(triageID int64, now time.Time) error {
	cur, err := s.TriageByID(triageID)
	if err != nil {
		return err
	}
	return s.tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE card_triages SET seen_by_product_at = ? WHERE id = ?`, now.UTC().Format(time.RFC3339Nano), triageID); err != nil {
			return err
		}
		return s.InboxMarkReadByRef(tx, cur.RequestedBy, []string{kindTriageDone, kindTriageError}, triageID, now)
	})
}
