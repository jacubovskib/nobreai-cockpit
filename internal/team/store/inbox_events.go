package store

import (
	"database/sql"
	"fmt"
	"strconv"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

// Tipos de aviso da caixa de entrada.
const (
	kindCardAssigned     = "card_assigned"
	kindCardUnassigned   = "card_unassigned"
	kindCardCanceled     = "card_canceled"
	kindScopeChanged     = "scope_changed"
	kindQuestionToDev    = "question_to_dev"
	kindQuestionAnswered = "question_answered"
	kindQuestionToProd   = "question_to_product"
	kindReadyForReview   = "ready_for_review"
	kindBlocked          = "blocked"
	kindTriageDone       = "triage_done"
	kindTriageError      = "triage_error"
)

// cardRoles são as pessoas e o texto do card que decidem quem é avisado.
type cardRoles struct {
	key, title                   string
	assignee, assignedBy, author sql.NullInt64
}

func rolesOf(q querier, cardID int64) (cardRoles, error) {
	var r cardRoles
	err := q.QueryRow(`SELECT key, title, assignee_id, assigned_by, created_by FROM cards WHERE id = ?`, cardID).
		Scan(&r.key, &r.title, &r.assignee, &r.assignedBy, &r.author)
	return r, mapErr(err)
}

func activeMember(q querier, id int64) bool {
	var n int
	err := q.QueryRow(`SELECT COUNT(*) FROM members WHERE id = ? AND removed_at IS NULL`, id).Scan(&n)
	return err == nil && n > 0
}

// productOf devolve o produto do card: quem o atribuiu (assigned_by); sem
// atribuição, quem o criou. Membro removido → !ok.
func productOf(q querier, cardID int64) (memberID int64, ok bool) {
	r, err := rolesOf(q, cardID)
	if err != nil {
		return 0, false
	}
	p := r.assignedBy
	if !p.Valid {
		p = r.author
	}
	if !p.Valid || !activeMember(q, p.Int64) {
		return 0, false
	}
	return p.Int64, true
}

// deliver grava o aviso para o destinatário, salvo se for o autor da ação ou um
// membro removido. actor 0 = sem autor (o Cockpit local).
func deliver(tx querier, to, actor int64, in NotifyIn, at time.Time) error {
	if to == 0 || to == actor || !activeMember(tx, to) {
		return nil
	}
	in.MemberID = to
	if actor != 0 {
		in.ActorID = &actor
	}
	return notify(tx, in, at)
}

// productForNotice é o produto do card para avisos "para produto": sem produto,
// ou quando o produto é o próprio engenheiro responsável, não há a quem avisar.
func productForNotice(tx querier, cardID int64, r cardRoles) (int64, bool) {
	p, ok := productOf(tx, cardID)
	if !ok || (r.assignee.Valid && r.assignee.Int64 == p) {
		return 0, false
	}
	return p, true
}

func cutText(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// notifyChange grava os avisos de uma mudança do histórico do card. É chamada
// por addChange, na transação de quem mudou o card; campos fora do mapa não
// gravam nada.
func notifyChange(tx querier, cardID, actor int64, field, old, new string, at time.Time) error {
	switch field {
	case "title", "goal", "done_when", "criteria", "assignee_id", "canceled":
	case "column":
		if new != string(domain.Revisao) {
			return nil
		}
	default:
		return nil
	}
	r, err := rolesOf(tx, cardID)
	if err != nil {
		return err
	}
	switch field {
	case "title", "goal", "done_when", "criteria":
		if !r.assignee.Valid {
			return nil
		}
		return deliver(tx, r.assignee.Int64, actor, NotifyIn{CardID: cardID, Kind: kindScopeChanged, Group: true,
			Title: fmt.Sprintf("O escopo de %s foi alterado", r.key)}, at)
	case "assignee_id":
		if id, err := strconv.ParseInt(new, 10, 64); err == nil && new != "" {
			if err := deliver(tx, id, actor, NotifyIn{CardID: cardID, Kind: kindCardAssigned,
				Title: fmt.Sprintf("%s foi atribuído a você: %s", r.key, cutText(r.title, 80))}, at); err != nil {
				return err
			}
		}
		if id, err := strconv.ParseInt(old, 10, 64); err == nil && old != "" {
			return deliver(tx, id, actor, NotifyIn{CardID: cardID, Kind: kindCardUnassigned,
				Title: fmt.Sprintf("%s não é mais seu", r.key)}, at)
		}
	case "canceled":
		if !r.assignee.Valid {
			return nil
		}
		return deliver(tx, r.assignee.Int64, actor, NotifyIn{CardID: cardID, Kind: kindCardCanceled,
			Title: fmt.Sprintf("%s foi cancelado", r.key)}, at)
	case "column":
		if p, ok := productForNotice(tx, cardID, r); ok {
			return deliver(tx, p, actor, NotifyIn{CardID: cardID, Kind: kindReadyForReview,
				Title: fmt.Sprintf("%s está pronto para revisão", r.key)}, at)
		}
	}
	return nil
}

// notifyQuestion avisa quem deve responder a pergunta nova: o eng responsável
// (dev) ou o produto do card (product). Sem produto, todos os admins ativos,
// porque a pergunta trava o engenheiro e não pode se perder em silêncio.
func notifyQuestion(tx querier, qn Question, at time.Time) error {
	r, err := rolesOf(tx, qn.CardID)
	if err != nil {
		return err
	}
	if qn.AddressedTo == "dev" {
		if !r.assignee.Valid {
			return nil
		}
		return deliver(tx, r.assignee.Int64, qn.AuthorID, NotifyIn{CardID: qn.CardID, Kind: kindQuestionToDev, Ref: qn.ID,
			Title: fmt.Sprintf("Pergunta em %s: %s", r.key, cutText(qn.Text, 80))}, at)
	}
	in := NotifyIn{CardID: qn.CardID, Kind: kindQuestionToProd, Ref: qn.ID,
		Title: fmt.Sprintf("Pergunta para produto em %s: %s", r.key, cutText(qn.Text, 80))}
	if p, ok := productOf(tx, qn.CardID); ok && p != qn.AuthorID {
		return deliver(tx, p, qn.AuthorID, in, at)
	}
	rows, err := tx.Query(`SELECT id FROM members WHERE role = 'admin' AND removed_at IS NULL ORDER BY id`)
	if err != nil {
		return err
	}
	var admins []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		admins = append(admins, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range admins {
		if err := deliver(tx, id, qn.AuthorID, in, at); err != nil {
			return err
		}
	}
	return nil
}

// notifyAnswer avisa quem fez a pergunta, de qualquer lado, que ela foi respondida.
func notifyAnswer(tx querier, qn Question, answeredBy int64, at time.Time) error {
	r, err := rolesOf(tx, qn.CardID)
	if err != nil {
		return err
	}
	return deliver(tx, qn.AuthorID, answeredBy, NotifyIn{CardID: qn.CardID, Kind: kindQuestionAnswered, Ref: qn.ID,
		Title: fmt.Sprintf("Sua pergunta em %s foi respondida", r.key)}, at)
}

// notifyBlocked avisa o produto quando "bloqueado por" passa de vazio a preenchido.
func notifyBlocked(tx querier, cardID, actor int64, prevBlocked, blocked string, at time.Time) error {
	if prevBlocked != "" || blocked == "" {
		return nil
	}
	r, err := rolesOf(tx, cardID)
	if err != nil {
		return err
	}
	p, ok := productForNotice(tx, cardID, r)
	if !ok {
		return nil
	}
	return deliver(tx, p, actor, NotifyIn{CardID: cardID, Kind: kindBlocked,
		Title: fmt.Sprintf("%s está bloqueado: %s", r.key, cutText(blocked, 80))}, at)
}

// notifyTriage avisa quem pediu a triagem que o resumo terminou (ou falhou).
func notifyTriage(tx querier, t CardTriage, at time.Time) error {
	in := NotifyIn{CardID: t.CardID, Ref: t.ID}
	switch t.Status {
	case "done":
		in.Kind, in.Title = kindTriageDone, fmt.Sprintf("O resumo técnico de %s está pronto", t.CardKey)
	case "error":
		in.Kind, in.Title = kindTriageError, fmt.Sprintf("O resumo técnico de %s falhou", t.CardKey)
	default:
		return nil
	}
	return deliver(tx, t.RequestedBy, t.AssigneeID, in, at)
}
