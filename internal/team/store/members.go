package store

import (
	"database/sql"
	"fmt"
	"slices"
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
	// ApprovalRoles são as áreas em nome das quais o membro decide um gate do
	// orquestrador, em ordem fixa. Nunca nil.
	ApprovalRoles []string `json:"approval_roles"`
}

// ApprovalRoles é o conjunto fechado de papéis de aprovação, na ordem de exibição.
var ApprovalRoles = []string{"negocio", "produto", "tecnologia"}

const memberCols = `id, email, name, role, COALESCE(password_hash, ''), created_at, removed_at,
 (SELECT COALESCE(group_concat(role), '') FROM member_approval_roles WHERE member_id = members.id)`

func scanMember(sc interface{ Scan(...any) error }) (Member, error) {
	var m Member
	var created string
	var removed sql.NullString
	var roles string
	if err := sc.Scan(&m.ID, &m.Email, &m.Name, &m.Role, &m.PasswordHash, &created, &removed, &roles); err != nil {
		return Member{}, mapErr(err)
	}
	m.ApprovalRoles = []string{}
	for _, role := range ApprovalRoles {
		if slices.Contains(strings.Split(roles, ","), role) {
			m.ApprovalRoles = append(m.ApprovalRoles, role)
		}
	}
	m.CreatedAt = parseTime(created)
	m.RemovedAt = parseTimePtr(removed)
	return m, nil
}

// SetApprovalRoles substitui os papéis de aprovação de um membro ativo. Lista
// vazia remove todos. Papel fora do conjunto → ErrInvalid; membro removido ou
// inexistente → ErrNotFound.
func (s *Store) SetApprovalRoles(memberID int64, roles []string, by int64, at time.Time) (Member, error) {
	for _, role := range roles {
		if !slices.Contains(ApprovalRoles, role) {
			return Member{}, fmt.Errorf("%w: papel de aprovação desconhecido: %s", ErrInvalid, role)
		}
	}
	err := s.tx(func(tx *sql.Tx) error {
		var id int64
		if err := tx.QueryRow(`SELECT id FROM members WHERE id = ? AND removed_at IS NULL`, memberID).Scan(&id); err != nil {
			return mapErr(err)
		}
		if _, err := tx.Exec(`DELETE FROM member_approval_roles WHERE member_id = ?`, memberID); err != nil {
			return err
		}
		for _, role := range roles {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO member_approval_roles(member_id, role, granted_by, granted_at) VALUES (?,?,?,?)`,
				memberID, role, by, fmtTime(at)); err != nil {
				return err
			}
		}
		// Decisão ainda não entregue por um papel perdido deixa de valer.
		return voidRevoked(tx)
	})
	if err != nil {
		return Member{}, err
	}
	return s.MemberByID(memberID)
}

// CreateMember cria um membro; o e-mail é guardado em minúsculas e é único.
func (s *Store) CreateMember(email, name, role, passwordHash string, at time.Time) (Member, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if err := checkMemberName(name); err != nil {
		return Member{}, err
	}
	var id int64
	err := s.tx(func(tx *sql.Tx) error {
		res, err := tx.Exec(`INSERT INTO members(email, name, role, password_hash, created_at) VALUES (?,?,?,?,?)`,
			email, name, role, passwordHash, fmtTime(at))
		if err != nil {
			return mapErr(err)
		}
		id, _ = res.LastInsertId()
		return insertLocalIdentity(tx, id, email, at)
	})
	if err != nil {
		return Member{}, err
	}
	return s.MemberByID(id)
}

// insertLocalIdentity registra a identidade 'local' (e-mail e senha) do
// membro, com o id dele como subject. Idempotente: reativar um membro
// removido não duplica (UNIQUE(provider, subject)).
func insertLocalIdentity(tx *sql.Tx, memberID int64, email string, at time.Time) error {
	_, err := tx.Exec(`INSERT OR IGNORE INTO user_identities(member_id, provider, subject, email, created_at)
 VALUES (?, 'local', CAST(? AS TEXT), ?, ?)`, memberID, memberID, email, fmtTime(at))
	return err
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

// RemoveMember marca removed_at, tira o membro de responsável dos cards (cada
// card ganha uma mudança de responsável em card_changes, feita por `by` com a
// origem dada), revoga os dispositivos (os cards deles param de sincronizar), apaga as sessões de login e os IPs conhecidos dele e anula os
// convites pendentes criados por ele ou endereçados ao e-mail dele (vencem em
// `at`) e os links de redefinição de senha. Se era o PO, o time fica sem PO.
// Remover o único admin ativo → ErrConflict.
func (s *Store) RemoveMember(id, by int64, origin string, at time.Time) error {
	return s.tx(func(tx *sql.Tx) error {
		var role, email string
		if err := tx.QueryRow(`SELECT role, email FROM members WHERE id = ? AND removed_at IS NULL`, id).Scan(&role, &email); err != nil {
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
		ts := fmtTime(at)
		res, err := tx.Exec(`UPDATE members SET removed_at = ? WHERE id = ? AND removed_at IS NULL`, ts, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		if _, err := tx.Exec(`DELETE FROM member_approval_roles WHERE member_id = ?`, id); err != nil {
			return err
		}
		if err := voidRevoked(tx); err != nil {
			return err
		}
		// Primeiro coleta os cards (e fecha o cursor), depois grava.
		rows, err := tx.Query(`SELECT id FROM cards WHERE assignee_id = ? ORDER BY id`, id)
		if err != nil {
			return err
		}
		var cards []int64
		for rows.Next() {
			var c int64
			if err := rows.Scan(&c); err != nil {
				rows.Close()
				return err
			}
			cards = append(cards, c)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		old := fmt.Sprint(id)
		for _, c := range cards {
			if _, err := tx.Exec(`UPDATE cards SET assignee_id = NULL, assigned_by = NULL, assigned_at = NULL WHERE id = ?`, c); err != nil {
				return err
			}
			if _, err := addChange(tx, c, by, "assignee_id", old, "", origin, at); err != nil {
				return mapErr(err)
			}
		}
		// O PO removido deixa o time sem PO, para a configuração seguir salvável.
		if _, err := tx.Exec(`UPDATE settings SET po_member_id = NULL WHERE id = 1 AND po_member_id = ?`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM login_sessions WHERE member_id = ?`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE devices SET revoked_at = ? WHERE member_id = ? AND revoked_at IS NULL`, ts, id); err != nil {
			return err
		}
		if err := stopDeviceCards(tx, `member_id = ?`, at, id); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM login_known_ips WHERE member_id = ?`, id); err != nil {
			return err
		}
		// Convite anulado vence agora: o aceite responde como convite expirado.
		if _, err := tx.Exec(`UPDATE invites SET expires_at = ? WHERE used_at IS NULL AND expires_at > ? AND (created_by = ? OR email = ?)`,
			ts, ts, id, email); err != nil {
			return err
		}
		_, err = tx.Exec(`UPDATE password_resets SET expires_at = ? WHERE member_id = ? AND used_at IS NULL AND expires_at > ?`, ts, id, ts)
		return err
	})
}

