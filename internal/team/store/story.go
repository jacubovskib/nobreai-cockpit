package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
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
