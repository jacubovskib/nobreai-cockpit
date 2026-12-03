package store

import (
	"database/sql"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/team/scrum"
)

// EpicRef é o épico de um item do backlog.
type EpicRef struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Color string `json:"color"`
}

// BacklogRow é uma linha do backlog ou do sprint planejado.
type BacklogRow struct {
	Key           string           `json:"key"`
	Type          string           `json:"type"`
	Title         string           `json:"title"`
	Goal          string           `json:"goal"`
	Epic          *EpicRef         `json:"epic"`
	Points        *float64         `json:"points"`
	AssigneeID    *int64           `json:"assignee_id"`
	ProjectID     *int64           `json:"project_id"`
	Ready         scrum.ReadyState `json:"ready"`
	CreatedBy     int64            `json:"created_by"`
	CreatedOrigin string           `json:"created_origin"`
	CreatedVia    string           `json:"created_via"`
	BacklogBy     *int64           `json:"backlog_by"`
	OwnerName     string           `json:"owner_name"` // dono do dispositivo, para "aberto pelo agente da <dono>"
}

// BacklogView é a tela do Backlog.
type BacklogView struct {
	Planned *struct {
		Sprint Sprint       `json:"sprint"`
		Items  []BacklogRow `json:"items"`
	} `json:"planned"`
	Active *struct {
		Number int `json:"number"`
	} `json:"active"`
	Backlog []BacklogRow `json:"backlog"`
	Summary struct {
		Count  int     `json:"count"`
		Points float64 `json:"points"`
		Ready  int     `json:"ready"`
	} `json:"summary"`
	Origins  []string `json:"origins"`  // distintas dos itens abertos do backlog + "Web do time" sempre (D16)
	Velocity *float64 `json:"velocity"` // nil nesta fatia: não há sprint encerrado
}

const originWeb = "Web do time"

// originLabel escreve o chip de origem: "Claude · MCP", "Gemini · markdown", "Web do time".
func originLabel(via, origin string) string {
	if origin == "web" {
		return originWeb
	}
	if origin == "mcp" {
		origin = "MCP"
	}
	if via == "" {
		return origin
	}
	return via + " · " + origin
}

