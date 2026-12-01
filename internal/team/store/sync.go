package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

// originSync é a origem das escritas feitas pela sincronização de um dispositivo.
const originSync = "sync"

func validColumn(c domain.Column) bool {
	for _, v := range domain.Columns {
		if v == c {
			return true
		}
	}
	return false
}

// ApplySnapshot aplica o retrato de um card do dispositivo, tudo numa
// transação. O par (dispositivo, localID) identifica o card: o primeiro envio
// cria com a chave do time; os seguintes atualizam.
//   - título, objetivo e critério de pronto: só valem se `At` for depois da
//     data atual do campo (o último a escrever vence);
//   - coluna: o servidor só mantém a dele (aprovar ou devolver) enquanto o
//     retrato ainda traz a coluna de onde ele moveu;
//   - campos do dev e `live`: o retrato manda;
//   - perguntas: entram uma vez (por id local); a resposta local só preenche
//     uma pergunta ainda sem resposta.
func (s *Store) ApplySnapshot(dev Device, member Member, localID int64, snap syncproto.Snapshot, at time.Time) (Card, error) {
	if !validColumn(snap.Column) {
		return Card{}, fmt.Errorf("%w: coluna inválida", ErrInvalid)
	}
	titulo, objetivo, criterio := fieldValue(snap.Title), fieldValue(snap.Goal), fieldValue(snap.DoneWhen)
	if err := checkCardText(titulo, objetivo, criterio); err != nil {
		return Card{}, err
	}
	if titulo != nil && strings.TrimSpace(*titulo) == "" {
		return Card{}, fmt.Errorf("%w: o título não pode ser vazio", ErrInvalid)
	}
	if err := checkDev(&snap.Dev); err != nil {
		return Card{}, err
	}
	if err := checkList("perguntas", len(snap.Questions)); err != nil {
		return Card{}, err
	}
	for _, q := range snap.Questions {
		if q.LocalID <= 0 {
			return Card{}, fmt.Errorf("%w: pergunta sem id local", ErrInvalid)
		}
		if strings.TrimSpace(q.Text) == "" {
			return Card{}, fmt.Errorf("%w: a pergunta não pode ser vazia", ErrInvalid)
		}
		if err := checkMax("pergunta", q.Text, MaxQuestion); err != nil {
			return Card{}, err
		}
		if err := checkMax("resposta", q.Answer, MaxQuestion); err != nil {
			return Card{}, err
		}
	}
	snap.Dev.Decisions = orEmpty(snap.Dev.Decisions)
	snap.Dev.Files = orEmpty(snap.Dev.Files)
	snap.Dev.Todos = orEmpty(snap.Dev.Todos)
	snap.Dev.Sessions = orEmpty(snap.Dev.Sessions)
	devJSON, err := json.Marshal(snap.Dev)
	if err != nil {
		return Card{}, err
	}

	var out Card
	err = s.tx(func(tx *sql.Tx) error {
		cur, err := scanCard(tx.QueryRow(`SELECT `+cardCols+` FROM cards WHERE owner_device_id = ? AND local_card_id = ?`,
			dev.ID, localID))
		found := err == nil
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		if !found {
			cur, err = createFromSnapshot(tx, dev, member, localID, snap, at)
			if err != nil {
				return err
			}
		} else if err := updateProduct(tx, cur, member, snap, at); err != nil {
			return err
		}
		// Coluna (card novo já nasce na coluna do retrato).
		if found {
			var moveFrom string
			if err := tx.QueryRow(`SELECT server_move_from FROM cards WHERE id = ?`, cur.ID).Scan(&moveFrom); err != nil {
				return err
			}
			if moveFrom != "" && string(snap.Column) == moveFrom {
				// O local ainda não sabe do movimento do servidor.
			} else {
				if snap.Column != cur.Column {
					if _, err := tx.Exec(`UPDATE cards SET col = ? WHERE id = ?`, string(snap.Column), cur.ID); err != nil {
						return err
					}
					if _, err := addChange(tx, cur.ID, member.ID, "column", string(cur.Column), string(snap.Column), originSync, at); err != nil {
						return err
					}
				}
				if _, err := tx.Exec(`UPDATE cards SET server_move_from = '' WHERE id = ?`, cur.ID); err != nil {
					return err
				}
			}
		}
		live := 0
		if snap.Live {
			live = 1
		}
		if _, err := tx.Exec(`UPDATE cards SET dev_json = ?, live = ?, synced_at = ?, sync_stopped_at = NULL WHERE id = ?`,
			string(devJSON), live, fmtTime(at), cur.ID); err != nil {
			return err
		}
		for _, q := range snap.Questions {
			if err := upsertDeviceQuestion(tx, dev, member, cur.ID, q, at); err != nil {
				return err
			}
		}
		out, err = cardByKey(tx, cur.Key)
		return err
	})
	if err != nil {
		return Card{}, err
	}
	return out, nil
}

func fieldValue(f *syncproto.ProductField) *string {
	if f == nil {
		return nil
	}
	return &f.Value
}

func orEmpty[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}

