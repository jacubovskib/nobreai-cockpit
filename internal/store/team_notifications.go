package store

import (
	"database/sql"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

// TeamNotification é um card atribuído ao engenheiro pelo servidor do time,
// com o resumo técnico gerado pelo agente local.
type TeamNotification struct {
	ID          int64      `json:"id"`
	TriageID    int64      `json:"triage_id"` // 0 nos avisos da caixa de entrada
	Kind        string     `json:"kind"`      // triage | card_assigned | question_answered | ...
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
		SELECT id, COALESCE(triage_id, 0), kind, card_key, project_path, project_name, title, goal, done_when,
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
			&n.ID, &n.TriageID, &n.Kind, &n.CardKey, &n.ProjectPath, &n.ProjectName, &n.Title, &n.Goal, &n.DoneWhen,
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
	// read_pushed usa o read_at de antes da leitura: só vira pendente de envio o
	// aviso do servidor (server_id) que ainda estava não lido.
	res, err := s.DB.Exec(`
		UPDATE team_notifications
		   SET read_pushed = CASE WHEN server_id IS NOT NULL AND read_at IS NULL THEN 0 ELSE read_pushed END,
		       read_at = ?
		 WHERE id = ?`, now.UTC().Format(time.RFC3339Nano), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// UpsertInboxNotification grava (ou atualiza, por server_id) um aviso da caixa
// de entrada do servidor do time. changed é true quando algo visível mudou:
// linha nova, texto novo ou leitura vinda do servidor. Uma leitura local ainda
// não enviada nunca é desfeita pelo servidor.
func (s *Store) UpsertInboxNotification(it syncproto.InboxItem, projectPath, projectName string, now time.Time) (changed bool, err error) {
	var id int64
	var title string
	var readAt sql.NullString
	err = s.DB.QueryRow(`SELECT id, title, read_at FROM team_notifications WHERE server_id = ?`, it.ID).Scan(&id, &title, &readAt)
	if err == sql.ErrNoRows {
		var read any
		if it.ReadAt != nil {
			read = it.ReadAt.UTC().Format(time.RFC3339Nano)
		}
		_, err = s.DB.Exec(`
			INSERT INTO team_notifications
			  (kind, server_id, server_seq, read_pushed, card_key, project_path, project_name, title, status, received_at, read_at)
			VALUES (?, ?, ?, 1, ?, ?, ?, ?, 'done', ?, ?)`,
			it.Kind, it.ID, it.Seq, it.CardKey, projectPath, projectName, it.Title, now.UTC().Format(time.RFC3339Nano), read)
		return err == nil, err
	}
	if err != nil {
		return false, err
	}
	newRead := !readAt.Valid && it.ReadAt != nil
	changed = title != it.Title || newRead
	var read any = readAt
	if !readAt.Valid && it.ReadAt != nil {
		read = it.ReadAt.UTC().Format(time.RFC3339Nano)
	}
	_, err = s.DB.Exec(`
		UPDATE team_notifications
		   SET kind = ?, title = ?, server_seq = MAX(server_seq, ?), read_at = ?,
		       read_pushed = CASE WHEN ? THEN 1 ELSE read_pushed END
		 WHERE id = ?`,
		it.Kind, it.Title, it.Seq, read, newRead, id)
	return changed && err == nil, err
}

// InboxCursor é o maior seq da caixa de entrada já gravado; 0 se não há nenhum.
func (s *Store) InboxCursor() (int64, error) {
	var n int64
	err := s.DB.QueryRow(`SELECT COALESCE(MAX(server_seq), 0) FROM team_notifications WHERE server_id IS NOT NULL`).Scan(&n)
	return n, err
}

// PendingInboxReads lista o server_id dos avisos lidos aqui e ainda não
// avisados ao servidor.
func (s *Store) PendingInboxReads() ([]int64, error) {
	rows, err := s.DB.Query(`
		SELECT server_id FROM team_notifications
		 WHERE server_id IS NOT NULL AND read_at IS NOT NULL AND read_pushed = 0
		 ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// MarkInboxReadPushed registra que o servidor já soube da leitura.
func (s *Store) MarkInboxReadPushed(serverID int64) error {
	_, err := s.DB.Exec(`UPDATE team_notifications SET read_pushed = 1 WHERE server_id = ?`, serverID)
	return err
}
