package store

import (
	"database/sql"
	"strings"
	"time"
)

// inboxRetention é quanto tempo uma linha lida fica na caixa de entrada.
const inboxRetention = 90 * 24 * time.Hour

// InboxItem é um aviso da caixa de entrada de um membro.
type InboxItem struct {
	ID        int64      `json:"id"`
	Seq       int64      `json:"seq"`
	MemberID  int64      `json:"member_id"`
	Kind      string     `json:"kind"`
	CardID    int64      `json:"card_id"`
	CardKey   string     `json:"card_key"`
	Title     string     `json:"title"`
	ActorID   *int64     `json:"actor_id"` // nil = o Cockpit local
	Ref       int64      `json:"ref"`      // id da pergunta ou da triagem; 0 = nenhum
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	ReadAt    *time.Time `json:"read_at"`
}

// NotifyIn descreve um aviso a gravar.
type NotifyIn struct {
	MemberID, CardID int64
	Kind, Title      string
	ActorID          *int64
	Ref              int64
	Group            bool // true: junta com a linha não lida do mesmo (membro, card, kind)
}

const inboxCols = `id, seq, member_id, kind, card_id, card_key, title, actor_id, COALESCE(ref, 0), created_at, updated_at, read_at`

func scanInbox(sc interface{ Scan(...any) error }) (InboxItem, error) {
	var it InboxItem
	var actor sql.NullInt64
	var created, updated string
	var read sql.NullString
	if err := sc.Scan(&it.ID, &it.Seq, &it.MemberID, &it.Kind, &it.CardID, &it.CardKey, &it.Title,
		&actor, &it.Ref, &created, &updated, &read); err != nil {
		return InboxItem{}, mapErr(err)
	}
	it.ActorID = ptrInt(actor)
	it.CreatedAt, it.UpdatedAt = parseTime(created), parseTime(updated)
	it.ReadAt = parseTimePtr(read)
	return it, nil
}

// nextInboxSeq reserva o próximo seq; nunca vem de MAX(seq), que reaproveitaria
// o valor de uma linha apagada.
func nextInboxSeq(tx querier) (int64, error) {
	var seq int64
	err := tx.QueryRow(`UPDATE inbox_counter SET seq = seq + 1 WHERE id = 1 RETURNING seq`).Scan(&seq)
	return seq, err
}

// notify grava o aviso, ou agrupa com o não lido do mesmo (membro, card, kind)
// quando in.Group. Apaga as lidas com mais de 90 dias. Roda na transação do
// evento que gerou o aviso.
func notify(tx querier, in NotifyIn, at time.Time) error {
	if _, err := tx.Exec(`DELETE FROM inbox WHERE read_at IS NOT NULL AND read_at < ?`, fmtTime(at.Add(-inboxRetention))); err != nil {
		return err
	}
	seq, err := nextInboxSeq(tx)
	if err != nil {
		return err
	}
	if in.Group {
		res, err := tx.Exec(`UPDATE inbox SET title = ?, updated_at = ?, seq = ?
 WHERE id = (SELECT id FROM inbox WHERE member_id = ? AND card_id = ? AND kind = ? AND read_at IS NULL ORDER BY id DESC LIMIT 1)`,
			in.Title, fmtTime(at), seq, in.MemberID, in.CardID, in.Kind)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			return nil
		}
	}
	var key string
	if err := tx.QueryRow(`SELECT key FROM cards WHERE id = ?`, in.CardID).Scan(&key); err != nil {
		return mapErr(err)
	}
	var ref any
	if in.Ref != 0 {
		ref = in.Ref
	}
	_, err = tx.Exec(`INSERT INTO inbox(seq, member_id, kind, card_id, card_key, title, actor_id, ref, created_at, updated_at)
 VALUES (?,?,?,?,?,?,?,?,?,?)`,
		seq, in.MemberID, in.Kind, in.CardID, key, in.Title, in.ActorID, ref, fmtTime(at), fmtTime(at))
	return mapErr(err)
}

