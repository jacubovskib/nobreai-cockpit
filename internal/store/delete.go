package store

import "errors"

// ErrHasHistory recusa a exclusão: alguma sessão de agente passou pelo card.
var ErrHasHistory = errors.New("card com histórico de agente")

// ErrHasChildren recusa a exclusão: o card tem filhas, arquivadas ou não.
var ErrHasChildren = errors.New("card com filhas")

// DeleteCard apaga de vez um card criado por engano, arquivado ou não, com o
// conteúdo que só pertence a ele, e tira o bloqueio de quem apontava para a
// chave. Recusa sem apagar nada com ErrHasHistory ou ErrHasChildren. A chave
// não volta: cards.id é AUTOINCREMENT.
func (s *Store) DeleteCard(key string) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	c, err := archiveRowTx(tx, key)
	if err != nil {
		return err
	}
	// Execuções também guardam evidências e custos do card.
	var history, children bool
	if err := tx.QueryRow(`SELECT
		EXISTS(SELECT 1 FROM sessions WHERE card_id=?1)
			OR EXISTS(SELECT 1 FROM usage WHERE card_id=?1)
			OR EXISTS(SELECT 1 FROM events WHERE card_id=?1)
            OR EXISTS(SELECT 1 FROM orch_runs WHERE card_id=?1),
		EXISTS(SELECT 1 FROM cards WHERE parent_id=?1)`, c.id).Scan(&history, &children); err != nil {
		return err
	}
	if history {
		return ErrHasHistory
	}
	if children {
		return ErrHasChildren
	}
	// team_cards e team_outbox caem em cascata com o card, inclusive o que os
	// gatilhos destes DELETEs puserem na fila.
	for _, q := range []string{
		`DELETE FROM decisions WHERE card_id=?`,
		`DELETE FROM essential_files WHERE card_id=?`,
		`DELETE FROM todos WHERE card_id=?`,
		`DELETE FROM questions WHERE card_id=?`,
		`DELETE FROM plan_tasks WHERE card_id=?`,
		`DELETE FROM card_labels WHERE card_id=?`,
		`DELETE FROM cards WHERE id=?`,
	} {
		if _, err := tx.Exec(q, c.id); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`UPDATE cards SET blocked_by='' WHERE blocked_by=?`, key); err != nil {
		return err
	}
	if c.parent.Valid {
		if err := recalcEpicTx(tx, c.parent.Int64); err != nil {
			return err
		}
	}
	return tx.Commit()
}
