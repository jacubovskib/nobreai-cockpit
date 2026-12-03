package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

const (
	knowledgeSweepsKeep = 50
	knowledgeAsksKeep   = 30
	// knowledgeRestartMsg fecha a varredura ou a pergunta que o daemon deixou no meio.
	knowledgeRestartMsg    = "o Cockpit reiniciou"
	knowledgeConnectionKey = "knowledge_connection"
)

const sweepCols = `id, scope, status, checked, fetched, added, updated, to_review, removed, error, started_at, finished_at`

func scanSweep(sc interface{ Scan(...any) error }) (domain.KnowledgeSweep, error) {
	var sw domain.KnowledgeSweep
	var started string
	var finished sql.NullString
	if err := sc.Scan(&sw.ID, &sw.Scope, &sw.Status, &sw.Checked, &sw.Fetched, &sw.Added, &sw.Updated,
		&sw.ToReview, &sw.Removed, &sw.Error, &started, &finished); err != nil {
		return sw, err
	}
	var err error
	if sw.StartedAt, err = time.Parse(time.RFC3339Nano, started); err != nil {
		return sw, err
	}
	sw.FinishedAt, err = parseNullTime(finished)
	return sw, err
}

func parseNullTime(v sql.NullString) (*time.Time, error) {
	if !v.Valid {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339Nano, v.String)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// StartSweep abre uma varredura rodando. Se já há uma rodando, devolve essa
// com running=true e não cria outra.
func (s *Store) StartSweep(scope string, now time.Time) (sw domain.KnowledgeSweep, running bool, err error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return sw, false, err
	}
	defer tx.Rollback()
	sw, err = scanSweep(tx.QueryRow(`SELECT ` + sweepCols + ` FROM knowledge_sweeps WHERE status = 'rodando' ORDER BY id DESC LIMIT 1`))
	if err == nil {
		return sw, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return sw, false, err
	}
	res, err := tx.Exec(`INSERT INTO knowledge_sweeps(scope, status, started_at) VALUES (?, 'rodando', ?)`, scope, fmtTime(now))
	if err != nil {
		return sw, false, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return sw, false, err
	}
	if sw, err = scanSweep(tx.QueryRow(`SELECT `+sweepCols+` FROM knowledge_sweeps WHERE id = ?`, id)); err != nil {
		return sw, false, err
	}
	return sw, false, tx.Commit()
}

