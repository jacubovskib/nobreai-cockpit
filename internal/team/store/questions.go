package store

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// Question é uma pergunta de um card. Só se acrescenta; a primeira resposta fecha.
type Question struct {
	ID           int64      `json:"id"`
	CardID       int64      `json:"card_id"`
	AuthorID     int64      `json:"author_id"`
	Text         string     `json:"text"`
	Origin       string     `json:"origin"`
	AskedBySide  string     `json:"asked_by_side"`
	AddressedTo  string     `json:"addressed_to"`
	CreatedAt    time.Time  `json:"created_at"`
	AskedAt      *time.Time `json:"asked_at"` // hora local da pergunta; nil = vale CreatedAt
	Answer       string     `json:"answer"`
	AnsweredBy   *int64     `json:"answered_by"`
	AnsweredAt   *time.Time `json:"answered_at"`
	AnswerOrigin string     `json:"answer_origin"`
	FromDevice   bool       `json:"from_device"` // veio da sincronização de um dispositivo
}

const questionCols = `id, card_id, author_id, text, origin, asked_by_side, addressed_to, created_at, answer, answered_by, answered_at, answer_origin, device_id IS NOT NULL, asked_at`

func scanQuestion(sc interface{ Scan(...any) error }) (Question, error) {
	var q Question
	var created string
	var by sql.NullInt64
	var at, asked sql.NullString
	if err := sc.Scan(&q.ID, &q.CardID, &q.AuthorID, &q.Text, &q.Origin, &q.AskedBySide, &q.AddressedTo,
		&created, &q.Answer, &by, &at, &q.AnswerOrigin, &q.FromDevice, &asked); err != nil {
		return Question{}, mapErr(err)
	}
	q.CreatedAt = parseTime(created)
	q.AnsweredBy = ptrInt(by)
	q.AnsweredAt = parseTimePtr(at)
	q.AskedAt = parseTimePtr(asked)
	return q, nil
}

func addQuestion(tx querier, cardID, author int64, text, origin, askedBySide, addressedTo string, at time.Time) (Question, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return Question{}, fmt.Errorf("%w: a pergunta não pode ser vazia", ErrInvalid)
	}
	if err := checkMax("pergunta", text, MaxQuestion); err != nil {
		return Question{}, err
	}
	if (askedBySide != "product" && askedBySide != "dev") || (addressedTo != "product" && addressedTo != "dev") {
		return Question{}, fmt.Errorf("%w: lado deve ser product ou dev", ErrInvalid)
	}
	res, err := tx.Exec(`INSERT INTO questions(card_id, author_id, text, origin, asked_by_side, addressed_to, created_at) VALUES (?,?,?,?,?,?,?)`,
		cardID, author, text, origin, askedBySide, addressedTo, fmtTime(at))
	if err != nil {
		return Question{}, mapErr(err)
	}
	id, _ := res.LastInsertId()
	return scanQuestion(tx.QueryRow(`SELECT `+questionCols+` FROM questions WHERE id = ?`, id))
}

// AddQuestion acrescenta uma pergunta ao card.
func (s *Store) AddQuestion(cardID, author int64, text, origin, askedBySide, addressedTo string, at time.Time) (Question, error) {
	var q Question
	err := s.tx(func(tx *sql.Tx) error {
		var err error
		if q, err = addQuestion(tx, cardID, author, text, origin, askedBySide, addressedTo, at); err != nil {
			return err
		}
		return notifyQuestion(tx, q, at)
	})
	if err != nil {
		return Question{}, err
	}
	return q, nil
}

// AnswerQuestion registra a primeira resposta; já respondida → ErrConflict.
func (s *Store) AnswerQuestion(id, by int64, answer, origin string, at time.Time) (Question, error) {
	answer = strings.TrimSpace(answer)
	if answer == "" {
		return Question{}, fmt.Errorf("%w: a resposta não pode ser vazia", ErrInvalid)
	}
	if err := checkMax("resposta", answer, MaxQuestion); err != nil {
		return Question{}, err
	}
	var q Question
	err := s.tx(func(tx *sql.Tx) error {
		cur, err := scanQuestion(tx.QueryRow(`SELECT `+questionCols+` FROM questions WHERE id = ?`, id))
		if err != nil {
			return err
		}
		if cur.AnsweredAt != nil {
			return ErrConflict
		}
		if _, err := tx.Exec(`UPDATE questions SET answer = ?, answered_by = ?, answered_at = ?, answer_origin = ? WHERE id = ?`,
			answer, by, fmtTime(at), origin, id); err != nil {
			return err
		}
		if q, err = scanQuestion(tx.QueryRow(`SELECT `+questionCols+` FROM questions WHERE id = ?`, id)); err != nil {
			return err
		}
		return notifyAnswer(tx, q, by, at)
	})
	return q, err
}

// Question devolve uma pergunta pelo id; inexistente → ErrNotFound.
func (s *Store) Question(id int64) (Question, error) {
	return scanQuestion(s.DB.QueryRow(`SELECT `+questionCols+` FROM questions WHERE id = ?`, id))
}

// Questions lista as perguntas do card em ordem de criação.
func (s *Store) Questions(cardID int64) ([]Question, error) {
	rows, err := s.DB.Query(`SELECT `+questionCols+` FROM questions WHERE card_id = ? ORDER BY id`, cardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Question{}
	for rows.Next() {
		q, err := scanQuestion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}
