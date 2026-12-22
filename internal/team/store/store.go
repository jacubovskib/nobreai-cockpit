// Package store implementa a persistência SQLite do servidor do time
// (nobre-team). É independente do store do daemon local.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

var (
	// ErrNotFound: o registro não existe.
	ErrNotFound = errors.New("não encontrado")
	// ErrConflict: unicidade violada ou transição inválida.
	ErrConflict = errors.New("conflito")
	// ErrInvalid: entrada vazia ou malformada.
	ErrInvalid = errors.New("entrada inválida")
	// ErrForbidden: o membro não tem o papel exigido para a ação.
	ErrForbidden = errors.New("sem permissão")
)

// Store encapsula a conexão com o banco.
type Store struct {
	DB *sql.DB
}

// Open cria o diretório, abre o banco e aplica as migrações pendentes.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("criar diretório do banco: %w", err)
	}
	// Mesmo DSN do store local: _txlock=immediate evita SQLITE_BUSY ao
	// promover leitura a escrita.
	dsn := "file:" + path + "?_txlock=immediate&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("abrir banco: %w", err)
	}
	s := &Store{DB: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close fecha a conexão.
func (s *Store) Close() error { return s.DB.Close() }

func (s *Store) migrate() error { return s.migrateUpTo(math.MaxInt) }

type migration struct {
	version int
	name    string
}

// noForeignKeysMarker na primeira linha pede que a migração rode sem FK
// (reconstrução de tabela referenciada por outras).
const noForeignKeysMarker = "-- nobre:foreign_keys=off"

// migrateUpTo aplica as migrações pendentes até a versão limit (inclusive).
func (s *Store) migrateUpTo(limit int) error {
	entries, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		return err
	}
	var ms []migration
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".sql") {
			continue
		}
		prefix, _, ok := strings.Cut(name, "_")
		v, err := strconv.Atoi(prefix)
		if !ok || err != nil {
			return fmt.Errorf("migração com nome inválido: %s", name)
		}
		ms = append(ms, migration{v, name})
	}
	sort.Slice(ms, func(i, j int) bool { return ms[i].version < ms[j].version })

	var current int
	if err := s.DB.QueryRow(`PRAGMA user_version`).Scan(&current); err != nil {
		return fmt.Errorf("ler user_version: %w", err)
	}
	for _, m := range ms {
		if m.version <= current || m.version > limit {
			continue
		}
		body, err := migrationsFS.ReadFile("migrations/" + m.name)
		if err != nil {
			return err
		}
		if strings.HasPrefix(string(body), noForeignKeysMarker) {
			if err := s.applyWithoutFK(m, string(body)); err != nil {
				return err
			}
			continue
		}
		tx, err := s.DB.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(string(body)); err != nil {
			tx.Rollback()
			return fmt.Errorf("migração %s: %w", m.name, err)
		}
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", m.version)); err != nil {
			tx.Rollback()
			return fmt.Errorf("migração %s: user_version: %w", m.name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("migração %s: %w", m.name, err)
		}
	}
	return nil
}

