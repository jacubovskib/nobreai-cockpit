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
	CreatedBy int64 // 0 quando o convite veio da linha de comando (NULL no banco)
	ExpiresAt time.Time
	UsedAt    *time.Time
}

// CreateInvite grava um convite; o e-mail é guardado em minúsculas. by = 0
// grava created_by NULL (convite criado pela linha de comando).
func (s *Store) CreateInvite(email, role, tokenHash string, by int64, at, expires time.Time) error {
	var creator any
	if by != 0 {
		creator = by
	}
	_, err := s.DB.Exec(`INSERT INTO invites(email, role, token_hash, created_by, created_at, expires_at) VALUES (?,?,?,?,?,?)`,
		strings.ToLower(strings.TrimSpace(email)), role, tokenHash, creator, fmtTime(at), fmtTime(expires))
	return mapErr(err)
}

// InviteByHash busca um convite pelo hash do token (ErrNotFound se não houver).
func (s *Store) InviteByHash(tokenHash string) (Invite, error) {
	var i Invite
	var exp string
	var used sql.NullString
	var by sql.NullInt64
	err := s.DB.QueryRow(`SELECT id, email, role, created_by, expires_at, used_at FROM invites WHERE token_hash = ?`, tokenHash).
		Scan(&i.ID, &i.Email, &i.Role, &by, &exp, &used)
	if err != nil {
		return Invite{}, mapErr(err)
	}
	i.CreatedBy = by.Int64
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
		_ = s.DeleteSession(tokenHash) // limpeza oportunista; falhar aqui não muda a resposta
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

// RegisterLoginAttempt conta as tentativas do e-mail depois de `since`; se já
// houver o máximo (`limite`), recusa (false) sem gravar nada, para que tentativas
// bloqueadas não prolonguem o bloqueio. Caso contrário grava esta tentativa
// (true). Contar e inserir ocorrem numa só transação imediata, então
// requisições concorrentes não furam o limite.
func (s *Store) RegisterLoginAttempt(email string, at, since time.Time, limite int) (bool, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	permitido := false
	err := s.tx(func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM login_failures WHERE email = ? AND at > ?`,
			email, fmtTime(since)).Scan(&n); err != nil {
			return err
		}
		if n >= limite {
			return nil
		}
		permitido = true
		_, err := tx.Exec(`INSERT INTO login_failures(email, at) VALUES (?,?)`, email, fmtTime(at))
		return err
	})
	return permitido, err
}

// CompleteLogin apaga as tentativas do e-mail e cria a sessão, atomicamente.
func (s *Store) CompleteLogin(email, tokenHash string, memberID int64, at, expires time.Time) error {
	email = strings.ToLower(strings.TrimSpace(email))
	return s.tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM login_failures WHERE email = ?`, email); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO login_sessions(token_hash, member_id, created_at, expires_at) VALUES (?,?,?,?)`,
			tokenHash, memberID, fmtTime(at), fmtTime(expires))
		return mapErr(err)
	})
}