// Backlog monta a tela: sprint planejado, sprint ativo e itens abertos fora de
// sprint, em ordem de backlog_rank. mode é reservado; "" traz tudo.
func (s *Store) Backlog(mode string) (BacklogView, error) {
	var v BacklogView
	cfg, err := s.TeamConfig()
	if err != nil {
		return v, err
	}
	planned, err := s.Sprints("planejado")
	if err != nil {
		return v, err
	}
	active, err := s.Sprints("ativo")
	if err != nil {
		return v, err
	}
	var plannedID int64
	if len(planned) > 0 {
		plannedID = planned[0].ID
		v.Planned = &struct {
			Sprint Sprint       `json:"sprint"`
			Items  []BacklogRow `json:"items"`
		}{Sprint: planned[0], Items: []BacklogRow{}}
	}
	if len(active) > 0 {
		v.Active = &struct {
			Number int `json:"number"`
		}{Number: active[0].Number}
	}
	rows, err := s.DB.Query(`SELECT c.id, c.key, c.type, c.title, c.goal, c.points, c.assignee_id, c.project_id,
 c.created_by, c.created_origin, c.created_via, c.backlog_by,
 e.key, e.title, e.epic_color,
 COALESCE((SELECT m.name FROM devices d JOIN members m ON m.id = d.member_id WHERE d.id = c.owner_device_id), ''),
 (SELECT COUNT(*) FROM criteria k WHERE k.card_id = c.id AND k.removed_at IS NULL),
 i.sprint_id, sp.state
 FROM cards c
 LEFT JOIN cards e ON e.id = c.parent_id
 LEFT JOIN sprint_items i ON i.card_id = c.id AND i.removed_at IS NULL
 LEFT JOIN sprints sp ON sp.id = i.sprint_id
 WHERE c.backlog_at IS NOT NULL AND c.story_id IS NULL AND c.accepted_at IS NULL AND c.canceled_at IS NULL
 ORDER BY c.backlog_rank, c.id`)
	if err != nil {
		return v, err
	}
	defer rows.Close()
	v.Backlog = []BacklogRow{}
	seen := map[string]bool{originWeb: true}
	for rows.Next() {
		var r BacklogRow
		var ek, et, ec sql.NullString
		var id int64
		var crit int
		var sprintID sql.NullInt64
		var state sql.NullString
		var points sql.NullFloat64
		var assignee, project, by sql.NullInt64
		if err := rows.Scan(&id, &r.Key, &r.Type, &r.Title, &r.Goal, &points, &assignee, &project,
			&r.CreatedBy, &r.CreatedOrigin, &r.CreatedVia, &by, &ek, &et, &ec, &r.OwnerName, &crit, &sprintID, &state); err != nil {
			return v, err
		}
		if state.String == "ativo" {
			continue
		}
		if points.Valid {
			r.Points = &points.Float64
		}
		r.AssigneeID, r.ProjectID, r.BacklogBy = ptrInt(assignee), ptrInt(project), ptrInt(by)
		if ek.Valid {
			r.Epic = &EpicRef{Key: ek.String, Title: et.String, Color: ec.String}
		}
		r.Ready = scrum.Ready(scrum.ReadyInput{Type: r.Type, Goal: r.Goal, Criteria: crit, Points: r.Points,
			HasProject: r.ProjectID != nil, ForecastMode: cfg.ForecastMode})
		if state.String == "planejado" && sprintID.Int64 == plannedID && v.Planned != nil {
			v.Planned.Items = append(v.Planned.Items, r)
			continue
		}
		v.Backlog = append(v.Backlog, r)
		v.Summary.Count++
		if r.Points != nil {
			v.Summary.Points += *r.Points
		}
		if r.Ready.Ready {
			v.Summary.Ready++
		}
		seen[originLabel(r.CreatedVia, r.CreatedOrigin)] = true
	}
	if err := rows.Err(); err != nil {
		return v, err
	}
	v.Origins = make([]string, 0, len(seen))
	for o := range seen {
		v.Origins = append(v.Origins, o)
	}
	sort.Strings(v.Origins)
	return v, nil
}

// Move pede a posição de um item: logo depois de AfterKey ou, sem ele, logo
// antes de BeforeKey (com os dois, vale AfterKey; BeforeKey só é conferido, e
// assim vizinhos que deixaram de ser adjacentes não empatam o rank). Sem
// nenhum, vai para o fim. SprintID põe no sprint planejado; nulo, no backlog.
type Move struct {
	Key       string  `json:"key"`
	BeforeKey *string `json:"before_key"`
	AfterKey  *string `json:"after_key"`
	SprintID  *int64  `json:"sprint_id"`
}

const openItemWhere = `backlog_at IS NOT NULL AND story_id IS NULL AND accepted_at IS NULL AND canceled_at IS NULL`

// neighbourRank lê o rank de um vizinho, que precisa ser outro item aberto.
func neighbourRank(tx *sql.Tx, key *string, self int64) (*float64, error) {
	if key == nil {
		return nil, nil
	}
	var id int64
	var rank sql.NullFloat64
	err := tx.QueryRow(`SELECT id, backlog_rank FROM cards WHERE key = ? AND `+openItemWhere, *key).Scan(&id, &rank)
	if err != nil {
		return nil, mapErr(err)
	}
	if id == self || !rank.Valid {
		return nil, fmt.Errorf("%w: vizinho inválido", ErrInvalid)
	}
	return &rank.Float64, nil
}

// adjacent acha o vizinho que falta quando só um lado veio: o item aberto mais
// próximo (fora o próprio) acima de prev ou abaixo de next.
func adjacent(tx *sql.Tx, prev, next *float64, self int64) (*float64, *float64, error) {
	var r sql.NullFloat64
	switch {
	case prev != nil && next == nil:
		if err := tx.QueryRow(`SELECT MIN(backlog_rank) FROM cards WHERE `+openItemWhere+` AND id <> ? AND backlog_rank > ?`,
			self, *prev).Scan(&r); err != nil {
			return nil, nil, err
		}
		if r.Valid {
			next = &r.Float64
		}
	case next != nil && prev == nil:
		if err := tx.QueryRow(`SELECT MAX(backlog_rank) FROM cards WHERE `+openItemWhere+` AND id <> ? AND backlog_rank < ?`,
			self, *next).Scan(&r); err != nil {
			return nil, nil, err
		}
		if r.Valid {
			prev = &r.Float64
		}
	}
	return prev, next, nil
}

