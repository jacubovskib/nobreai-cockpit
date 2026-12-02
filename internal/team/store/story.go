package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/team/scrum"
)

// Recusas de trazer para o backlog e de ligar a uma história (R1).
var (
	errCanceladoR1   = fmt.Errorf("%w: o card foi cancelado", ErrInvalid)
	errEpicoR1       = fmt.Errorf("%w: um épico não é item nem card de implementação", ErrInvalid)
	errSoDispositivo = fmt.Errorf("%w: só card de dispositivo vem para o backlog", ErrInvalid)
	errJaItem        = fmt.Errorf("%w: o card já é um item do backlog", ErrInvalid)
	errImplNoBacklog = fmt.Errorf("%w: um card de implementação não vem para o backlog", ErrInvalid)
	errAlvoNoBacklog = fmt.Errorf("%w: um card com cards de implementação não vem para o backlog", ErrInvalid)
	errItemSemStory  = fmt.Errorf("%w: um item não pode ser ligado a uma história", ErrInvalid)
	errAlvoSemStory  = fmt.Errorf("%w: um card com cards de implementação não vira card de implementação", ErrInvalid)
)

// isStoryTargetTx diz se algum card não cancelado tem story_id neste card.
func isStoryTargetTx(q querier, cardID int64) (bool, error) {
	var n int
	err := q.QueryRow(`SELECT COUNT(*) FROM cards WHERE story_id = ? AND canceled_at IS NULL`, cardID).Scan(&n)
	return n > 0, err
}

// BringToBacklog faz do card avulso de um dispositivo um item no fim do
// backlog (R1): grava backlog_at, backlog_by e backlog_rank, o card_changes
// "backlog" e passa o pronto quando para o primeiro critério.
func (s *Store) BringToBacklog(key string, by int64, origin string, at time.Time) (Card, error) {
	var out Card
	err := s.tx(func(tx *sql.Tx) error {
		c, err := cardByKey(tx, key)
		if err != nil {
			return err
		}
		switch {
		case c.CanceledAt != nil:
			return errCanceladoR1
		case c.Type == string(domain.TypeEpico):
			return errEpicoR1
		case c.OwnerMemberID == nil:
			return errSoDispositivo
		case c.IsItem:
			return errJaItem
		case c.StoryID != nil:
			return errImplNoBacklog
		}
		alvo, err := isStoryTargetTx(tx, c.ID)
		if err != nil {
			return err
		}
		if alvo {
			return errAlvoNoBacklog
		}
		if err := intoBacklogTx(tx, c.ID, by, at); err != nil {
			return err
		}
		if _, err := addChange(tx, c.ID, by, "backlog", "", "backlog", origin, at); err != nil {
			return err
		}
		if _, err := doneWhenToCriterionTx(tx, c.ID, by, origin, at); err != nil {
			return err
		}
		out, err = cardByKey(tx, key)
		return err
	})
	return out, err
}

// LinkStory liga o card ao item storyKey (story_id), pela R1; storyKey ""
// desliga. A mesma ligação não grava nada.
func (s *Store) LinkStory(key, storyKey string, by int64, origin string, at time.Time) (Card, error) {
	var out Card
	err := s.tx(func(tx *sql.Tx) error {
		c, err := cardByKey(tx, key)
		if err != nil {
			return err
		}
		if _, err := linkStoryTx(tx, c, storyKey, by, origin, at); err != nil {
			return err
		}
		out, err = cardByKey(tx, key)
		return err
	})
	return out, err
}

