package store

import (
	"database/sql"
	"errors"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

// ErrArchived indica que o card está arquivado e não aceita sessão.
var ErrArchived = errors.New("card arquivado")

// OpenSessionError recusa o arquivamento: o card Key (o pedido ou uma filha do
// épico) tem sessão não encerrada. Dead: todas as que bloqueiam são de processo
// morto, na carência, e fecham sozinhas.
type OpenSessionError struct {
	Key  string
	Dead bool
}

func (e *OpenSessionError) Error() string {
	return "o card " + e.Key + " tem sessão não encerrada"
}

// archiveRow é o que arquivar e restaurar precisam saber do card.
type archiveRow struct {
	id       int64
	typ      domain.CardType
	parent   sql.NullInt64
	archived bool
}

func archiveRowTx(tx *sql.Tx, key string) (archiveRow, error) {
	var r archiveRow
	err := tx.QueryRow(`SELECT id, type, parent_id, archived_at IS NOT NULL FROM cards WHERE key=?`, key).
		Scan(&r.id, &r.typ, &r.parent, &r.archived)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

// keysTx devolve as chaves da consulta (uma coluna).
func keysTx(tx *sql.Tx, q string, args ...any) ([]string, error) {
	rows, err := tx.Query(q, args...)
	if err != nil {
		return nil, err
	}
	var out []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, k)
	}
	return out, closeRows(rows)
}

// ArchiveCard arquiva o card sem mudar a coluna; o épico leva junto as filhas
// ainda não arquivadas (archived_via guarda essa origem). Sessão não encerrada,
// mesmo de processo morto, no card ou numa dessas filhas recusa tudo com
// *OpenSessionError, que prefere citar um card com processo vivo. Devolve as chaves arquivadas agora, a do card primeiro;
// card já arquivado devolve nil.
func (s *Store) ArchiveCard(key string, at time.Time) ([]string, error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	c, err := archiveRowTx(tx, key)
	if err != nil || c.archived {
		return nil, err
	}
	// Filhas que vão junto; card que não é épico não tem nenhuma.
	var children []string
	if c.typ == domain.TypeEpico {
		if children, err = keysTx(tx, `SELECT key FROM cards WHERE parent_id=? AND archived_at IS NULL ORDER BY id`, c.id); err != nil {
			return nil, err
		}
	}
	keys := append([]string{key}, children...)
	var blocked *OpenSessionError
	for _, k := range keys {
		var open, live bool
		if err := tx.QueryRow(`SELECT count(*) > 0, COALESCE(SUM(pid_dead_at IS NULL), 0) > 0 FROM sessions
			WHERE card_id=(SELECT id FROM cards WHERE key=?) AND ended_at IS NULL`, k).Scan(&open, &live); err != nil {
			return nil, err
		}
		if live {
			return nil, &OpenSessionError{Key: k}
		}
		if open && blocked == nil {
			blocked = &OpenSessionError{Key: k, Dead: true}
		}
	}
	if blocked != nil {
		return nil, blocked
	}
	if _, err := tx.Exec(`UPDATE cards SET archived_at=?, archived_via=NULL WHERE id=?`, fmtTime(at), c.id); err != nil {
		return nil, err
	}
	if c.typ == domain.TypeEpico {
		if _, err := tx.Exec(`UPDATE cards SET archived_at=?, archived_via=? WHERE parent_id=? AND archived_at IS NULL`,
			fmtTime(at), c.id, c.id); err != nil {
			return nil, err
		}
	}
	if err := recalcParentTx(tx, c.id); err != nil {
		return nil, err
	}
	return keys, tx.Commit()
}

// RestoreCard desarquiva o card, na coluna em que estava. O épico traz de volta
// as filhas arquivadas junto com ele; a filha de épico arquivado traz o épico,
// sem as irmãs, que deixam de voltar com ele. Devolve as chaves restauradas (o
// épico primeiro); card não arquivado devolve nil.
func (s *Store) RestoreCard(key string) ([]string, error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	c, err := archiveRowTx(tx, key)
	if err != nil || !c.archived {
		return nil, err
	}
	const restore = `UPDATE cards SET archived_at=NULL, archived_via=NULL WHERE `
	if _, err := tx.Exec(restore+`id=?`, c.id); err != nil {
		return nil, err
	}
	keys := []string{key}
	if c.parent.Valid {
		epic, err := keysTx(tx, `SELECT key FROM cards WHERE id=? AND archived_at IS NOT NULL`, c.parent.Int64)
		if err != nil {
			return nil, err
		}
		if len(epic) > 0 {
			if _, err := tx.Exec(restore+`id=?`, c.parent.Int64); err != nil {
				return nil, err
			}
			if _, err := tx.Exec(`UPDATE cards SET archived_via=NULL WHERE archived_via=? AND parent_id=?`, c.parent.Int64, c.parent.Int64); err != nil {
				return nil, err
			}
			keys = append(epic, key)
		}
	}
	if c.typ == domain.TypeEpico {
		// Só as que ainda são filhas: a que mudou de épico não volta por este.
		children, err := keysTx(tx, `SELECT key FROM cards WHERE archived_via=? AND parent_id=? ORDER BY id`, c.id, c.id)
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(restore+`archived_via=? AND parent_id=?`, c.id, c.id); err != nil {
			return nil, err
		}
		keys = append(keys, children...)
	}
	// O próprio card, se for épico, e o épico pai.
	if err := recalcEpicTx(tx, c.id); err != nil {
		return nil, err
	}
	if err := recalcParentTx(tx, c.id); err != nil {
		return nil, err
	}
	return keys, tx.Commit()
}
