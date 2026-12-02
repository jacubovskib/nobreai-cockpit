package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	// ErrPending: o código ainda não foi aprovado.
	ErrPending = errors.New("pendente")
	// ErrGone: o código venceu ou já foi usado.
	ErrGone = errors.New("vencido ou já usado")
)

// MaxPendingCodes é o teto de códigos de dispositivo pendentes ao mesmo tempo.
const MaxPendingCodes = 50

const userCodeAlphabet = "BCDFGHJKLMNPQRSTVWXZ"

// Device é uma máquina (nobred) autorizada a sincronizar em nome de um membro.
type Device struct {
	ID         int64      `json:"id"`
	MemberID   int64      `json:"member_id"`
	MemberName string     `json:"member_name"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"created_at"`
	LastSeenAt *time.Time `json:"last_seen_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
}

const deviceCols = `d.id, d.member_id, m.name, d.name, d.created_at, d.last_seen_at, d.revoked_at`

func scanDevice(sc interface{ Scan(...any) error }) (Device, error) {
	var d Device
	var created string
	var seen, revoked sql.NullString
	if err := sc.Scan(&d.ID, &d.MemberID, &d.MemberName, &d.Name, &created, &seen, &revoked); err != nil {
		return Device{}, mapErr(err)
	}
	d.CreatedAt = parseTime(created)
	d.LastSeenAt, d.RevokedAt = parseTimePtr(seen), parseTimePtr(revoked)
	return d, nil
}

// normUserCode aceita o código com ou sem hífen e em qualquer caixa; devolve
// XXXX-XXXX ou false se não for um código válido.
func normUserCode(s string) (string, bool) {
	s = strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(s))
	if len(s) != 8 {
		return "", false
	}
	for _, r := range s {
		if !strings.ContainsRune(userCodeAlphabet, r) {
			return "", false
		}
	}
	return s[:4] + "-" + s[4:], true
}

// StartDeviceCode registra um pedido de login de dispositivo. Apaga os vencidos
// antes; com MaxPendingCodes pendentes → ErrConflict. user_code repetido
// também dá ErrConflict (quem chama sorteia outro).
func (s *Store) StartDeviceCode(deviceCodeHash, userCode, name string, at, expires time.Time) error {
	uc, ok := normUserCode(userCode)
	if !ok {
		return fmt.Errorf("%w: código do dispositivo malformado", ErrInvalid)
	}
	if strings.TrimSpace(name) == "" || strings.ContainsAny(name, "\r\n") {
		return fmt.Errorf("%w: o nome do dispositivo não pode ser vazio", ErrInvalid)
	}
	if err := checkMax("nome do dispositivo", name, MaxName); err != nil {
		return err
	}
	return s.tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM device_codes WHERE expires_at <= ?`, fmtTime(at)); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM device_codes WHERE consumed_at IS NULL`).Scan(&n); err != nil {
			return err
		}
		if n >= MaxPendingCodes {
			return ErrConflict
		}
		_, err := tx.Exec(`INSERT INTO device_codes(device_code_hash, user_code, name, created_at, expires_at) VALUES (?,?,?,?,?)`,
			deviceCodeHash, uc, name, fmtTime(at), fmtTime(expires))
		return mapErr(err)
	})
}

// DeviceCodeInfo devolve o nome do dispositivo de um código ainda aberto
// (não vencido, não aprovado). Senão ErrNotFound.
func (s *Store) DeviceCodeInfo(userCode string, at time.Time) (string, error) {
	uc, ok := normUserCode(userCode)
	if !ok {
		return "", ErrNotFound
	}
	var name string
	err := s.DB.QueryRow(`SELECT name FROM device_codes WHERE user_code = ? AND expires_at > ? AND approved_at IS NULL`,
		uc, fmtTime(at)).Scan(&name)
	return name, mapErr(err)
}

// ApproveDeviceCode liga o código ao membro que aprovou. Vencido, já aprovado,
// inexistente ou membro removido → ErrNotFound.
func (s *Store) ApproveDeviceCode(userCode string, memberID int64, at time.Time) error {
	uc, ok := normUserCode(userCode)
	if !ok {
		return ErrNotFound
	}
	res, err := s.DB.Exec(`UPDATE device_codes SET member_id = ?, approved_at = ?
 WHERE user_code = ? AND expires_at > ? AND approved_at IS NULL
 AND EXISTS (SELECT 1 FROM members WHERE id = ? AND removed_at IS NULL)`,
		memberID, fmtTime(at), uc, fmtTime(at), memberID)
	if err != nil {
		return mapErr(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ExchangeDeviceCode troca o código aprovado pelo dispositivo (com o hash do
// token novo). Não aprovado → ErrPending; vencido, já usado ou membro removido
// → ErrGone; código desconhecido → ErrNotFound.
func (s *Store) ExchangeDeviceCode(deviceCodeHash, tokenHash string, at time.Time) (Device, Member, error) {
	var dev Device
	var mem Member
	err := s.tx(func(tx *sql.Tx) error {
		var id int64
		var name, expires string
		var memberID sql.NullInt64
		var approved, consumed sql.NullString
		err := tx.QueryRow(`SELECT id, name, expires_at, member_id, approved_at, consumed_at FROM device_codes WHERE device_code_hash = ?`,
			deviceCodeHash).Scan(&id, &name, &expires, &memberID, &approved, &consumed)
		if err != nil {
			return mapErr(err)
		}
		if consumed.Valid || expires <= fmtTime(at) {
			return ErrGone
		}
		if !approved.Valid {
			return ErrPending
		}
		mem, err = scanMember(tx.QueryRow(`SELECT `+memberCols+` FROM members WHERE id = ?`, memberID.Int64))
		if err != nil {
			return err
		}
		if mem.RemovedAt != nil {
			return ErrGone
		}
		if _, err := tx.Exec(`UPDATE device_codes SET consumed_at = ? WHERE id = ?`, fmtTime(at), id); err != nil {
			return err
		}
		res, err := tx.Exec(`INSERT INTO devices(member_id, name, token_hash, created_at) VALUES (?,?,?,?)`,
			mem.ID, name, tokenHash, fmtTime(at))
		if err != nil {
			return mapErr(err)
		}
		did, _ := res.LastInsertId()
		dev, err = scanDevice(tx.QueryRow(`SELECT `+deviceCols+` FROM devices d JOIN members m ON m.id = d.member_id WHERE d.id = ?`, did))
		return err
	})
	if err != nil {
		return Device{}, Member{}, err
	}
	return dev, mem, nil
}

// DeviceByToken autentica pelo hash do token e grava a última notícia.
// Revogado, membro removido ou desconhecido → ErrNotFound.
func (s *Store) DeviceByToken(tokenHash string, at time.Time) (Device, Member, error) {
	var dev Device
	var mem Member
	err := s.tx(func(tx *sql.Tx) error {
		var err error
		dev, err = scanDevice(tx.QueryRow(`SELECT `+deviceCols+` FROM devices d JOIN members m ON m.id = d.member_id
 WHERE d.token_hash = ? AND d.revoked_at IS NULL AND m.removed_at IS NULL`, tokenHash))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE devices SET last_seen_at = ? WHERE id = ?`, fmtTime(at), dev.ID); err != nil {
			return err
		}
		seen := at.UTC()
		dev.LastSeenAt = &seen
		mem, err = scanMember(tx.QueryRow(`SELECT `+memberCols+` FROM members WHERE id = ?`, dev.MemberID))
		return err
	})
	if err != nil {
		return Device{}, Member{}, err
	}
	return dev, mem, nil
}