// linkStoryTx grava o story_id do card c (R1) e o card_changes "story_id" com
// as chaves. Item alvo inexistente ou cancelado é ErrConflict com a frase da R3.
func linkStoryTx(tx *sql.Tx, c Card, storyKey string, by int64, origin string, at time.Time) ([]Change, error) {
	if storyKey == c.StoryKey {
		return nil, nil
	}
	var storyID *int64
	if storyKey != "" {
		switch {
		case c.CanceledAt != nil:
			return nil, errCanceladoR1
		case c.Type == string(domain.TypeEpico):
			return nil, errEpicoR1
		case c.IsItem:
			return nil, errItemSemStory
		}
		alvo, err := isStoryTargetTx(tx, c.ID)
		if err != nil {
			return nil, err
		}
		if alvo {
			return nil, errAlvoSemStory
		}
		var id int64
		var canceled, backlog sql.NullString
		var story sql.NullInt64
		err = tx.QueryRow(`SELECT id, canceled_at, backlog_at, story_id FROM cards WHERE key = ?`, storyKey).
			Scan(&id, &canceled, &backlog, &story)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && canceled.Valid) {
			return nil, fmt.Errorf("%w: o item %s não existe no servidor do time", ErrConflict, storyKey)
		}
		if err != nil {
			return nil, err
		}
		if !backlog.Valid || story.Valid {
			return nil, fmt.Errorf("%w: %s não é um item do backlog", ErrInvalid, storyKey)
		}
		storyID = &id
	}
	if _, err := tx.Exec(`UPDATE cards SET story_id = ? WHERE id = ?`, storyID, c.ID); err != nil {
		return nil, err
	}
	ch, err := addChange(tx, c.ID, by, "story_id", c.StoryKey, storyKey, origin, at)
	if err != nil {
		return nil, err
	}
	return []Change{ch}, nil
}

// Recusas de aceitar, reabrir e devolver item.
var (
	errSoAberto  = fmt.Errorf("%w: só dá para aceitar item aberto", ErrConflict)
	errSoAtivo   = fmt.Errorf("%w: só dá para reabrir item aceito no sprint ativo", ErrConflict)
	errSoRevisao = fmt.Errorf("%w: só dá para devolver item em revisão", ErrConflict)
)

