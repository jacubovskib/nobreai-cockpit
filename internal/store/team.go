package store

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

// TeamLink liga um projeto local a um projeto do servidor do time.
type TeamLink struct {
	ProjectID       int64     `json:"project_id"`
	TeamProjectID   int64     `json:"team_project_id"`
	TeamProjectName string    `json:"team_project_name"`
	RepoURL         string    `json:"repo_url"`
	LinkedAt        time.Time `json:"linked_at"`
}

// TeamCardState é o que se sabe do card no servidor do time: a chave dele e o
// que foi enviado por último.
type TeamCardState struct {
	CardID       int64
	TeamKey      string
	SentTitle    *string
	SentGoal     *string
	SentDoneWhen *string
	PushedAt     *time.Time
	Error        string
}

// OutboxItem é um card sujo à espera de envio; Rev sobe a cada escrita.
type OutboxItem struct {
	CardID   int64
	Rev      int64
	Attempts int
}

// LinkTeamProject grava a ligação do projeto (a do pai vale para os filhos).
// Com uploadOpen, os cards fora de concluido entram na fila; sem ele, os
// cards que já existem ficam fora da sincronização. Devolve quantos entraram
// na fila agora.
func (s *Store) LinkTeamProject(l TeamLink, uploadOpen bool) (int, error) {
	if l.LinkedAt.IsZero() {
		l.LinkedAt = time.Now()
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO team_links(project_id, team_project_id, team_project_name, repo_url, linked_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(project_id) DO UPDATE SET team_project_id=excluded.team_project_id,
		team_project_name=excluded.team_project_name, repo_url=excluded.repo_url, linked_at=excluded.linked_at`,
		l.ProjectID, l.TeamProjectID, l.TeamProjectName, l.RepoURL, fmtTime(l.LinkedAt)); err != nil {
		return 0, err
	}
	queued := 0
	if uploadOpen {
		const open = `SELECT c.id FROM cards c JOIN projects p ON p.id = c.project_id
			WHERE (p.id = ? OR p.parent_id = ?) AND c.col <> ?`
		if _, err := tx.Exec(`INSERT OR IGNORE INTO team_cards(card_id) `+open, l.ProjectID, l.ProjectID, string(domain.Concluido)); err != nil {
			return 0, err
		}
		res, err := tx.Exec(`INSERT OR IGNORE INTO team_outbox(card_id) `+open, l.ProjectID, l.ProjectID, string(domain.Concluido))
		if err != nil {
			return 0, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return 0, err
		}
		queued = int(n)
	}
	return queued, tx.Commit()
}

// UnlinkTeamProject apaga o link e a fila dos cards do projeto e dos filhos;
// team_cards fica (a chave do time continua visível). Sem link, as escritas
// deixam de entrar na fila.
func (s *Store) UnlinkTeamProject(projectID int64) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM team_outbox WHERE card_id IN
		(SELECT c.id FROM cards c JOIN projects p ON p.id = c.project_id WHERE p.id = ? OR p.parent_id = ?)`,
		projectID, projectID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM team_links WHERE project_id = ?`, projectID); err != nil {
		return err
	}
	return tx.Commit()
}

func scanTeamLink(sc interface{ Scan(...any) error }) (TeamLink, error) {
	var l TeamLink
	var at string
	err := sc.Scan(&l.ProjectID, &l.TeamProjectID, &l.TeamProjectName, &l.RepoURL, &at)
	if err != nil {
		return l, err
	}
	l.LinkedAt, err = time.Parse(time.RFC3339Nano, at)
	return l, err
}

const teamLinkCols = `project_id, team_project_id, team_project_name, repo_url, linked_at`

// TeamLinks lista as ligações, por projeto.
func (s *Store) TeamLinks() ([]TeamLink, error) {
	rows, err := s.DB.Query(`SELECT ` + teamLinkCols + ` FROM team_links ORDER BY project_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TeamLink
	for rows.Next() {
		l, err := scanTeamLink(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// TeamLinkFor devolve a ligação do projeto ou, na falta, a do pai; nil se não ligado.
func (s *Store) TeamLinkFor(projectID int64) (*TeamLink, error) {
	l, err := scanTeamLink(s.DB.QueryRow(`SELECT `+teamLinkCols+` FROM team_links
		WHERE project_id = ? OR project_id = (SELECT parent_id FROM projects WHERE id = ?)
		ORDER BY project_id = ? DESC LIMIT 1`, projectID, projectID, projectID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &l, nil
}

// OpenCardsCount conta os cards do projeto e dos filhos fora de concluido.
func (s *Store) OpenCardsCount(projectID int64) (int, error) {
	var n int
	err := s.DB.QueryRow(`SELECT count(*) FROM cards c JOIN projects p ON p.id = c.project_id
		WHERE (p.id = ? OR p.parent_id = ?) AND c.col <> ?`, projectID, projectID, string(domain.Concluido)).Scan(&n)
	return n, err
}

// DueOutbox lista os cards prontos para envio: a espera do erro anterior já
// passou e o último envio do card foi há pelo menos minGap.
func (s *Store) DueOutbox(now time.Time, minGap time.Duration, limit int) ([]OutboxItem, error) {
	rows, err := s.DB.Query(`SELECT o.card_id, o.rev, o.attempts FROM team_outbox o
		LEFT JOIN team_cards tc ON tc.card_id = o.card_id
		WHERE o.next_try_ms <= ? AND (tc.pushed_at IS NULL OR tc.pushed_at <= ?)
		ORDER BY o.next_try_ms, o.card_id LIMIT ?`,
		now.UnixMilli(), now.Add(-minGap).UnixMilli(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OutboxItem
	for rows.Next() {
		var it OutboxItem
		if err := rows.Scan(&it.CardID, &it.Rev, &it.Attempts); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// TeamCard devolve o estado do card no servidor do time; ErrNotFound se o card
// nunca entrou na sincronização.
func (s *Store) TeamCard(cardID int64) (TeamCardState, error) {
	st := TeamCardState{CardID: cardID}
	var at sql.NullInt64
	err := s.DB.QueryRow(`SELECT team_key, sent_title, sent_goal, sent_done_when, pushed_at, error
		FROM team_cards WHERE card_id = ?`, cardID).
		Scan(&st.TeamKey, &st.SentTitle, &st.SentGoal, &st.SentDoneWhen, &at, &st.Error)
	if errors.Is(err, sql.ErrNoRows) {
		return st, ErrNotFound
	}
	if err != nil {
		return st, err
	}
	if at.Valid {
		t := time.UnixMilli(at.Int64)
		st.PushedAt = &t
	}
	return st, nil
}

// MarkPushed grava a chave do time e o que foi enviado. A fila só é apagada se
// o rev ainda é o enviado: escrita durante o envio mantém o card na fila.
func (s *Store) MarkPushed(cardID, rev int64, teamKey string, sent TeamCardState, at time.Time) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO team_cards(card_id, team_key, sent_title, sent_goal, sent_done_when, pushed_at, error)
		VALUES (?, ?, ?, ?, ?, ?, '')
		ON CONFLICT(card_id) DO UPDATE SET team_key=excluded.team_key, sent_title=excluded.sent_title,
		sent_goal=excluded.sent_goal, sent_done_when=excluded.sent_done_when, pushed_at=excluded.pushed_at, error=''`,
		cardID, teamKey, sent.SentTitle, sent.SentGoal, sent.SentDoneWhen, at.UnixMilli()); err != nil {
		return err
	}
	res, err := tx.Exec(`DELETE FROM team_outbox WHERE card_id = ? AND rev = ?`, cardID, rev)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// Mudou durante o envio: continua na fila, sem herdar a falha anterior.
		if _, err := tx.Exec(`UPDATE team_outbox SET attempts = 0, next_try_ms = 0, last_error = '' WHERE card_id = ?`, cardID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// MarkPushFailed registra a falha e a próxima tentativa do card.
func (s *Store) MarkPushFailed(cardID int64, attempts int, nextTry time.Time, msg string) error {
	_, err := s.DB.Exec(`UPDATE team_outbox SET attempts = ?, next_try_ms = ?, last_error = ? WHERE card_id = ?`,
		attempts, nextTry.UnixMilli(), msg, cardID)
	return err
}

// DropFromOutbox tira o card da fila por recusa definitiva (4xx) e grava o motivo.
func (s *Store) DropFromOutbox(cardID int64, msg string) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM team_outbox WHERE card_id = ?`, cardID); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE team_cards SET error = ? WHERE card_id = ?`, msg, cardID); err != nil {
		return err
	}
	return tx.Commit()
}

// OutboxStats conta os cards na fila e, entre eles, os que já falharam.
func (s *Store) OutboxStats() (pending, failing int, err error) {
	err = s.DB.QueryRow(`SELECT count(*), COALESCE(SUM(attempts > 0), 0) FROM team_outbox`).Scan(&pending, &failing)
	return
}

// TeamKeys devolve card_id → chave do time dos cards que já têm uma.
func (s *Store) TeamKeys() (map[int64]string, error) {
	rows, err := s.DB.Query(`SELECT card_id, team_key FROM team_cards WHERE team_key <> ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var k string
		if err := rows.Scan(&id, &k); err != nil {
			return nil, err
		}
		out[id] = k
	}
	return out, rows.Err()
}

// ResolveCardKey aceita a chave local (NAC-n) ou a do time (PRD-n), sem
// diferença de maiúsculas, e devolve a chave local; ErrNotFound se não existe.
func (s *Store) ResolveCardKey(key string) (string, error) {
	key = strings.ToUpper(strings.TrimSpace(key))
	var local string
	err := s.DB.QueryRow(`SELECT c.key FROM cards c WHERE c.key = ?
		UNION ALL SELECT c.key FROM team_cards tc JOIN cards c ON c.id = tc.card_id WHERE tc.team_key = ? AND tc.team_key <> ''
		LIMIT 1`, key, key).Scan(&local)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return local, err
}
