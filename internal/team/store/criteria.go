package store

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// Criterion é um critério de aceite de um item.
type Criterion struct {
	ID            int64      `json:"id"`
	Pos           int        `json:"pos"`
	Text          string     `json:"text"`
	CheckedAt     *time.Time `json:"checked_at"`
	CheckedBy     *int64     `json:"checked_by"`
	CheckedOrigin string     `json:"checked_origin"`
	Note          string     `json:"note"`
}

// CriterionInput é um critério da lista completa de SetCriteria; ID nil = novo.
type CriterionInput struct {
	ID   *int64 `json:"id"`
	Text string `json:"text"`
}

// cleanCriteria tira os espaços das pontas e confere vazio, tamanho e quantidade.
func cleanCriteria(in []string) ([]string, error) {
	if err := checkList("critérios", len(in)); err != nil {
		return nil, err
	}
	out := make([]string, len(in))
	for i, t := range in {
		t = strings.TrimSpace(t)
		if t == "" {
			return nil, fmt.Errorf("%w: o critério não pode ser vazio", ErrInvalid)
		}
		if err := checkMax("critério", t, MaxText); err != nil {
			return nil, err
		}
		out[i] = t
	}
	return out, nil
}

func criteriaOf(q querier, cardID int64) ([]Criterion, error) {
	rows, err := q.Query(`SELECT id, pos, text, checked_at, checked_by, checked_origin, note
 FROM criteria WHERE card_id = ? AND removed_at IS NULL ORDER BY pos, id`, cardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Criterion{}
	for rows.Next() {
		var c Criterion
		var at sql.NullString
		var by sql.NullInt64
		if err := rows.Scan(&c.ID, &c.Pos, &c.Text, &at, &by, &c.CheckedOrigin, &c.Note); err != nil {
			return nil, err
		}
		c.CheckedAt, c.CheckedBy = parseTimePtr(at), ptrInt(by)
		out = append(out, c)
	}
	return out, rows.Err()
}

// Criteria lista os critérios vivos do card, na ordem; nunca nil.
func (s *Store) Criteria(cardID int64) ([]Criterion, error) {
	return criteriaOf(s.DB, cardID)
}

// critérios escreve a quantidade para o histórico: "1 critério", "3 critérios".
func criterios(n int) string {
	if n == 1 {
		return "1 critério"
	}
	return fmt.Sprintf("%d critérios", n)
}

// SetCriteria recebe a lista completa na ordem: id presente edita, ausente cria, id que
// sumiu ganha removed_at. Grava card_changes "criteria" ("N critérios"). Só em item.
// Um id que não é critério vivo deste card, ou repetido, é recusado.
func (s *Store) SetCriteria(key string, list []CriterionInput, by int64, origin string, at time.Time) ([]Criterion, error) {
	texts := make([]string, len(list))
	for i, in := range list {
		texts[i] = in.Text
	}
	texts, err := cleanCriteria(texts)
	if err != nil {
		return nil, err
	}
	var out []Criterion
	err = s.tx(func(tx *sql.Tx) error {
		c, err := cardByKey(tx, key)
		if err != nil {
			return err
		}
		if !c.IsItem {
			return errSoEmItem
		}
		cur, err := criteriaOf(tx, c.ID)
		if err != nil {
			return err
		}
		byID := map[int64]Criterion{}
		for _, x := range cur {
			byID[x.ID] = x
		}
		ts := fmtTime(at)
		changed := false
		kept := map[int64]bool{}
		for i, in := range list {
			if in.ID == nil {
				if _, err := tx.Exec(`INSERT INTO criteria(card_id, pos, text, created_at) VALUES (?,?,?,?)`, c.ID, i, texts[i], ts); err != nil {
					return err
				}
				changed = true
				continue
			}
			old, ok := byID[*in.ID]
			if !ok || kept[*in.ID] {
				return fmt.Errorf("%w: critério %d não é deste item", ErrInvalid, *in.ID)
			}
			kept[*in.ID] = true
			if old.Pos == i && old.Text == texts[i] {
				continue
			}
			if _, err := tx.Exec(`UPDATE criteria SET pos = ?, text = ? WHERE id = ?`, i, texts[i], old.ID); err != nil {
				return err
			}
			changed = true
		}
		for _, x := range cur {
			if kept[x.ID] {
				continue
			}
			if _, err := tx.Exec(`UPDATE criteria SET removed_at = ? WHERE id = ?`, ts, x.ID); err != nil {
				return err
			}
			changed = true
		}
		if changed {
			if _, err := addChange(tx, c.ID, by, "criteria", criterios(len(cur)), criterios(len(list)), origin, at); err != nil {
				return err
			}
		}
		out, err = criteriaOf(tx, c.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

var (
	errCriterioAceito    = fmt.Errorf("%w: critério de item aceito não muda", ErrConflict)
	errCriterioCancelado = fmt.Errorf("%w: o card foi cancelado", ErrConflict)
)

// CheckCriterion marca ou desmarca um critério. Marcar grava hora, membro e origem;
// desmarcar limpa os três e mantém a nota. Já no estado pedido devolve o critério
// como está, sem histórico. Critério removido ou inexistente é ErrNotFound; de item
// aceito ou cancelado é ErrConflict. Grava card_changes "criteria" ("☐ texto" ↔ "☑ texto").
func (s *Store) CheckCriterion(id int64, checked bool, by int64, origin string, at time.Time) (Criterion, error) {
	var out Criterion
	err := s.tx(func(tx *sql.Tx) error {
		var cardID int64
		if err := tx.QueryRow(`SELECT card_id FROM criteria WHERE id = ? AND removed_at IS NULL`, id).Scan(&cardID); err != nil {
			return mapErr(err)
		}
		var accepted, canceled sql.NullString
		if err := tx.QueryRow(`SELECT accepted_at, canceled_at FROM cards WHERE id = ?`, cardID).Scan(&accepted, &canceled); err != nil {
			return mapErr(err)
		}
		if accepted.Valid {
			return errCriterioAceito
		}
		if canceled.Valid {
			return errCriterioCancelado
		}
		cur, err := criteriaOf(tx, cardID)
		if err != nil {
			return err
		}
		for _, c := range cur {
			if c.ID == id {
				out = c
			}
		}
		if (out.CheckedAt != nil) == checked {
			return nil
		}
		if checked {
			_, err = tx.Exec(`UPDATE criteria SET checked_at = ?, checked_by = ?, checked_origin = ? WHERE id = ?`, fmtTime(at), by, origin, id)
		} else {
			_, err = tx.Exec(`UPDATE criteria SET checked_at = NULL, checked_by = NULL, checked_origin = '' WHERE id = ?`, id)
		}
		if err != nil {
			return err
		}
		old, new := "☑ "+out.Text, "☐ "+out.Text
		if checked {
			old, new = new, old
		}
		if _, err := addChange(tx, cardID, by, "criteria", old, new, origin, at); err != nil {
			return err
		}
		cur, err = criteriaOf(tx, cardID)
		if err != nil {
			return err
		}
		for _, c := range cur {
			if c.ID == id {
				out = c
			}
		}
		return nil
	})
	if err != nil {
		return Criterion{}, err
	}
	return out, nil
}
