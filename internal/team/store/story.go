package store

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/team/scrum"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

// Recusas de trazer para o backlog e de ligar a uma história (R1).
var (
	errCanceladoR1   = fmt.Errorf("%w: o card foi cancelado", ErrInvalid)
	errEpicoR1       = fmt.Errorf("%w: um épico não é item nem card de implementação", ErrInvalid)
	errSoDispositivo = fmt.Errorf("%w: só card de dispositivo vem para o backlog", ErrInvalid)
	errJaItem        = fmt.Errorf("%w: o card já é um item do backlog", ErrInvalid)
	errImplNoBacklog = fmt.Errorf("%w: um card de implementação não vem para o backlog", ErrInvalid)
	errAlvoNoBacklog = fmt.Errorf("%w: um card com cards de implementação não vem para o backlog", ErrInvalid)
	errItemSemStory  = fmt.Errorf("%w: um item não pode ser ligado a uma história", ErrInvalid)
	errAlvoSemStory  = fmt.Errorf("%w: um card com cards de implementação não vira card de implementação", ErrInvalid)
)

// isStoryTargetTx diz se algum card não cancelado tem story_id neste card.
func isStoryTargetTx(q querier, cardID int64) (bool, error) {
	var n int
	err := q.QueryRow(`SELECT COUNT(*) FROM cards WHERE story_id = ? AND canceled_at IS NULL`, cardID).Scan(&n)
	return n > 0, err
}

// BringToBacklog faz do card avulso de um dispositivo um item no fim do
// backlog (R1): grava backlog_at, backlog_by e backlog_rank, o card_changes
// "backlog" e passa o pronto quando para o primeiro critério.
func (s *Store) BringToBacklog(key string, by int64, origin string, at time.Time) (Card, error) {
	var out Card
	err := s.tx(func(tx *sql.Tx) error {
		c, err := cardByKey(tx, key)
		if err != nil {
			return err
		}
		switch {
		case c.CanceledAt != nil:
			return errCanceladoR1
		case c.Type == string(domain.TypeEpico):
			return errEpicoR1
		case c.OwnerMemberID == nil:
			return errSoDispositivo
		case c.IsItem:
			return errJaItem
		case c.StoryID != nil:
			return errImplNoBacklog
		}
		alvo, err := isStoryTargetTx(tx, c.ID)
		if err != nil {
			return err
		}
		if alvo {
			return errAlvoNoBacklog
		}
		if err := intoBacklogTx(tx, c.ID, by, at); err != nil {
			return err
		}
		if _, err := addChange(tx, c.ID, by, "backlog", "", "backlog", origin, at); err != nil {
			return err
		}
		if _, err := doneWhenToCriterionTx(tx, c.ID, by, origin, at); err != nil {
			return err
		}
		out, err = cardByKey(tx, key)
		return err
	})
	return out, err
}

// LinkStory liga o card ao item storyKey (story_id), pela R1; storyKey ""
// desliga. A mesma ligação não grava nada.
func (s *Store) LinkStory(key, storyKey string, by int64, origin string, at time.Time) (Card, error) {
	var out Card
	err := s.tx(func(tx *sql.Tx) error {
		c, err := cardByKey(tx, key)
		if err != nil {
			return err
		}
		if _, err := linkStoryTx(tx, c, storyKey, by, origin, at); err != nil {
			return err
		}
		out, err = cardByKey(tx, key)
		return err
	})
	return out, err
}

