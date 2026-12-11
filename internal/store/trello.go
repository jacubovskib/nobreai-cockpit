package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

// TrelloImportItem (ImportItem já existe nas memórias) é um cartão do Trello pronto para virar card.
type TrelloImportItem struct {
	Card         domain.Card
	TrelloCardID string
	ListID       string
	ShortLink    string
	Snapshot     string
}

func validColumn(c domain.Column) bool {
	for _, k := range domain.Columns {
		if k == c {
			return true
		}
	}
	return false
}

// clearTrelloTx apaga o vínculo, as listas, os membros e os trello_cards do
// projeto. Os cards ficam.
func clearTrelloTx(tx *sql.Tx, projectID int64) error {
	for _, t := range []string{"trello_cards", "trello_lists", "trello_members", "trello_boards"} {
		if _, err := tx.Exec(`DELETE FROM `+t+` WHERE project_id=?`, projectID); err != nil {
			return fmt.Errorf("limpar %s: %w", t, err)
		}
	}
	return nil
}

func insertTrelloListTx(tx *sql.Tx, projectID int64, l domain.TrelloList) error {
	_, err := tx.Exec(`INSERT INTO trello_lists(project_id, list_id, name, col, is_primary, closed) VALUES (?, ?, ?, ?, ?, ?)`,
		projectID, l.ListID, l.Name, nullableColumn(l.Column), l.Primary, l.Closed)
	return err
}

func insertTrelloMemberTx(tx *sql.Tx, projectID int64, m domain.TrelloMember) error {
	_, err := tx.Exec(`INSERT INTO trello_members(project_id, member_id, username, full_name, assignee) VALUES (?, ?, ?, ?, ?)`,
		projectID, m.MemberID, m.Username, m.FullName, m.Assignee)
	return err
}

func nullableColumn(c *domain.Column) any {
	if c == nil {
		return nil
	}
	return string(*c)
}

