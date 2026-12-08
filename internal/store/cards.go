package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

// ErrNotFound indica que o registro pedido não existe.
var ErrNotFound = errors.New("não encontrado")

// CardFilter filtra ListCards. Campos zerados não filtram.
type CardFilter struct {
	ProjectID  int64
	ProjectIDs []int64 // vale junto com ProjectID, como IN (...)
	Agent      string  // cards com alguma sessão desse agente
	Archived   bool    // false esconde os arquivados; true traz só eles
}

const cardCols = `id, key, title, goal, done_when, where_stopped, where_stopped_at, how_to_test, branch, project_id, col, created_at, updated_at, branch_head, branch_diverged, branch_merged_at, pause_reason, handoff_incomplete, blocked_by, type, parent_id, priority, points, col_at, assignee, due_at, pm_summary, pm_summary_at, archived_at, (SELECT group_concat(label, char(31)) FROM (SELECT label FROM card_labels WHERE card_id=cards.id ORDER BY rowid))`

func requireAffected(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func fmtTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

// FmtTime é o formato em que o store grava instantes (UTC, RFC 3339 com nanossegundos).
func FmtTime(t time.Time) string { return fmtTime(t) }

func scanCard(sc interface{ Scan(...any) error }) (domain.Card, error) {
	var c domain.Card
	var stopAt sql.NullString
	var created, updated string
	var mergedAt sql.NullString
	var parent sql.NullInt64
	var points sql.NullFloat64
	var labels, colAt, pmSumAt, archivedAt sql.NullString
	err := sc.Scan(&c.ID, &c.Key, &c.Title, &c.Goal, &c.DoneWhen, &c.WhereStopped, &stopAt,
		&c.HowToTest, &c.Branch, &c.ProjectID, &c.Column, &created, &updated, &c.BranchHead, &c.BranchDiverged, &mergedAt, &c.PauseReason, &c.HandoffIncomplete, &c.BlockedBy,
		&c.Type, &parent, &c.Priority, &points, &colAt, &c.Assignee, &c.DueAt, &c.PMSummary, &pmSumAt, &archivedAt, &labels)
	if err != nil {
		return c, err
	}
	if parent.Valid {
		c.ParentID = &parent.Int64
	}
	if points.Valid {
		c.Points = &points.Float64
	}
	if labels.Valid && labels.String != "" {
		c.Labels = strings.Split(labels.String, "\x1f")
	}
	if colAt.Valid {
		t, err := time.Parse(time.RFC3339Nano, colAt.String)
		if err != nil {
			return c, err
		}
		c.ColumnAt = &t
	}
	if pmSumAt.Valid && pmSumAt.String != "" {
		t, err := time.Parse(time.RFC3339Nano, pmSumAt.String)
		if err != nil {
			return c, err
		}
		c.PMSummaryAt = &t
	}
	if archivedAt.Valid {
		t, err := time.Parse(time.RFC3339Nano, archivedAt.String)
		if err != nil {
			return c, err
		}
		c.ArchivedAt = &t
	}
	if mergedAt.Valid {
		t, err := time.Parse(time.RFC3339Nano, mergedAt.String)
		if err != nil {
			return c, err
		}
		c.BranchMergedAt = &t
	}
	if stopAt.Valid {
		t, err := time.Parse(time.RFC3339Nano, stopAt.String)
		if err != nil {
			return c, err
		}
		c.WhereStoppedAt = &t
	}
	if c.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
		return c, err
	}
	c.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated)
	return c, err
}

func nullableTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return fmtTime(*t)
}

// CreateCard insere o card, atribuindo Key = NAC-<id> na mesma transação.
func (s *Store) CreateCard(c domain.Card) (domain.Card, error) {
	if c.Column == "" {
		c.Column = domain.Backlog
	}
	now := time.Now().UTC()
	c.CreatedAt, c.UpdatedAt = now, now
	tx, err := s.DB.Begin()
	if err != nil {
		return c, err
	}
	defer tx.Rollback()
	c, err = createCardTx(tx, c, now)
	if err != nil {
		return c, err
	}
	return c, tx.Commit()
}

