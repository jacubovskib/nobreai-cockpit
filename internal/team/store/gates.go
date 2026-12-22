package store

import (
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

// Gate é uma decisão pendente do orquestrador num card do time.
type Gate struct {
	ID        int64    `json:"id"`
	CardKey   string   `json:"card_key"`
	CardTitle string   `json:"card_title"`
	RunID     int64    `json:"run_id"`
	Step      string   `json:"step"`
	Title     string   `json:"title"`
	Version   int64    `json:"version"`
	Digest    string   `json:"digest"`
	Roles     []string `json:"roles"`
	Pending   []string `json:"pending"`
	Summary   string   `json:"summary"`
	// Decisions são as já tomadas aqui; Missing é Pending menos elas.
	Decisions []GateDecision `json:"decisions"`
	Missing   []string       `json:"missing"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
}

// CheckGate valida o que o dispositivo mandou antes de qualquer gravação.
func CheckGate(g syncproto.Gate) error {
	if err := g.Check(); err != nil {
		return fmt.Errorf("%w: decisão pendente inválida: %s", ErrInvalid, err)
	}
	return nil
}

// ApplyGate grava a decisão pendente que veio no retrato do card. nil encerra
// a que houver. Reenvio igual não cria linha nova; outra execução, etapa ou
// hash encerra a anterior. Uma decisão encerrada volta a ficar pendente se o
// nobred a reenviar (execução pausada e retomada, por exemplo); versão mais
// antiga que a gravada é ignorada.
func (s *Store) ApplyGate(cardID int64, g *syncproto.Gate, at time.Time) error {
	if g != nil {
		if err := CheckGate(*g); err != nil {
			return err
		}
	}
	ts := fmtTime(at)
	return s.tx(func(tx *sql.Tx) error {
		if g == nil {
			_, err := tx.Exec(`UPDATE orch_gates SET state = 'closed', updated_at = ? WHERE card_id = ? AND state = 'pending'`, ts, cardID)
			return err
		}
		if _, err := tx.Exec(`UPDATE orch_gates SET state = 'closed', updated_at = ?
 WHERE card_id = ? AND state = 'pending' AND NOT (run_id = ? AND step = ? AND digest = ?)`, ts, cardID, g.RunID, g.Step, g.Digest); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO orch_gates(card_id, run_id, step, title, version, digest, roles, pending, summary, created_at, updated_at)
 VALUES (?,?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT(card_id, run_id, step, digest) DO UPDATE SET
  state = 'pending', version = excluded.version, pending = excluded.pending, title = excluded.title, summary = excluded.summary, updated_at = excluded.updated_at
 WHERE excluded.version >= orch_gates.version
  AND (orch_gates.state <> 'pending' OR excluded.version <> orch_gates.version OR excluded.pending <> orch_gates.pending)`,
			cardID, g.RunID, g.Step, g.Title, g.Version, g.Digest, strings.Join(g.Roles, ","), strings.Join(g.Pending, ","), g.Summary, ts, ts)
		return err
	})
}

// GateDecision é uma decisão tomada na web do time sobre um gate.
type GateDecision struct {
	ID         int64     `json:"id"`
	Role       string    `json:"role"`
	Action     string    `json:"action"`
	Comment    string    `json:"comment"`
	MemberID   int64     `json:"member_id"`
	MemberName string    `json:"member_name"`
	DecidedAt  time.Time `json:"decided_at"`
	Delivered  bool      `json:"delivered"`
	Outcome    string    `json:"outcome"`
}

// MaxDecisionComment é o teto, em bytes, da justificativa de uma decisão.
const MaxDecisionComment = 4000

// gateLive restringe aos gates que ainda podem ser decididos: pendentes, de
// card cujo dispositivo dono segue ativo e sincronizando. Dispositivo revogado
// (o que inclui membro removido) ou projeto desligado deixam o gate órfão.
const gateLive = ` FROM orch_gates g JOIN cards c ON c.id = g.card_id JOIN devices d ON d.id = c.owner_device_id
 WHERE g.state = 'pending' AND d.revoked_at IS NULL AND c.sync_stopped_at IS NULL`

