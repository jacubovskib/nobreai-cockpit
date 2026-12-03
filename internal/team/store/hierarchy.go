package store

import (
	"database/sql"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

// ErrDoDev recusa mudar os campos de produto de um card do dispositivo.
var ErrDoDev = fmt.Errorf("%w: tipo, épico, prioridade, pontos e labels deste card vêm do dev", ErrConflict)

// errDevNaoViraEpico recusa transformar em épico, pela web, um item do dispositivo.
var errDevNaoViraEpico = fmt.Errorf("%w: um card do dev não vira épico", ErrConflict)

// errEpicoDoDev recusa pôr um card da web num épico do dispositivo (P1): o
// retrato sobrescreveria a coluna que o servidor recalcula.
var errEpicoDoDev = fmt.Errorf("%w: este épico vem do dev; só cards do dev entram nele", ErrConflict)

// cleanPoints valida os pontos (nil = sem pontos).
func cleanPoints(p *float64) error {
	if err := domain.ValidPoints(p); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	return nil
}

// cleanLabels normaliza e ordena as labels; nil vira lista vazia.
func cleanLabels(in []string) ([]string, error) {
	out, err := domain.NormalizeLabels(in)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if len(out) > syncproto.MaxListItems {
		return nil, fmt.Errorf("%w: no máximo %d labels", ErrInvalid, syncproto.MaxListItems)
	}
	if out == nil {
		out = []string{}
	}
	sort.Strings(out)
	return out, nil
}

// pointsStr é o valor de pontos no histórico; "" = sem pontos.
func pointsStr(p *float64) string {
	if p == nil {
		return ""
	}
	return strconv.FormatFloat(*p, 'f', -1, 64)
}

// samePoints diz se dois valores de pontos são iguais (nil só iguala nil).
func samePoints(a, b *float64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// setLabelsTx troca as labels do card pelas dadas (já normalizadas).
func setLabelsTx(tx querier, cardID int64, labels []string) error {
	if _, err := tx.Exec(`DELETE FROM card_labels WHERE card_id = ?`, cardID); err != nil {
		return err
	}
	for _, l := range labels {
		if _, err := tx.Exec(`INSERT INTO card_labels(card_id, label) VALUES (?, ?)`, cardID, l); err != nil {
			return err
		}
	}
	return nil
}

// keyOf devolve a chave do card de id dado; "" para nil.
func keyOf(q querier, id *int64) (string, error) {
	if id == nil {
		return "", nil
	}
	var key string
	if err := q.QueryRow(`SELECT key FROM cards WHERE id = ?`, *id).Scan(&key); err != nil {
		return "", mapErr(err)
	}
	return key, nil
}

// checkHierarchyTx monta domain.HierarchyCheck com o pai (tipo, dono) e as filhas
// do banco; erro de validação volta embrulhado em ErrInvalid. Ao entrar no
// épico, recusa épico cancelado (ErrInvalid "o épico está cancelado") e pai de
// dispositivo (P1) com ErrConflict "este épico vem do dev; só cards do dev entram nele".
func checkHierarchyTx(tx querier, card domain.Card, oldType domain.CardType, parentID *int64, isNew bool) error {
	h := domain.HierarchyCheck{Card: card, OldType: oldType, New: isNew}
	parentFromDevice, parentCanceled := false, false
	if parentID != nil {
		var typ string
		err := tx.QueryRow(`SELECT type, owner_device_id IS NOT NULL, canceled_at IS NOT NULL FROM cards WHERE id = ?`, *parentID).
			Scan(&typ, &parentFromDevice, &parentCanceled)
		if err == sql.ErrNoRows {
			return fmt.Errorf("%w: épico não encontrado", ErrInvalid)
		}
		if err != nil {
			return err
		}
		h.Parent = &domain.Card{ID: *parentID, Type: domain.CardType(typ)}
	}
	entering := true
	if !isNew {
		// Só as filhas vivas: são as que a tela mostra no épico.
		if err := tx.QueryRow(`SELECT COUNT(*) FROM cards WHERE parent_id = ? AND canceled_at IS NULL`, card.ID).
			Scan(&h.ChildCount); err != nil {
			return err
		}
		var cur sql.NullInt64
		if err := tx.QueryRow(`SELECT live, parent_id FROM cards WHERE id = ?`, card.ID).Scan(&h.Live, &cur); err != nil {
			return mapErr(err)
		}
		entering = idStr(ptrInt(cur)) != idStr(parentID)
	}
	if err := domain.CheckHierarchy(h); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	// As duas recusas valem para entrar no épico: a filha que já estava num
	// épico depois cancelado ou adotado por um dispositivo continua editável.
	if parentCanceled && entering {
		return fmt.Errorf("%w: o épico está cancelado", ErrInvalid)
	}
	if parentFromDevice && entering {
		return errEpicoDoDev
	}
	return nil
}

// childColumns devolve as colunas das filhas não canceladas do épico.
func childColumns(q querier, epicID int64) ([]domain.Column, error) {
	children, err := childrenOf(q, epicID)
	if err != nil {
		return nil, err
	}
	cols := make([]domain.Column, len(children))
	for i, ch := range children {
		cols[i] = ch.Column
	}
	return cols, nil
}

// recalcEpicTx aplica domain.EpicColumn ao épico da web epicID (filhas não
// canceladas); épico de dispositivo ou nil: não faz nada. Grava card_changes
// "column" quando muda.
func recalcEpicTx(tx *sql.Tx, epicID *int64, by int64, origin string, at time.Time) error {
	if epicID == nil {
		return nil
	}
	var cur, typ string
	var fromDevice, canceled bool
	if err := tx.QueryRow(`SELECT col, type, owner_device_id IS NOT NULL, canceled_at IS NOT NULL FROM cards WHERE id = ?`,
		*epicID).Scan(&cur, &typ, &fromDevice, &canceled); err != nil {
		return mapErr(err)
	}
	// Épico cancelado fica parado na coluna, como todo card cancelado.
	if fromDevice || canceled || typ != string(domain.TypeEpico) {
		return nil
	}
	cols, err := childColumns(tx, *epicID)
	if err != nil {
		return err
	}
	next := domain.EpicColumn(domain.Column(cur), cols)
	if string(next) == cur {
		return nil
	}
	if _, err := tx.Exec(`UPDATE cards SET col = ? WHERE id = ?`, string(next), *epicID); err != nil {
		return err
	}
	_, err = addChange(tx, *epicID, by, "column", cur, string(next), origin, at)
	return err
}

// epicMoveTx valida a mudança manual de coluna de um épico da web
// (domain.EpicManualMove, P3); card que não é épico ou épico do dispositivo
// passa: a coluna dele vem do retrato.
func epicMoveTx(tx querier, c Card, to domain.Column) error {
	if c.Type != string(domain.TypeEpico) {
		return nil
	}
	var fromDevice bool
	if err := tx.QueryRow(`SELECT owner_device_id IS NOT NULL FROM cards WHERE id = ?`, c.ID).Scan(&fromDevice); err != nil {
		return mapErr(err)
	}
	if fromDevice {
		return nil
	}
	cols, err := childColumns(tx, c.ID)
	if err != nil {
		return err
	}
	if _, err := domain.EpicManualMove(c.Column, to, cols); err != nil {
		return fmt.Errorf("%w: %v", ErrConflict, err)
	}
	return nil
}

// productPatch são os campos de produto de um patch que de fato mudam.
type productPatch struct {
	typ, priority *string
	parent        **int64
	points        **float64
	labels        *[]string
}

func (p productPatch) any() bool {
	return p.typ != nil || p.priority != nil || p.parent != nil || p.points != nil || p.labels != nil
}

// diffProduct compara o patch com o card e guarda só o que muda. labels já
// vem normalizada e ordenada.
func diffProduct(c Card, p CardPatch, labels *[]string) productPatch {
	var d productPatch
	if p.Type != nil && *p.Type != c.Type {
		d.typ = p.Type
	}
	if p.Priority != nil && *p.Priority != c.Priority {
		d.priority = p.Priority
	}
	if p.ParentID != nil && idStr(*p.ParentID) != idStr(c.ParentID) {
		d.parent = p.ParentID
	}
	if p.Points != nil && !samePoints(*p.Points, c.Points) {
		d.points = p.Points
	}
	if labels != nil && strings.Join(*labels, ",") != strings.Join(c.Labels, ",") {
		d.labels = labels
	}
	return d
}

// applyProductTx valida e grava os campos de produto que mudam, com um
// card_changes por campo, e recalcula os épicos afetados.
func applyProductTx(tx *sql.Tx, c Card, d productPatch, by int64, origin string, at time.Time) ([]Change, error) {
	if !d.any() {
		return nil, nil
	}
	// Card do dispositivo: o retrato manda nesses campos, salvo no item, em
	// que são de produto.
	if c.OwnerMemberID != nil && !c.IsItem {
		return nil, ErrDoDev
	}
	// O item do dev que virasse épico sairia do backlog e o retrato do dono
	// desfaria o tipo: pela web, ele nunca vira épico.
	if c.OwnerMemberID != nil && d.typ != nil && *d.typ == string(domain.TypeEpico) {
		return nil, errDevNaoViraEpico
	}
	newType, newPrio, newParent := c.Type, c.Priority, c.ParentID
	if d.typ != nil {
		newType = *d.typ
	}
	if d.priority != nil {
		newPrio = *d.priority
	}
	if d.parent != nil {
		newParent = *d.parent
	}
	if d.typ != nil || d.priority != nil || d.parent != nil {
		dc := domain.Card{ID: c.ID, Type: domain.CardType(newType), Priority: domain.Priority(newPrio)}
		if err := checkHierarchyTx(tx, dc, domain.CardType(c.Type), newParent, false); err != nil {
			return nil, err
		}
	}
	var changes []Change
	add := func(field, old, new string) error {
		ch, err := addChange(tx, c.ID, by, field, old, new, origin, at)
		if err == nil {
			changes = append(changes, ch)
		}
		return err
	}
	if d.typ != nil {
		if _, err := tx.Exec(`UPDATE cards SET type = ? WHERE id = ?`, newType, c.ID); err != nil {
			return nil, err
		}
		if err := add("type", c.Type, newType); err != nil {
			return nil, err
		}
	}
	if d.priority != nil {
		if _, err := tx.Exec(`UPDATE cards SET priority = ? WHERE id = ?`, newPrio, c.ID); err != nil {
			return nil, err
		}
		if err := add("priority", c.Priority, newPrio); err != nil {
			return nil, err
		}
	}
	if d.points != nil {
		if _, err := tx.Exec(`UPDATE cards SET points = ? WHERE id = ?`, *d.points, c.ID); err != nil {
			return nil, err
		}
		if err := add("points", pointsStr(c.Points), pointsStr(*d.points)); err != nil {
			return nil, err
		}
	}
	if d.labels != nil {
		if err := setLabelsTx(tx, c.ID, *d.labels); err != nil {
			return nil, err
		}
		if err := add("labels", strings.Join(c.Labels, ","), strings.Join(*d.labels, ",")); err != nil {
			return nil, err
		}
	}
	if d.parent != nil {
		if _, err := tx.Exec(`UPDATE cards SET parent_id = ? WHERE id = ?`, newParent, c.ID); err != nil {
			return nil, err
		}
		newKey, err := keyOf(tx, newParent)
		if err != nil {
			return nil, err
		}
		if err := add("parent_id", c.ParentKey, newKey); err != nil {
			return nil, err
		}
		if err := recalcEpicTx(tx, c.ParentID, by, origin, at); err != nil {
			return nil, err
		}
		if err := recalcEpicTx(tx, newParent, by, origin, at); err != nil {
			return nil, err
		}
	}
	if d.typ != nil && newType == string(domain.TypeEpico) {
		if err := recalcEpicTx(tx, &c.ID, by, origin, at); err != nil {
			return nil, err
		}
	}
	return changes, nil
}