// ConnectTrelloBoard liga o projeto ao quadro: apaga o vínculo anterior (com
// listas, membros e ligações de cartão; os cards ficam) e grava o novo com
// envio desligado, ensaio ligado e conflito "cockpit".
func (s *Store) ConnectTrelloBoard(b domain.TrelloBoard, lists []domain.TrelloList, members []domain.TrelloMember) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := clearTrelloTx(tx, b.ProjectID); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO trello_boards(project_id, account_id, board_id, board_name, send_enabled, dry_run, conflict_default, conflict_column, conflict_text, conflict_people, imported_at, created_at)
		VALUES (?, ?, ?, ?, 0, 1, 'cockpit', '', '', '', NULL, ?)`,
		b.ProjectID, b.AccountID, b.BoardID, b.BoardName, fmtTime(time.Now())); err != nil {
		if isUniqueErr(err) {
			return fmt.Errorf("esse quadro já está ligado a outro projeto")
		}
		return fmt.Errorf("ligar quadro: %w", err)
	}
	for _, l := range lists {
		if err := insertTrelloListTx(tx, b.ProjectID, l); err != nil {
			return fmt.Errorf("gravar lista: %w", err)
		}
	}
	for _, m := range members {
		if err := insertTrelloMemberTx(tx, b.ProjectID, m); err != nil {
			return fmt.Errorf("gravar membro: %w", err)
		}
	}
	return tx.Commit()
}

// GetTrelloBoard devolve o vínculo do projeto (ErrNotFound se não houver).
func (s *Store) GetTrelloBoard(projectID int64) (domain.TrelloBoard, error) {
	var b domain.TrelloBoard
	var conflict, col, text, people, created string
	var imported sql.NullString
	err := s.DB.QueryRow(`SELECT project_id, account_id, board_id, board_name, send_enabled, dry_run, conflict_default, conflict_column, conflict_text, conflict_people, imported_at, created_at
		FROM trello_boards WHERE project_id=?`, projectID).
		Scan(&b.ProjectID, &b.AccountID, &b.BoardID, &b.BoardName, &b.SendEnabled, &b.DryRun, &conflict, &col, &text, &people, &imported, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return b, ErrNotFound
	}
	if err != nil {
		return b, err
	}
	b.Conflict = domain.ConflictRule(conflict)
	b.ConflictColumn = domain.ConflictRule(col)
	b.ConflictText = domain.ConflictRule(text)
	b.ConflictPeople = domain.ConflictRule(people)
	if imported.Valid && imported.String != "" {
		t, err := time.Parse(time.RFC3339Nano, imported.String)
		if err != nil {
			return b, err
		}
		b.ImportedAt = &t
	}
	if b.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
		return b, err
	}
	return b, nil
}

// ListTrelloLists devolve as listas do projeto na ordem de gravação.
func (s *Store) ListTrelloLists(projectID int64) ([]domain.TrelloList, error) {
	rows, err := s.DB.Query(`SELECT project_id, list_id, name, col, is_primary, closed FROM trello_lists WHERE project_id=? ORDER BY rowid`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.TrelloList{}
	for rows.Next() {
		var l domain.TrelloList
		var col sql.NullString
		if err := rows.Scan(&l.ProjectID, &l.ListID, &l.Name, &col, &l.Primary, &l.Closed); err != nil {
			return nil, err
		}
		if col.Valid {
			c := domain.Column(col.String)
			l.Column = &c
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// ListTrelloMembers devolve os membros do projeto na ordem de gravação.
func (s *Store) ListTrelloMembers(projectID int64) ([]domain.TrelloMember, error) {
	rows, err := s.DB.Query(`SELECT project_id, member_id, username, full_name, assignee FROM trello_members WHERE project_id=? ORDER BY rowid`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.TrelloMember{}
	for rows.Next() {
		var m domain.TrelloMember
		if err := rows.Scan(&m.ProjectID, &m.MemberID, &m.Username, &m.FullName, &m.Assignee); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// validGroupRule aceita vazio ("usar o padrão") ou uma regra conhecida.
func validGroupRule(r domain.ConflictRule) bool {
	return r == "" || domain.ValidConflictRule(r)
}

// SaveTrelloMaps grava só a coluna e a principal das listas, só o responsável
// dos membros e só as quatro regras de conflito. Rejeita coluna inválida, mais
// de uma principal na mesma coluna, principal sem coluna e regra inválida; nada
// é gravado nesses casos.
func (s *Store) SaveTrelloMaps(projectID int64, lists []domain.TrelloList, members []domain.TrelloMember, c domain.TrelloBoard) error {
	if !domain.ValidConflictRule(c.Conflict) {
		return fmt.Errorf("regra de conflito inválida: %q", c.Conflict)
	}
	for _, r := range []domain.ConflictRule{c.ConflictColumn, c.ConflictText, c.ConflictPeople} {
		if !validGroupRule(r) {
			return fmt.Errorf("regra de conflito inválida: %q", r)
		}
	}
	primaries := map[domain.Column]string{}
	for _, l := range lists {
		if l.Column != nil && !validColumn(*l.Column) {
			return fmt.Errorf("coluna inválida: %q", *l.Column)
		}
		if !l.Primary {
			continue
		}
		if l.Column == nil {
			return fmt.Errorf("a lista %s é principal mas não tem coluna", l.ListID)
		}
		if other, dup := primaries[*l.Column]; dup {
			return fmt.Errorf("duas listas principais na coluna %s (%s e %s)", *l.Column, other, l.ListID)
		}
		primaries[*l.Column] = l.ListID
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, l := range lists {
		res, err := tx.Exec(`UPDATE trello_lists SET col=?, is_primary=? WHERE project_id=? AND list_id=?`,
			nullableColumn(l.Column), l.Primary, projectID, l.ListID)
		if err != nil {
			return err
		}
		if err := requireAffected(res); err != nil {
			return fmt.Errorf("lista %s: %w", l.ListID, err)
		}
	}
	for _, m := range members {
		res, err := tx.Exec(`UPDATE trello_members SET assignee=? WHERE project_id=? AND member_id=?`, m.Assignee, projectID, m.MemberID)
		if err != nil {
			return err
		}
		if err := requireAffected(res); err != nil {
			return fmt.Errorf("membro %s: %w", m.MemberID, err)
		}
	}
	res, err := tx.Exec(`UPDATE trello_boards SET conflict_default=?, conflict_column=?, conflict_text=?, conflict_people=? WHERE project_id=?`,
		string(c.Conflict), string(c.ConflictColumn), string(c.ConflictText), string(c.ConflictPeople), projectID)
	if err != nil {
		return err
	}
	if err := requireAffected(res); err != nil {
		return err
	}
	return tx.Commit()
}

// SyncTrelloLists atualiza nome e "closed" das listas, acrescenta listas e
// membros novos como pendentes e preserva o mapa existente. Não apaga o que
// sumiu do Trello.
func (s *Store) SyncTrelloLists(projectID int64, lists []domain.TrelloList, members []domain.TrelloMember) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, l := range lists {
		if _, err := tx.Exec(`INSERT INTO trello_lists(project_id, list_id, name, col, is_primary, closed) VALUES (?, ?, ?, NULL, 0, ?)
			ON CONFLICT(project_id, list_id) DO UPDATE SET name=excluded.name, closed=excluded.closed`,
			projectID, l.ListID, l.Name, l.Closed); err != nil {
			return fmt.Errorf("sincronizar lista: %w", err)
		}
	}
	for _, m := range members {
		if _, err := tx.Exec(`INSERT INTO trello_members(project_id, member_id, username, full_name, assignee) VALUES (?, ?, ?, ?, '')
			ON CONFLICT(project_id, member_id) DO UPDATE SET username=excluded.username, full_name=excluded.full_name`,
			projectID, m.MemberID, m.Username, m.FullName); err != nil {
			return fmt.Errorf("sincronizar membro: %w", err)
		}
	}
	return tx.Commit()
}

// ImportTrelloCards cria os cards numa só transação; cartão cujo TrelloCardID
// já existe é pulado sem erro. Ao fim marca imported_at, desliga o envio e liga
// o ensaio. Se um card falhar, nada é gravado.
func (s *Store) ImportTrelloCards(projectID int64, items []TrelloImportItem) (created int, err error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	now := time.Now().UTC()
	for _, it := range items {
		var one int
		switch err := tx.QueryRow(`SELECT 1 FROM trello_cards WHERE trello_card_id=?`, it.TrelloCardID).Scan(&one); {
		case err == nil:
			continue
		case !errors.Is(err, sql.ErrNoRows):
			return 0, err
		}
		c := it.Card
		if c.Column == "" {
			c.Column = domain.Backlog
		}
		c.CreatedAt, c.UpdatedAt = now, now
		c, err := createCardTx(tx, c, now)
		if err != nil {
			return 0, err
		}
		if _, err := tx.Exec(`INSERT INTO trello_cards(card_id, project_id, trello_card_id, list_id, short_link, snapshot, synced_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			c.ID, projectID, it.TrelloCardID, it.ListID, it.ShortLink, it.Snapshot, fmtTime(now)); err != nil {
			return 0, fmt.Errorf("ligar cartão ao card: %w", err)
		}
		created++
	}
	res, err := tx.Exec(`UPDATE trello_boards SET imported_at=?, send_enabled=0, dry_run=1 WHERE project_id=?`, fmtTime(now), projectID)
	if err != nil {
		return 0, err
	}
	if err := requireAffected(res); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return created, nil
}

// TrelloLinkedCards devolve id do cartão no Trello -> id do card.
func (s *Store) TrelloLinkedCards(projectID int64) (map[string]int64, error) {
	rows, err := s.DB.Query(`SELECT trello_card_id, card_id FROM trello_cards WHERE project_id=?`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var tid string
		var id int64
		if err := rows.Scan(&tid, &id); err != nil {
			return nil, err
		}
		out[tid] = id
	}
	return out, rows.Err()
}

// DisconnectTrelloBoard apaga o vínculo, as listas, os membros e os
// trello_cards do projeto. Os cards ficam.
func (s *Store) DisconnectTrelloBoard(projectID int64) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := clearTrelloTx(tx, projectID); err != nil {
		return err
	}
	return tx.Commit()
}

// TrelloBoardsByAccount devolve os ids dos projetos cujo quadro usa a conta.
func (s *Store) TrelloBoardsByAccount(accountID int64) ([]int64, error) {
	rows, err := s.DB.Query(`SELECT project_id FROM trello_boards WHERE account_id=? ORDER BY project_id`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