// CreateCardAndAttach cria o card e liga a sessão a ele numa só transação:
// se a ligação falhar, o card não fica órfão.
func (s *Store) CreateCardAndAttach(c domain.Card, sessionID string) (domain.Card, error) {
	if c.Column == "" {
		c.Column = domain.Backlog
	}
	now := time.Now().UTC()
	c.CreatedAt, c.UpdatedAt = now, now
	tx, err := s.DB.Begin()
	if err != nil {
		return c, err
	}
	defer tx.Rollback()
	c, err = createCardTx(tx, c, now)
	if err != nil {
		return c, err
	}
	if err := attachSessionTx(tx, sessionID, c.Key, false); err != nil {
		return c, err
	}
	return c, tx.Commit()
}

func nullableFloat(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

// replaceLabelsTx apaga as labels do card e grava as novas (duplicadas são ignoradas).
func replaceLabelsTx(tx *sql.Tx, cardID int64, labels []string) error {
	if _, err := tx.Exec(`DELETE FROM card_labels WHERE card_id=?`, cardID); err != nil {
		return err
	}
	for _, l := range labels {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO card_labels(card_id, label) VALUES (?, ?)`, cardID, l); err != nil {
			return err
		}
	}
	return nil
}

func createCardTx(tx *sql.Tx, c domain.Card, now time.Time) (domain.Card, error) {
	if c.Type == "" {
		c.Type = domain.TypeTarefa
	}
	if c.Priority == "" {
		c.Priority = domain.PrioMedia
	}
	if c.Type == domain.TypeEpico {
		// Épico nasce sem filhas: a coluna vem delas, não do pedido.
		c.Column = domain.EpicColumn(c.Column, nil)
	}
	res, err := tx.Exec(`INSERT INTO cards(key, project_id, title, goal, done_when, where_stopped, where_stopped_at, how_to_test, branch, col, created_at, updated_at, type, parent_id, priority, points, assignee, due_at)
		VALUES ('', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ProjectID, c.Title, c.Goal, c.DoneWhen, c.WhereStopped, nullableTime(c.WhereStoppedAt),
		c.HowToTest, c.Branch, string(c.Column), fmtTime(now), fmtTime(now),
		string(c.Type), nullableInt(c.ParentID), string(c.Priority), nullableFloat(c.Points), c.Assignee, c.DueAt)
	if err != nil {
		return c, fmt.Errorf("criar card: %w", err)
	}
	c.ID, err = res.LastInsertId()
	if err != nil {
		return c, err
	}
	c.Key = "NAC-" + strconv.FormatInt(c.ID, 10)
	if _, err := tx.Exec(`UPDATE cards SET key=? WHERE id=?`, c.Key, c.ID); err != nil {
		return c, err
	}
	if err := replaceLabelsTx(tx, c.ID, c.Labels); err != nil {
		return c, err
	}
	if c.ParentID != nil {
		// A filha nova entra no cálculo do épico.
		if err := recalcEpicTx(tx, *c.ParentID); err != nil {
			return c, err
		}
	}
	return c, nil
}

// ListChildren lista as filhas visíveis do card (por id), em qualquer projeto:
// as não arquivadas e, num épico arquivado, as que foram com ele.
func (s *Store) ListChildren(parentID int64) ([]domain.Card, error) {
	return s.queryCards(`SELECT `+cardCols+` FROM cards WHERE parent_id=? AND (archived_at IS NULL OR archived_via=?) ORDER BY id`, parentID, parentID)
}

// ListAllChildren lista todas as filhas do card, inclusive as arquivadas (o
// custo delas continua contando no épico).
func (s *Store) ListAllChildren(parentID int64) ([]domain.Card, error) {
	return s.queryCards(`SELECT `+cardCols+` FROM cards WHERE parent_id=? ORDER BY id`, parentID)
}

// queryCards roda uma consulta que seleciona cardCols.
func (s *Store) queryCards(q string, args ...any) ([]domain.Card, error) {
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Card
	for rows.Next() {
		c, err := scanCard(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// CountChildren conta todas as filhas do card, inclusive as arquivadas.
func (s *Store) CountChildren(parentID int64) (int, error) {
	var n int
	err := s.DB.QueryRow(`SELECT count(*) FROM cards WHERE parent_id=?`, parentID).Scan(&n)
	return n, err
}

// GetCard busca um card pela chave (ErrNotFound se não existir).
func (s *Store) GetCard(key string) (domain.Card, error) {
	c, err := scanCard(s.DB.QueryRow(`SELECT `+cardCols+` FROM cards WHERE key=?`, key))
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

// GetCardByID busca um card pelo id (ErrNotFound se não existir).
func (s *Store) GetCardByID(id int64) (domain.Card, error) {
	return s.cardWhere(`id=?`, id)
}

// cardWhere busca o card da condição (ErrNotFound se não houver).
func (s *Store) cardWhere(cond string, args ...any) (domain.Card, error) {
	c, err := scanCard(s.DB.QueryRow(`SELECT `+cardCols+` FROM cards WHERE `+cond, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

// ListCards lista cards por id, com filtros opcionais; os arquivados só vêm
// (sozinhos) com f.Archived.
func (s *Store) ListCards(f CardFilter) ([]domain.Card, error) {
	q := `SELECT ` + cardCols + ` FROM cards WHERE archived_at IS NULL`
	if f.Archived {
		q = `SELECT ` + cardCols + ` FROM cards WHERE archived_at IS NOT NULL`
	}
	var args []any
	if f.ProjectID != 0 {
		q += ` AND project_id=?`
		args = append(args, f.ProjectID)
	}
	if len(f.ProjectIDs) > 0 {
		q += ` AND project_id IN (` + placeholders(len(f.ProjectIDs)) + `)`
		for _, id := range f.ProjectIDs {
			args = append(args, id)
		}
	}
	if f.Agent != "" {
		q += ` AND id IN (SELECT card_id FROM sessions WHERE agent=? AND card_id IS NOT NULL)`
		args = append(args, f.Agent)
	}
	return s.queryCards(q+` ORDER BY id`, args...)
}

// ListIntegrationCandidates lista os cards não arquivados com branch que estão
// em em_andamento, pausado ou revisao (inclusive os já integrados: o branch pode
// ganhar commits novos e voltar a ser acompanhado).
func (s *Store) ListIntegrationCandidates() ([]domain.Card, error) {
	return s.queryCards(`SELECT ` + cardCols + ` FROM cards WHERE col IN ('em_andamento','pausado','revisao') AND branch<>'' AND type<>'epico' AND archived_at IS NULL ORDER BY id`)
}

// UpdateCard grava os campos editáveis do card (identificado por ID) e
// recalcula o épico pai antigo, o novo e o próprio card, se for épico.
func (s *Store) UpdateCard(c domain.Card) error {
	if c.Type == "" {
		c.Type = domain.TypeTarefa
	}
	if c.Priority == "" {
		c.Priority = domain.PrioMedia
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Card inexistente: oldParent fica nulo e requireAffected decide abaixo.
	var oldParent sql.NullInt64
	if err := tx.QueryRow(`SELECT parent_id FROM cards WHERE id=?`, c.ID).Scan(&oldParent); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	res, err := tx.Exec(`UPDATE cards SET title=?, goal=?, done_when=?, where_stopped=?, where_stopped_at=?, how_to_test=?, branch=?, project_id=?, col=?, pause_reason=?, handoff_incomplete=?, blocked_by=?, type=?, parent_id=?, priority=?, points=?, assignee=?, due_at=?, updated_at=? WHERE id=?`,
		c.Title, c.Goal, c.DoneWhen, c.WhereStopped, nullableTime(c.WhereStoppedAt), c.HowToTest, c.Branch,
		c.ProjectID, string(c.Column), c.PauseReason, c.HandoffIncomplete, c.BlockedBy,
		string(c.Type), nullableInt(c.ParentID), string(c.Priority), nullableFloat(c.Points), c.Assignee, c.DueAt, fmtTime(time.Now()), c.ID)
	if err != nil {
		return err
	}
	if err := requireAffected(res); err != nil {
		return err
	}
	if err := replaceLabelsTx(tx, c.ID, c.Labels); err != nil {
		return err
	}
	if oldParent.Valid && (c.ParentID == nil || *c.ParentID != oldParent.Int64) {
		if err := recalcEpicTx(tx, oldParent.Int64); err != nil {
			return err
		}
	}
	if c.ParentID != nil {
		if err := recalcEpicTx(tx, *c.ParentID); err != nil {
			return err
		}
	}
	if err := recalcEpicTx(tx, c.ID); err != nil {
		return err
	}
	return tx.Commit()
}

// SetCardBranch troca o branch do card se for diferente do atual; nesse caso
// zera as marcas do branch anterior (head, divergência, merge). Devolve se mudou.
func (s *Store) SetCardBranch(cardID int64, branch string) (bool, error) {
	res, err := s.DB.Exec(`UPDATE cards SET branch=?, branch_head='', branch_diverged=0, branch_merged_at=NULL, updated_at=? WHERE id=? AND branch<>?`,
		branch, fmtTime(time.Now()), cardID, branch)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// SetBranchHead grava o último commit visto no branch do card e se divergiu,
// e zera a marca de integração (commit novo fora da base reabre o
// acompanhamento). Só grava se o card ainda está em branch (a leitura pode
// estar velha); devolve se gravou.
func (s *Store) SetBranchHead(cardID int64, branch, head string, diverged bool) (bool, error) {
	res, err := s.DB.Exec(`UPDATE cards SET branch_head=?, branch_diverged=?, branch_merged_at=NULL WHERE id=? AND branch=?`,
		head, diverged, cardID, branch)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// MarkBranchMerged registra quando o branch do card entrou na base. Só grava se
// o card ainda está em branch, não foi marcado e não está arquivado; devolve se
// gravou.
func (s *Store) MarkBranchMerged(cardID int64, branch string, at time.Time) (bool, error) {
	return markBranchMerged(s.DB, cardID, branch, at)
}

type execer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

func markBranchMerged(db execer, cardID int64, branch string, at time.Time) (bool, error) {
	res, err := db.Exec(`UPDATE cards SET branch_merged_at=? WHERE id=? AND branch=? AND branch_merged_at IS NULL AND archived_at IS NULL`,
		fmtTime(at), cardID, branch)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// RecordIntegration registra numa transação que o branch do card entrou na
// base: a marca (MarkBranchMerged), a decisão d e, se o card ainda está em
// revisao, a ida para concluido. Se a marca não pega (o branch do card mudou, já
// estava marcado ou o card foi arquivado), nada é gravado. Devolve se gravou.
func (s *Store) RecordIntegration(cardID int64, branch string, at time.Time, d domain.Decision) (bool, error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	marked, err := markBranchMerged(tx, cardID, branch, at)
	if err != nil || !marked {
		return false, err
	}
	d.CardID = cardID
	if d.At.IsZero() {
		d.At = at
	}
	if _, err := tx.Exec(`INSERT INTO decisions(card_id, what, why, session_id, at) VALUES (?, ?, ?, ?, ?)`,
		d.CardID, d.What, d.Why, d.SessionID, fmtTime(d.At)); err != nil {
		return false, err
	}
	res, err := tx.Exec(`UPDATE cards SET col=?, updated_at=? WHERE id=? AND col=? AND type<>'epico'`,
		string(domain.Concluido), fmtTime(time.Now()), cardID, string(domain.Revisao))
	if err != nil {
		return false, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return false, err
	} else if n > 0 {
		if err := recalcParentTx(tx, cardID); err != nil {
			return false, err
		}
	}
	return true, tx.Commit()
}

// MoveCard move o card manualmente, sem aplicar regras. O épico recebe a
// coluna como veio (a API já validou com domain.EpicManualMove); a filha
// recalcula o épico pai.
func (s *Store) MoveCard(key string, to domain.Column) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id int64
	var typ domain.CardType
	var parent sql.NullInt64
	if err := tx.QueryRow(`SELECT id, type, parent_id FROM cards WHERE key=?`, key).Scan(&id, &typ, &parent); errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE cards SET col=?, updated_at=? WHERE id=?`, string(to), fmtTime(time.Now()), id); err != nil {
		return err
	}
	if typ != domain.TypeEpico && parent.Valid {
		if err := recalcEpicTx(tx, parent.Int64); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// moveForLimit roda numa transação a mudança de coluna por limite de custo
// (q com os args), que nunca pega épico, e recalcula o épico pai se mudou.
func (s *Store) moveForLimit(cardID int64, q string, args ...any) (bool, error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(q+` AND type<>'epico'`, args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return false, err
	}
	if err := recalcParentTx(tx, cardID); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// PauseForLimit move para pausado o card em andamento e grava o motivo
// "limite de custo". Devolve se mudou.
func (s *Store) PauseForLimit(cardID int64, at time.Time) (bool, error) {
	return s.moveForLimit(cardID, `UPDATE cards SET col=?, pause_reason=?, updated_at=? WHERE id=? AND col=?`,
		string(domain.Pausado), domain.PauseReasonLimit, fmtTime(at), cardID, string(domain.EmAndamento))
}

// ResumeFromLimit devolve para em andamento o card pausado por limite de
// custo e limpa o motivo, a marca de handoff incompleto e o bloqueio. Devolve se mudou.
func (s *Store) ResumeFromLimit(cardID int64, at time.Time) (bool, error) {
	return s.moveForLimit(cardID, `UPDATE cards SET col=?, pause_reason='', handoff_incomplete=0, blocked_by='', updated_at=? WHERE id=? AND col=? AND pause_reason=?`,
		string(domain.EmAndamento), fmtTime(at), cardID, string(domain.Pausado), domain.PauseReasonLimit)
}

// DoneFromLimit leva para revisão o card pausado por limite de custo (o
// nobre done da sessão que ainda é dona dele) e limpa o motivo da pausa e a
// marca de handoff incompleto. Devolve se mudou.
func (s *Store) DoneFromLimit(cardID int64, at time.Time) (bool, error) {
	return s.moveForLimit(cardID, `UPDATE cards SET col=?, pause_reason='', handoff_incomplete=0, updated_at=? WHERE id=? AND col=? AND pause_reason=?`,
		string(domain.Revisao), fmtTime(at), cardID, string(domain.Pausado), domain.PauseReasonLimit)
}

// SetHandoffIncomplete grava a marca de handoff incompleto do card.
func (s *Store) SetHandoffIncomplete(cardID int64, v bool, at time.Time) error {
	res, err := s.DB.Exec(`UPDATE cards SET handoff_incomplete=?, updated_at=? WHERE id=?`, v, fmtTime(at), cardID)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

// CardIDsActiveBetween devolve os IDs dos cards que tiveram atividade no
// intervalo [from, to): atualização, mudança de coluna, "onde parei", sessão,
// evento, uso ou atualização de tarefa do plano.
func (s *Store) CardIDsActiveBetween(from, to time.Time) (map[int64]bool, error) {
	f, t := fmtTime(from), fmtTime(to)
	rows, err := s.DB.Query(`
		SELECT DISTINCT card_id FROM (
			SELECT id AS card_id FROM cards
				WHERE (julianday(updated_at) >= julianday(?) AND julianday(updated_at) < julianday(?))
				   OR (col_at IS NOT NULL AND julianday(col_at) >= julianday(?) AND julianday(col_at) < julianday(?))
				   OR (where_stopped_at IS NOT NULL AND julianday(where_stopped_at) >= julianday(?) AND julianday(where_stopped_at) < julianday(?))
			UNION
			SELECT card_id FROM sessions
				WHERE card_id IS NOT NULL
				  AND julianday(started_at) < julianday(?)
				  AND (
					  (ended_at IS NOT NULL AND julianday(ended_at) >= julianday(?))
					  OR (julianday(last_event_at) >= julianday(?))
				  )
			UNION
			SELECT card_id FROM events
				WHERE card_id IS NOT NULL
				  AND julianday(at) >= julianday(?) AND julianday(at) < julianday(?)
			UNION
			SELECT card_id FROM usage
				WHERE card_id IS NOT NULL
				  AND julianday(at) >= julianday(?) AND julianday(at) < julianday(?)
			UNION
			SELECT card_id FROM plan_tasks
				WHERE julianday(updated_at) >= julianday(?) AND julianday(updated_at) < julianday(?)
		)`,
		f, t, f, t, f, t,
		t, f, f,
		f, t,
		f, t,
		f, t,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// SetCardPMSummary grava o resumo técnico gerado por um agente para o card.
func (s *Store) SetCardPMSummary(cardID int64, summary string, at time.Time) error {
	res, err := s.DB.Exec(`UPDATE cards SET pm_summary=?, pm_summary_at=?, updated_at=? WHERE id=?`,
		strings.TrimSpace(summary), fmtTime(at), fmtTime(at), cardID)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}
