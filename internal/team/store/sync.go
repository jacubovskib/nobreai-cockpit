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
//   - campos do dev, `live` e a chave local: o retrato manda;
//   - num item (avulso trazido para o backlog), tipo, épico, prioridade,
//     pontos, labels e o pronto quando são de produto: o retrato não muda;
//   - atividade: mudança de coluna, do total do plano e do onde parei entra no
//     histórico com a hora local, limitada à hora de chegada (clampAt);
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
		// Campos do dev antes deste retrato (card novo: sem plano e sem onde parei).
		prevDev := cur.Dev.Dev
		// Os scans acima não leem as labels: recarrega o card antes de comparar.
		if cur, err = cardByKey(tx, cur.Key); err != nil {
			return err
		}
		if err := applyProductClass(tx, cur, member, snap, !found, at); err != nil {
			return err
		}
		// Coluna (card novo já nasce na coluna do retrato).
		if found {
			var moveFrom string
			if err := tx.QueryRow(`SELECT server_move_from FROM cards WHERE id = ?`, cur.ID).Scan(&moveFrom); err != nil {
				return err
			}
			keep := moveFrom != "" && string(snap.Column) == moveFrom
			if moveFrom != "" && snap.ServerMoveSeen != nil {
				// Dispositivo que confirma: enquanto não disser que aplicou este
				// movimento do servidor (aprovar ou devolver), a coluna dele não
				// vale, esteja onde estiver. Depois de confirmar, mover é reabrir.
				id, err := serverMoveID(tx, cur.ID)
				if err != nil {
					return err
				}
				keep = *snap.ServerMoveSeen != id
			}
			if keep {
				// O local ainda não sabe do movimento do servidor.
			} else {
				if snap.Column != cur.Column {
					if _, err := tx.Exec(`UPDATE cards SET col = ? WHERE id = ?`, string(snap.Column), cur.ID); err != nil {
						return err
					}
					if _, err := addChange(tx, cur.ID, member.ID, "column", string(cur.Column), string(snap.Column), originSync, clampAt(snap.ColumnAt, at)); err != nil {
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
		if err := addDevActivity(tx, cur.ID, member.ID, prevDev, snap.Dev, at); err != nil {
			return err
		}
		if err := notifyBlocked(tx, cur.ID, member.ID, prevDev.BlockedBy, snap.Dev.BlockedBy, at); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE cards SET dev_json = ?, live = ?, local_key = ?, synced_at = ?, sync_stopped_at = NULL WHERE id = ?`,
			string(devJSON), live, snap.LocalKey, fmtTime(at), cur.ID); err != nil {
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

// serverMoveID identifica o movimento do servidor em vigor no card: o id da
// última mudança de coluna no histórico. Só faz sentido com server_move_from
// preenchido (a coluna do dispositivo ignorada não entra no histórico).
func serverMoveID(q interface {
	QueryRow(string, ...any) *sql.Row
}, cardID int64) (int64, error) {
	var id int64
	err := q.QueryRow(`SELECT COALESCE(MAX(id), 0) FROM card_changes WHERE card_id = ? AND field = 'column'`, cardID).Scan(&id)
	return id, err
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

// clampAt devolve a hora local do retrato limitada à hora de chegada: nil ou
// depois de at vira at.
func clampAt(t *time.Time, at time.Time) time.Time {
	if t == nil || t.After(at) {
		return at
	}
	return *t
}

// maxActivity é o tamanho, em runes, do texto do onde parei no histórico.
const maxActivity = 200

// planTotal é o total de tarefas do plano; sem plano é 0.
func planTotal(p *syncproto.Plan) int {
	if p == nil {
		return 0
	}
	return p.Total
}

func cutRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// addDevActivity grava no histórico a mudança do total do plano e do onde
// parei entre o retrato anterior (prev) e o novo (cur).
func addDevActivity(tx *sql.Tx, cardID, member int64, prev, cur syncproto.Dev, at time.Time) error {
	if a, b := planTotal(prev.Plan), planTotal(cur.Plan); a != b {
		if _, err := addChange(tx, cardID, member, "plan", fmt.Sprintf("%d tarefas", a), fmt.Sprintf("%d tarefas", b), originSync, at); err != nil {
			return err
		}
	}
	if prev.WhereStopped != cur.WhereStopped {
		if _, err := addChange(tx, cardID, member, "where_stopped", cutRunes(prev.WhereStopped, maxActivity),
			cutRunes(cur.WhereStopped, maxActivity), originSync, clampAt(cur.WhereStoppedAt, at)); err != nil {
			return err
		}
	}
	return nil
}

func msgMexido(key string) string {
	return "o card " + key + " foi reatribuído ou cancelado no servidor do time"
}

// mexidoPeloPM diz se o card foi cancelado ou passou a outro responsável
// (sem responsável não conta como reatribuído).
func mexidoPeloPM(c Card, member Member) bool {
	return c.CanceledAt != nil || (c.AssigneeID != nil && *c.AssigneeID != member.ID)
}

// adoptCard passa para o dispositivo o card de chave key em dois casos:
//  1. o dono atual é um dispositivo revogado do mesmo membro (login de novo),
//     desde que o PM não tenha reatribuído ou cancelado no intervalo;
//  2. o card nasceu na web/chat do produto (sem dispositivo dono), não está
//     cancelado e está atribuído a este membro.
//
// As perguntas do card vindas do dispositivo antigo passam junto (o id local
// delas não muda).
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
	var cur Card
	if canceled.Valid {
		cur.CanceledAt = &time.Time{}
	}
	if assignee.Valid {
		cur.AssigneeID = &assignee.Int64
	}
	if !owner.Valid {
		// Card nascido no produto: só o membro atribuído pode adotar, enquanto ativo.
		if canceled.Valid || !assignee.Valid || assignee.Int64 != member.ID {
			return Card{}, fmt.Errorf("%w: %s", ErrConflict, msgMexido(key))
		}
		if _, err := tx.Exec(`UPDATE cards SET owner_device_id = ?, local_card_id = ? WHERE id = ?`, dev.ID, localID, id); err != nil {
			return Card{}, mapErr(err)
		}
		return scanCard(tx.QueryRow(`SELECT `+cardCols+` FROM cards WHERE id = ?`, id))
	}
	if ownerMember.Int64 != member.ID || !revoked.Valid {
		return Card{}, fmt.Errorf("%w: o card %s pertence a outro dispositivo", ErrConflict, key)
	}
	// O PM reatribuiu ou cancelou: adotar religaria um card que não é mais do dono.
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

// itemDoProduto diz se o card do dispositivo virou item: tipo, épico,
// prioridade, pontos, labels e o pronto quando (critérios) passam a ser de
// produto, e o retrato deixa de mandar neles.
func itemDoProduto(c Card) bool {
	return c.IsItem && c.OwnerMemberID != nil
}

// updateProduct aplica os campos de produto do retrato mais novos que os
// atuais. Num item, o pronto quando do retrato é ignorado (virou critérios).
func updateProduct(tx *sql.Tx, cur Card, member Member, snap syncproto.Snapshot, at time.Time) error {
	doneWhen := snap.DoneWhen
	if itemDoProduto(cur) {
		doneWhen = nil
	}
	for _, f := range []struct {
		name string
		cur  Field
		val  *syncproto.ProductField
	}{
		{"title", cur.Title, snap.Title},
		{"goal", cur.Goal, snap.Goal},
		{"done_when", cur.DoneWhen, doneWhen},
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
// Card novo (isNew) recebe os valores sem histórico, como no CreateCard.
// cur precisa vir de cardByKey (com as labels). Num item, nada muda.
func applyProductClass(tx *sql.Tx, cur Card, member Member, snap syncproto.Snapshot, isNew bool, at time.Time) error {
	if itemDoProduto(cur) {
		return nil
	}
	add := func(field, old, new string) error {
		if isNew {
			return nil
		}
		_, err := addChange(tx, cur.ID, member.ID, field, old, new, originSync, at)
		return err
	}
	typ := cur.Type
	if snap.Type != nil && *snap.Type != cur.Type && domain.ValidType(domain.CardType(*snap.Type)) {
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
	// Épico: um card épico não tem pai; os demais só entram em épico vivo de um
	// dispositivo do mesmo membro, revogado ou não: no login novo a filha pode
	// ser adotada antes do épico (senão ficam sem épico, nunca com erro).
	var parent *int64
	switch {
	case typ == string(domain.TypeEpico):
	case snap.EpicKey == nil:
		parent = cur.ParentID
	case *snap.EpicKey != "":
		var id int64
		err := tx.QueryRow(`SELECT id FROM cards WHERE key = ? AND type = 'epico' AND canceled_at IS NULL
 AND owner_device_id IN (SELECT id FROM devices WHERE member_id = ?) AND id <> ?`,
			*snap.EpicKey, member.ID, cur.ID).Scan(&id)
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
// preenche a resposta só se a pergunta ainda não tem uma. Quando q.ServerID > 0,
// trata-se de uma pergunta já existente no servidor (ex.: feita pelo produto e
// baixada para o dev): nunca duplica, apenas preenche a resposta se ainda aberta.
// As horas locais passam por clampAt, e a resposta nunca fica antes da pergunta.
// O destino (addressed_to) fica o do primeiro envio.
func upsertDeviceQuestion(tx *sql.Tx, dev Device, member Member, cardID int64, q syncproto.Question, at time.Time) error {
	var id, qCard int64
	var answered sql.NullString
	var asked string
	if q.ServerID > 0 {
		err := tx.QueryRow(`SELECT id, card_id, answered_at, COALESCE(asked_at, created_at) FROM questions WHERE id = ?`, q.ServerID).
			Scan(&id, &qCard, &answered, &asked)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if qCard != cardID {
			return fmt.Errorf("%w: pergunta %d pertence a outro card", ErrInvalid, q.ServerID)
		}
		if q.Answer != "" && !answered.Valid {
			if _, err := tx.Exec(`UPDATE questions SET answer = ?, answered_by = ?, answered_at = ?, answer_origin = 'agent' WHERE id = ?`,
				q.Answer, member.ID, fmtTime(answerAt(q.AnsweredAt, parseTime(asked), at)), id); err != nil {
				return err
			}
			qn, err := scanQuestion(tx.QueryRow(`SELECT `+questionCols+` FROM questions WHERE id = ?`, id))
			if err != nil {
				return err
			}
			return notifyAnswer(tx, qn, member.ID, at)
		}
		return nil
	}
	err := tx.QueryRow(`SELECT id, card_id, answered_at, COALESCE(asked_at, created_at) FROM questions WHERE device_id = ? AND local_id = ?`, dev.ID, q.LocalID).
		Scan(&id, &qCard, &answered, &asked)
	switch {
	case err == sql.ErrNoRows:
		askedAt := clampAt(q.AskedAt, at)
		var ansBy, ansAt any
		origin := ""
		if q.Answer != "" {
			ansBy, ansAt, origin = member.ID, fmtTime(answerAt(q.AnsweredAt, askedAt, at)), "agent"
		}
		to := "dev"
		if q.AddressedTo == "product" {
			to = "product"
		}
		res, err := tx.Exec(`INSERT INTO questions(card_id, author_id, text, origin, asked_by_side, addressed_to, created_at, asked_at,
 answer, answered_by, answered_at, answer_origin, device_id, local_id)
 VALUES (?,?,?,?,?,?,?,?, ?,?,?,?, ?,?)`,
			cardID, member.ID, strings.TrimSpace(q.Text), "agent", "dev", to, fmtTime(at), fmtTime(askedAt),
			q.Answer, ansBy, ansAt, origin, dev.ID, q.LocalID)
		if err != nil {
			return mapErr(err)
		}
		newID, _ := res.LastInsertId()
		qn, err := scanQuestion(tx.QueryRow(`SELECT `+questionCols+` FROM questions WHERE id = ?`, newID))
		if err != nil {
			return err
		}
		if err := notifyQuestion(tx, qn, at); err != nil {
			return err
		}
		if q.Answer != "" {
			return notifyAnswer(tx, qn, member.ID, at)
		}
		return nil
	case err != nil:
		return err
	case qCard != cardID:
		return fmt.Errorf("%w: pergunta %d pertence a outro card", ErrInvalid, q.LocalID)
	}
	if q.Answer != "" && !answered.Valid {
		if _, err := tx.Exec(`UPDATE questions SET answer = ?, answered_by = ?, answered_at = ?, answer_origin = 'agent' WHERE id = ?`,
			q.Answer, member.ID, fmtTime(answerAt(q.AnsweredAt, parseTime(asked), at)), id); err != nil {
			return err
		}
		qn, err := scanQuestion(tx.QueryRow(`SELECT `+questionCols+` FROM questions WHERE id = ?`, id))
		if err != nil {
			return err
		}
		return notifyAnswer(tx, qn, member.ID, at)
	}
	return nil
}

// answerAt é a hora da resposta: a local limitada a at, nunca antes da pergunta.
func answerAt(t *time.Time, asked, at time.Time) time.Time {
	a := clampAt(t, at)
	if a.Before(asked) {
		return asked
	}
	return a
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