// voidRevoked apaga decisões ainda não entregues de quem perdeu o papel ou
// saiu do time: o papel volta a ficar em aberto para outra pessoa decidir.
func voidRevoked(tx *sql.Tx) error {
	_, err := tx.Exec(`DELETE FROM orch_decisions WHERE delivered_at IS NULL AND NOT EXISTS (
 SELECT 1 FROM members m JOIN member_approval_roles r ON r.member_id = m.id
 WHERE m.id = orch_decisions.member_id AND m.removed_at IS NULL AND r.role = orch_decisions.role)`)
	return err
}

// PendingGates lista os gates que ainda podem ser decididos, do mais antigo
// para o mais novo, com as decisões já tomadas. Só lê: a decisão de quem
// perdeu o papel é apagada na hora em que o papel muda.
func (s *Store) PendingGates() ([]Gate, error) {
	out := []Gate{}
	err := s.tx(func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT g.id, c.key, c.title, g.run_id, g.step, g.title, g.version, g.digest, g.roles, g.pending, g.summary, g.created_at, g.updated_at` +
			gateLive + ` ORDER BY g.created_at, g.id`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var g Gate
			var roles, pending, created, updated string
			if err := rows.Scan(&g.ID, &g.CardKey, &g.CardTitle, &g.RunID, &g.Step, &g.Title, &g.Version, &g.Digest, &roles, &pending, &g.Summary, &created, &updated); err != nil {
				return err
			}
			g.Roles, g.Pending = strings.Split(roles, ","), strings.Split(pending, ",")
			g.CreatedAt, g.UpdatedAt = parseTime(created), parseTime(updated)
			g.Decisions, g.Missing = []GateDecision{}, []string{}
			out = append(out, g)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		for i := range out {
			ds, err := tx.Query(`SELECT d.id, d.role, d.action, d.comment, d.member_id, m.name, d.decided_at, d.delivered_at IS NOT NULL, d.outcome
 FROM orch_decisions d JOIN members m ON m.id = d.member_id WHERE d.gate_id = ? ORDER BY d.id`, out[i].ID)
			if err != nil {
				return err
			}
			decided := map[string]bool{}
			for ds.Next() {
				var d GateDecision
				var at string
				if err := ds.Scan(&d.ID, &d.Role, &d.Action, &d.Comment, &d.MemberID, &d.MemberName, &at, &d.Delivered, &d.Outcome); err != nil {
					ds.Close()
					return err
				}
				d.DecidedAt = parseTime(at)
				// Decisão que chegou tarde não ocupa o papel: outra pode ser tomada.
				decided[d.Role] = decided[d.Role] || d.Outcome != "stale"
				out[i].Decisions = append(out[i].Decisions, d)
			}
			if err := ds.Err(); err != nil {
				ds.Close()
				return err
			}
			ds.Close()
			for _, role := range out[i].Pending {
				if !decided[role] {
					out[i].Missing = append(out[i].Missing, role)
				}
			}
		}
		return nil
	})
	return out, err
}

// DecideGate grava a decisão de um membro em nome de um papel. Exige que o
// gate ainda possa ser decidido, que o hash seja o que a pessoa viu, que o
// papel esteja pendente e sem decisão e que o membro tenha esse papel agora.
// Pedir ajuste exige justificativa.
func (s *Store) DecideGate(gateID int64, me Member, role, action, digest, comment string, at time.Time) error {
	comment = strings.TrimSpace(comment)
	if action != "approve" && action != "adjust" {
		return fmt.Errorf("%w: ação desconhecida", ErrInvalid)
	}
	if action == "adjust" && comment == "" {
		return fmt.Errorf("%w: pedir ajuste exige justificativa", ErrInvalid)
	}
	// O limite é em bytes, o mesmo que o nobred aplica ao gravar a decisão.
	if len(comment) > MaxDecisionComment {
		return fmt.Errorf("%w: justificativa longa demais", ErrInvalid)
	}
	return s.tx(func(tx *sql.Tx) error {
		if err := voidRevoked(tx); err != nil {
			return err
		}
		var current, pending string
		if err := tx.QueryRow(`SELECT g.digest, g.pending`+gateLive+` AND g.id = ?`, gateID).Scan(&current, &pending); err != nil {
			return mapErr(err)
		}
		if current != digest {
			return fmt.Errorf("%w: a entrega mudou; recarregue antes de decidir", ErrConflict)
		}
		if !slices.Contains(strings.Split(pending, ","), role) {
			return fmt.Errorf("%w: este papel não está pendente", ErrConflict)
		}
		var has int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM members m JOIN member_approval_roles r ON r.member_id = m.id
 WHERE m.id = ? AND m.removed_at IS NULL AND r.role = ?`, me.ID, role).Scan(&has); err != nil {
			return err
		}
		if has == 0 {
			return ErrForbidden
		}
		// Uma decisão vencida dá lugar à nova, com outro id para o nobred.
		if _, err := tx.Exec(`DELETE FROM orch_decisions WHERE gate_id = ? AND role = ? AND outcome = 'stale'`, gateID, role); err != nil {
			return err
		}
		res, err := tx.Exec(`INSERT INTO orch_decisions(gate_id, role, action, comment, member_id, decided_at) VALUES (?,?,?,?,?,?)
 ON CONFLICT(gate_id, role) DO NOTHING`, gateID, role, action, comment, me.ID, fmtTime(at))
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return fmt.Errorf("%w: este papel já decidiu", ErrConflict)
		}
		return nil
	})
}