// HasActiveAdmin diz se existe ao menos um admin não removido.
func (s *Store) HasActiveAdmin() (bool, error) {
	var n int
	err := s.DB.QueryRow(`SELECT COUNT(*) FROM members WHERE role = 'admin' AND removed_at IS NULL`).Scan(&n)
	return n > 0, err
}

// CreateFirstAdmin cria o primeiro admin, atomicamente: dentro da transação
// (imediata, então dois chamadores se serializam) confere que não há admin
// ativo, senão ErrConflict; e-mail de membro já existente → ErrInvalid. Cria também a identidade local e marca o IP como
// conhecido. Nome inválido → ErrInvalid. O e-mail vai para minúsculas.
func (s *Store) CreateFirstAdmin(email, name, passwordHash, ip string, at time.Time) (Member, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if err := checkMemberName(name); err != nil {
		return Member{}, err
	}
	var id int64
	err := s.tx(func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM members WHERE role = 'admin' AND removed_at IS NULL`).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return ErrConflict
		}
		// E-mail de membro que já existe não é corrida perdida: é dado
		// incorreto (o UNIQUE viraria ErrConflict).
		if err := tx.QueryRow(`SELECT COUNT(*) FROM members WHERE email = ?`, email).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return ErrInvalid
		}
		res, err := tx.Exec(`INSERT INTO members(email, name, role, password_hash, created_at) VALUES (?,?,'admin',?,?)`,
			email, name, passwordHash, fmtTime(at))
		if err != nil {
			return mapErr(err)
		}
		id, _ = res.LastInsertId()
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