// applyWithoutFK aplica uma migração com foreign_keys=OFF. O PRAGMA só vale
// fora de transação, então tudo roda numa conexão dedicada: PRAGMA, BEGIN, o
// corpo, foreign_key_check e COMMIT. Se a checagem achar violações, aborta.
func (s *Store) applyWithoutFK(m migration, body string) (err error) {
	ctx := context.Background()
	conn, err := s.DB.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys=OFF`); err != nil {
		return fmt.Errorf("migração %s: desligar FK: %w", m.name, err)
	}
	// Religa a FK em qualquer saída: a conexão volta ao pool.
	defer func() {
		if _, e := conn.ExecContext(ctx, `PRAGMA foreign_keys=ON`); e != nil && err == nil {
			err = fmt.Errorf("migração %s: religar FK: %w", m.name, e)
		}
	}()
	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return fmt.Errorf("migração %s: %w", m.name, err)
	}
	committed := false
	defer func() {
		if !committed {
			conn.ExecContext(ctx, `ROLLBACK`)
		}
	}()
	if _, err := conn.ExecContext(ctx, body); err != nil {
		return fmt.Errorf("migração %s: %w", m.name, err)
	}
	if _, err := conn.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", m.version)); err != nil {
		return fmt.Errorf("migração %s: user_version: %w", m.name, err)
	}
	rows, err := conn.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return fmt.Errorf("migração %s: foreign_key_check: %w", m.name, err)
	}
	violations := rows.Next()
	rows.Close()
	if violations {
		return fmt.Errorf("migração %s: foreign_key_check encontrou violações", m.name)
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return fmt.Errorf("migração %s: %w", m.name, err)
	}
	committed = true
	return nil
}

// tx roda fn numa transação (imediata); desfaz se fn devolver erro.
func (s *Store) tx(fn func(tx *sql.Tx) error) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// querier é o que *sql.DB e *sql.Tx têm em comum.
type querier interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
	Exec(query string, args ...any) (sql.Result, error)
}

// timeLayout tem largura fixa (9 casas): a ordem lexical do texto é a ordem
// cronológica, então comparações em SQL funcionam.
const timeLayout = "2006-01-02T15:04:05.000000000Z"

// fmtTime grava um horário em UTC com largura fixa.
func fmtTime(t time.Time) string { return t.UTC().Format(timeLayout) }

func parseTime(s string) time.Time {
	// RFC3339Nano também aceita o layout de largura fixa.
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

func parseTimePtr(s sql.NullString) *time.Time {
	if !s.Valid {
		return nil
	}
	t := parseTime(s.String)
	return &t
}

func nullTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return fmtTime(*t)
}

func ptrInt(n sql.NullInt64) *int64 {
	if !n.Valid {
		return nil
	}
	v := n.Int64
	return &v
}

// mapErr traduz violação de unicidade em ErrConflict e ausência de linha em
// ErrNotFound.
func mapErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, sql.ErrNoRows):
		return ErrNotFound
	case strings.Contains(err.Error(), "UNIQUE constraint failed"):
		return ErrConflict
	case strings.Contains(err.Error(), "FOREIGN KEY constraint failed"):
		// projeto, responsável, card ou membro inexistente
		return ErrNotFound
	}
	return err
}

// Settings devolve o nome do time e o prefixo das chaves de card.
func (s *Store) Settings() (name, keyPrefix string, err error) {
	err = s.DB.QueryRow(`SELECT name, key_prefix FROM settings WHERE id = 1`).Scan(&name, &keyPrefix)
	return
}

// SetSettings grava o nome do time e o prefixo das chaves. O contador não volta.
func (s *Store) SetSettings(name, keyPrefix string) error {
	if err := checkTeamName(name); err != nil {
		return err
	}
	_, err := s.DB.Exec(`UPDATE settings SET name = ?, key_prefix = ? WHERE id = 1`, name, keyPrefix)
	return err
}

// TeamConfig é a configuração Scrum do time (tabela settings).
type TeamConfig struct {
	POMemberID   *int64 `json:"po_member_id"`
	Timezone     string `json:"timezone"`
	SprintDays   int    `json:"sprint_days"`
	ForecastMode string `json:"forecast_mode"`
}

// TeamConfig devolve o PO, o fuso, a duração do sprint e o modo de previsão.
func (s *Store) TeamConfig() (TeamConfig, error) {
	var c TeamConfig
	var po sql.NullInt64
	err := s.DB.QueryRow(`SELECT po_member_id, timezone, sprint_days, forecast_mode FROM settings WHERE id = 1`).
		Scan(&po, &c.Timezone, &c.SprintDays, &c.ForecastMode)
	if po.Valid {
		c.POMemberID = &po.Int64
	}
	return c, err
}

// ValidateTeamConfig confere fuso, duração (1 a 60 dias) e PO, sem gravar. O PO
// só é conferido (membro ativo) quando muda: manter o gravado nunca trava o salvar.
func (s *Store) ValidateTeamConfig(c TeamConfig) error {
	if _, err := time.LoadLocation(c.Timezone); err != nil || c.Timezone == "" {
		return fmt.Errorf("%w: fuso inválido", ErrInvalid)
	}
	if c.SprintDays < 1 || c.SprintDays > 60 {
		return fmt.Errorf("%w: a duração do sprint deve ser de 1 a 60 dias", ErrInvalid)
	}
	var cur sql.NullInt64
	if err := s.DB.QueryRow(`SELECT po_member_id FROM settings WHERE id = 1`).Scan(&cur); err != nil {
		return err
	}
	if c.POMemberID != nil && !(cur.Valid && cur.Int64 == *c.POMemberID) {
		var n int
		if err := s.DB.QueryRow(`SELECT COUNT(*) FROM members WHERE id = ? AND removed_at IS NULL`, *c.POMemberID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("%w: esse membro foi removido e não pode ser PO", ErrInvalid)
		}
	}
	return nil
}

// SetTeamConfig valida e grava a configuração Scrum do time.
func (s *Store) SetTeamConfig(c TeamConfig) error {
	if err := s.ValidateTeamConfig(c); err != nil {
		return err
	}
	_, err := s.DB.Exec(`UPDATE settings SET po_member_id = ?, timezone = ?, sprint_days = ?, forecast_mode = ? WHERE id = 1`,
		c.POMemberID, c.Timezone, c.SprintDays, c.ForecastMode)
	return err
}