// InboxList devolve os avisos do membro, mais novos primeiro, e o total de não lidos.
func (s *Store) InboxList(memberID int64, limit int) ([]InboxItem, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.DB.Query(`SELECT `+inboxCols+` FROM inbox WHERE member_id = ? ORDER BY updated_at DESC, id DESC LIMIT ?`, memberID, limit)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []InboxItem{}
	for rows.Next() {
		it, err := scanInbox(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, it)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var unread int
	err = s.DB.QueryRow(`SELECT COUNT(*) FROM inbox WHERE member_id = ? AND read_at IS NULL`, memberID).Scan(&unread)
	return out, unread, err
}

// InboxAfter devolve, em ordem de seq, as linhas do membro com seq > afterSeq
// (novas, agrupadas ou lidas depois), sem os kinds excluídos.
func (s *Store) InboxAfter(memberID, afterSeq int64, excludeKinds ...string) ([]InboxItem, error) {
	q := `SELECT ` + inboxCols + ` FROM inbox WHERE member_id = ? AND seq > ?`
	args := []any{memberID, afterSeq}
	if len(excludeKinds) > 0 {
		q += ` AND kind NOT IN (?` + strings.Repeat(`,?`, len(excludeKinds)-1) + `)`
		for _, k := range excludeKinds {
			args = append(args, k)
		}
	}
	rows, err := s.DB.Query(q+` ORDER BY seq`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []InboxItem{}
	for rows.Next() {
		it, err := scanInbox(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// markInboxRead marca as linhas como lidas, cada uma com um seq novo.
func markInboxRead(tx querier, ids []int64, at time.Time) error {
	for _, id := range ids {
		seq, err := nextInboxSeq(tx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE inbox SET read_at = ?, seq = ? WHERE id = ?`, fmtTime(at), seq, id); err != nil {
			return err
		}
	}
	return nil
}

func unreadIDs(tx querier, query string, args ...any) ([]int64, error) {
	rows, err := tx.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// InboxMarkRead marca um aviso do membro como lido. Aviso de outro membro ou
// inexistente → ErrNotFound; já lido → sem erro e sem novo seq.
func (s *Store) InboxMarkRead(memberID, id int64, at time.Time) error {
	return s.tx(func(tx *sql.Tx) error {
		var read sql.NullString
		if err := tx.QueryRow(`SELECT read_at FROM inbox WHERE id = ? AND member_id = ?`, id, memberID).Scan(&read); err != nil {
			return mapErr(err)
		}
		if read.Valid {
			return nil
		}
		return markInboxRead(tx, []int64{id}, at)
	})
}

// InboxMarkAllRead marca todos os avisos não lidos do membro como lidos.
func (s *Store) InboxMarkAllRead(memberID int64, at time.Time) error {
	return s.tx(func(tx *sql.Tx) error {
		ids, err := unreadIDs(tx, `SELECT id FROM inbox WHERE member_id = ? AND read_at IS NULL ORDER BY id`, memberID)
		if err != nil {
			return err
		}
		return markInboxRead(tx, ids, at)
	})
}

// InboxMarkReadByRef marca como lidos os avisos não lidos do membro, dos kinds
// dados, com esse ref (ex.: ler a triagem marca a linha da caixa de entrada).
func (s *Store) InboxMarkReadByRef(tx querier, memberID int64, kinds []string, ref int64, at time.Time) error {
	if len(kinds) == 0 {
		return nil
	}
	args := []any{memberID, ref}
	for _, k := range kinds {
		args = append(args, k)
	}
	ids, err := unreadIDs(tx, `SELECT id FROM inbox WHERE member_id = ? AND ref = ? AND read_at IS NULL AND kind IN (?`+
		strings.Repeat(`,?`, len(kinds)-1)+`) ORDER BY id`, args...)
	if err != nil {
		return err
	}
	return markInboxRead(tx, ids, at)
}
