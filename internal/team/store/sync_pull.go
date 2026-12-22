package store

import (
	"database/sql"
	"strings"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

// CardsForDevice lista os cards do servidor relevantes para o dispositivo e o
// membro dono dele:
//   - cards atribuídos ao membro e ativos (canceled_at IS NULL), e
//   - cards já sincronizados por este dispositivo (owner_device_id = dev.ID),
//     mesmo após reatribuição ou cancelamento, para o local receber atualizações.
//
// Se projectIDs não for vazio, filtra só os projetos pedidos (os projetos
// ligados na máquina do dev). Cards sem projeto (project_id IS NULL) nunca
// descem.
func (s *Store) CardsForDevice(dev Device, member Member, projectIDs []int64) ([]syncproto.RemoteCard, error) {
	where := []string{
		`c.project_id IS NOT NULL`,
		`((c.assignee_id = ? AND c.canceled_at IS NULL) OR c.owner_device_id = ?)`,
	}
	args := []any{member.ID, dev.ID}
	if len(projectIDs) > 0 {
		ph := make([]string, len(projectIDs))
		for i, pid := range projectIDs {
			ph[i] = "?"
			args = append(args, pid)
		}
		where = append(where, `c.project_id IN (`+strings.Join(ph, ",")+`)`)
	}

	rows, err := s.DB.Query(`SELECT c.id, c.key, c.project_id,
		c.title, c.title_at, c.goal, c.goal_at, c.done_when, c.done_when_at,
		c.col, c.server_move_from, c.type, c.priority, c.points,
		(SELECT p.key FROM cards p WHERE p.id = c.parent_id),
		c.assignee_id, COALESCE((SELECT m.name FROM members m WHERE m.id = c.assignee_id), ''),
		c.owner_device_id, c.local_card_id,
		(c.backlog_at IS NOT NULL AND c.story_id IS NULL),
		c.canceled_at
		FROM cards c WHERE `+strings.Join(where, " AND ")+` ORDER BY c.id`, args...)
	if err != nil {
		return nil, err
	}
	type rawRow struct {
		id   int64
		card syncproto.RemoteCard
	}
	var list []rawRow
	for rows.Next() {
		var r rawRow
		var col string
		var titleAt, goalAt, doneAt string
		var epicKey, canceledAt sql.NullString
		var points sql.NullFloat64
		var assigneeID, ownerDev, localCard sql.NullInt64
		var isItem int
		if err := rows.Scan(
			&r.id, &r.card.Key, &r.card.ProjectID,
			&r.card.Title.Value, &titleAt,
			&r.card.Goal.Value, &goalAt,
			&r.card.DoneWhen.Value, &doneAt,
			&col, &r.card.ServerMoveFrom, &r.card.Type, &r.card.Priority, &points,
			&epicKey, &assigneeID, &r.card.AssigneeName,
			&ownerDev, &localCard, &isItem, &canceledAt,
		); err != nil {
			rows.Close()
			return nil, err
		}
		r.card.Column = domain.Column(col)
		r.card.Title.At = parseTime(titleAt)
		r.card.Goal.At = parseTime(goalAt)
		r.card.DoneWhen.At = parseTime(doneAt)
		if points.Valid {
			v := points.Float64
			r.card.Points = &v
		}
		r.card.EpicKey = epicKey.String
		r.card.AssigneeID = ptrInt(assigneeID)
		r.card.OwnerDeviceID = ptrInt(ownerDev)
		r.card.LocalCardID = ptrInt(localCard)
		r.card.IsItem = isItem != 0
		r.card.CanceledAt = parseTimePtr(canceledAt)
		list = append(list, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	out := make([]syncproto.RemoteCard, 0, len(list))
	for _, r := range list {
		if r.card.ServerMoveFrom != "" {
			id, err := serverMoveID(s.DB, r.id)
			if err != nil {
				return nil, err
			}
			r.card.ServerMoveID = id
		}
		labels, err := s.cardLabels(r.id)
		if err != nil {
			return nil, err
		}
		crit, err := s.Criteria(r.id)
		if err != nil {
			return nil, err
		}
		rcrit := make([]syncproto.RemoteCriterion, 0, len(crit))
		for _, cr := range crit {
			rcrit = append(rcrit, syncproto.RemoteCriterion{
				Pos:       cr.Pos,
				Text:      cr.Text,
				CheckedAt: cr.CheckedAt,
			})
		}
		rqs, err := s.remoteQuestionsForCard(r.id, dev.ID)
		if err != nil {
			return nil, err
		}
		r.card.Labels = labels
		r.card.Criteria = rcrit
		r.card.Questions = rqs
		out = append(out, r.card)
	}
	return out, nil
}

func (s *Store) cardLabels(cardID int64) ([]string, error) {
	rows, err := s.DB.Query(`SELECT label FROM card_labels WHERE card_id = ? ORDER BY label`, cardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var l string
		if err := rows.Scan(&l); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Store) remoteQuestionsForCard(cardID, devID int64) ([]syncproto.RemoteQuestion, error) {
	rows, err := s.DB.Query(`SELECT id, device_id, local_id, text, addressed_to, asked_by_side, created_at, asked_at, answer, answered_at
		FROM questions WHERE card_id = ? ORDER BY id`, cardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []syncproto.RemoteQuestion{}
	for rows.Next() {
		var rq syncproto.RemoteQuestion
		var qDev, qLocal sql.NullInt64
		var created, asked, answered sql.NullString
		if err := rows.Scan(&rq.ServerID, &qDev, &qLocal, &rq.Text, &rq.AddressedTo, &rq.AskedBySide, &created, &asked, &rq.Answer, &answered); err != nil {
			return nil, err
		}
		if qDev.Valid && qDev.Int64 == devID && qLocal.Valid {
			v := qLocal.Int64
			rq.LocalID = &v
		}
		if asked.Valid && asked.String != "" {
			rq.AskedAt = parseTimePtr(asked)
		} else if created.Valid && created.String != "" {
			t := parseTime(created.String)
			rq.AskedAt = &t
		}
		rq.AnsweredAt = parseTimePtr(answered)
		out = append(out, rq)
	}
	return out, rows.Err()
}
