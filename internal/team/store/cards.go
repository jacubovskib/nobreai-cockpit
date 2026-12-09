package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/team/scrum"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

// Field é um campo de produto: o último a escrever vence.
type Field struct {
	Value     string    `json:"value"`
	UpdatedAt time.Time `json:"updated_at"`
	UpdatedBy int64     `json:"updated_by"`
	Origin    string    `json:"origin"`
}

// DevFields são os campos do dev, enviados pelo nobred do dispositivo dono;
// ficam vazios num card que nenhum dispositivo sincronizou. LastSeen é a
// última notícia do dispositivo dono.
type DevFields struct {
	syncproto.Dev
	// Sessions faz sombra de Dev.Sessions: o encoding/json usa o campo mais raso.
	Sessions       []SessionView `json:"sessions"`
	CostRestricted bool          `json:"cost_restricted"`
	LastSeen       *time.Time    `json:"last_seen"`
}

// Card é um card do time.
type Card struct {
	ID         int64         `json:"id"`
	Key        string        `json:"key"`
	ProjectID  *int64        `json:"project_id"` // nulo só em item sem projeto (D28)
	Title      Field         `json:"title"`
	Goal       Field         `json:"goal"`
	DoneWhen   Field         `json:"done_when"`
	AssigneeID *int64        `json:"assignee_id"`
	AssignedBy *int64        `json:"assigned_by"`
	AssignedAt *time.Time    `json:"assigned_at"`
	Column     domain.Column `json:"column"`
	Type       string        `json:"type"`
	ParentID   *int64        `json:"parent_id"`
	ParentKey  string        `json:"parent_key"` // "" sem épico
	Priority   string        `json:"priority"`
	Points     *float64      `json:"points"`
	Labels     []string      `json:"labels"` // nunca nil; ordem alfabética
	// Children só vem no épico e só em Card(key); na lista fica nil.
	Children      []Child    `json:"children,omitempty"`
	CreatedBy     int64      `json:"created_by"`
	CreatedOrigin string     `json:"created_origin"`
	CreatedAt     time.Time  `json:"created_at"`
	CanceledAt    *time.Time `json:"canceled_at"`
	Dev           DevFields  `json:"dev"`

	// Camada Scrum. Item = BacklogAt preenchido e sem StoryID (R1).
	BacklogAt    *time.Time `json:"backlog_at"`
	BacklogBy    *int64     `json:"backlog_by"`
	BacklogRank  *float64   `json:"backlog_rank"`
	StoryID      *int64     `json:"story_id"`
	StoryKey     string     `json:"story_key"` // chave do time do item ligado; "" = nenhum
	AcceptedAt   *time.Time `json:"accepted_at"`
	AcceptedBy   *int64     `json:"accepted_by"`
	CreatedVia   string     `json:"created_via"`
	EpicColor    string     `json:"epic_color"` // "" = automática
	TargetSprint *int       `json:"target_sprint"`
	IsItem       bool       `json:"is_item"`
	LocalKey     string     `json:"local_key"` // chave do card no dispositivo dono; "" = card da web

	// OwnerMemberID é o membro do dispositivo dono (mesmo revogado); nil = card da web.
	// Sai no JSON: o Board dos agentes já mostra a todos de quem é o card.
	OwnerMemberID *int64 `json:"owner_member_id,omitempty"`

	// Sincronização: Synced = tem dispositivo dono e a sincronização não foi
	// desligada; Live = sessão viva no último retrato.
	Synced        bool       `json:"synced"`
	Live          bool       `json:"live"`
	SyncStoppedAt *time.Time `json:"sync_stopped_at"`

	// Perguntas sem resposta; preenchidos por ListCards e por GET /api/cards/{key}.
	OpenQuestions           int `json:"open_questions"`
	OpenQuestionsForProduct int `json:"open_questions_for_product"`
}

// Child é uma filha de um épico.
type Child struct {
	Key    string        `json:"key"`
	Title  string        `json:"title"`
	Column domain.Column `json:"column"`
	Points *float64      `json:"points"`
}

// Change é uma mudança de campo de produto ou de responsável.
type Change struct {
	ID       int64     `json:"id"`
	CardID   int64     `json:"card_id"`
	MemberID int64     `json:"member_id"`
	Field    string    `json:"field"`
	Old      string    `json:"old"`
	New      string    `json:"new"`
	Origin   string    `json:"origin"`
	At       time.Time `json:"at"`
}

// CardFilter filtra ListCards. Canceled=false esconde cancelados; true mostra só eles.
type CardFilter struct {
	ProjectID, AssigneeID *int64
	Column                *domain.Column
	Canceled              bool
}

// NewCard são os dados de um card novo. Todo card que não é épico nasce item (R1).
type NewCard struct {
	ProjectID             *int64 // nil só em item
	Title, Goal, DoneWhen string
	AssigneeID            *int64
	Type                  string // "" = "tarefa"
	ParentID              *int64
	Priority              string // "" = "media"
	Points                *float64
	Labels                []string
	Criteria              []string // só em item; cada um até MaxText, no máximo MaxListItems
	SprintID              *int64   // nil = Backlog
	CreatedVia            string   // Claude | ChatGPT | Gemini | Copilot | outro | ""
	Origin                string   // "web" | "markdown" | "" (vale a origem de quem escreve)
	EpicColor             string   // só em épico; "" = automática
	TargetSprint          *int     // só em épico
}

