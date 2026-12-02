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
// cria com a chave do time; os seguintes atualizam. Par desconhecido com
// TeamKey: o dispositivo assume o card se o dono atual é um dispositivo
// revogado do mesmo membro (login de novo); senão ErrConflict, sem duplicar.
//   - título, objetivo e critério de pronto: só valem se `At` for depois da
//     data atual do campo (o último a escrever vence); `At` no futuro vale `at`;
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
	snap.Title, snap.Goal, snap.DoneWhen = notAfter(snap.Title, at), notAfter(snap.Goal, at), notAfter(snap.DoneWhen, at)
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
		if found && cur.SyncStoppedAt != nil && mexidoPeloPM(cur, member) {
			// Desligou e religou: se o PM reatribuiu ou cancelou no intervalo,
			// o envio não religa o card.
			return fmt.Errorf("%w: %s", ErrConflict, msgMexido(cur.Key))
		}
		if !found && snap.TeamKey != "" {
			if cur, err = adoptCard(tx, dev, member, localID, snap.TeamKey); err != nil {
				return err
			}
			found = true
		}
		if !found {
			cur, err = createFromSnapshot(tx, dev, member, localID, snap, at)
			if err != nil {
				return err
			}
		} else if err := updateProduct(tx, cur, member, snap, at); err != nil {
			return err
		}
		// Os scans acima não leem as labels: recarrega o card antes de comparar.
		if cur, err = cardByKey(tx, cur.Key); err != nil {
			return err
		}
		if err := applyProductClass(tx, cur, dev, member, snap, at); err != nil {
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

// notAfter devolve uma cópia do campo com a data limitada a at: um relógio
// adiantado no dispositivo não pode vencer toda edição futura.
func notAfter(f *syncproto.ProductField, at time.Time) *syncproto.ProductField {
	if f == nil {
		return nil
	}
	c := *f
	if c.At.After(at) {
		c.At = at
	}
	return &c
}

func msgMexido(key string) string {
	return "o card " + key + " foi reatribuído ou cancelado no servidor do time"
}

// mexidoPeloPM diz se o card foi cancelado ou passou a outro responsável
// (sem responsável não conta como reatribuído).
func mexidoPeloPM(c Card, member Member) bool {
	return c.CanceledAt != nil || (c.AssigneeID != nil && *c.AssigneeID != member.ID)
}

// adoptCard passa para o dispositivo o card de chave key, desde que o dono
// atual seja um dispositivo revogado do mesmo membro. As perguntas do card
// vindas do dispositivo antigo passam junto (o id local delas não muda).
func adoptCard(tx *sql.Tx, dev Device, member Member, localID int64, key string) (Card, error) {
	var id int64
	var owner, ownerMember, assignee sql.NullInt64
	var revoked, canceled sql.NullString
	err := tx.QueryRow(`SELECT c.id, c.owner_device_id, d.member_id, d.revoked_at, c.assignee_id, c.canceled_at
 FROM cards c LEFT JOIN devices d ON d.id = c.owner_device_id WHERE c.key = ?`, key).
		Scan(&id, &owner, &ownerMember, &revoked, &assignee, &canceled)
	if errors.Is(err, sql.ErrNoRows) {
		return Card{}, fmt.Errorf("%w: o card %s não existe no servidor do time", ErrConflict, key)
	}
	if err != nil {
		return Card{}, err
	}
	if !owner.Valid || ownerMember.Int64 != member.ID || !revoked.Valid {
		return Card{}, fmt.Errorf("%w: o card %s pertence a outro dispositivo", ErrConflict, key)
	}
	// O PM reatribuiu ou cancelou: adotar religaria um card que não é mais do dono.
	var cur Card
	if canceled.Valid {
		cur.CanceledAt = &time.Time{}
	}
	if assignee.Valid {
		cur.AssigneeID = &assignee.Int64
	}
	if mexidoPeloPM(cur, member) {
		return Card{}, fmt.Errorf("%w: %s", ErrConflict, msgMexido(key))
	}
	if _, err := tx.Exec(`UPDATE cards SET owner_device_id = ?, local_card_id = ? WHERE id = ?`, dev.ID, localID, id); err != nil {
		return Card{}, mapErr(err)
	}
	if _, err := tx.Exec(`UPDATE questions SET device_id = ? WHERE card_id = ? AND device_id = ?`, dev.ID, id, owner.Int64); err != nil {
		return Card{}, mapErr(err)
	}
	return scanCard(tx.QueryRow(`SELECT `+cardCols+` FROM cards WHERE id = ?`, id))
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
// (o mesmo caminho de CreateCard). O dev dono do dispositivo nasce como
// responsável, para o PM poder reatribuir depois.
func createFromSnapshot(tx *sql.Tx, dev Device, member Member, localID int64, snap syncproto.Snapshot, at time.Time) (Card, error) {
	if snap.Title == nil || strings.TrimSpace(snap.Title.Value) == "" {
		return Card{}, fmt.Errorf("%w: o primeiro envio precisa do título", ErrInvalid)
	}
	key, err := allocKey(tx)
	if err != nil {
		return Card{}, err
	}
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
	_, err = tx.Exec(`INSERT INTO cards(key, project_id,
 title, title_at, title_by, title_origin, goal, goal_at, goal_by, goal_origin,
 done_when, done_when_at, done_when_by, done_when_origin,
 assignee_id, assigned_by, assigned_at,
 col, created_by, created_origin, created_at, owner_device_id, local_card_id)
 VALUES (?,?, ?,?,?,?, ?,?,?,?, ?,?,?,?, ?,?,?, ?,?,?,?,?,?)`,
		key, snap.ProjectID,
		title, titleAt, member.ID, originSync, goal, goalAt, member.ID, originSync, done, doneAt, member.ID, originSync,
		member.ID, member.ID, ts,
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

// applyProductClass aplica tipo, épico, prioridade, pontos e labels do retrato.
// O retrato é o dono desses campos: não passa pela regra de dono da web. Campo
// ausente não muda nada, valor inválido mantém o atual e valor igual não grava.
// cur precisa vir de cardByKey (com as labels).
func applyProductClass(tx *sql.Tx, cur Card, dev Device, member Member, snap syncproto.Snapshot, at time.Time) error {
	add := func(field, old, new string) error {
		_, err := addChange(tx, cur.ID, member.ID, field, old, new, originSync, at)
		return err
	}
	typ := cur.Type
	filhas := 0
	if snap.Type != nil && cur.Type == string(domain.TypeEpico) {
		if err := tx.QueryRow(`SELECT COUNT(*) FROM cards WHERE parent_id = ? AND canceled_at IS NULL`, cur.ID).Scan(&filhas); err != nil {
			return err
		}
	}
	// Épico com filhas vivas não vira outro tipo.
	if snap.Type != nil && *snap.Type != cur.Type && domain.ValidType(domain.CardType(*snap.Type)) && filhas == 0 {
		typ = *snap.Type
		if _, err := tx.Exec(`UPDATE cards SET type = ? WHERE id = ?`, typ, cur.ID); err != nil {
			return err
		}
		if err := add("type", cur.Type, typ); err != nil {
			return err
		}
	}
	if snap.Priority != nil && *snap.Priority != cur.Priority && domain.ValidPriority(domain.Priority(*snap.Priority)) {
		if _, err := tx.Exec(`UPDATE cards SET priority = ? WHERE id = ?`, *snap.Priority, cur.ID); err != nil {
			return err
		}
		if err := add("priority", cur.Priority, *snap.Priority); err != nil {
			return err
		}
	}
	if p := snap.Points; p.Set && !samePoints(p.Value, cur.Points) && cleanPoints(p.Value) == nil {
		if _, err := tx.Exec(`UPDATE cards SET points = ? WHERE id = ?`, p.Value, cur.ID); err != nil {
			return err
		}
		if err := add("points", pointsStr(cur.Points), pointsStr(p.Value)); err != nil {
			return err
		}
	}
	if snap.Labels != nil {
		if labels, err := cleanLabels(*snap.Labels); err == nil && strings.Join(labels, ",") != strings.Join(cur.Labels, ",") {
			if err := setLabelsTx(tx, cur.ID, labels); err != nil {
				return err
			}
			if err := add("labels", strings.Join(cur.Labels, ","), strings.Join(labels, ",")); err != nil {
				return err
			}
		}
	}
	// Épico: um card épico não tem pai; os demais só entram em épico vivo do
	// mesmo dispositivo (senão ficam sem épico, nunca com erro).
	var parent *int64
	switch {
	case typ == string(domain.TypeEpico):
	case snap.EpicKey == nil:
		parent = cur.ParentID
	case *snap.EpicKey != "":
		var id int64
		err := tx.QueryRow(`SELECT id FROM cards WHERE key = ? AND type = 'epico' AND canceled_at IS NULL AND owner_device_id = ? AND id <> ?`,
			*snap.EpicKey, dev.ID, cur.ID).Scan(&id)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if err == nil {
			parent = &id
		}
	}
	if snap.EpicKey == nil && typ != string(domain.TypeEpico) || idStr(parent) == idStr(cur.ParentID) {
		return nil
	}
	if _, err := tx.Exec(`UPDATE cards SET parent_id = ? WHERE id = ?`, parent, cur.ID); err != nil {
		return err
	}
	newKey, err := keyOf(tx, parent)
	if err != nil {
		return err
	}
	if err := add("parent_id", cur.ParentKey, newKey); err != nil {
		return err
	}
	return recalcEpicTx(tx, cur.ParentID, member.ID, originSync, at)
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

// StopSync marca como desligados (e não mais ao vivo) os cards do dispositivo
// no projeto. O card volta a sincronizar no próximo retrato.
func (s *Store) StopSync(deviceID, projectID int64, at time.Time) error {
	_, err := s.DB.Exec(`UPDATE cards SET sync_stopped_at = ?, live = 0 WHERE owner_device_id = ? AND project_id = ?`,
		fmtTime(at), deviceID, projectID)
	return err
}

// stopDeviceCards para a sincronização dos cards dos dispositivos que casam
// com where (revogados agora): sem dono ativo, o card deixa de travar a web.
// Já parado mantém a data.
func stopDeviceCards(tx *sql.Tx, where string, at time.Time, args ...any) error {
	_, err := tx.Exec(`UPDATE cards SET sync_stopped_at = COALESCE(sync_stopped_at, ?), live = 0
 WHERE owner_device_id IN (SELECT id FROM devices WHERE `+where+`)`, append([]any{fmtTime(at)}, args...)...)
	return err
}
