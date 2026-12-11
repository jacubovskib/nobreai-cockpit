package store

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

// Invite é um convite pendente ou usado. Guarda só o hash do token.
type Invite struct {
	ID        int64
	Email     string
	Role      string
	CreatedBy int64     // 0 quando o convite veio da linha de comando (NULL no banco)
	CreatedAt time.Time // só preenchido por ListPendingInvites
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

// ListPendingInvites lista os convites não usados e não expirados em `now`,
// os mais novos primeiro.
func (s *Store) ListPendingInvites(now time.Time) ([]Invite, error) {
	rows, err := s.DB.Query(`SELECT id, email, role, created_at, expires_at FROM invites
		WHERE used_at IS NULL AND expires_at > ? ORDER BY created_at DESC, id DESC`, fmtTime(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Invite{}
	for rows.Next() {
		var i Invite
		var created, exp string
		if err := rows.Scan(&i.ID, &i.Email, &i.Role, &created, &exp); err != nil {
			return nil, err
		}
		i.CreatedAt = parseTime(created)
		i.ExpiresAt = parseTime(exp)
		out = append(out, i)
	}
	return out, rows.Err()
}

// RevokeInvite apaga um convite ainda pendente em `now`. Inexistente, já usado
// ou expirado → ErrNotFound.
func (s *Store) RevokeInvite(id int64, now time.Time) error {
	res, err := s.DB.Exec(`DELETE FROM invites WHERE id = ? AND used_at IS NULL AND expires_at > ?`, id, fmtTime(now))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// AcceptInvite consome o convite e cria o membro numa só transação. Se o
// e-mail é de um membro removido, ele é reativado: removed_at volta a NULL e
// nome, senha e papel são os novos; id e histórico ficam. ip (chave de IP do
// cliente; vazio não grava) vira par conhecido, para o teto por e-mail não
// barrar o primeiro login. Erros: ErrNotFound (convite inexistente),
// ErrConflict (já usado, expirado em `at` ou e-mail de membro ativo),
// ErrInvalid (nome).
func (s *Store) AcceptInvite(tokenHash, name, passwordHash, ip string, at time.Time) (Member, error) {
	if err := checkMemberName(name); err != nil {
		return Member{}, err
	}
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
		var removed sql.NullString
		err = tx.QueryRow(`SELECT id, removed_at FROM members WHERE email = ?`, email).Scan(&id, &removed)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			res, err = tx.Exec(`INSERT INTO members(email, name, role, password_hash, created_at) VALUES (?,?,?,?,?)`,
				email, name, role, passwordHash, fmtTime(at))
			if err != nil {
				return mapErr(err)
			}
			id, _ = res.LastInsertId()
		case err != nil:
			return err
		case !removed.Valid:
			return ErrConflict // e-mail de membro ativo
		default:
			if _, err := tx.Exec(`UPDATE members SET removed_at = NULL, name = ?, role = ?, password_hash = ? WHERE id = ?`,
				name, role, passwordHash, id); err != nil {
				return err
			}
		}
		if err := insertLocalIdentity(tx, id, email, at); err != nil {
			return err
		}
		return marcaConhecido(tx, id, ip, at)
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

// KnownIPTTL: um par (membro, IP) sem login certo, aceite de convite ou
// redefinição de senha há mais que isso deixa de ser conhecido e é podado.
const KnownIPTTL = 90 * 24 * time.Hour

// loginBloqueado decide o limite de login em `at`, contando as tentativas
// depois de `since`: o par (e-mail, ip) com `porIP` ou mais está bloqueado; o
// e-mail com `porEmail` ou mais (somando todos os IPs) também, a menos que o
// par seja conhecido (login certo, convite ou reset desse IP nos últimos
// KnownIPTTL). Só lê.
func loginBloqueado(q querier, email, ip string, at, since time.Time, porIP, porEmail int) (bool, error) {
	desde := fmtTime(since)
	var nIP, nEmail int
	if err := q.QueryRow(`SELECT COUNT(*) FROM login_failures WHERE email = ? AND ip = ? AND at > ?`,
		email, ip, desde).Scan(&nIP); err != nil {
		return false, err
	}
	if nIP >= porIP {
		return true, nil
	}
	if err := q.QueryRow(`SELECT COUNT(*) FROM login_failures WHERE email = ? AND at > ?`,
		email, desde).Scan(&nEmail); err != nil {
		return false, err
	}
	if nEmail < porEmail {
		return false, nil
	}
	conhecido, err := parConhecido(q, email, ip, at)
	return !conhecido, err
}

// parConhecido diz se o par (e-mail de membro ativo, ip) teve login certo,
// convite aceito ou redefinição de senha nos últimos KnownIPTTL antes de `at`.
func parConhecido(q querier, email, ip string, at time.Time) (bool, error) {
	var n int
	if err := q.QueryRow(`SELECT COUNT(*) FROM login_known_ips k JOIN members m ON m.id = k.member_id
		WHERE m.email = ? AND m.removed_at IS NULL AND k.ip = ? AND k.last_seen > ?`,
		email, ip, fmtTime(at.Add(-KnownIPTTL))).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// LoginKnownIP diz, sem gravar nada, se o par (e-mail, ip) é conhecido em `at`
// (veja parConhecido). O login usa para deixar passar quem já entrou desse IP
// quando o limite global está vazio.
func (s *Store) LoginKnownIP(email, ip string, at time.Time) (bool, error) {
	return parConhecido(s.DB, strings.ToLower(strings.TrimSpace(email)), ip, at)
}

// LoginBlocked diz, sem gravar nada, se a próxima tentativa do par seria
// recusada (mesma regra de RegisterLoginAttempt). Serve para recusar antes de
// ocupar uma vaga de bcrypt; a decisão que vale é a de RegisterLoginAttempt.
func (s *Store) LoginBlocked(email, ip string, at, since time.Time, porIP, porEmail int) (bool, error) {
	return loginBloqueado(s.DB, strings.ToLower(strings.TrimSpace(email)), ip, at, since, porIP, porEmail)
}

// RegisterLoginAttempt conta as tentativas depois de `since`: as do par
// (e-mail, ip) e as do e-mail vindas de qualquer IP (o teto por e-mail não vale
// para par conhecido, veja loginBloqueado). Se o limite já foi atingido,
// recusa (false) sem gravar nada, para que tentativas bloqueadas não prolonguem
// o bloqueio. Caso contrário apaga as linhas fora da janela (at <= since) e
// grava esta tentativa (true). Tudo numa só transação imediata: requisições
// concorrentes não furam o limite.
func (s *Store) RegisterLoginAttempt(email, ip string, at, since time.Time, porIP, porEmail int) (bool, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	permitido := false
	err := s.tx(func(tx *sql.Tx) error {
		bloq, err := loginBloqueado(tx, email, ip, at, since, porIP, porEmail)
		if err != nil || bloq {
			return err
		}
		permitido = true
		if _, err := tx.Exec(`DELETE FROM login_failures WHERE at <= ?`, fmtTime(since)); err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO login_failures(email, ip, at) VALUES (?,?,?)`, email, ip, fmtTime(at))
		return err
	})
	return permitido, err
}

// marcaConhecido grava o par (membro, ip) como conhecido em `at`, podando os
// vencidos. ip vazio não grava nada.
func marcaConhecido(tx *sql.Tx, memberID int64, ip string, at time.Time) error {
	if ip == "" {
		return nil
	}
	if _, err := tx.Exec(`DELETE FROM login_known_ips WHERE last_seen <= ?`, fmtTime(at.Add(-KnownIPTTL))); err != nil {
		return err
	}
	_, err := tx.Exec(`INSERT INTO login_known_ips(member_id, ip, last_seen) VALUES (?,?,?)
		ON CONFLICT(member_id, ip) DO UPDATE SET last_seen = excluded.last_seen`, memberID, ip, fmtTime(at))
	return err
}

// CompleteLogin apaga as tentativas do par (e-mail, ip), marca o par
// (membro, ip) como conhecido (podando os vencidos) e cria a sessão,
// atomicamente. As falhas de outros IPs ficam: o login do dono não zera o
// contador de quem tenta adivinhar a senha de outro lugar.
func (s *Store) CompleteLogin(email, ip, tokenHash string, memberID int64, at, expires time.Time) error {
	email = strings.ToLower(strings.TrimSpace(email))
	return s.tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM login_failures WHERE email = ? AND ip = ?`, email, ip); err != nil {
			return err
		}
		if err := marcaConhecido(tx, memberID, ip, at); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO login_sessions(token_hash, member_id, created_at, expires_at) VALUES (?,?,?,?)`,
			tokenHash, memberID, fmtTime(at), fmtTime(expires))
		return mapErr(err)
	})
}

// PasswordReset é um link de redefinição de senha. Guarda só o hash do token.
type PasswordReset struct {
	MemberID  int64
	ExpiresAt time.Time
	UsedAt    *time.Time
}

// CreatePasswordReset grava um link de redefinição para um membro ativo
// (removido ou inexistente → ErrNotFound) e anula os links anteriores dele
// ainda não usados: só o mais novo vale.
func (s *Store) CreatePasswordReset(tokenHash string, memberID int64, at, expires time.Time) error {
	return s.tx(func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM members WHERE id = ? AND removed_at IS NULL`, memberID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		ts := fmtTime(at)
		if _, err := tx.Exec(`UPDATE password_resets SET expires_at = ? WHERE member_id = ? AND used_at IS NULL AND expires_at > ?`,
			ts, memberID, ts); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO password_resets(token_hash, member_id, created_at, expires_at) VALUES (?,?,?,?)`,
			tokenHash, memberID, ts, fmtTime(expires))
		return mapErr(err)
	})
}

// PasswordResetByHash busca um link de redefinição (ErrNotFound se não houver).
func (s *Store) PasswordResetByHash(tokenHash string) (PasswordReset, error) {
	var r PasswordReset
	var exp string
	var used sql.NullString
	err := s.DB.QueryRow(`SELECT member_id, expires_at, used_at FROM password_resets WHERE token_hash = ?`, tokenHash).
		Scan(&r.MemberID, &exp, &used)
	if err != nil {
		return PasswordReset{}, mapErr(err)
	}
	r.ExpiresAt = parseTime(exp)
	r.UsedAt = parseTimePtr(used)
	return r, nil
}

// ResetPassword consome o link, troca a senha, apaga todas as sessões do
// membro, as tentativas de login do e-mail dele e os IPs conhecidos dele,
// grava ip (chave de IP de quem usou o link; vazio não grava) como par
// conhecido e abre a sessão nova, numa só transação. Link inexistente →
// ErrNotFound; já usado, vencido em `at` ou de membro removido → ErrConflict.
func (s *Store) ResetPassword(tokenHash, passwordHash, sessionHash, ip string, at, sessionExpires time.Time) (Member, error) {
	var id int64
	err := s.tx(func(tx *sql.Tx) error {
		if err := tx.QueryRow(`SELECT member_id FROM password_resets WHERE token_hash = ?`, tokenHash).Scan(&id); err != nil {
			return mapErr(err)
		}
		ts := fmtTime(at)
		res, err := tx.Exec(`UPDATE password_resets SET used_at = ? WHERE token_hash = ? AND used_at IS NULL AND expires_at > ?`,
			ts, tokenHash, ts)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrConflict
		}
		var email string
		var removed sql.NullString
		if err := tx.QueryRow(`SELECT email, removed_at FROM members WHERE id = ?`, id).Scan(&email, &removed); err != nil {
			return mapErr(err)
		}
		if removed.Valid {
			return ErrConflict
		}
		if _, err := tx.Exec(`UPDATE members SET password_hash = ? WHERE id = ?`, passwordHash, id); err != nil {
			return err
		}
		if err := insertLocalIdentity(tx, id, email, at); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM login_sessions WHERE member_id = ?`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM login_failures WHERE email = ?`, email); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM login_known_ips WHERE member_id = ?`, id); err != nil {
			return err
		}
		if err := marcaConhecido(tx, id, ip, at); err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO login_sessions(token_hash, member_id, created_at, expires_at) VALUES (?,?,?,?)`,
			sessionHash, id, ts, fmtTime(sessionExpires))
		return mapErr(err)
	})
	if err != nil {
		return Member{}, err
	}
	return s.MemberByID(id)
}
