package store

import (
	"database/sql"
	"strings"
	"time"
)

// Member é um integrante do time.
type Member struct {
	ID           int64      `json:"id"`
	Email        string     `json:"email"`
	Name         string     `json:"name"`
	Role         string     `json:"role"`
	CreatedAt    time.Time  `json:"created_at"`
	RemovedAt    *time.Time `json:"removed_at"`
	PasswordHash string     `json:"-"`
}

const memberCols = `id, email, name, role, password_hash, created_at, removed_at`

func scanMember(sc interface{ Scan(...any) error }) (Member, error) {
	var m Member
	var created string
	var removed sql.NullString
	if err := sc.Scan(&m.ID, &m.Email, &m.Name, &m.Role, &m.PasswordHash, &created, &removed); err != nil {
		return Member{}, mapErr(err)
	}
	m.CreatedAt = parseTime(created)
	m.RemovedAt = parseTimePtr(removed)
	return m, nil
}

// CreateMember cria um membro; o e-mail é guardado em minúsculas e é único.
func (s *Store) CreateMember(email, name, role, passwordHash string, at time.Time) (Member, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	res, err := s.DB.Exec(`INSERT INTO members(email, name, role, password_hash, created_at) VALUES (?,?,?,?,?)`,
		email, name, role, passwordHash, fmtTime(at))
	if err != nil {
		return Member{}, mapErr(err)
	}
	id, _ := res.LastInsertId()
	return s.MemberByID(id)
}

// MemberByEmail busca por e-mail (comparado em minúsculas). Devolve também
// membros removidos: quem autentica deve checar RemovedAt.
func (s *Store) MemberByEmail(email string) (Member, error) {
	return scanMember(s.DB.QueryRow(`SELECT `+memberCols+` FROM members WHERE email = ?`,
		strings.ToLower(strings.TrimSpace(email))))
}

// MemberByID busca por id (inclui removidos).
func (s *Store) MemberByID(id int64) (Member, error) {
	return scanMember(s.DB.QueryRow(`SELECT `+memberCols+` FROM members WHERE id = ?`, id))
}

// ListMembers lista os membros ativos.
func (s *Store) ListMembers() ([]Member, error) {
	rows, err := s.DB.Query(`SELECT ` + memberCols + ` FROM members WHERE removed_at IS NULL ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Member{}
	for rows.Next() {
		m, err := scanMember(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// RemoveMember marca removed_at, tira o membro de responsável dos cards e
// apaga as sessões de login dele. Remover o único admin ativo → ErrConflict.
func (s *Store) RemoveMember(id int64, at time.Time) error {
	return s.tx(func(tx *sql.Tx) error {
		var role string
		if err := tx.QueryRow(`SELECT role FROM members WHERE id = ? AND removed_at IS NULL`, id).Scan(&role); err != nil {
			return mapErr(err)
		}
		if role == "admin" {
			var outros int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM members WHERE role = 'admin' AND removed_at IS NULL AND id <> ?`, id).Scan(&outros); err != nil {
				return err
			}
			if outros == 0 {
				return ErrConflict
			}
		}
		res, err := tx.Exec(`UPDATE members SET removed_at = ? WHERE id = ? AND removed_at IS NULL`, fmtTime(at), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		if _, err := tx.Exec(`UPDATE cards SET assignee_id = NULL, assigned_by = NULL, assigned_at = NULL WHERE assignee_id = ?`, id); err != nil {
			return err
		}
		_, err = tx.Exec(`DELETE FROM login_sessions WHERE member_id = ?`, id)
		return err
	})
}
