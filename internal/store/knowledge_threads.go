package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

func normalizeThreadAgent(a string) string {
	switch strings.ToLower(strings.TrimSpace(a)) {
	case "claude", "codex", "kiro", "agy", "local":
		return strings.ToLower(strings.TrimSpace(a))
	default:
		return "local"
	}
}

func marshalThreadScopes(sc domain.KnowledgeThreadScopes) string {
	b, err := json.Marshal(sc)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func unmarshalThreadScopes(raw string) domain.KnowledgeThreadScopes {
	var sc domain.KnowledgeThreadScopes
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &sc)
	}
	return sc
}

func (s *Store) ListKnowledgeThreads(projectID *int64, limit int) ([]domain.KnowledgeThread, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	where := ""
	var args []any
	if projectID != nil {
		where = " WHERE (t.project_id = ? OR t.project_id IS NULL)"
		args = append(args, *projectID)
	}
	args = append(args, limit)
	rows, err := s.DB.Query(`
		SELECT t.id, t.project_id, t.title, t.agent, t.scopes_json,
		       (SELECT count(*) FROM knowledge_thread_messages m WHERE m.thread_id = t.id) AS msg_count,
		       t.created_at, t.updated_at
		FROM knowledge_threads t`+where+`
		ORDER BY t.updated_at DESC, t.id DESC
		LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.KnowledgeThread{}
	for rows.Next() {
		var t domain.KnowledgeThread
		var pid sql.NullInt64
		var scopesJSON string
		if err := rows.Scan(&t.ID, &pid, &t.Title, &t.Agent, &scopesJSON, &t.MessageCount, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		if pid.Valid {
			v := pid.Int64
			t.ProjectID = &v
		}
		t.Scopes = unmarshalThreadScopes(scopesJSON)
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) CreateKnowledgeThread(projectID *int64, title, agent string, scopes domain.KnowledgeThreadScopes, now time.Time) (domain.KnowledgeThread, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "Nova conversa"
	}
	agent = normalizeThreadAgent(agent)
	res, err := s.DB.Exec(`
		INSERT INTO knowledge_threads (project_id, title, agent, scopes_json, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		projectID, title, agent, marshalThreadScopes(scopes), now.UTC(), now.UTC())
	if err != nil {
		return domain.KnowledgeThread{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return domain.KnowledgeThread{}, err
	}
	t, _, err := s.GetKnowledgeThread(id)
	return t, err
}

func (s *Store) GetKnowledgeThread(id int64) (domain.KnowledgeThread, []domain.KnowledgeThreadMessage, error) {
	var t domain.KnowledgeThread
	var pid sql.NullInt64
	var scopesJSON string
	err := s.DB.QueryRow(`
		SELECT t.id, t.project_id, t.title, t.agent, t.scopes_json,
		       (SELECT count(*) FROM knowledge_thread_messages m WHERE m.thread_id = t.id),
		       t.created_at, t.updated_at
		FROM knowledge_threads t
		WHERE t.id = ?`, id).
		Scan(&t.ID, &pid, &t.Title, &t.Agent, &scopesJSON, &t.MessageCount, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.KnowledgeThread{}, nil, ErrNotFound
	}
	if err != nil {
		return domain.KnowledgeThread{}, nil, err
	}
	if pid.Valid {
		v := pid.Int64
		t.ProjectID = &v
	}
	t.Scopes = unmarshalThreadScopes(scopesJSON)

	rows, err := s.DB.Query(`
		SELECT id, thread_id, role, content, citations_json, block_ids_json, agent, cost, status, error, created_at
		FROM knowledge_thread_messages
		WHERE thread_id = ?
		ORDER BY id ASC`, id)
	if err != nil {
		return domain.KnowledgeThread{}, nil, err
	}
	defer rows.Close()
	msgs := []domain.KnowledgeThreadMessage{}
	for rows.Next() {
		var m domain.KnowledgeThreadMessage
		var citsJSON, bidsJSON string
		if err := rows.Scan(&m.ID, &m.ThreadID, &m.Role, &m.Content, &citsJSON, &bidsJSON, &m.Agent, &m.Cost, &m.Status, &m.Error, &m.CreatedAt); err != nil {
			return domain.KnowledgeThread{}, nil, err
		}
		m.Citations = []domain.AskCitation{}
		m.BlockIDs = []int64{}
		_ = json.Unmarshal([]byte(citsJSON), &m.Citations)
		_ = json.Unmarshal([]byte(bidsJSON), &m.BlockIDs)
		msgs = append(msgs, m)
	}
	return t, msgs, rows.Err()
}

func (s *Store) UpdateKnowledgeThread(id int64, title *string, agent *string, scopes *domain.KnowledgeThreadScopes, now time.Time) (domain.KnowledgeThread, error) {
	t, _, err := s.GetKnowledgeThread(id)
	if err != nil {
		return domain.KnowledgeThread{}, err
	}
	if title != nil && strings.TrimSpace(*title) != "" {
		t.Title = strings.TrimSpace(*title)
	}
	if agent != nil {
		t.Agent = normalizeThreadAgent(*agent)
	}
	if scopes != nil {
		t.Scopes = *scopes
	}
	if _, err := s.DB.Exec(`
		UPDATE knowledge_threads SET title = ?, agent = ?, scopes_json = ?, updated_at = ?
		WHERE id = ?`,
		t.Title, t.Agent, marshalThreadScopes(t.Scopes), now.UTC(), id); err != nil {
		return domain.KnowledgeThread{}, err
	}
	updated, _, err := s.GetKnowledgeThread(id)
	return updated, err
}

func (s *Store) DeleteKnowledgeThread(id int64) error {
	res, err := s.DB.Exec(`DELETE FROM knowledge_threads WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) AddThreadMessage(msg domain.KnowledgeThreadMessage, now time.Time) (domain.KnowledgeThreadMessage, error) {
	cits := msg.Citations
	if cits == nil {
		cits = []domain.AskCitation{}
	}
	bids := msg.BlockIDs
	if bids == nil {
		bids = []int64{}
	}
	citsJSON, _ := json.Marshal(cits)
	bidsJSON, _ := json.Marshal(bids)
	status := msg.Status
	if status == "" {
		status = "pronta"
	}
	res, err := s.DB.Exec(`
		INSERT INTO knowledge_thread_messages
			(thread_id, role, content, citations_json, block_ids_json, agent, cost, status, error, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		msg.ThreadID, msg.Role, msg.Content, string(citsJSON), string(bidsJSON),
		msg.Agent, msg.Cost, status, msg.Error, now.UTC())
	if err != nil {
		return domain.KnowledgeThreadMessage{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return domain.KnowledgeThreadMessage{}, err
	}
	_, _ = s.DB.Exec(`UPDATE knowledge_threads SET updated_at = ? WHERE id = ?`, now.UTC(), msg.ThreadID)
	msg.ID = id
	msg.Citations = cits
	msg.BlockIDs = bids
	msg.Status = status
	msg.CreatedAt = now.UTC()
	return msg, nil
}