// DecisionsForDevice lista as decisões ainda não confirmadas dos cards deste
// dispositivo. Reconfere o papel de quem decidiu: decisão de quem o perdeu é
// apagada e não desce.
func (s *Store) DecisionsForDevice(deviceID int64) ([]syncproto.GateDecision, error) {
	out := []syncproto.GateDecision{}
	err := s.tx(func(tx *sql.Tx) error {
		if err := voidRevoked(tx); err != nil {
			return err
		}
		rows, err := tx.Query(`SELECT x.id, c.local_card_id, g.run_id, g.step, g.digest, x.role, x.action, x.comment, x.member_id, m.name
 FROM orch_decisions x JOIN orch_gates g ON g.id = x.gate_id JOIN cards c ON c.id = g.card_id JOIN members m ON m.id = x.member_id
 WHERE x.delivered_at IS NULL AND c.owner_device_id = ? AND c.sync_stopped_at IS NULL ORDER BY x.id`, deviceID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var d syncproto.GateDecision
			if err := rows.Scan(&d.ID, &d.LocalID, &d.RunID, &d.Step, &d.Digest, &d.Role, &d.Action, &d.Comment, &d.MemberID, &d.MemberName); err != nil {
				return err
			}
			out = append(out, d)
		}
		return rows.Err()
	})
	return out, err
}

// AckDecision grava o que o nobred fez com a decisão. Só o dispositivo dono do
// card confirma; repetir a mesma confirmação não muda nada.
func (s *Store) AckDecision(id, deviceID int64, outcome string, at time.Time) error {
	if outcome != "applied" && outcome != "stale" {
		return fmt.Errorf("%w: resultado desconhecido", ErrInvalid)
	}
	return s.tx(func(tx *sql.Tx) error {
		var delivered sql.NullString
		if err := tx.QueryRow(`SELECT x.delivered_at FROM orch_decisions x JOIN orch_gates g ON g.id = x.gate_id JOIN cards c ON c.id = g.card_id
 WHERE x.id = ? AND c.owner_device_id = ?`, id, deviceID).Scan(&delivered); err != nil {
			return mapErr(err)
		}
		if delivered.Valid {
			return nil
		}
		_, err := tx.Exec(`UPDATE orch_decisions SET delivered_at = ?, outcome = ? WHERE id = ?`, fmtTime(at), outcome, id)
		return err
	})
}
