package store

import (
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

// formatRemoteCriteria formata os critérios de aceite de um item de produto
// como checklist Markdown para exibição em "Pronto quando" no Cockpit local.
func formatRemoteCriteria(criteria []syncproto.RemoteCriterion) string {
	if len(criteria) == 0 {
		return ""
	}
	lines := make([]string, 0, len(criteria))
	for _, c := range criteria {
		box := "[ ]"
		if c.CheckedAt != nil {
			box = "[x]"
		}
		lines = append(lines, "- "+box+" "+c.Text)
	}
	return strings.Join(lines, "\n")
}

func remoteDoneWhen(rc syncproto.RemoteCard) string {
	if strings.TrimSpace(rc.DoneWhen.Value) != "" {
		return rc.DoneWhen.Value
	}
	return formatRemoteCriteria(rc.Criteria)
}

func validLocalColumn(c domain.Column) domain.Column {
	for _, v := range domain.Columns {
		if v == c {
			return c
		}
	}
	return domain.Backlog
}

func sameFloatPtr(a, b *float64) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func sameInt64Ptr(a, b *int64) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

// ApplyRemoteCard aplica no banco local um card vindo do servidor do time
// (GET /api/sync/v1/cards):
//   - se o card ainda não existe localmente (por team_key), cria-o no
//     localProjectID caso esteja ativo e atribuído a myMemberID;
//   - se já existe, aplica alterações mais recentes de produto (título, objetivo,
//     pronto quando/critérios, coluna movida pelo servidor, classificação de item,
//     responsável) e sincroniza perguntas/respostas nos dois sentidos;
//   - não gera reenvio na team_outbox quando o card não tinha alterações locais
//     pendentes antes do pull (evita ping-pong).
func (s *Store) ApplyRemoteCard(localProjectID int64, rc syncproto.RemoteCard, myMemberID, myDeviceID int64, at time.Time) (changed bool, localCardID int64, err error) {
	if strings.TrimSpace(rc.Key) == "" {
		return false, 0, nil
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}

	tx, err := s.DB.Begin()
	if err != nil {
		return false, 0, err
	}
	defer tx.Rollback()

	// 1. Localiza card existente por team_key (ou por local_card_id se este dispositivo é o dono).
	var cardID int64
	err = tx.QueryRow(`SELECT card_id FROM team_cards WHERE team_key = ?`, rc.Key).Scan(&cardID)
	found := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, 0, err
	}
	if !found && rc.OwnerDeviceID != nil && *rc.OwnerDeviceID == myDeviceID && rc.LocalCardID != nil {
		err = tx.QueryRow(`SELECT id FROM cards WHERE id = ?`, *rc.LocalCardID).Scan(&cardID)
		if err == nil {
			found = true
		} else if !errors.Is(err, sql.ErrNoRows) {
			return false, 0, err
		}
	}

	// Resolve parent_id local se o épico remoto já existir localmente.
	var parentID *int64
	if rc.EpicKey != "" {
		var pid int64
		if err := tx.QueryRow(`SELECT card_id FROM team_cards WHERE team_key = ?`, rc.EpicKey).Scan(&pid); err == nil {
			parentID = &pid
		} else if !errors.Is(err, sql.ErrNoRows) {
			return false, 0, err
		}
	}

	doneText := remoteDoneWhen(rc)
	col := validLocalColumn(rc.Column)
	typ := domain.TypeTarefa
	if domain.ValidType(domain.CardType(rc.Type)) {
		typ = domain.CardType(rc.Type)
	}
	prio := domain.PrioMedia
	if domain.ValidPriority(domain.Priority(rc.Priority)) {
		prio = domain.Priority(rc.Priority)
	}

	if !found {
		// Card novo só desce se estiver ativo e atribuído a este membro.
		if rc.CanceledAt != nil || rc.AssigneeID == nil || *rc.AssigneeID != myMemberID {
			return false, 0, nil
		}
		if strings.TrimSpace(rc.Title.Value) == "" {
			return false, 0, nil
		}
		c, err := createCardTx(tx, domain.Card{
			ProjectID: localProjectID,
			Title:     rc.Title.Value,
			Goal:      rc.Goal.Value,
			DoneWhen:  doneText,
			Column:    col,
			Type:      typ,
			ParentID:  parentID,
			Priority:  prio,
			Points:    rc.Points,
			Labels:    rc.Labels,
			Assignee:  rc.AssigneeName,
		}, at)
		if err != nil {
			return false, 0, err
		}
		cardID = c.ID
		// Grava estado sincronizado com as datas exatas do servidor.
		if _, err := tx.Exec(`INSERT INTO team_cards(card_id, team_key, sent_title, sent_goal, sent_done_when, pushed_at, error, title_at, goal_at, done_when_at)
			VALUES (?, ?, ?, ?, ?, ?, '', ?, ?, ?)
			ON CONFLICT(card_id) DO UPDATE SET team_key=excluded.team_key,
			sent_title=excluded.sent_title, sent_goal=excluded.sent_goal, sent_done_when=excluded.sent_done_when,
			pushed_at=excluded.pushed_at, error='',
			title_at=excluded.title_at, goal_at=excluded.goal_at, done_when_at=excluded.done_when_at`,
			cardID, rc.Key, rc.Title.Value, rc.Goal.Value, doneText, at.UnixMilli(),
			fmtTime(rc.Title.At), fmtTime(rc.Goal.At), fmtTime(rc.DoneWhen.At)); err != nil {
			return false, 0, err
		}
		if _, err := syncRemoteQuestionsTx(tx, cardID, rc.Questions, at); err != nil {
			return false, 0, err
		}
		// Cancela o sujamento da team_outbox criado pelos triggers durante a descida.
		if _, err := tx.Exec(`DELETE FROM team_outbox WHERE card_id = ?`, cardID); err != nil {
			return false, 0, err
		}
		if err := tx.Commit(); err != nil {
			return false, 0, err
		}
		return true, cardID, nil
	}

	// 2. Card já existe localmente: verifica se há escrita local pendente na outbox.
	var outboxRev int64
	hadOutbox := tx.QueryRow(`SELECT rev FROM team_outbox WHERE card_id = ?`, cardID).Scan(&outboxRev) == nil

	cur, err := scanCard(tx.QueryRow(`SELECT `+cardCols+` FROM cards WHERE id = ?`, cardID))
	if err != nil {
		return false, 0, err
	}
	tc, err := teamCardTx(tx, cardID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return false, 0, err
	}

	newTitle, newTitleAt := cur.Title, tc.TitleAt
	newGoal, newGoalAt := cur.Goal, tc.GoalAt
	newDone, newDoneAt := cur.DoneWhen, tc.DoneWhenAt
	sentTitle, sentGoal, sentDone := tc.SentTitle, tc.SentGoal, tc.SentDoneWhen
	cardDirty := false
	tcDirty := tc.TeamKey != rc.Key

	// Título: aplica se o servidor tem data mais recente (ou local não tem data).
	if strings.TrimSpace(rc.Title.Value) != "" && (tc.TitleAt == nil || rc.Title.At.After(*tc.TitleAt)) {
		if rc.Title.Value != cur.Title {
			newTitle = rc.Title.Value
			cardDirty = true
		}
		t := rc.Title.At
		newTitleAt = &t
		v := rc.Title.Value
		sentTitle = &v
		tcDirty = true
	}
	// Objetivo.
	if tc.GoalAt == nil || rc.Goal.At.After(*tc.GoalAt) {
		if rc.Goal.Value != cur.Goal {
			newGoal = rc.Goal.Value
			cardDirty = true
		}
		t := rc.Goal.At
		newGoalAt = &t
		v := rc.Goal.Value
		sentGoal = &v
		tcDirty = true
	}
	// Pronto quando / critérios de aceite.
	if rc.IsItem && len(rc.Criteria) > 0 {
		if doneText != cur.DoneWhen {
			newDone = doneText
			cardDirty = true
		}
		v := doneText
		sentDone = &v
		tcDirty = true
	} else if tc.DoneWhenAt == nil || rc.DoneWhen.At.After(*tc.DoneWhenAt) {
		if doneText != cur.DoneWhen {
			newDone = doneText
			cardDirty = true
		}
		t := rc.DoneWhen.At
		newDoneAt = &t
		v := doneText
		sentDone = &v
		tcDirty = true
	}

	// Coluna: respeita movimento explícito do servidor (aprovar/devolver/aceitar/reabrir)
	// ou card ainda não assumido pelo dispositivo sem edição local pendente.
	newCol := cur.Column
	// confirmar: este pull aplica um movimento do servidor que o card ainda não
	// tinha visto; a confirmação precisa subir no próximo retrato.
	confirmar := false
	if rc.ServerMoveFrom != "" && rc.ServerMoveID != 0 {
		// Servidor que identifica o movimento: enquanto este card não o viu, a
		// coluna do servidor vence, esteja o card onde estiver (o dev moveu sem
		// saber da aprovação). Depois de visto, mover é reabrir: não se mexe.
		if tc.ServerMoveSeen != rc.ServerMoveID {
			confirmar = true
			tcDirty = true
			if col != cur.Column {
				newCol = col
				cardDirty = true
			}
		}
	} else if rc.ServerMoveFrom != "" && string(cur.Column) == rc.ServerMoveFrom && col != cur.Column {
		newCol = col
		cardDirty = true
	} else if rc.OwnerDeviceID == nil && !hadOutbox && col != cur.Column {
		newCol = col
		cardDirty = true
	}

	// Classificação: num item de produto ou card ainda não adotado sem outbox, servidor manda.
	newType, newPrio, newPoints, newParent := cur.Type, cur.Priority, cur.Points, cur.ParentID
	labelsChanged := false
	if rc.IsItem || (rc.OwnerDeviceID == nil && !hadOutbox) {
		if typ != cur.Type {
			newType = typ
			cardDirty = true
		}
		if prio != cur.Priority {
			newPrio = prio
			cardDirty = true
		}
		if !sameFloatPtr(rc.Points, cur.Points) {
			newPoints = rc.Points
			cardDirty = true
		}
		if parentID != nil && !sameInt64Ptr(parentID, cur.ParentID) {
			newParent = parentID
			cardDirty = true
		}
		if !slices.Equal(rc.Labels, cur.Labels) {
			labelsChanged = true
		}
	}

	newAssignee := cur.Assignee
	if rc.AssigneeName != cur.Assignee {
		newAssignee = rc.AssigneeName
		cardDirty = true
	}

	if cardDirty {
		if _, err := tx.Exec(`UPDATE cards SET title = ?, goal = ?, done_when = ?, col = ?,
			type = ?, priority = ?, points = ?, parent_id = ?, assignee = ?, updated_at = ? WHERE id = ?`,
			newTitle, newGoal, newDone, string(newCol),
			string(newType), string(newPrio), nullableFloat(newPoints), newParent, newAssignee, fmtTime(at), cardID); err != nil {
			return false, 0, err
		}
		changed = true
	}
	if labelsChanged {
		if err := replaceLabelsTx(tx, cardID, rc.Labels); err != nil {
			return false, 0, err
		}
		changed = true
	}
	// Atualiza team_cards DEPOIS do UPDATE em cards para que o trigger
	// team_campos_at não sobrescreva as datas exatas do servidor.
	if tcDirty || cardDirty {
		if _, err := tx.Exec(`INSERT INTO team_cards(card_id, team_key, sent_title, sent_goal, sent_done_when, pushed_at, error, title_at, goal_at, done_when_at)
			VALUES (?, ?, ?, ?, ?, ?, '', ?, ?, ?)
			ON CONFLICT(card_id) DO UPDATE SET team_key=excluded.team_key,
			sent_title=COALESCE(excluded.sent_title, team_cards.sent_title),
			sent_goal=COALESCE(excluded.sent_goal, team_cards.sent_goal),
			sent_done_when=COALESCE(excluded.sent_done_when, team_cards.sent_done_when),
			title_at=COALESCE(excluded.title_at, team_cards.title_at),
			goal_at=COALESCE(excluded.goal_at, team_cards.goal_at),
			done_when_at=COALESCE(excluded.done_when_at, team_cards.done_when_at)`,
			cardID, rc.Key, sentTitle, sentGoal, sentDone, at.UnixMilli(),
			nullableTime(newTitleAt), nullableTime(newGoalAt), nullableTime(newDoneAt)); err != nil {
			return false, 0, err
		}
	}

	if confirmar {
		if _, err := tx.Exec(`UPDATE team_cards SET server_move_seen = ? WHERE card_id = ?`, rc.ServerMoveID, cardID); err != nil {
			return false, 0, err
		}
	}

	qChanged, err := syncRemoteQuestionsTx(tx, cardID, rc.Questions, at)
	if err != nil {
		return false, 0, err
	}
	if qChanged {
		changed = true
	}

	// Se não havia nada na outbox antes deste pull, limpa qualquer sujamento
	// gerado pelos triggers acima para evitar ping-pong.
	if confirmar {
		// A confirmação sobe no retrato: o card entra (ou fica) na fila mesmo sem
		// escrita local, senão o servidor nunca saberia que o movimento foi visto.
		// Só se o card sincroniza (mesmo filtro dos gatilhos): num projeto sem
		// ligação não há por onde enviar, e o envio marcaria o card como recusado.
		if _, err := tx.Exec(`INSERT INTO team_outbox(card_id)
			SELECT ? WHERE EXISTS (SELECT 1 FROM team_synced_cards WHERE card_id = ?)
			ON CONFLICT(card_id) DO UPDATE SET rev = rev + 1`, cardID, cardID); err != nil {
			return false, 0, err
		}
	} else if !hadOutbox {
		if _, err := tx.Exec(`DELETE FROM team_outbox WHERE card_id = ?`, cardID); err != nil {
			return false, 0, err
		}
	}

	if err := tx.Commit(); err != nil {
		return false, 0, err
	}
	return changed, cardID, nil
}