// createFromSnapshot cria o card no servidor com a chave do contador do time
// (o mesmo caminho de CreateCard).
func createFromSnapshot(tx *sql.Tx, dev Device, member Member, localID int64, snap syncproto.Snapshot, at time.Time) (Card, error) {
	if snap.Title == nil || strings.TrimSpace(snap.Title.Value) == "" {
		return Card{}, fmt.Errorf("%w: o primeiro envio precisa do título", ErrInvalid)
	}
	var n int64
	if err := tx.QueryRow(`UPDATE key_counter SET n = n + 1 WHERE id = 1 RETURNING n`).Scan(&n); err != nil {
		return Card{}, err
	}
	var prefix string
	if err := tx.QueryRow(`SELECT key_prefix FROM settings WHERE id = 1`).Scan(&prefix); err != nil {
		return Card{}, err
	}
	key := fmt.Sprintf("%s-%d", prefix, n)
	ts := fmtTime(at)
	// Campo ausente no primeiro envio nasce vazio, datado do envio.
	val := func(f *syncproto.ProductField) (string, string) {
		if f == nil {
			return "", ts
		}
		return f.Value, fmtTime(f.At)
	}
	title, titleAt := val(snap.Title)
	goal, goalAt := val(snap.Goal)
	done, doneAt := val(snap.DoneWhen)
	_, err := tx.Exec(`INSERT INTO cards(key, project_id,
 title, title_at, title_by, title_origin, goal, goal_at, goal_by, goal_origin,
 done_when, done_when_at, done_when_by, done_when_origin,
 col, created_by, created_origin, created_at, owner_device_id, local_card_id)
 VALUES (?,?, ?,?,?,?, ?,?,?,?, ?,?,?,?, ?,?,?,?,?,?)`,
		key, snap.ProjectID,
		title, titleAt, member.ID, originSync, goal, goalAt, member.ID, originSync, done, doneAt, member.ID, originSync,
		string(snap.Column), member.ID, originSync, ts, dev.ID, localID)
	if err != nil {
		return Card{}, mapErr(err)
	}
	return cardByKey(tx, key)
}

// updateProduct aplica os campos de produto do retrato mais novos que os atuais.
func updateProduct(tx *sql.Tx, cur Card, member Member, snap syncproto.Snapshot, at time.Time) error {
	for _, f := range []struct {
		name string
		cur  Field
		val  *syncproto.ProductField
	}{
		{"title", cur.Title, snap.Title},
		{"goal", cur.Goal, snap.Goal},
		{"done_when", cur.DoneWhen, snap.DoneWhen},
	} {
		if f.val == nil || !f.val.At.After(f.cur.UpdatedAt) || f.val.Value == f.cur.Value {
			continue
		}
		// f.name vem da lista fixa acima, nunca de entrada externa.
		if _, err := tx.Exec(fmt.Sprintf(`UPDATE cards SET %[1]s = ?, %[1]s_at = ?, %[1]s_by = ?, %[1]s_origin = ? WHERE id = ?`, f.name),
			f.val.Value, fmtTime(f.val.At), member.ID, originSync, cur.ID); err != nil {
			return err
		}
		if _, err := addChange(tx, cur.ID, member.ID, f.name, f.cur.Value, f.val.Value, originSync, at); err != nil {
			return err
		}
	}
	return nil
}

// upsertDeviceQuestion grava a pergunta do dev uma única vez (por id local) e
// preenche a resposta só se a pergunta ainda não tem uma.
func upsertDeviceQuestion(tx *sql.Tx, dev Device, member Member, cardID int64, q syncproto.Question, at time.Time) error {
	var id, qCard int64
	var answered sql.NullString
	err := tx.QueryRow(`SELECT id, card_id, answered_at FROM questions WHERE device_id = ? AND local_id = ?`, dev.ID, q.LocalID).
		Scan(&id, &qCard, &answered)
	ts := fmtTime(at)
	switch {
	case err == sql.ErrNoRows:
		var ansBy, ansAt any
		origin := ""
		if q.Answer != "" {
			ansBy, ansAt, origin = member.ID, ts, "agent"
		}
		_, err := tx.Exec(`INSERT INTO questions(card_id, author_id, text, origin, asked_by_side, addressed_to, created_at,
 answer, answered_by, answered_at, answer_origin, device_id, local_id)
 VALUES (?,?,?,?,?,?,?, ?,?,?,?, ?,?)`,
			cardID, member.ID, strings.TrimSpace(q.Text), "agent", "dev", "dev", ts,
			q.Answer, ansBy, ansAt, origin, dev.ID, q.LocalID)
		return mapErr(err)
	case err != nil:
		return err
	case qCard != cardID:
		return fmt.Errorf("%w: pergunta %d pertence a outro card", ErrInvalid, q.LocalID)
	}
	if q.Answer != "" && !answered.Valid {
		_, err := tx.Exec(`UPDATE questions SET answer = ?, answered_by = ?, answered_at = ?, answer_origin = 'agent' WHERE id = ?`,
			q.Answer, member.ID, ts, id)
		return err
	}
	return nil
}

// StopSync marca como desligados os cards do dispositivo no projeto. O card
// volta a sincronizar no próximo retrato.
func (s *Store) StopSync(deviceID, projectID int64, at time.Time) error {
	_, err := s.DB.Exec(`UPDATE cards SET sync_stopped_at = ? WHERE owner_device_id = ? AND project_id = ?`,
		fmtTime(at), deviceID, projectID)
	return err
}