// FinishSweep grava as contagens, o estado, o erro e o fim da varredura, e
// apaga as que passam das 50 mais novas.
func (s *Store) FinishSweep(sw domain.KnowledgeSweep, now time.Time) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`UPDATE knowledge_sweeps SET status = ?, checked = ?, fetched = ?, added = ?, updated = ?,
		to_review = ?, removed = ?, error = ?, finished_at = ? WHERE id = ?`,
		sw.Status, sw.Checked, sw.Fetched, sw.Added, sw.Updated, sw.ToReview, sw.Removed, sw.Error, fmtTime(now), sw.ID)
	if err != nil {
		return err
	}
	if err := requireAffected(res); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM knowledge_sweeps WHERE id NOT IN (SELECT id FROM knowledge_sweeps ORDER BY id DESC LIMIT ?)`, knowledgeSweepsKeep); err != nil {
		return err
	}
	return tx.Commit()
}

// ListSweeps devolve até n varreduras, a mais nova primeiro.
func (s *Store) ListSweeps(n int) ([]domain.KnowledgeSweep, error) {
	rows, err := s.DB.Query(`SELECT `+sweepCols+` FROM knowledge_sweeps ORDER BY id DESC LIMIT ?`, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.KnowledgeSweep
	for rows.Next() {
		sw, err := scanSweep(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sw)
	}
	return out, rows.Err()
}

// LastSweep devolve a varredura mais nova (só as ok, com okOnly), ou nil se
// não há nenhuma.
func (s *Store) LastSweep(okOnly bool) (*domain.KnowledgeSweep, error) {
	q := `SELECT ` + sweepCols + ` FROM knowledge_sweeps`
	if okOnly {
		q += ` WHERE status = 'ok'`
	}
	sw, err := scanSweep(s.DB.QueryRow(q + ` ORDER BY id DESC LIMIT 1`))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &sw, nil
}

// FailRunningSweeps fecha com erro as varreduras que o daemon deixou rodando
// ao parar. Chamado na subida, antes de qualquer laço.
func (s *Store) FailRunningSweeps(now time.Time) error {
	_, err := s.DB.Exec(`UPDATE knowledge_sweeps SET status = 'erro', error = ?, finished_at = ? WHERE status = 'rodando'`,
		knowledgeRestartMsg, fmtTime(now))
	return err
}

// FailRunningAsks fecha com erro as perguntas que o daemon deixou buscando ao
// parar. Chamado na subida, antes de qualquer laço.
func (s *Store) FailRunningAsks(now time.Time) error {
	_, err := s.DB.Exec(`UPDATE knowledge_asks SET status = 'erro', error = ?, finished_at = ? WHERE status = 'buscando'`,
		knowledgeRestartMsg, fmtTime(now))
	return err
}

// FailAsk fecha com erro a pergunta id se ela ainda está buscando: a saída do
// Asker quando o FinishAsk falha. Pergunta apagada, ou que já terminou, fica
// como está (sem erro).
func (s *Store) FailAsk(id int64, msg string, now time.Time) error {
	_, err := s.DB.Exec(`UPDATE knowledge_asks SET status = 'erro', error = ?, finished_at = ? WHERE id = ? AND status = 'buscando'`,
		msg, fmtTime(now), id)
	return err
}

const askCols = `id, project_id, question, only_verified, agent, went_to_source, status, answer, citations, block_ids,
	error, cost, started_at, finished_at`

func scanAsk(sc interface{ Scan(...any) error }) (domain.KnowledgeAsk, error) {
	var a domain.KnowledgeAsk
	var project sql.NullInt64
	var citations, blockIDs, started string
	var finished sql.NullString
	if err := sc.Scan(&a.ID, &project, &a.Question, &a.OnlyVerified, &a.Agent, &a.WentToSource, &a.Status, &a.Answer,
		&citations, &blockIDs, &a.Error, &a.Cost, &started, &finished); err != nil {
		return a, err
	}
	if project.Valid {
		a.ProjectID = &project.Int64
	}
	if err := json.Unmarshal([]byte(citations), &a.Citations); err != nil {
		return a, err
	}
	if err := json.Unmarshal([]byte(blockIDs), &a.BlockIDs); err != nil {
		return a, err
	}
	if a.Citations == nil {
		a.Citations = []domain.AskCitation{}
	}
	if a.BlockIDs == nil {
		a.BlockIDs = []int64{}
	}
	var err error
	if a.StartedAt, err = time.Parse(time.RFC3339Nano, started); err != nil {
		return a, err
	}
	a.FinishedAt, err = parseNullTime(finished)
	return a, err
}

// askLists codifica as citações e os blocos da pergunta; nil vira [].
func askLists(a domain.KnowledgeAsk) (citations, blockIDs string, err error) {
	cs, ids := a.Citations, a.BlockIDs
	if cs == nil {
		cs = []domain.AskCitation{}
	}
	if ids == nil {
		ids = []int64{}
	}
	cb, err := json.Marshal(cs)
	if err != nil {
		return "", "", err
	}
	ib, err := json.Marshal(ids)
	return string(cb), string(ib), err
}

func nullTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return fmtTime(*t)
}

// CreateAsk grava uma pergunta (Status vazio vira buscando) e apaga as que
// passam das 30 mais novas. Devolve a pergunta como ficou no banco.
func (s *Store) CreateAsk(a domain.KnowledgeAsk) (domain.KnowledgeAsk, error) {
	if a.Status == "" {
		a.Status = "buscando"
	}
	citations, blockIDs, err := askLists(a)
	if err != nil {
		return a, err
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return a, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT INTO knowledge_asks(project_id, question, only_verified, agent, went_to_source, status,
		answer, citations, block_ids, error, cost, started_at, finished_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ProjectID, a.Question, a.OnlyVerified, a.Agent, a.WentToSource, a.Status, a.Answer, citations, blockIDs,
		a.Error, a.Cost, fmtTime(a.StartedAt), nullTime(a.FinishedAt))
	if err != nil {
		return a, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return a, err
	}
	if _, err := tx.Exec(`DELETE FROM knowledge_asks WHERE id NOT IN (SELECT id FROM knowledge_asks ORDER BY id DESC LIMIT ?)`, knowledgeAsksKeep); err != nil {
		return a, err
	}
	got, err := scanAsk(tx.QueryRow(`SELECT `+askCols+` FROM knowledge_asks WHERE id = ?`, id))
	if err != nil {
		return a, err
	}
	return got, tx.Commit()
}

// FinishAsk grava o fim da pergunta: estado, resposta, citações, blocos, erro,
// custo e fim. Não mexe em went_to_source, que é do SetAskSource.
func (s *Store) FinishAsk(a domain.KnowledgeAsk) error {
	citations, blockIDs, err := askLists(a)
	if err != nil {
		return err
	}
	res, err := s.DB.Exec(`UPDATE knowledge_asks SET status = ?, answer = ?, citations = ?, block_ids = ?, error = ?,
		cost = ?, finished_at = ? WHERE id = ?`,
		a.Status, a.Answer, citations, blockIDs, a.Error, a.Cost, nullTime(a.FinishedAt), a.ID)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

// SetAskSource marca que a pergunta foi buscar no Confluence.
func (s *Store) SetAskSource(id int64) error {
	res, err := s.DB.Exec(`UPDATE knowledge_asks SET went_to_source = 1 WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

// GetAsk lê uma pergunta; ErrNotFound se não existe.
func (s *Store) GetAsk(id int64) (domain.KnowledgeAsk, error) {
	a, err := scanAsk(s.DB.QueryRow(`SELECT `+askCols+` FROM knowledge_asks WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	return a, err
}

// ListAsks devolve até limit perguntas, a mais nova primeiro.
func (s *Store) ListAsks(limit int) ([]domain.KnowledgeAsk, error) {
	rows, err := s.DB.Query(`SELECT `+askCols+` FROM knowledge_asks ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.KnowledgeAsk
	for rows.Next() {
		a, err := scanAsk(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// DeleteAsk apaga uma pergunta; ErrNotFound se não existe.
func (s *Store) DeleteAsk(id int64) error {
	res, err := s.DB.Exec(`DELETE FROM knowledge_asks WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

// GetKnowledgeConnection lê o estado da conexão com o Confluence. Sem nada
// gravado, o estado é sem_credencial.
func (s *Store) GetKnowledgeConnection() (domain.KnowledgeConnection, error) {
	var c domain.KnowledgeConnection
	ok, err := s.GetKV(knowledgeConnectionKey, &c)
	if err != nil {
		return domain.KnowledgeConnection{}, err
	}
	if !ok {
		return domain.KnowledgeConnection{State: "sem_credencial"}, nil
	}
	return c, nil
}

// PutKnowledgeConnection grava o estado da conexão com o Confluence.
func (s *Store) PutKnowledgeConnection(c domain.KnowledgeConnection) error {
	return s.PutKV(knowledgeConnectionKey, c)
}