// CardPatch altera campos de produto. Ponteiro nil = não muda; AssigneeID
// &nil = sem responsável, ParentID &nil = tira do épico, Points &nil = sem pontos.
type CardPatch struct {
	Title, Goal, DoneWhen *string
	AssigneeID            **int64
	Type                  *string
	ParentID              **int64
	Priority              *string
	Points                **float64
	Labels                *[]string
	ProjectID             **int64 // &nil = sem projeto (só em item)
	EpicColor             *string
	TargetSprint          **int
	StoryKey              *string // "" = desliga (só por produto)
}

const cardCols = `id, key, project_id,
 title, title_at, title_by, title_origin,
 goal, goal_at, goal_by, goal_origin,
 done_when, done_when_at, done_when_by, done_when_origin,
 assignee_id, assigned_by, assigned_at, col, created_by, created_origin, created_at, canceled_at, dev_json,
 (owner_device_id IS NOT NULL AND sync_stopped_at IS NULL), live, sync_stopped_at,
 (SELECT last_seen_at FROM devices WHERE devices.id = cards.owner_device_id),
 (SELECT member_id FROM devices WHERE devices.id = cards.owner_device_id),
 type, parent_id, (SELECT p.key FROM cards p WHERE p.id = cards.parent_id), priority, points,
 backlog_at, backlog_by, backlog_rank, story_id, (SELECT s.key FROM cards s WHERE s.id = cards.story_id), accepted_at, accepted_by, created_via, epic_color, target_sprint, local_key`

func scanCard(sc interface{ Scan(...any) error }) (Card, error) {
	var c Card
	var titleAt, goalAt, doneAt, createdAt, devJSON, col string
	var assignee, assignedBy, ownerMember, parent, project sql.NullInt64
	var backlogBy, story, acceptedBy, target sql.NullInt64
	var parentKey, storyKey, backlogAt, acceptedAt sql.NullString
	var points, rank sql.NullFloat64
	var assignedAt, canceledAt, stoppedAt, lastSeen sql.NullString
	if err := sc.Scan(&c.ID, &c.Key, &project,
		&c.Title.Value, &titleAt, &c.Title.UpdatedBy, &c.Title.Origin,
		&c.Goal.Value, &goalAt, &c.Goal.UpdatedBy, &c.Goal.Origin,
		&c.DoneWhen.Value, &doneAt, &c.DoneWhen.UpdatedBy, &c.DoneWhen.Origin,
		&assignee, &assignedBy, &assignedAt, &col, &c.CreatedBy, &c.CreatedOrigin, &createdAt, &canceledAt, &devJSON,
		&c.Synced, &c.Live, &stoppedAt, &lastSeen, &ownerMember,
		&c.Type, &parent, &parentKey, &c.Priority, &points,
		&backlogAt, &backlogBy, &rank, &story, &storyKey, &acceptedAt, &acceptedBy, &c.CreatedVia, &c.EpicColor, &target, &c.LocalKey); err != nil {
		return Card{}, mapErr(err)
	}
	c.ProjectID = ptrInt(project)
	c.BacklogAt, c.BacklogBy, c.StoryID = parseTimePtr(backlogAt), ptrInt(backlogBy), ptrInt(story)
	c.StoryKey = storyKey.String
	c.AcceptedAt, c.AcceptedBy = parseTimePtr(acceptedAt), ptrInt(acceptedBy)
	if rank.Valid {
		c.BacklogRank = &rank.Float64
	}
	if target.Valid {
		n := int(target.Int64)
		c.TargetSprint = &n
	}
	c.IsItem = c.BacklogAt != nil && c.StoryID == nil
	c.Title.UpdatedAt, c.Goal.UpdatedAt, c.DoneWhen.UpdatedAt = parseTime(titleAt), parseTime(goalAt), parseTime(doneAt)
	c.AssigneeID, c.AssignedBy = ptrInt(assignee), ptrInt(assignedBy)
	c.OwnerMemberID = ptrInt(ownerMember)
	c.ParentID, c.ParentKey = ptrInt(parent), parentKey.String
	if points.Valid {
		c.Points = &points.Float64
	}
	c.Labels = []string{}
	c.AssignedAt, c.CanceledAt = parseTimePtr(assignedAt), parseTimePtr(canceledAt)
	c.SyncStoppedAt = parseTimePtr(stoppedAt)
	c.Column = domain.Column(col)
	c.CreatedAt = parseTime(createdAt)
	if err := json.Unmarshal([]byte(devJSON), &c.Dev); err != nil {
		return Card{}, fmt.Errorf("dev_json do card %s: %w", c.Key, err)
	}
	c.Dev.LastSeen = parseTimePtr(lastSeen)
	c.Dev.fill()
	return c, nil
}