// ListDevices lista todos os dispositivos, inclusive os revogados.
func (s *Store) ListDevices() ([]Device, error) {
	rows, err := s.DB.Query(`SELECT ` + deviceCols + ` FROM devices d JOIN members m ON m.id = d.member_id ORDER BY d.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Device{}
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// RevokeDevice revoga o dispositivo e para a sincronização dos cards dele;
// revogar de novo não muda as datas. Inexistente → ErrNotFound.
func (s *Store) RevokeDevice(id int64, at time.Time) error {
	return s.tx(func(tx *sql.Tx) error {
		res, err := tx.Exec(`UPDATE devices SET revoked_at = COALESCE(revoked_at, ?) WHERE id = ?`, fmtTime(at), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return stopDeviceCards(tx, `id = ?`, at, id)
	})
}

// TeamStatus conta os membros ativos e os dispositivos ativos (não revogados,
// de membro não removido) com notícia desde `since`.
func (s *Store) TeamStatus(since time.Time) (members, devicesSynced int, err error) {
	err = s.DB.QueryRow(`SELECT COUNT(*) FROM members WHERE removed_at IS NULL`).Scan(&members)
	if err != nil {
		return 0, 0, mapErr(err)
	}
	err = s.DB.QueryRow(`SELECT COUNT(*) FROM devices d JOIN members m ON m.id = d.member_id
 WHERE d.revoked_at IS NULL AND m.removed_at IS NULL AND d.last_seen_at >= ?`, fmtTime(since)).Scan(&devicesSynced)
	if err != nil {
		return 0, 0, mapErr(err)
	}
	return members, devicesSynced, nil
}