// linkStoryTx grava o story_id do card c (R1) e o card_changes "story_id" com
// as chaves. Item alvo inexistente ou cancelado é ErrConflict com a frase da R3.
func linkStoryTx(tx *sql.Tx, c Card, storyKey string, by int64, origin string, at time.Time) ([]Change, error) {
	if storyKey == c.StoryKey {
		return nil, nil
	}
	var storyID *int64
	if storyKey != "" {
		switch {
		case c.CanceledAt != nil:
			return nil, errCanceladoR1
		case c.Type == string(domain.TypeEpico):
			return nil, errEpicoR1
		case c.IsItem:
			return nil, errItemSemStory
		}
		alvo, err := isStoryTargetTx(tx, c.ID)
		if err != nil {
			return nil, err
		}
		if alvo {
			return nil, errAlvoSemStory
		}
		var id int64
		var canceled, backlog sql.NullString
		var story sql.NullInt64
		err = tx.QueryRow(`SELECT id, canceled_at, backlog_at, story_id FROM cards WHERE key = ?`, storyKey).
			Scan(&id, &canceled, &backlog, &story)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && canceled.Valid) {
			return nil, fmt.Errorf("%w: o item %s não existe no servidor do time", ErrConflict, storyKey)
		}
		if err != nil {
			return nil, err
		}
		if !backlog.Valid || story.Valid {
			return nil, fmt.Errorf("%w: %s não é um item do backlog", ErrInvalid, storyKey)
		}
		storyID = &id
	}
	if _, err := tx.Exec(`UPDATE cards SET story_id = ? WHERE id = ?`, storyID, c.ID); err != nil {
		return nil, err
	}
	ch, err := addChange(tx, c.ID, by, "story_id", c.StoryKey, storyKey, origin, at)
	if err != nil {
		return nil, err
	}
	return []Change{ch}, nil
}

// Recusas de aceitar, reabrir e devolver item.
var (
	errSoAberto  = fmt.Errorf("%w: só dá para aceitar item aberto", ErrConflict)
	errSoAtivo   = fmt.Errorf("%w: só dá para reabrir item aceito no sprint ativo", ErrConflict)
	errSoRevisao = fmt.Errorf("%w: só dá para devolver item em revisão", ErrConflict)
	errSemRev    = fmt.Errorf("%w: nenhum card de implementação em Revisão para devolver", ErrConflict)
)

