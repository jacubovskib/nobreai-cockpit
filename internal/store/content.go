package store

import (
	"database/sql"
	"fmt"
	"sort"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

// SetWhereStopped grava o "onde parei" do card e o instante da edição.
func (s *Store) SetWhereStopped(cardID int64, text string, at time.Time) error {
	res, err := s.DB.Exec(`UPDATE cards SET where_stopped = ?, where_stopped_at = ?, updated_at = ? WHERE id = ?`,
		text, fmtTime(at), fmtTime(time.Now()), cardID)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

func (s *Store) AddDecision(d domain.Decision) (domain.Decision, error) {
	if d.At.IsZero() {
		d.At = time.Now().UTC()
	}
	res, err := s.DB.Exec(`INSERT INTO decisions(card_id, what, why, session_id, at) VALUES (?, ?, ?, ?, ?)`,
		d.CardID, d.What, d.Why, d.SessionID, fmtTime(d.At))
	if err != nil {
		return d, err
	}
	d.ID, err = res.LastInsertId()
	return d, err
}

// UpsertEssentialFile insere o arquivo ou, se o path já existir no card, atualiza lines e why.
func (s *Store) UpsertEssentialFile(f domain.EssentialFile) error {
	_, err := s.DB.Exec(`INSERT INTO essential_files(card_id, path, lines, why) VALUES (?, ?, ?, ?)
		ON CONFLICT(card_id, path) DO UPDATE SET lines = excluded.lines, why = excluded.why`,
		f.CardID, f.Path, f.Lines, f.Why)
	return err
}

func (s *Store) AddTodo(t domain.Todo) (domain.Todo, error) {
	res, err := s.DB.Exec(`INSERT INTO todos(card_id, text, done, session_id) VALUES (?, ?, ?, ?)`,
		t.CardID, t.Text, t.Done, t.SessionID)
	if err != nil {
		return t, err
	}
	t.ID, err = res.LastInsertId()
	return t, err
}

func (s *Store) SetTodoDone(id int64, done bool) error {
	res, err := s.DB.Exec(`UPDATE todos SET done = ? WHERE id = ?`, done, id)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

func (s *Store) AddQuestion(q domain.Question) (domain.Question, error) {
	if q.AddressedTo == "" {
		q.AddressedTo = "dev"
	}
	if q.AddressedTo != "dev" && q.AddressedTo != "product" {
		return q, fmt.Errorf("%w: destino da pergunta deve ser dev ou product", ErrInvalid)
	}
	if q.AskedAt.IsZero() {
		q.AskedAt = time.Now().UTC()
	}
	res, err := s.DB.Exec(`INSERT INTO questions(card_id, text, answer, session_id, addressed_to, asked_at) VALUES (?, ?, ?, ?, ?, ?)`,
		q.CardID, q.Text, q.Answer, q.SessionID, q.AddressedTo, fmtTime(q.AskedAt))
	if err != nil {
		return q, err
	}
	q.ID, err = res.LastInsertId()
	return q, err
}

// AnswerQuestion grava a resposta; answered_at guarda a hora da primeira resposta.
func (s *Store) AnswerQuestion(id int64, answer string, at time.Time) error {
	res, err := s.DB.Exec(`UPDATE questions SET answer = ?, answered_at = COALESCE(answered_at, ?) WHERE id = ?`, answer, fmtTime(at), id)
	if err != nil {
		return err
	}
	return requireAffected(res)
}

// OpenQuestionCardKeys devolve as chaves dos cards com pergunta sem resposta
// que não é para produto (a regra de domain.Question.OpenForYou: resposta só
// de espaços ou quebras de linha conta como em branco).
func (s *Store) OpenQuestionCardKeys() (map[string]bool, error) {
	rows, err := s.DB.Query(`SELECT c.key, q.answer, q.addressed_to FROM questions q JOIN cards c ON c.id = q.card_id
		WHERE q.addressed_to <> 'product'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var k string
		q := domain.Question{}
		if err := rows.Scan(&k, &q.Answer, &q.AddressedTo); err != nil {
			return nil, err
		}
		if q.OpenForYou() {
			out[k] = true
		}
	}
	return out, rows.Err()
}

// TodoCard devolve o card da pendência (ErrNotFound se ela não existe).
func (s *Store) TodoCard(id int64) (domain.Card, error) {
	return s.cardWhere(`id = (SELECT card_id FROM todos WHERE id = ?)`, id)
}

// QuestionCard devolve o card da pergunta (ErrNotFound se ela não existe).
func (s *Store) QuestionCard(id int64) (domain.Card, error) {
	return s.cardWhere(`id = (SELECT card_id FROM questions WHERE id = ?)`, id)
}

// CardContent devolve decisões, arquivos essenciais, pendências e perguntas do card, em ordem de criação.
func (s *Store) CardContent(cardID int64) (domain.Content, error) {
	var ct domain.Content

	rows, err := s.DB.Query(`SELECT id, card_id, what, why, session_id, at FROM decisions WHERE card_id = ? ORDER BY id`, cardID)
	if err != nil {
		return ct, err
	}
	for rows.Next() {
		var d domain.Decision
		var at string
		if err := rows.Scan(&d.ID, &d.CardID, &d.What, &d.Why, &d.SessionID, &at); err != nil {
			rows.Close()
			return ct, err
		}
		if d.At, err = time.Parse(time.RFC3339Nano, at); err != nil {
			rows.Close()
			return ct, err
		}
		ct.Decisions = append(ct.Decisions, d)
	}
	if err := closeRows(rows); err != nil {
		return ct, err
	}

	rows, err = s.DB.Query(`SELECT id, card_id, path, lines, why FROM essential_files WHERE card_id = ? ORDER BY id`, cardID)
	if err != nil {
		return ct, err
	}
	for rows.Next() {
		var f domain.EssentialFile
		if err := rows.Scan(&f.ID, &f.CardID, &f.Path, &f.Lines, &f.Why); err != nil {
			rows.Close()
			return ct, err
		}
		ct.Files = append(ct.Files, f)
	}
	if err := closeRows(rows); err != nil {
		return ct, err
	}

	rows, err = s.DB.Query(`SELECT id, card_id, text, done, session_id FROM todos WHERE card_id = ? ORDER BY id`, cardID)
	if err != nil {
		return ct, err
	}
	for rows.Next() {
		var t domain.Todo
		if err := rows.Scan(&t.ID, &t.CardID, &t.Text, &t.Done, &t.SessionID); err != nil {
			rows.Close()
			return ct, err
		}
		ct.Todos = append(ct.Todos, t)
	}
	if err := closeRows(rows); err != nil {
		return ct, err
	}

	rows, err = s.DB.Query(`SELECT id, card_id, text, answer, session_id, addressed_to, asked_at, answered_at, COALESCE(server_question_id, 0) FROM questions WHERE card_id = ? ORDER BY id`, cardID)
	if err != nil {
		return ct, err
	}
	for rows.Next() {
		var q domain.Question
		var asked, answered sql.NullString
		if err := rows.Scan(&q.ID, &q.CardID, &q.Text, &q.Answer, &q.SessionID, &q.AddressedTo, &asked, &answered, &q.ServerQuestionID); err != nil {
			rows.Close()
			return ct, err
		}
		if asked.Valid {
			if q.AskedAt, err = time.Parse(time.RFC3339Nano, asked.String); err != nil {
				rows.Close()
				return ct, err
			}
		}
		if answered.Valid {
			t, err := time.Parse(time.RFC3339Nano, answered.String)
			if err != nil {
				rows.Close()
				return ct, err
			}
			q.AnsweredAt = &t
		}
		ct.Questions = append(ct.Questions, q)
	}
	if err := closeRows(rows); err != nil {
		return ct, err
	}
	ct.Plan, err = s.cardPlan(cardID)
	return ct, err
}

func closeRows(rows *sql.Rows) error {
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	return rows.Close()
}

// LastEventAt devolve o instante do evento mais recente do tipo kind no card, ou nil se não houver.
func (s *Store) LastEventAt(cardID int64, kind string) (*time.Time, error) {
	var at sql.NullString
	err := s.DB.QueryRow(`SELECT at FROM events WHERE card_id = ? AND kind = ? ORDER BY julianday(at) DESC LIMIT 1`, cardID, kind).Scan(&at)
	if err == sql.ErrNoRows || (err == nil && !at.Valid) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	t, err := time.Parse(time.RFC3339Nano, at.String)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// TouchedFile é um arquivo lido ou editado pelas sessões do card.
type TouchedFile struct {
	Path   string    `json:"path"`
	Kind   string    `json:"kind"` // "editado" ou "lido"
	Count  int       `json:"count"`
	LastAt time.Time `json:"last_at"`
}

// TouchedFiles agrega os eventos file_edit/file_read do card por caminho. Um
// caminho lido e editado conta como "editado". Ordem: editados primeiro,
// depois o toque mais recente primeiro.
func (s *Store) TouchedFiles(cardID int64) ([]TouchedFile, error) {
	rows, err := s.DB.Query(`SELECT COALESCE(json_extract(data, '$.path'), ''), kind, at FROM events
		WHERE card_id = ? AND kind IN (?, ?)`, cardID, domain.EvFileEdit, domain.EvFileRead)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byPath := map[string]*TouchedFile{}
	for rows.Next() {
		var path, kind, at string
		if err := rows.Scan(&path, &kind, &at); err != nil {
			return nil, err
		}
		if path == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339Nano, at)
		if err != nil {
			return nil, err
		}
		f, ok := byPath[path]
		if !ok {
			f = &TouchedFile{Path: path, Kind: "lido", LastAt: t}
			byPath[path] = f
		}
		f.Count++
		if kind == domain.EvFileEdit {
			f.Kind = "editado"
		}
		if t.After(f.LastAt) {
			f.LastAt = t
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]TouchedFile, 0, len(byPath))
	for _, f := range byPath {
		out = append(out, *f)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.Kind == "editado") != (b.Kind == "editado") {
			return a.Kind == "editado"
		}
		if !a.LastAt.Equal(b.LastAt) {
			return a.LastAt.After(b.LastAt)
		}
		return a.Path < b.Path
	})
	return out, nil
}