func teamCardTx(tx *sql.Tx, cardID int64) (TeamCardState, error) {
	st := TeamCardState{CardID: cardID}
	var at sql.NullInt64
	var titleAt, goalAt, doneAt sql.NullString
	err := tx.QueryRow(`SELECT team_key, sent_title, sent_goal, sent_done_when, pushed_at, error,
		title_at, goal_at, done_when_at, server_move_seen FROM team_cards WHERE card_id = ?`, cardID).
		Scan(&st.TeamKey, &st.SentTitle, &st.SentGoal, &st.SentDoneWhen, &at, &st.Error, &titleAt, &goalAt, &doneAt, &st.ServerMoveSeen)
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
	for _, f := range []struct {
		raw sql.NullString
		dst **time.Time
	}{{titleAt, &st.TitleAt}, {goalAt, &st.GoalAt}, {doneAt, &st.DoneWhenAt}} {
		if !f.raw.Valid {
			continue
		}
		t, err := time.Parse(time.RFC3339Nano, f.raw.String)
		if err != nil {
			return st, err
		}
		*f.dst = &t
	}
	return st, nil
}

// syncRemoteQuestionsTx aplica perguntas e respostas vindas do servidor no card
// local sem duplicar:
//   - match por LocalID (pergunta nascida neste dispositivo): grava server_question_id
//     e preenche a resposta caso produto tenha respondido;
//   - match por server_question_id: preenche a resposta se ainda vazia localmente;
//   - sem match: insere a pergunta nascida no produto com server_question_id.
func syncRemoteQuestionsTx(tx *sql.Tx, cardID int64, rqs []syncproto.RemoteQuestion, at time.Time) (bool, error) {
	changed := false
	for _, rq := range rqs {
		if rq.ServerID <= 0 || strings.TrimSpace(rq.Text) == "" {
			continue
		}
		var localID int64
		var curAnswer string
		var curServerID sql.NullInt64
		found := false

		// 1. Tenta por server_question_id.
		err := tx.QueryRow(`SELECT id, answer, server_question_id FROM questions WHERE server_question_id = ?`, rq.ServerID).
			Scan(&localID, &curAnswer, &curServerID)
		if err == nil {
			found = true
		} else if !errors.Is(err, sql.ErrNoRows) {
			return false, err
		}

		// 2. Se veio com LocalID (deste dispositivo), tenta casar pelo id local no mesmo card.
		if !found && rq.LocalID != nil && *rq.LocalID > 0 {
			err = tx.QueryRow(`SELECT id, answer, server_question_id FROM questions WHERE id = ? AND card_id = ?`, *rq.LocalID, cardID).
				Scan(&localID, &curAnswer, &curServerID)
			if err == nil {
				found = true
			} else if !errors.Is(err, sql.ErrNoRows) {
				return false, err
			}
		}

		if found {
			if !curServerID.Valid {
				if _, err := tx.Exec(`UPDATE questions SET server_question_id = ? WHERE id = ?`, rq.ServerID, localID); err != nil {
					return false, err
				}
			}
			if strings.TrimSpace(rq.Answer) != "" && strings.TrimSpace(curAnswer) == "" {
				ansAt := at
				if rq.AnsweredAt != nil {
					ansAt = *rq.AnsweredAt
				}
				if _, err := tx.Exec(`UPDATE questions SET answer = ?, answered_at = COALESCE(answered_at, ?) WHERE id = ?`,
					rq.Answer, fmtTime(ansAt), localID); err != nil {
					return false, err
				}
				changed = true
			}
			continue
		}

		// 3. Pergunta nova nascida no servidor do time (produto -> dev).
		to := "dev"
		if rq.AddressedTo == "product" {
			to = "product"
		}
		askedAt := at
		if rq.AskedAt != nil {
			askedAt = *rq.AskedAt
		}
		var ansAt any
		if strings.TrimSpace(rq.Answer) != "" {
			if rq.AnsweredAt != nil {
				ansAt = fmtTime(*rq.AnsweredAt)
			} else {
				ansAt = fmtTime(at)
			}
		}
		if _, err := tx.Exec(`INSERT INTO questions(card_id, text, answer, session_id, addressed_to, asked_at, answered_at, server_question_id)
			VALUES (?, ?, ?, '', ?, ?, ?, ?)`,
			cardID, rq.Text, rq.Answer, to, fmtTime(askedAt), ansAt, rq.ServerID); err != nil {
			return false, err
		}
		changed = true
	}
	return changed, nil
}