// implCardsTx lista os cards de implementação do item: os cards com story_id
// no item, não cancelados, em ordem de id; mais o próprio item se ele tem
// dispositivo dono (P2).
func implCardsTx(q querier, item Card) ([]Card, error) {
	rows, err := q.Query(`SELECT key FROM cards WHERE story_id = ? AND canceled_at IS NULL ORDER BY id`, item.ID)
	if err != nil {
		return nil, err
	}
	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			rows.Close()
			return nil, err
		}
		keys = append(keys, k)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []Card
	if item.OwnerMemberID != nil && item.CanceledAt == nil {
		out = append(out, item)
	}
	for _, k := range keys {
		c, err := cardByKey(q, k)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// itemStateTx calcula o estado de produto do item (R2) e devolve também os
// cards de implementação.
func itemStateTx(q querier, item Card) (scrum.State, []Card, error) {
	impl, err := implCardsTx(q, item)
	if err != nil {
		return "", nil, err
	}
	in := make([]scrum.ImplCard, len(impl))
	for i, c := range impl {
		in[i] = scrum.ImplCard{Key: c.Key, LocalKey: c.LocalKey, Column: c.Column}
	}
	return scrum.ProductState(item.AcceptedAt, in), impl, nil
}

// inReview filtra os cards em revisao.
func inReview(cards []Card) []Card {
	var out []Card
	for _, c := range cards {
		if c.Column == domain.Revisao {
			out = append(out, c)
		}
	}
	return out
}

// lastTouchTx é a última mudança do card, usada para "mais recente": a maior
// entre created_at, synced_at (último retrato) e o último card_changes.
func lastTouchTx(q querier, c Card) (time.Time, error) {
	var synced, change sql.NullString
	if err := q.QueryRow(`SELECT synced_at, (SELECT MAX(at) FROM card_changes WHERE card_id = cards.id) FROM cards WHERE id = ?`, c.ID).
		Scan(&synced, &change); err != nil {
		return time.Time{}, err
	}
	last := c.CreatedAt
	for _, s := range []sql.NullString{synced, change} {
		if t := parseTimePtr(s); t != nil && t.After(last) {
			last = *t
		}
	}
	return last, nil
}

// mostRecentTx devolve o card de última mudança mais nova; empate fica com o id maior.
func mostRecentTx(q querier, cards []Card) (Card, error) {
	var best Card
	var bestAt time.Time
	for i, c := range cards {
		at, err := lastTouchTx(q, c)
		if err != nil {
			return Card{}, err
		}
		if i == 0 || at.After(bestAt) || (at.Equal(bestAt) && c.ID > best.ID) {
			best, bestAt = c, at
		}
	}
	return best, nil
}

// Accept aceita o item aberto (R2, D12): exige todos os critérios marcados,
// grava accepted_at, accepted_by e o card_changes "accepted", e aprova cada
// card de implementação em revisao, na mesma transação.
func (s *Store) Accept(key string, by int64, origin string, at time.Time) (Card, error) {
	var out Card
	err := s.tx(func(tx *sql.Tx) error {
		c, err := cardByKey(tx, key)
		if err != nil {
			return err
		}
		if !c.IsItem || c.AcceptedAt != nil || c.CanceledAt != nil {
			return errSoAberto
		}
		crit, err := criteriaOf(tx, c.ID)
		if err != nil {
			return err
		}
		faltam := 0
		for _, cr := range crit {
			if cr.CheckedAt == nil {
				faltam++
			}
		}
		if faltam == 1 {
			return fmt.Errorf("%w: marque o critério que falta antes de aceitar", ErrConflict)
		}
		if faltam > 1 {
			return fmt.Errorf("%w: marque os %d critérios que faltam antes de aceitar", ErrConflict, faltam)
		}
		impl, err := implCardsTx(tx, c)
		if err != nil {
			return err
		}
		for _, ic := range inReview(impl) {
			if err := leaveReviewTx(tx, ic, domain.Concluido, by, origin, at); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`UPDATE cards SET accepted_at = ?, accepted_by = ? WHERE id = ?`, fmtTime(at), by, c.ID); err != nil {
			return err
		}
		if _, err := addChange(tx, c.ID, by, "accepted", "", fmtTime(at), origin, at); err != nil {
			return err
		}
		out, err = cardByKey(tx, key)
		return err
	})
	return out, err
}

// Reopen reabre o item aceito cuja linha aberta em sprint_items é do sprint
// ativo: limpa accepted_* e grava o card_changes "accepted" com new = "".
// Não mexe nos cards de implementação.
func (s *Store) Reopen(key string, by int64, origin string, at time.Time) (Card, error) {
	var out Card
	err := s.tx(func(tx *sql.Tx) error {
		c, err := cardByKey(tx, key)
		if err != nil {
			return err
		}
		if !c.IsItem || c.AcceptedAt == nil || c.CanceledAt != nil {
			return errSoAtivo
		}
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM sprint_items i JOIN sprints s ON s.id = i.sprint_id
 WHERE i.card_id = ? AND i.removed_at IS NULL AND s.state = 'ativo'`, c.ID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return errSoAtivo
		}
		if _, err := tx.Exec(`UPDATE cards SET accepted_at = NULL, accepted_by = NULL WHERE id = ?`, c.ID); err != nil {
			return err
		}
		if _, err := addChange(tx, c.ID, by, "accepted", fmtTime(*c.AcceptedAt), "", origin, at); err != nil {
			return err
		}
		out, err = cardByKey(tx, key)
		return err
	})
	return out, err
}

// ReturnItem devolve o item em revisao (R2): o motivo vira pergunta ao dev no
// card de implementação em revisao mais recente, e cada card de implementação
// em revisao volta para pausado.
func (s *Store) ReturnItem(key, reason string, by int64, origin string, at time.Time) (Card, Question, error) {
	reason, err := cleanQuestion(reason)
	if err != nil {
		return Card{}, Question{}, err
	}
	var out Card
	var q Question
	err = s.tx(func(tx *sql.Tx) error {
		c, err := cardByKey(tx, key)
		if err != nil {
			return err
		}
		if !c.IsItem {
			return errSoRevisao
		}
		out, q, err = returnItemTx(tx, c, reason, by, origin, at)
		return err
	})
	if err != nil {
		return Card{}, Question{}, err
	}
	return out, q, nil
}

// returnItemTx é o corpo de ReturnItem para o item c, com o motivo já limpo.
// Estado revisao só com cards concluídos não tem o que devolver: recusa com
// frase própria.
func returnItemTx(tx *sql.Tx, c Card, reason string, by int64, origin string, at time.Time) (Card, Question, error) {
	if c.CanceledAt != nil {
		return Card{}, Question{}, errSoRevisao
	}
	state, impl, err := itemStateTx(tx, c)
	if err != nil {
		return Card{}, Question{}, err
	}
	if state != scrum.StateRevisao {
		return Card{}, Question{}, errSoRevisao
	}
	rev := inReview(impl)
	if len(rev) == 0 {
		return Card{}, Question{}, errSemRev
	}
	alvo, err := mostRecentTx(tx, rev)
	if err != nil {
		return Card{}, Question{}, err
	}
	q, err := addQuestion(tx, alvo.ID, by, reason, origin, "product", "dev", at)
	if err != nil {
		return Card{}, Question{}, err
	}
	for _, ic := range rev {
		if err := leaveReviewTx(tx, ic, domain.Pausado, by, origin, at); err != nil {
			return Card{}, Question{}, err
		}
	}
	out, err := cardByKey(tx, c.Key)
	return out, q, err
}

// ErrNotStory: o card existe, mas não é um item do backlog.
var ErrNotStory = fmt.Errorf("%w: não é uma história", ErrNotFound)

// ImplView é um card de implementação na página da história, com FilterCost
// aplicado.
type ImplView struct {
	Card
	Status   string          `json:"status"` // ao_vivo | sem_noticia | pausado | revisao | concluido | backlog_do_dev | em_andamento
	Plan     *syncproto.Plan `json:"plan"`
	Sessions int             `json:"sessions"`
}

// ActivityEvent é uma linha da atividade (R7); o texto é montado na web.
type ActivityEvent struct {
	At       time.Time `json:"at"`
	Kind     string    `json:"kind"` // change | question | answer | impl_created
	CardKey  string    `json:"card_key"`
	LocalKey string    `json:"local_key"`
	MemberID *int64    `json:"member_id"`
	// Agent é o agente da sessão mais recente do card, nos eventos de origem sync/agent.
	Agent  string `json:"agent"`
	Field  string `json:"field"` // em change
	Old    string `json:"old"`
	New    string `json:"new"`
	Origin string `json:"origin"` // em change; em question e answer, a origem de cada um
	Text   string `json:"text"`   // em question e answer (primeiros 200 runes)
	// AddressedTo só em question: product ou dev.
	AddressedTo string `json:"addressed_to,omitempty"`
}

// Effort é o "Esforço até agora", somado dos cards de implementação.
type Effort struct {
	Cost      CostView `json:"cost"`
	DurationS int64    `json:"duration_s"`
	// ActiveS só quando há sessões e todas trazem active_s.
	ActiveS *int64 `json:"active_s"`
	// Tokens soma os quatro tipos das sessões que compartilham os quatro; nil
	// quando restrito (TokensRestricted) ou quando nenhuma sessão compartilha.
	// Sem sessões, 0. TokensPartial: algumas compartilham e outras não.
	Tokens           *int64 `json:"tokens"`
	TokensRestricted bool   `json:"tokens_restricted"`
	TokensPartial    bool   `json:"tokens_partial,omitempty"`
}

// StoryView é a Tela 3 (História) já calculada. Markdown e Package ficam
// vazios aqui: a API os preenche com o cardmd, que depende do store.
type StoryView struct {
	Item      Card            `json:"item"`
	State     scrum.State     `json:"state"`
	Sprint    *Sprint         `json:"sprint"` // em que o item está agora; nil = backlog
	Criteria  []Criterion     `json:"criteria"`
	Impl      []ImplView      `json:"impl"`      // mais recente primeiro
	Questions []Question      `json:"questions"` // do item e dos cards, mais recente primeiro
	Activity  []ActivityEvent `json:"activity"`  // ordem cronológica
	Effort    Effort          `json:"effort"`
	Markdown  string          `json:"markdown"` // cardmd do item
	Package   string          `json:"package"`  // markdown do item + de cada card de implementação aberto
}

const maxActivityText = 200

// Story monta a página da história do item key. As contas usam os valores
// completos; o custo só é filtrado na saída, por can (D46, D51, D52).
func (s *Store) Story(key string, me scrum.Member, can scrum.Policy, now time.Time, staleAfter time.Duration) (StoryView, error) {
	q := s.DB
	item, err := cardByKey(q, key)
	if err != nil {
		return StoryView{}, err
	}
	if !item.IsItem {
		return StoryView{}, ErrNotStory
	}
	v := StoryView{Item: item, Impl: []ImplView{}}
	state, impl, err := itemStateTx(q, item)
	if err != nil {
		return StoryView{}, err
	}
	v.State = state
	if v.Criteria, err = criteriaOf(q, item.ID); err != nil {
		return StoryView{}, err
	}
	if v.Sprint, err = currentSprintTx(q, item.ID); err != nil {
		return StoryView{}, err
	}

	// Cards de implementação, do mais recente ao mais antigo (empate: id maior).
	ics := make([]scrum.ImplCard, len(impl))
	for i, c := range impl {
		if ics[i], err = implCardTx(q, c); err != nil {
			return StoryView{}, err
		}
	}
	order := make([]int, len(impl))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		ta, tb := ics[order[a]].UpdatedAt, ics[order[b]].UpdatedAt
		if !ta.Equal(tb) {
			return ta.After(tb)
		}
		return impl[order[a]].ID > impl[order[b]].ID
	})

	// Esforço e custo antes de qualquer filtro: FilterCost mexe nas sessões.
	v.Effort = effortOf(impl, me, can)

	byID := map[int64]Card{item.ID: item}
	ids := []int64{item.ID}
	for _, c := range impl {
		if _, ok := byID[c.ID]; !ok {
			ids = append(ids, c.ID)
		}
		byID[c.ID] = c
	}
	if v.Questions, err = questionsOfTx(q, ids); err != nil {
		return StoryView{}, err
	}
	if v.Activity, err = activityTx(q, item, impl, byID, ids, v.Questions); err != nil {
		return StoryView{}, err
	}
	sort.SliceStable(v.Questions, func(a, b int) bool {
		ta, tb := askedAt(v.Questions[a]), askedAt(v.Questions[b])
		if !ta.Equal(tb) {
			return ta.After(tb)
		}
		return v.Questions[a].ID > v.Questions[b].ID
	})

	for _, i := range order {
		c := impl[i]
		c.Dev.Sessions = slices.Clone(c.Dev.Sessions)
		FilterCost(me, can, &c)
		v.Impl = append(v.Impl, ImplView{Card: c, Status: implStatus(ics[i], now, staleAfter),
			Plan: c.Dev.Plan, Sessions: len(c.Dev.Sessions)})
	}
	v.Item.Dev.Sessions = slices.Clone(v.Item.Dev.Sessions)
	FilterCost(me, can, &v.Item)
	return v, nil
}

// implStatus é o estado do card na coluna lateral: ao vivo e sem notícia
// seguem a regra do sinal (ItemSignal); o resto vem da coluna.
func implStatus(c scrum.ImplCard, now time.Time, staleAfter time.Duration) string {
	fresh := c.LastSeen != nil && now.Sub(*c.LastSeen) <= staleAfter
	switch {
	case c.Live && fresh:
		return "ao_vivo"
	case c.Column == domain.EmAndamento && !fresh:
		return "sem_noticia"
	case c.Column == domain.Backlog:
		return "backlog_do_dev"
	}
	return string(c.Column) // pausado | revisao | concluido | em_andamento
}

// effortOf soma o esforço dos cards de implementação (sem FilterCost). Os
// tokens seguem o custo do item (D52).
func effortOf(impl []Card, me scrum.Member, can scrum.Policy) Effort {
	e := Effort{Cost: itemCostView(impl, me, can)}
	var active, tokens int64
	n, shared, allActive := 0, 0, true
	for _, c := range impl {
		for _, x := range c.Dev.Sessions {
			n++
			e.DurationS += x.DurationS
			if x.ActiveS == nil {
				allActive = false
			} else {
				active += *x.ActiveS
			}
			if x.Input != nil && x.Output != nil && x.CacheRead != nil && x.CacheWrite != nil {
				shared++
				tokens += *x.Input + *x.Output + *x.CacheRead + *x.CacheWrite
			}
		}
	}
	if n > 0 && allActive {
		e.ActiveS = &active
	}
	switch {
	case e.Cost.Restricted:
		e.TokensRestricted = true
	case n == 0 || shared > 0:
		e.Tokens = &tokens
		e.TokensPartial = shared > 0 && shared < n
	}
	return e
}

// currentSprintTx é o sprint com a linha aberta do item; nil no backlog.
func currentSprintTx(q querier, cardID int64) (*Sprint, error) {
	var id int64
	err := q.QueryRow(`SELECT sprint_id FROM sprint_items WHERE card_id = ? AND removed_at IS NULL`, cardID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	sp, err := sprintByID(q, id)
	if err != nil {
		return nil, err
	}
	return &sp, nil
}

// inIDs monta "(?,?,…)" e os argumentos para os ids.
func inIDs(ids []int64) (string, []any) {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return `(?` + strings.Repeat(",?", len(ids)-1) + `)`, args
}

// questionsOfTx lista as perguntas dos cards ids, em ordem de id.
func questionsOfTx(q querier, ids []int64) ([]Question, error) {
	in, args := inIDs(ids)
	rows, err := q.Query(`SELECT `+questionCols+` FROM questions WHERE card_id IN `+in+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Question{}
	for rows.Next() {
		x, err := scanQuestion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// askedAt é a hora da pergunta: a local, quando veio do dispositivo; senão a de chegada.
func askedAt(x Question) time.Time {
	if x.AskedAt != nil {
		return *x.AskedAt
	}
	return x.CreatedAt
}

// fromAgent diz se a origem é do Cockpit do dev (sincronização ou agente).
func fromAgent(origin string) bool { return origin == originSync || origin == "agent" }

// Ordem dos tipos no empate de hora: o card nasce antes de mudar.
var kindOrder = map[string]int{"impl_created": 0, "change": 1, "question": 2, "answer": 3}

// activityTx junta a atividade da história (R7) em ordem de hora; no empate,
// pelo tipo (kindOrder) e depois pelo id de cada fonte.
func activityTx(q querier, item Card, impl []Card, byID map[int64]Card, ids []int64, qs []Question) ([]ActivityEvent, error) {
	type ev struct {
		ActivityEvent
		id int64
	}
	var evs []ev
	agentOf := map[int64]string{}
	for id, c := range byID {
		agentOf[id] = lastAgent(c)
	}
	base := func(cardID int64, at time.Time, kind string, member *int64) ActivityEvent {
		c := byID[cardID]
		return ActivityEvent{At: at, Kind: kind, CardKey: c.Key, LocalKey: c.LocalKey, MemberID: member}
	}

	in, args := inIDs(ids)
	rows, err := q.Query(`SELECT id, card_id, member_id, field, old, new, origin, at FROM card_changes WHERE card_id IN `+in+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var ch Change
		var at string
		if err := rows.Scan(&ch.ID, &ch.CardID, &ch.MemberID, &ch.Field, &ch.Old, &ch.New, &ch.Origin, &at); err != nil {
			rows.Close()
			return nil, err
		}
		member := ch.MemberID
		e := base(ch.CardID, parseTime(at), "change", &member)
		e.Field, e.Old, e.New, e.Origin = ch.Field, ch.Old, ch.New, ch.Origin
		if fromAgent(ch.Origin) {
			e.Agent = agentOf[ch.CardID]
		}
		evs = append(evs, ev{e, ch.ID})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for _, x := range qs {
		author := x.AuthorID
		e := base(x.CardID, askedAt(x), "question", &author)
		e.Origin, e.Text, e.AddressedTo = x.Origin, cutRunes(x.Text, maxActivityText), x.AddressedTo
		if fromAgent(x.Origin) {
			e.Agent = agentOf[x.CardID]
		}
		evs = append(evs, ev{e, x.ID})
		if x.AnsweredAt == nil {
			continue
		}
		a := base(x.CardID, *x.AnsweredAt, "answer", x.AnsweredBy)
		a.Origin, a.Text = x.AnswerOrigin, cutRunes(x.Answer, maxActivityText)
		if fromAgent(x.AnswerOrigin) {
			a.Agent = agentOf[x.CardID]
		}
		evs = append(evs, ev{a, x.ID})
	}

	for _, c := range impl {
		if c.ID == item.ID {
			continue // o item que é o próprio card (P2) não "nasce" como card de implementação
		}
		evs = append(evs, ev{base(c.ID, c.CreatedAt, "impl_created", c.OwnerMemberID), c.ID})
	}

	sort.SliceStable(evs, func(a, b int) bool {
		x, y := evs[a], evs[b]
		if !x.At.Equal(y.At) {
			return x.At.Before(y.At)
		}
		if kindOrder[x.Kind] != kindOrder[y.Kind] {
			return kindOrder[x.Kind] < kindOrder[y.Kind]
		}
		return x.id < y.id
	})
	out := make([]ActivityEvent, len(evs))
	for i, e := range evs {
		out[i] = e.ActivityEvent
	}
	return out, nil
}