// renumberTx renumera os itens abertos em 1..n, mantendo a ordem atual.
func renumberTx(tx *sql.Tx) error {
	rows, err := tx.Query(`SELECT id FROM cards WHERE ` + openItemWhere + ` ORDER BY backlog_rank, id`)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for i, id := range ids {
		if _, err := tx.Exec(`UPDATE cards SET backlog_rank = ? WHERE id = ?`, float64(i+1), id); err != nil {
			return err
		}
	}
	return nil
}

// MoveItem põe o item entre os vizinhos e, se pedido, no sprint planejado ou de
// volta ao backlog, numa transação só.
func (s *Store) MoveItem(m Move, by int64, origin string, at time.Time) error {
	return s.tx(func(tx *sql.Tx) error {
		c, err := cardByKey(tx, m.Key)
		if err != nil {
			return err
		}
		if !c.IsItem || c.AcceptedAt != nil || c.CanceledAt != nil {
			return errSoItemAberto
		}
		var curSprint int64
		var curState string
		err = tx.QueryRow(`SELECT s.id, s.state FROM sprint_items i JOIN sprints s ON s.id = i.sprint_id
 WHERE i.card_id = ? AND i.removed_at IS NULL`, c.ID).Scan(&curSprint, &curState)
		switch {
		case err == sql.ErrNoRows:
			curSprint = 0
		case err != nil:
			return err
		case curState == "ativo":
			return fmt.Errorf("%w: o item está no sprint ativo", ErrConflict)
		}
		if m.SprintID != nil {
			sp, err := sprintByID(tx, *m.SprintID)
			if err != nil {
				return err
			}
			if sp.State != "planejado" {
				return fmt.Errorf("%w: só dá para arrastar para o sprint planejado", ErrConflict)
			}
			if curSprint != sp.ID {
				if curSprint != 0 {
					if _, err := leaveSprintTx(tx, curSprint, c.ID, by, at); err != nil {
						return err
					}
				}
				if err := putSprintItemTx(tx, sp.ID, c.ID, by, origin, at); err != nil {
					return err
				}
			}
		} else if curSprint != 0 {
			sp, err := leaveSprintTx(tx, curSprint, c.ID, by, at)
			if err != nil {
				return err
			}
			if _, err := addChange(tx, c.ID, by, "sprint", strconv.Itoa(sp.Number), "", origin, at); err != nil {
				return err
			}
		}
		for tries := 0; ; tries++ {
			prev, err := neighbourRank(tx, m.AfterKey, c.ID)
			if err != nil {
				return err
			}
			next, err := neighbourRank(tx, m.BeforeKey, c.ID)
			if err != nil {
				return err
			}
			if prev != nil {
				next = nil
			}
			var rank float64
			var renumber bool
			if prev == nil && next == nil {
				var max sql.NullFloat64
				if err := tx.QueryRow(`SELECT MAX(backlog_rank) FROM cards WHERE `+openItemWhere+` AND id <> ?`, c.ID).Scan(&max); err != nil {
					return err
				}
				var mx *float64
				if max.Valid {
					mx = &max.Float64
				}
				rank = scrum.RankEnd(mx)
			} else {
				if prev, next, err = adjacent(tx, prev, next, c.ID); err != nil {
					return err
				}
				rank, renumber = scrum.RankBetween(prev, next)
			}
			if renumber {
				if tries > 0 {
					return fmt.Errorf("%w: não foi possível reordenar", ErrConflict)
				}
				if err := renumberTx(tx); err != nil {
					return err
				}
				continue
			}
			_, err = tx.Exec(`UPDATE cards SET backlog_rank = ? WHERE id = ?`, rank, c.ID)
			return err
		}
	})
}
