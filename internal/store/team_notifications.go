package store

import (
	"database/sql"
	"strings"
	"time"
)

// TeamNotification é um card atribuído ao engenheiro pelo servidor do time,
// com o resumo técnico gerado pelo agente local.
type TeamNotification struct {
	ID          int64      `json:"id"`
	TriageID    int64      `json:"triage_id"`
	CardKey     string     `json:"card_key"`
	ProjectPath string     `json:"project_path"`
	ProjectName string     `json:"project_name"`
	Title       string     `json:"title"`
	Goal        string     `json:"goal"`
	DoneWhen    string     `json:"done_when"`
	RequestedBy string     `json:"requested_by"`
	Status      string     `json:"status"` // pending | summarizing | done | error
	Summary     string     `json:"summary"`
	Error       string     `json:"error"`
	ReceivedAt  time.Time  `json:"received_at"`
	CompletedAt *time.Time `json:"completed_at"`
	ReadAt      *time.Time `json:"read_at"`
}

// CreateTeamNotificationIfNew insere a notificação para triage_id se ainda não
// existir. Devolve created=true quando inseriu uma nova.
func (s *Store) CreateTeamNotificationIfNew(n TeamNotification) (TeamNotification, bool, error) {
	if n.ReceivedAt.IsZero() {
		n.ReceivedAt = time.Now().UTC()
	}
	if n.Status == "" {
		n.Status = "summarizing"
	}
	res, err := s.DB.Exec(`
		INSERT OR IGNORE INTO team_notifications
		  (triage_id, card_key, project_path, project_name, title, goal, done_when, requested_by, status, summary, error, received_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, '', '', ?)`,
		n.TriageID, n.CardKey, n.ProjectPath, n.ProjectName, n.Title, n.Goal, n.DoneWhen, n.RequestedBy,
		n.Status, n.ReceivedAt.UTC().Format(time.RFC3339Nano),
	)
	if err != nil {
		return TeamNotification{}, false, err
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return TeamNotification{}, false, nil
	}
	id, _ := res.LastInsertId()
	n.ID = id
	return n, true, nil
}

// UpdateTeamNotification atualiza o status e o resumo/erro de uma notificação.
func (s *Store) UpdateTeamNotification(triageID int64, status, summary, errMsg string, now time.Time) error {
	var comp any
	if status == "done" || status == "error" {
		comp = now.UTC().Format(time.RFC3339Nano)
	}
	_, err := s.DB.Exec(`
		UPDATE team_notifications
		   SET status = ?, summary = ?, error = ?, completed_at = COALESCE(?, completed_at), read_at = NULL
		 WHERE triage_id = ?`,
		status, strings.TrimSpace(summary), strings.TrimSpace(errMsg), comp, triageID,
	)
	return err
}

// ListTeamNotifications lista as notificações mais recentes.
func (s *Store) ListTeamNotifications(limit int) ([]TeamNotification, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.DB.Query(`
		SELECT id, triage_id, card_key, project_path, project_name, title, goal, done_when,
		       requested_by, status, summary, error, received_at, completed_at, read_at
		  FROM team_notifications
		 ORDER BY received_at DESC
		 LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]TeamNotification, 0)
	for rows.Next() {
		var n TeamNotification
		var recAt string
		var compAt, readAt sql.NullString
		if err := rows.Scan(
			&n.ID, &n.TriageID, &n.CardKey, &n.ProjectPath, &n.ProjectName, &n.Title, &n.Goal, &n.DoneWhen,
			&n.RequestedBy, &n.Status, &n.Summary, &n.Error, &recAt, &compAt, &readAt,
		); err != nil {
			return nil, err
		}
		n.ReceivedAt, _ = time.Parse(time.RFC3339Nano, recAt)
		if compAt.Valid && compAt.String != "" {
			if t, err := time.Parse(time.RFC3339Nano, compAt.String); err == nil {
				n.CompletedAt = &t
			}
		}
		if readAt.Valid && readAt.String != "" {
			if t, err := time.Parse(time.RFC3339Nano, readAt.String); err == nil {
				n.ReadAt = &t
			}
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// MarkTeamNotificationRead marca a notificação como lida na UI local.
func (s *Store) MarkTeamNotificationRead(id int64, now time.Time) error {
	res, err := s.DB.Exec(`UPDATE team_notifications SET read_at = ? WHERE id = ?`, now.UTC().Format(time.RFC3339Nano), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}