// fill troca slices nulas por vazias, para serializar como [].
func (d *DevFields) fill() {
	if d.Decisions == nil {
		d.Decisions = []syncproto.Decision{}
	}
	if d.Files == nil {
		d.Files = []syncproto.File{}
	}
	if d.Todos == nil {
		d.Todos = []syncproto.Todo{}
	}
	// Nunca leia d.Dev.Sessions: fica sempre nil depois do Unmarshal (a sombra
	// d.Sessions recebe o JSON).
	if d.Sessions == nil {
		d.Sessions = []SessionView{}
	}
}

func cardByKey(q querier, key string) (Card, error) {
	c, err := scanCard(q.QueryRow(`SELECT `+cardCols+` FROM cards WHERE key = ?`, key))
	if err != nil {
		return Card{}, err
	}
	labels, err := labelsOf(q, []int64{c.ID})
	if err != nil {
		return Card{}, err
	}
	if l := labels[c.ID]; l != nil {
		c.Labels = l
	}
	return c, nil
}

// labelsOf devolve as labels de cada card, em ordem alfabética, numa consulta só.
func labelsOf(q querier, ids []int64) (map[int64][]string, error) {
	out := map[int64][]string{}
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := q.Query(`SELECT card_id, label FROM card_labels WHERE card_id IN (?`+
		strings.Repeat(",?", len(ids)-1)+`) ORDER BY card_id, label`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var l string
		if err := rows.Scan(&id, &l); err != nil {
			return nil, err
		}
		out[id] = append(out[id], l)
	}
	return out, rows.Err()
}

