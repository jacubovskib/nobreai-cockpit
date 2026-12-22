package store

import (
	"database/sql"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

// Gate é uma decisão pendente do orquestrador num card do time.
type Gate struct {
	ID        int64     `json:"id"`
	CardKey   string    `json:"card_key"`
	CardTitle string    `json:"card_title"`
	RunID     int64     `json:"run_id"`
	Step      string    `json:"step"`
	Title     string    `json:"title"`
	Version   int64     `json:"version"`
	Digest    string    `json:"digest"`
	Roles     []string  `json:"roles"`
	Pending   []string  `json:"pending"`
	Summary   string    `json:"summary"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

var gateDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

// CheckGate valida o que o dispositivo mandou antes de qualquer gravação.
func CheckGate(g syncproto.Gate) error {
	bad := func(msg string) error { return fmt.Errorf("%w: decisão pendente inválida: %s", ErrInvalid, msg) }
	if g.RunID <= 0 || g.Version <= 0 || !gateDigest.MatchString(g.Digest) {
		return bad("execução, versão ou hash")
	}
	if g.Step == "" || len(g.Step) > 40 || utf8.RuneCountInString(g.Title) > syncproto.MaxShort || utf8.RuneCountInString(g.Summary) > syncproto.MaxText {
		return bad("etapa, título ou resumo")
	}
	if len(g.Roles) == 0 || len(g.Pending) == 0 {
		return bad("sem papéis")
	}
	for _, list := range [][]string{g.Roles, g.Pending} {
		seen := map[string]bool{}
		for _, role := range list {
			if !slices.Contains(syncproto.GateRoles, role) || seen[role] {
				return bad("papel " + role)
			}
			seen[role] = true
		}
	}
	for _, role := range g.Pending {
		if !slices.Contains(g.Roles, role) {
			return bad("papel pendente fora dos exigidos")
		}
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

// PendingGates lista as decisões pendentes, da mais antiga para a mais nova.
func (s *Store) PendingGates() ([]Gate, error) {
	rows, err := s.DB.Query(`SELECT g.id, c.key, c.title, g.run_id, g.step, g.title, g.version, g.digest, g.roles, g.pending, g.summary, g.created_at, g.updated_at
 FROM orch_gates g JOIN cards c ON c.id = g.card_id WHERE g.state = 'pending' ORDER BY g.created_at, g.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Gate{}
	for rows.Next() {
		var g Gate
		var roles, pending, created, updated string
		if err := rows.Scan(&g.ID, &g.CardKey, &g.CardTitle, &g.RunID, &g.Step, &g.Title, &g.Version, &g.Digest, &roles, &pending, &g.Summary, &created, &updated); err != nil {
			return nil, err
		}
		g.Roles, g.Pending = strings.Split(roles, ","), strings.Split(pending, ",")
		g.CreatedAt, g.UpdatedAt = parseTime(created), parseTime(updated)
		out = append(out, g)
	}
	return out, rows.Err()
}
