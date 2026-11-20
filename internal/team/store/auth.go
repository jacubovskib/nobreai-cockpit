package store

import (
	"database/sql"
	"strings"
	"time"
)

// Invite é um convite pendente ou usado. Guarda só o hash do token.
type Invite struct {
	ID        int64
	Email     string
	Role      string
	CreatedBy int64
	ExpiresAt time.Time
	UsedAt    *time.Time
}

// CreateInvite grava um convite; o e-mail é guardado em minúsculas.
func (s *Store) CreateInvite(email, role, tokenHash string, by int64, at, expires time.Time) error {
	_, err := s.DB.Exec(`INSERT INTO invites(email, role, token_hash, created_by, created_at, expires_at) VALUES (?,?,?,?,?,?)`,
		strings.ToLower(strings.TrimSpace(email)), role, tokenHash, by, fmtTime(at), fmtTime(expires))
	return mapErr(err)
}

// InviteByHash busca um convite pelo hash do token (ErrNotFound se não houver).
func (s *Store) InviteByHash(tokenHash string) (Invite, error) {
	var i Invite
	var exp string
	var used sql.NullString
	err := s.DB.QueryRow(`SELECT id, email, role, created_by, expires_at, used_at FROM invites WHERE token_hash = ?`, tokenHash).
		Scan(&i.ID, &i.Email, &i.Role, &i.CreatedBy, &exp, &used)
	if err != nil {
		return Invite{}, mapErr(err)
	}
	i.ExpiresAt = parseTime(exp)
	i.UsedAt = parseTimePtr(used)
	return i, nil
}

// AcceptInvite consome o convite e cria o membro numa só transação. Erros:
// ErrNotFound (convite inexistente), ErrConflict (já usado, expirado em `at`
// ou e-mail já ocupado).
func (s *Store) AcceptInvite(tokenHash, name, passwordHash string, at time.Time) (Member, error) {
	var id int64
	err := s.tx(func(tx *sql.Tx) error {
		var email, role string
		err := tx.QueryRow(`SELECT email, role FROM invites WHERE token_hash = ?`, tokenHash).Scan(&email, &role)
		if err != nil {
			return mapErr(err)
		}
		res, err := tx.Exec(`UPDATE invites SET used_at = ? WHERE token_hash = ? AND used_at IS NULL AND expires_at > ?`,
			fmtTime(at), tokenHash, fmtTime(at))
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrConflict
		}
		res, err = tx.Exec(`INSERT INTO members(email, name, role, password_hash, created_at) VALUES (?,?,?,?,?)`,
			email, name, role, passwordHash, fmtTime(at))
		if err != nil {
			return mapErr(err)
		}
		id, _ = res.LastInsertId()
		return nil
	})
	if err != nil {
		return Member{}, err
	}
	return s.MemberByID(id)
}

// CreateSession grava uma sessão de login (só o hash do token).
func (s *Store) CreateSession(tokenHash string, memberID int64, at, expires time.Time) error {
	_, err := s.DB.Exec(`INSERT INTO login_sessions(token_hash, member_id, created_at, expires_at) VALUES (?,?,?,?)`,
		tokenHash, memberID, fmtTime(at), fmtTime(expires))
	return mapErr(err)
}

// SessionMember devolve o membro dono da sessão. Sessão inexistente, expirada
// em `now` ou de membro removido → ErrNotFound; a expirada é apagada.
func (s *Store) SessionMember(tokenHash string, now time.Time) (Member, error) {
	var memberID int64
	var exp string
	err := s.DB.QueryRow(`SELECT member_id, expires_at FROM login_sessions WHERE token_hash = ?`, tokenHash).Scan(&memberID, &exp)
	if err != nil {
		return Member{}, mapErr(err)
	}
	if !parseTime(exp).After(now) {
		s.DeleteSession(tokenHash)
		return Member{}, ErrNotFound
	}
	m, err := s.MemberByID(memberID)
	if err != nil {
		return Member{}, err
	}
	if m.RemovedAt != nil {
		return Member{}, ErrNotFound
	}
	return m, nil
}

// DeleteSession apaga uma sessão (não falha se ela não existir).
func (s *Store) DeleteSession(tokenHash string) error {
	_, err := s.DB.Exec(`DELETE FROM login_sessions WHERE token_hash = ?`, tokenHash)
	return err
}

// AddLoginFailure registra uma falha de login para o e-mail (em minúsculas).
func (s *Store) AddLoginFailure(email string, at time.Time) error {
	_, err := s.DB.Exec(`INSERT INTO login_failures(email, at) VALUES (?,?)`,
		strings.ToLower(strings.TrimSpace(email)), fmtTime(at))
	return err
}

// CountLoginFailures conta as falhas do e-mail depois de `since`.
func (s *Store) CountLoginFailures(email string, since time.Time) (int, error) {
	var n int
	err := s.DB.QueryRow(`SELECT COUNT(*) FROM login_failures WHERE email = ? AND at > ?`,
		strings.ToLower(strings.TrimSpace(email)), fmtTime(since)).Scan(&n)
	return n, err
}

// ClearLoginFailures apaga as falhas do e-mail.
func (s *Store) ClearLoginFailures(email string) error {
	_, err := s.DB.Exec(`DELETE FROM login_failures WHERE email = ?`, strings.ToLower(strings.TrimSpace(email)))
	return err
}