// childrenOf lista as filhas não canceladas de um épico, por id.
func childrenOf(q querier, id int64) ([]Child, error) {
	rows, err := q.Query(`SELECT key, title, col, points FROM cards
 WHERE parent_id = ? AND canceled_at IS NULL ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Child
	for rows.Next() {
		var ch Child
		var col string
		var pts sql.NullFloat64
		if err := rows.Scan(&ch.Key, &ch.Title, &col, &pts); err != nil {
			return nil, err
		}
		ch.Column = domain.Column(col)
		if pts.Valid {
			ch.Points = &pts.Float64
		}
		out = append(out, ch)
	}
	return out, rows.Err()
}

// allocKey aloca a próxima chave do time (prefixo e contador) na transação.
func allocKey(tx querier) (string, error) {
	var n int64
	if err := tx.QueryRow(`UPDATE key_counter SET n = n + 1 WHERE id = 1 RETURNING n`).Scan(&n); err != nil {
		return "", err
	}
	var prefix string
	if err := tx.QueryRow(`SELECT key_prefix FROM settings WHERE id = 1`).Scan(&prefix); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s-%d", prefix, n), nil
}

// CreateCard cria o card em backlog e aloca a chave na mesma transação.
func (s *Store) CreateCard(in NewCard, by int64, origin string, at time.Time) (Card, error) {
	if strings.TrimSpace(in.Title) == "" {
		return Card{}, fmt.Errorf("%w: o título não pode ser vazio", ErrInvalid)
	}
	if err := checkCardText(&in.Title, &in.Goal, &in.DoneWhen); err != nil {
		return Card{}, err
	}
	if in.Type == "" {
		in.Type = string(domain.TypeTarefa)
	}
	if in.Priority == "" {
		in.Priority = string(domain.PrioMedia)
	}
	if err := cleanPoints(in.Points); err != nil {
		return Card{}, err
	}
	labels, err := cleanLabels(in.Labels)
	if err != nil {
		return Card{}, err
	}
	isItem := in.Type != string(domain.TypeEpico)
	createdOrigin, err := checkNewItem(&in, isItem, origin)
	if err != nil {
		return Card{}, err
	}
	var c Card
	err = s.tx(func(tx *sql.Tx) error {
		if err := checkAssignee(tx, in.AssigneeID); err != nil {
			return err
		}
		dc := domain.Card{Type: domain.CardType(in.Type), Priority: domain.Priority(in.Priority)}
		if err := checkHierarchyTx(tx, dc, "", in.ParentID, true); err != nil {
			return err
		}
		key, err := allocKey(tx)
		if err != nil {
			return err
		}
		ts := fmtTime(at)
		var assignedBy any
		var assignedAt any
		if in.AssigneeID != nil {
			assignedBy, assignedAt = by, ts
		}
		res, err := tx.Exec(`INSERT INTO cards(key, project_id,
 title, title_at, title_by, title_origin, goal, goal_at, goal_by, goal_origin,
 done_when, done_when_at, done_when_by, done_when_origin,
 assignee_id, assigned_by, assigned_at, created_by, created_origin, created_at,
 type, parent_id, priority, points, created_via, epic_color, target_sprint)
 VALUES (?,?, ?,?,?,?, ?,?,?,?, ?,?,?,?, ?,?,?, ?,?,?, ?,?,?,?, ?,?,?)`,
			key, in.ProjectID,
			in.Title, ts, by, origin, in.Goal, ts, by, origin, in.DoneWhen, ts, by, origin,
			in.AssigneeID, assignedBy, assignedAt, by, createdOrigin, ts,
			in.Type, in.ParentID, in.Priority, in.Points, in.CreatedVia, in.EpicColor, in.TargetSprint)
		if err != nil {
			return mapErr(err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		if err := setLabelsTx(tx, id, labels); err != nil {
			return err
		}
		if in.AssigneeID != nil {
			if err := notifyChange(tx, id, by, "assignee_id", "", fmt.Sprint(*in.AssigneeID), at); err != nil {
				return err
			}
		}
		if isItem {
			if err := intoBacklogTx(tx, id, by, at); err != nil {
				return err
			}
			for i, text := range in.Criteria {
				if _, err := tx.Exec(`INSERT INTO criteria(card_id, pos, text, created_at) VALUES (?,?,?,?)`, id, i, text, ts); err != nil {
					return err
				}
			}
			if in.SprintID != nil {
				if err := putSprintItemTx(tx, *in.SprintID, id, by, origin, at); err != nil {
					return err
				}
			}
		}
		if err := recalcEpicTx(tx, in.ParentID, by, origin, at); err != nil {
			return err
		}
		c, err = cardByKey(tx, key)
		return err
	})
	return c, err
}

// checkNewItem confere as regras do item e do épico num card novo (R1, D17) e
// devolve a origem de criação: in.Origin quando vem, senão a de quem escreve.
// Normaliza os critérios.
func checkNewItem(in *NewCard, isItem bool, origin string) (string, error) {
	if err := checkScrumFields(in.CreatedVia, &in.EpicColor, &in.TargetSprint, isItem); err != nil {
		return "", err
	}
	if in.Origin != "" && in.Origin != "web" && in.Origin != "markdown" {
		return "", fmt.Errorf("%w: origem inválida", ErrInvalid)
	}
	if !isItem {
		if in.ProjectID == nil {
			return "", errEscolhaProjeto
		}
		if len(in.Criteria) > 0 {
			return "", errSoEmItem
		}
		if in.SprintID != nil {
			return "", errSoItemNoSprint
		}
	}
	if isItem && strings.TrimSpace(in.DoneWhen) != "" {
		return "", errDoneWhenItem
	}
	crit, err := cleanCriteria(in.Criteria)
	if err != nil {
		return "", err
	}
	in.Criteria = crit
	if in.Origin != "" {
		return in.Origin, nil
	}
	return origin, nil
}

// intoBacklogTx faz do card um item no fim do backlog (R1).
func intoBacklogTx(tx *sql.Tx, cardID, by int64, at time.Time) error {
	var max sql.NullFloat64
	if err := tx.QueryRow(`SELECT MAX(backlog_rank) FROM cards WHERE backlog_at IS NOT NULL AND story_id IS NULL`).Scan(&max); err != nil {
		return err
	}
	var cur *float64
	if max.Valid {
		cur = &max.Float64
	}
	_, err := tx.Exec(`UPDATE cards SET backlog_at = ?, backlog_by = ?, backlog_rank = ? WHERE id = ?`,
		fmtTime(at), by, scrum.RankEnd(cur), cardID)
	return err
}

// putSprintItemTx põe o item no sprint pela regra da Task 10 (PutSprintItem
// deve reusar): sprint inexistente é ErrNotFound, encerrado é ErrConflict, o
// item fica em no máximo um sprint, e grava card_changes "sprint" com o número.
// Quem chama garante que o card é um item aberto.
func putSprintItemTx(tx *sql.Tx, sprintID, cardID, by int64, origin string, at time.Time) error {
	var number int
	var state string
	if err := tx.QueryRow(`SELECT number, state FROM sprints WHERE id = ?`, sprintID).Scan(&number, &state); err != nil {
		return mapErr(err)
	}
	if state == "encerrado" {
		return fmt.Errorf("%w: o sprint já foi encerrado", ErrConflict)
	}
	var other int
	err := tx.QueryRow(`SELECT s.number FROM sprint_items i JOIN sprints s ON s.id = i.sprint_id
 WHERE i.card_id = ? AND i.removed_at IS NULL`, cardID).Scan(&other)
	switch {
	case err == nil:
		return fmt.Errorf("%w: o item já está no Sprint %d", ErrConflict, other)
	case err != sql.ErrNoRows:
		return err
	}
	if _, err := tx.Exec(`INSERT INTO sprint_items(sprint_id, card_id, added_at, added_by) VALUES (?,?,?,?)`,
		sprintID, cardID, fmtTime(at), by); err != nil {
		return mapErr(err)
	}
	_, err = addChange(tx, cardID, by, "sprint", "", strconv.Itoa(number), origin, at)
	return err
}

// Card busca um card pela chave.
func (s *Store) Card(key string) (Card, error) {
	c, err := cardByKey(s.DB, key)
	if err != nil || c.Type != "epico" {
		return c, err
	}
	c.Children, err = childrenOf(s.DB, c.ID)
	return c, err
}

// ListCards lista por coluna (ordem do board) e created_at decrescente.
func (s *Store) ListCards(f CardFilter) ([]Card, error) {
	var where []string
	var args []any
	if f.Canceled {
		where = append(where, "canceled_at IS NOT NULL")
	} else {
		where = append(where, "canceled_at IS NULL")
	}
	if f.ProjectID != nil {
		where = append(where, "project_id = ?")
		args = append(args, *f.ProjectID)
	}
	if f.AssigneeID != nil {
		where = append(where, "assignee_id = ?")
		args = append(args, *f.AssigneeID)
	}
	if f.Column != nil {
		where = append(where, "col = ?")
		args = append(args, string(*f.Column))
	}
	var order strings.Builder
	order.WriteString("CASE col")
	for i, col := range domain.Columns {
		fmt.Fprintf(&order, " WHEN '%s' THEN %d", col, i)
	}
	order.WriteString(" END")
	rows, err := s.DB.Query(`SELECT `+cardCols+` FROM cards WHERE `+strings.Join(where, " AND ")+
		` ORDER BY `+order.String()+`, created_at DESC, id DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Card{}
	for rows.Next() {
		c, err := scanCard(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	ids := make([]int64, len(out))
	for i := range out {
		ids[i] = out[i].ID
	}
	labels, err := labelsOf(s.DB, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if l := labels[out[i].ID]; l != nil {
			out[i].Labels = l
		}
	}
	// Uma consulta agrupada para as perguntas abertas de todos os cards.
	qrows, err := s.DB.Query(`SELECT card_id, COUNT(*), COALESCE(SUM(addressed_to = 'product'), 0)
 FROM questions WHERE answered_at IS NULL GROUP BY card_id`)
	if err != nil {
		return nil, err
	}
	defer qrows.Close()
	type cnt struct{ open, product int }
	counts := map[int64]cnt{}
	for qrows.Next() {
		var id int64
		var c cnt
		if err := qrows.Scan(&id, &c.open, &c.product); err != nil {
			return nil, err
		}
		counts[id] = c
	}
	if err := qrows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		c := counts[out[i].ID]
		out[i].OpenQuestions, out[i].OpenQuestionsForProduct = c.open, c.product
	}
	return out, nil
}

func addChange(tx querier, cardID, member int64, field, old, new, origin string, at time.Time) (Change, error) {
	res, err := tx.Exec(`INSERT INTO card_changes(card_id, member_id, field, old, new, origin, at) VALUES (?,?,?,?,?,?,?)`,
		cardID, member, field, old, new, origin, fmtTime(at))
	if err != nil {
		return Change{}, err
	}
	id, _ := res.LastInsertId()
	if err := notifyChange(tx, cardID, member, field, old, new, at); err != nil {
		return Change{}, err
	}
	return Change{ID: id, CardID: cardID, MemberID: member, Field: field, Old: old, New: new, Origin: origin, At: at.UTC()}, nil
}

// checkAssignee recusa responsável inexistente (ErrNotFound) ou removido (ErrConflict).
func checkAssignee(q querier, id *int64) error {
	if id == nil {
		return nil
	}
	var removed sql.NullString
	if err := q.QueryRow(`SELECT removed_at FROM members WHERE id = ?`, *id).Scan(&removed); err != nil {
		return mapErr(err)
	}
	if removed.Valid {
		return ErrConflict
	}
	return nil
}

func idStr(p *int64) string {
	if p == nil {
		return ""
	}
	return fmt.Sprint(*p)
}

// PatchCard altera só os campos passados e que de fato mudam; cada mudança
// vira um Change. Patch sem mudança real não grava nada.
func (s *Store) PatchCard(key string, p CardPatch, by int64, origin string, at time.Time) (Card, []Change, error) {
	if err := checkCardText(p.Title, p.Goal, p.DoneWhen); err != nil {
		return Card{}, nil, err
	}
	if p.Points != nil {
		if err := cleanPoints(*p.Points); err != nil {
			return Card{}, nil, err
		}
	}
	if err := checkScrumFields("", p.EpicColor, p.TargetSprint, false); err != nil {
		return Card{}, nil, err
	}
	var labels *[]string
	if p.Labels != nil {
		l, err := cleanLabels(*p.Labels)
		if err != nil {
			return Card{}, nil, err
		}
		labels = &l
	}
	changes := []Change{}
	var out Card
	err := s.tx(func(tx *sql.Tx) error {
		c, err := cardByKey(tx, key)
		if err != nil {
			return err
		}
		if err := checkItemPatch(c, p); err != nil {
			return err
		}
		ts := fmtTime(at)
		for _, f := range []struct {
			name, col string
			cur       Field
			val       *string
		}{
			{"title", "title", c.Title, p.Title},
			{"goal", "goal", c.Goal, p.Goal},
			{"done_when", "done_when", c.DoneWhen, p.DoneWhen},
		} {
			if f.val == nil || *f.val == f.cur.Value {
				continue
			}
			// f.col vem da lista fixa acima, nunca de entrada externa.
			if _, err := tx.Exec(fmt.Sprintf(`UPDATE cards SET %[1]s = ?, %[1]s_at = ?, %[1]s_by = ?, %[1]s_origin = ? WHERE id = ?`, f.col),
				*f.val, ts, by, origin, c.ID); err != nil {
				return err
			}
			ch, err := addChange(tx, c.ID, by, f.name, f.cur.Value, *f.val, origin, at)
			if err != nil {
				return err
			}
			changes = append(changes, ch)
		}
		if p.AssigneeID != nil {
			novo := *p.AssigneeID
			if idStr(novo) != idStr(c.AssigneeID) {
				if err := checkAssignee(tx, novo); err != nil {
					return err
				}
				if novo == nil {
					_, err = tx.Exec(`UPDATE cards SET assignee_id = NULL, assigned_by = NULL, assigned_at = NULL WHERE id = ?`, c.ID)
				} else {
					_, err = tx.Exec(`UPDATE cards SET assignee_id = ?, assigned_by = ?, assigned_at = ? WHERE id = ?`, *novo, by, ts, c.ID)
				}
				if err != nil {
					return mapErr(err)
				}
				ch, err := addChange(tx, c.ID, by, "assignee_id", idStr(c.AssigneeID), idStr(novo), origin, at)
				if err != nil {
					return err
				}
				changes = append(changes, ch)
			}
		}
		// Recusa do dono (ErrDoDev) desfaz também o título: a transação volta inteira.
		chs, err := applyProductTx(tx, c, diffProduct(c, p, labels), by, origin, at)
		if err != nil {
			return err
		}
		changes = append(changes, chs...)
		chs, err = applyScrumPatchTx(tx, c, p, by, origin, at)
		if err != nil {
			return err
		}
		changes = append(changes, chs...)
		if p.StoryKey != nil {
			// Relê o card: o patch pode ter trocado o tipo antes da ligação.
			if c, err = cardByKey(tx, key); err != nil {
				return err
			}
			chs, err = linkStoryTx(tx, c, *p.StoryKey, by, origin, at)
			if err != nil {
				return err
			}
			changes = append(changes, chs...)
		}
		out, err = cardByKey(tx, key)
		return err
	})
	if err != nil {
		return Card{}, nil, err
	}
	return out, changes, nil
}

// Approve move de revisao para concluido; fora de revisao → ErrConflict.
func (s *Store) Approve(key string, by int64, origin string, at time.Time) (Card, error) {
	var out Card
	err := s.tx(func(tx *sql.Tx) error {
		c, err := cardByKey(tx, key)
		if err != nil {
			return err
		}
		if c.Column != domain.Revisao || c.CanceledAt != nil {
			return ErrConflict
		}
		if err := leaveReviewTx(tx, c, domain.Concluido, by, origin, at); err != nil {
			return err
		}
		out, err = cardByKey(tx, key)
		return err
	})
	return out, err
}

// leaveReviewTx tira de revisao o card c (que quem chama conferiu) para to:
// concluido (aprovar) ou pausado (devolver). Grava server_move_from, o
// card_changes "column" e recalcula o épico.
func leaveReviewTx(tx *sql.Tx, c Card, to domain.Column, by int64, origin string, at time.Time) error {
	// O épico da web segue as filhas e nunca pausa (P3): devolver um épico recusa.
	if err := epicMoveTx(tx, c, to); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE cards SET col = ?, server_move_from = 'revisao' WHERE id = ?`, string(to), c.ID); err != nil {
		return err
	}
	if _, err := addChange(tx, c.ID, by, "column", string(domain.Revisao), string(to), origin, at); err != nil {
		return err
	}
	return recalcEpicTx(tx, c.ParentID, by, origin, at)
}

// cleanQuestion apara a pergunta da devolução e recusa vazia ou longa demais.
func cleanQuestion(question string) (string, error) {
	question = strings.TrimSpace(question)
	if question == "" {
		return "", fmt.Errorf("%w: a pergunta não pode ser vazia", ErrInvalid)
	}
	if err := checkMax("pergunta", question, MaxQuestion); err != nil {
		return "", err
	}
	return question, nil
}

// Return devolve de revisao para pausado com uma pergunta ao dev (obrigatória).
// O item segue a regra dele (ReturnItem); a rota escolhe.
func (s *Store) Return(key, question string, by int64, origin string, at time.Time) (Card, Question, error) {
	question, err := cleanQuestion(question)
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
		if c.Column != domain.Revisao || c.CanceledAt != nil {
			return ErrConflict
		}
		// Se o épico recusar em leaveReviewTx, a transação desfaz a pergunta.
		q, err = addQuestion(tx, c.ID, by, question, origin, "product", "dev", at)
		if err != nil {
			return err
		}
		if err := leaveReviewTx(tx, c, domain.Pausado, by, origin, at); err != nil {
			return err
		}
		out, err = cardByKey(tx, key)
		return err
	})
	if err != nil {
		return Card{}, Question{}, err
	}
	return out, q, nil
}

// Cancel marca canceled_at sem mudar a coluna; já cancelado → ErrConflict.
func (s *Store) Cancel(key string, by int64, origin string, at time.Time) (Card, error) {
	var out Card
	err := s.tx(func(tx *sql.Tx) error {
		res, err := tx.Exec(`UPDATE cards SET canceled_at = ? WHERE key = ? AND canceled_at IS NULL`, fmtTime(at), key)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			if _, err := cardByKey(tx, key); err != nil {
				return err
			}
			return ErrConflict
		}
		c, err := cardByKey(tx, key)
		if err != nil {
			return err
		}
		if _, err := addChange(tx, c.ID, by, "canceled", "", "true", origin, at); err != nil {
			return err
		}
		// Item cancelado num sprint aberto sai do escopo (R6).
		var sprintID int64
		err = tx.QueryRow(`SELECT i.sprint_id FROM sprint_items i JOIN sprints s ON s.id = i.sprint_id
 WHERE i.card_id = ? AND i.removed_at IS NULL AND s.state <> 'encerrado'`, c.ID).Scan(&sprintID)
		switch {
		case err == nil:
			sp, err := closeSprintRowTx(tx, sprintID, c.ID, by, "cancelado", at)
			if err != nil {
				return err
			}
			if _, err := addChange(tx, c.ID, by, "sprint", strconv.Itoa(sp.Number), "", origin, at); err != nil {
				return err
			}
		case err != sql.ErrNoRows:
			return err
		}
		// A filha cancelada deixa de contar na coluna do épico.
		if err := recalcEpicTx(tx, c.ParentID, by, origin, at); err != nil {
			return err
		}
		out = c
		return nil
	})
	return out, err
}

// SetColumn muda a coluna direto (sincronização e testes).
func (s *Store) SetColumn(key string, col domain.Column) error {
	valid := false
	for _, c := range domain.Columns {
		valid = valid || c == col
	}
	if !valid {
		return errors.New("coluna inválida")
	}
	res, err := s.DB.Exec(`UPDATE cards SET col = ? WHERE key = ?`, string(col), key)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Changes lista o histórico de mudanças do card em ordem de criação.
func (s *Store) Changes(cardID int64) ([]Change, error) {
	rows, err := s.DB.Query(`SELECT id, card_id, member_id, field, old, new, origin, at FROM card_changes WHERE card_id = ? ORDER BY id`, cardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Change{}
	for rows.Next() {
		var c Change
		var at string
		if err := rows.Scan(&c.ID, &c.CardID, &c.MemberID, &c.Field, &c.Old, &c.New, &c.Origin, &at); err != nil {
			return nil, err
		}
		c.At = parseTime(at)
		out = append(out, c)
	}
	return out, rows.Err()
}

// Recusas das regras do item (R1, D17) e do épico.
var (
	errEscolhaProjeto = fmt.Errorf("%w: escolha um projeto", ErrInvalid)
	errSoEmItem       = fmt.Errorf("%w: critérios só em item", ErrInvalid)
	errSoItemNoSprint = fmt.Errorf("%w: só itens abertos entram num sprint", ErrInvalid)
	errDoneWhenItem   = fmt.Errorf("%w: num item, o pronto quando vira critérios de aceite", ErrInvalid)
	errCorSoEpico     = fmt.Errorf("%w: cor e meta só em épico", ErrInvalid)
	errProjetoDoDev   = fmt.Errorf("%w: o projeto deste card vem do dev", ErrConflict)
)

// Assistentes de origem aceitos em created_via ("" = não dito).
var assistentes = map[string]bool{"": true, "Claude": true, "ChatGPT": true, "Gemini": true, "Copilot": true, "outro": true}

// EpicColors é a paleta dos épicos (P5); os tons ficam na web.
var EpicColors = []string{"azul", "verde", "roxo", "laranja", "rosa", "ciano", "amarelo", "cinza"}

// checkScrumFields confere os valores do assistente, da cor e da meta do
// épico (nil = ausente). onlyEpic recusa cor e meta preenchidas.
func checkScrumFields(via string, color *string, target **int, onlyEpic bool) error {
	if !assistentes[via] {
		return fmt.Errorf("%w: assistente desconhecido", ErrInvalid)
	}
	if color != nil && *color != "" {
		ok := false
		for _, c := range EpicColors {
			ok = ok || c == *color
		}
		if !ok {
			return fmt.Errorf("%w: cor de épico inválida", ErrInvalid)
		}
	}
	if target != nil && *target != nil && **target < 1 {
		return fmt.Errorf("%w: a meta deve ser um número de sprint", ErrInvalid)
	}
	if onlyEpic && ((color != nil && *color != "") || (target != nil && *target != nil)) {
		return errCorSoEpico
	}
	return nil
}

// checkItemPatch aplica ao patch as regras do item e do épico que dependem do
// card atual: pronto quando em texto (D17), cor e meta só em épico, projeto
// nulo só em item e projeto do card do dispositivo.
func checkItemPatch(c Card, p CardPatch) error {
	newType := c.Type
	if p.Type != nil {
		newType = *p.Type
	}
	// D17 vale para o estado final: o item que continua item e o épico da web
	// que vira item neste patch.
	if willBeItem(c, newType) && p.DoneWhen != nil && strings.TrimSpace(*p.DoneWhen) != "" {
		return errDoneWhenItem
	}
	if newType != string(domain.TypeEpico) {
		if err := checkScrumFields("", p.EpicColor, p.TargetSprint, true); err != nil {
			return err
		}
	}
	if p.ProjectID != nil && idStr(*p.ProjectID) != idStr(c.ProjectID) {
		if c.OwnerMemberID != nil {
			return errProjetoDoDev
		}
		if *p.ProjectID == nil && !c.IsItem {
			return errEscolhaProjeto
		}
	}
	// Projeto nulo só em item: o item que vira épico precisa de projeto.
	newProject := c.ProjectID
	if p.ProjectID != nil {
		newProject = *p.ProjectID
	}
	if newType == string(domain.TypeEpico) && newProject == nil {
		return errEscolhaProjeto
	}
	return nil
}

// epicBecomesItem diz se o card é um épico da web que vira item ao trocar de
// tipo (R1): sem dispositivo, não cancelado, sem story_id e fora do backlog.
func epicBecomesItem(c Card, newType string) bool {
	return c.Type == string(domain.TypeEpico) && newType != string(domain.TypeEpico) &&
		c.OwnerMemberID == nil && c.CanceledAt == nil && c.StoryID == nil && c.BacklogAt == nil
}

// willBeItem diz se o card é item depois de um patch que deixa o tipo em newType.
func willBeItem(c Card, newType string) bool {
	return (c.IsItem && newType != string(domain.TypeEpico)) || epicBecomesItem(c, newType)
}

// doneWhenToCriterionTx passa o pronto quando em texto do card que acaba de
// virar item para um critério, no fim da lista, e limpa o texto (D17). Grava
// card_changes de done_when e de criteria.
func doneWhenToCriterionTx(tx *sql.Tx, cardID, by int64, origin string, at time.Time) ([]Change, error) {
	var done string
	if err := tx.QueryRow(`SELECT done_when FROM cards WHERE id = ?`, cardID).Scan(&done); err != nil {
		return nil, err
	}
	text := strings.TrimSpace(done)
	if done == "" {
		return nil, nil
	}
	ts := fmtTime(at)
	if _, err := tx.Exec(`UPDATE cards SET done_when = '', done_when_at = ?, done_when_by = ?, done_when_origin = ? WHERE id = ?`,
		ts, by, origin, cardID); err != nil {
		return nil, err
	}
	ch, err := addChange(tx, cardID, by, "done_when", done, "", origin, at)
	if err != nil {
		return nil, err
	}
	changes := []Change{ch}
	if text == "" {
		return changes, nil
	}
	var n, next int
	if err := tx.QueryRow(`SELECT COUNT(*), COALESCE(MAX(pos) + 1, 0) FROM criteria WHERE card_id = ? AND removed_at IS NULL`, cardID).
		Scan(&n, &next); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`INSERT INTO criteria(card_id, pos, text, created_at) VALUES (?,?,?,?)`, cardID, next, text, ts); err != nil {
		return nil, err
	}
	ch, err = addChange(tx, cardID, by, "criteria", criterios(n), criterios(n+1), origin, at)
	if err != nil {
		return nil, err
	}
	return append(changes, ch), nil
}

// errItemNoSprint recusa virar épico com o item num sprint aberto.
var errItemNoSprint = fmt.Errorf("%w: tire o item do sprint antes de virar épico", ErrConflict)

// applyScrumPatchTx grava projeto, cor e meta do épico que mudam, e mantém a
// R1 na troca de tipo de um card da web ou de um item: o item que vira épico sai do backlog,
// e o épico que vira outro tipo nasce item no fim. Projeto e backlog entram em
// card_changes (spec, "Histórico").
func applyScrumPatchTx(tx *sql.Tx, c Card, p CardPatch, by int64, origin string, at time.Time) ([]Change, error) {
	var changes []Change
	add := func(field, old, new string) error {
		ch, err := addChange(tx, c.ID, by, field, old, new, origin, at)
		if err == nil {
			changes = append(changes, ch)
		}
		return err
	}
	if p.Type != nil && *p.Type != c.Type && (c.OwnerMemberID == nil || c.IsItem) {
		toEpic := *p.Type == string(domain.TypeEpico)
		switch {
		case toEpic && c.IsItem:
			var n int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM sprint_items WHERE card_id = ? AND removed_at IS NULL`, c.ID).Scan(&n); err != nil {
				return nil, err
			}
			if n > 0 {
				return nil, errItemNoSprint
			}
			if _, err := tx.Exec(`UPDATE cards SET backlog_at = NULL, backlog_by = NULL, backlog_rank = NULL WHERE id = ?`, c.ID); err != nil {
				return nil, err
			}
			if err := add("backlog", "backlog", ""); err != nil {
				return nil, err
			}
		case epicBecomesItem(c, *p.Type):
			if err := intoBacklogTx(tx, c.ID, by, at); err != nil {
				return nil, err
			}
			if err := add("backlog", "", "backlog"); err != nil {
				return nil, err
			}
			chs, err := doneWhenToCriterionTx(tx, c.ID, by, origin, at)
			if err != nil {
				return nil, err
			}
			changes = append(changes, chs...)
		}
	}
	if p.ProjectID != nil && idStr(*p.ProjectID) != idStr(c.ProjectID) {
		if _, err := tx.Exec(`UPDATE cards SET project_id = ? WHERE id = ?`, *p.ProjectID, c.ID); err != nil {
			return nil, mapErr(err)
		}
		if err := add("project_id", idStr(c.ProjectID), idStr(*p.ProjectID)); err != nil {
			return nil, err
		}
	}
	if p.EpicColor != nil && *p.EpicColor != c.EpicColor {
		if _, err := tx.Exec(`UPDATE cards SET epic_color = ? WHERE id = ?`, *p.EpicColor, c.ID); err != nil {
			return nil, err
		}
	}
	if p.TargetSprint != nil {
		if _, err := tx.Exec(`UPDATE cards SET target_sprint = ? WHERE id = ?`, *p.TargetSprint, c.ID); err != nil {
			return nil, err
		}
	}
	return changes, nil
}
