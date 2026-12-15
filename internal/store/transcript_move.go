package store

import (
	"database/sql"
	"errors"
)

// TranscriptFile descreve um arquivo .jsonl movido de conta (principal ou subagente).
type TranscriptFile struct {
	From     string
	To       string
	FromSize int64
	ToSize   int64
}

// MoveTranscript move a medição de contexto e os cursores da sessão de From
// para To em cada arquivo, numa única transação, sem perder nem somar de novo
// o que já foi lido. Para files[0], atualiza também sessions.transcript_path
// na sessão e nas janelas filhas.
func (s *Store) MoveTranscript(sessionID string, files []TranscriptFile) error {
	if len(files) == 0 {
		return nil
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, f := range files {
		if f.From == "" || f.To == "" || f.From == f.To {
			continue
		}
		var seg int
		err := tx.QueryRow(`SELECT segment FROM transcript_offsets WHERE session_id=? AND path=?`,
			sessionID, f.From).Scan(&seg)
		if errors.Is(err, sql.ErrNoRows) {
			err = nil
		}
		if err != nil {
			return err
		}

		for _, table := range []string{"context_turns", "window_lines", "context_compactions", "subagent_windows"} {
			if _, err := tx.Exec(`DELETE FROM `+table+` WHERE session_id=? AND path=?`, sessionID, f.To); err != nil {
				return err
			}
			if _, err := tx.Exec(`UPDATE `+table+` SET path=? WHERE session_id=? AND path=?`, f.To, sessionID, f.From); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`UPDATE tool_outputs SET path=? WHERE session_id=? AND path=?`, f.To, sessionID, f.From); err != nil {
			return err
		}

		const upsertOffset = `INSERT INTO transcript_offsets(session_id, path, offset, tool_offset, segment) VALUES (?,?,?,?,?)
			ON CONFLICT(session_id, path) DO UPDATE SET
			  offset=excluded.offset,
			  tool_offset=excluded.tool_offset,
			  segment=excluded.segment`
		if _, err := tx.Exec(upsertOffset, sessionID, f.To, f.ToSize, f.ToSize, seg); err != nil {
			return err
		}
		if _, err := tx.Exec(upsertOffset, sessionID, f.From, f.FromSize, f.FromSize, seg); err != nil {
			return err
		}
	}

	if files[0].To != "" {
		if _, err := tx.Exec(`UPDATE sessions SET transcript_path=? WHERE id=? OR parent_session_id=?`,
			files[0].To, sessionID, sessionID); err != nil {
			return err
		}
	}

	return tx.Commit()
}