// implCardsTx lista os cards de implementação do item: os cards com story_id
// no item, não cancelados, em ordem de id; mais o próprio item se ele tem
// dispositivo dono (P2).
func implCardsTx(q querier, item Card) ([]Card, error) {
	rows, err := q.Query(`SELECT key FROM cards WHERE story_id = ? AND canceled_at IS NULL ORDER BY id`, item.ID)
	if err != nil {
		return nil, err
	}
	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			rows.Close()
			return nil, err
		}
		keys = append(keys, k)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []Card
	if item.OwnerMemberID != nil && item.CanceledAt == nil {
		out = append(out, item)
	}
	for _, k := range keys {
		c, err := cardByKey(q, k)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// itemStateTx calcula o estado de produto do item (R2) e devolve também os
// cards de implementação.
func itemStateTx(q querier, item Card) (scrum.State, []Card, error) {
	impl, err := implCardsTx(q, item)
	if err != nil {
		return "", nil, err
	}
	in := make([]scrum.ImplCard, len(impl))
	for i, c := range impl {
		in[i] = scrum.ImplCard{Key: c.Key, LocalKey: c.LocalKey, Column: c.Column}
	}
	return scrum.ProductState(item.AcceptedAt, in), impl, nil
}

// inReview filtra os cards em revisao.
func inReview(cards []Card) []Card {
	var out []Card
	for _, c := range cards {
		if c.Column == domain.Revisao {
			out = append(out, c)
		}
	}
	return out
}

// lastTouchTx é a última mudança do card, usada para "mais recente": a maior
// entre created_at, synced_at (último retrato) e o último card_changes.
func lastTouchTx(q querier, c Card) (time.Time, error) {
	var synced, change sql.NullString
	if err := q.QueryRow(`SELECT synced_at, (SELECT MAX(at) FROM card_changes WHERE card_id = cards.id) FROM cards WHERE id = ?`, c.ID).
		Scan(&synced, &change); err != nil {
		return time.Time{}, err
	}
	last := c.CreatedAt
	for _, s := range []sql.NullString{synced, change} {
		if t := parseTimePtr(s); t != nil && t.After(last) {
			last = *t
		}
	}
	return last, nil
}

// mostRecentTx devolve o card de última mudança mais nova; empate fica com o id maior.
func mostRecentTx(q querier, cards []Card) (Card, error) {
	var best Card
	var bestAt time.Time
	for i, c := range cards {
		at, err := lastTouchTx(q, c)
		if err != nil {
			return Card{}, err
		}
		if i == 0 || at.After(bestAt) || (at.Equal(bestAt) && c.ID > best.ID) {
			best, bestAt = c, at
		}
	}
	return best, nil
}

// Accept aceita o item aberto (R2, D12): exige todos os critérios marcados,
// grava accepted_at, accepted_by e o card_changes "accepted", e aprova cada
// card de implementação em revisao, na mesma transação.
func (s *Store) Accept(key string, by int64, origin string, at time.Time) (Card, error) {
	var out Card
	err := s.tx(func(tx *sql.Tx) error {
		c, err := cardByKey(tx, key)
		if err != nil {
			return err
		}
		if !c.IsItem || c.AcceptedAt != nil || c.CanceledAt != nil {
			return errSoAberto
		}
		crit, err := criteriaOf(tx, c.ID)
		if err != nil {
			return err
		}
		faltam := 0
		for _, cr := range crit {
			if cr.CheckedAt == nil {
				faltam++
			}
		}
		if faltam > 0 {
			return fmt.Errorf("%w: marque os %d critérios que faltam antes de aceitar", ErrConflict, faltam)
		}
		impl, err := implCardsTx(tx, c)
		if err != nil {
			return err
		}
		for _, ic := range inReview(impl) {
			if err := leaveReviewTx(tx, ic, domain.Concluido, by, origin, at); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`UPDATE cards SET accepted_at = ?, accepted_by = ? WHERE id = ?`, fmtTime(at), by, c.ID); err != nil {
			return err
		}
		if _, err := addChange(tx, c.ID, by, "accepted", "", fmtTime(at), origin, at); err != nil {
			return err
		}
		out, err = cardByKey(tx, key)
		return err
	})
	return out, err
}

// Reopen reabre o item aceito cuja linha aberta em sprint_items é do sprint
// ativo: limpa accepted_* e grava o card_changes "accepted" com new = "".
// Não mexe nos cards de implementação.
func (s *Store) Reopen(key string, by int64, origin string, at time.Time) (Card, error) {
	var out Card
	err := s.tx(func(tx *sql.Tx) error {
		c, err := cardByKey(tx, key)
		if err != nil {
			return err
		}
		if !c.IsItem || c.AcceptedAt == nil || c.CanceledAt != nil {
			return errSoAtivo
		}
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM sprint_items i JOIN sprints s ON s.id = i.sprint_id
 WHERE i.card_id = ? AND i.removed_at IS NULL AND s.state = 'ativo'`, c.ID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return errSoAtivo
		}
		if _, err := tx.Exec(`UPDATE cards SET accepted_at = NULL, accepted_by = NULL WHERE id = ?`, c.ID); err != nil {
			return err
		}
		if _, err := addChange(tx, c.ID, by, "accepted", fmtTime(*c.AcceptedAt), "", origin, at); err != nil {
			return err
		}
		out, err = cardByKey(tx, key)
		return err
	})
	return out, err
}

// ReturnItem devolve o item em revisao (R2): o motivo vira pergunta ao dev no
// card de implementação em revisao mais recente, e cada card de implementação
// em revisao volta para pausado.
func (s *Store) ReturnItem(key, reason string, by int64, origin string, at time.Time) (Card, Question, error) {
	reason, err := cleanQuestion(reason)
	if err != nil {
		return Card{}, Question{}, err
	}
	var out Card
	var q Question
	err = s.tx(func(tx *sql.Tx) error {
		c, err := cardByKey(tx, key)
		if err != nil {
			return err
		}
		if !c.IsItem {
			return errSoRevisao
		}
		out, q, err = returnItemTx(tx, c, reason, by, origin, at)
		return err
	})
	if err != nil {
		return Card{}, Question{}, err
	}
	return out, q, nil
}

// returnItemTx é o corpo de ReturnItem para o item c, com o motivo já limpo.
// Estado revisao só com cards concluídos não tem o que devolver: recusa igual.
func returnItemTx(tx *sql.Tx, c Card, reason string, by int64, origin string, at time.Time) (Card, Question, error) {
	if c.CanceledAt != nil {
		return Card{}, Question{}, errSoRevisao
	}
	state, impl, err := itemStateTx(tx, c)
	if err != nil {
		return Card{}, Question{}, err
	}
	rev := inReview(impl)
	if state != scrum.StateRevisao || len(rev) == 0 {
		return Card{}, Question{}, errSoRevisao
	}
	alvo, err := mostRecentTx(tx, rev)
	if err != nil {
		return Card{}, Question{}, err
	}
	q, err := addQuestion(tx, alvo.ID, by, reason, origin, "product", "dev", at)
	if err != nil {
		return Card{}, Question{}, err
	}
	for _, ic := range rev {
		if err := leaveReviewTx(tx, ic, domain.Pausado, by, origin, at); err != nil {
			return Card{}, Question{}, err
		}
	}
	out, err := cardByKey(tx, c.Key)
	return out, q, err
}
