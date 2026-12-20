package store

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

var ErrPersonaConflict = errors.New("versão ou seleção em conflito, recarregue a equipe")
var ErrPersonaInput = errors.New("dados da persona inválidos")

type PersonaChange struct {
	ExpectedID       int64
	ExpectedRevision int
	Project          int64
	Action           string
	ID               int64
	Revision         int
	Role             string
	Profile          domain.PersonaProfile
}

// A chave é local ao projeto e ao usuário do daemon. A operação integra o digest.
func orchRequest[T any](s *Store, project int64, key string, input any, apply func(*sql.Tx) (T, error)) (out T, err error) {
	if key == "" || len(key) > 128 {
		return out, ErrPersonaInput
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return out, err
	}
	digest := sha256.Sum256(raw)
	tx, err := s.DB.Begin()
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var prev, result []byte
	err = tx.QueryRow("SELECT digest,result FROM orch_requests WHERE project_id=? AND request_key=?", project, key).Scan(&prev, &result)
	if err == nil {
		if !bytes.Equal(prev, digest[:]) {
			return out, ErrPersonaConflict
		}
		err = json.Unmarshal(result, &out)
		return out, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	out, err = apply(tx)
	if err != nil {
		return out, err
	}
	result, err = json.Marshal(out)
	if err != nil {
		return out, err
	}
	_, err = tx.Exec("INSERT INTO orch_requests(project_id,request_key,digest,result) VALUES(?,?,?,?)", project, key, digest[:], string(result))
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func (s *Store) ChangePersona(key string, m PersonaChange) (domain.Persona, error) {
	return orchRequest(s, m.Project, key, m, func(tx *sql.Tx) (domain.Persona, error) {
		v := domain.Persona{ID: m.ID, Revision: m.Revision, PersonaProfile: m.Profile}
		if m.Action == "activate" {
			var activeID int64
			var activeRevision int
			err := tx.QueryRow("SELECT persona_id, revision FROM project_personas WHERE project_id=? AND role=?", m.Project, m.Role).Scan(&activeID, &activeRevision)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return v, err
			}
			if activeID != m.ExpectedID || activeRevision != m.ExpectedRevision {
				return v, ErrPersonaConflict
			}
			res, e := tx.Exec(`INSERT INTO project_personas(project_id,role,persona_id,revision)
 SELECT project_id,role,id,revision FROM personas JOIN persona_versions ON persona_id=id
 WHERE project_id=? AND role=? AND id=? AND revision=? AND archived=0
 ON CONFLICT(project_id,role) DO UPDATE SET persona_id=excluded.persona_id,revision=excluded.revision`, m.Project, m.Role, m.ID, m.Revision)
			if e != nil {
				return v, e
			}
			if n, _ := res.RowsAffected(); n != 1 {
				return v, ErrPersonaConflict
			}
			v.Active = true
			v.Role = m.Role
			return v, nil
		}
		if m.Action == "archive" {
			res, e := tx.Exec(`UPDATE personas SET archived=1 WHERE project_id=? AND id=? AND archived=0
 AND NOT EXISTS(SELECT 1 FROM project_personas WHERE persona_id=personas.id)
 AND ?=(SELECT max(revision) FROM persona_versions WHERE persona_id=personas.id)`, m.Project, m.ID, m.Revision)
			if e != nil {
				return v, e
			}
			if n, _ := res.RowsAffected(); n != 1 {
				return v, ErrPersonaConflict
			}
			return v, nil
		}
		if v.BudgetCents < 0 || v.BudgetCents > 100000000 {
			return v, ErrPersonaInput
		}
		for area, routes := range v.Routes {
			if area != "main" && (v.Role != "engineer" || area != "back" && area != "front" && area != "review") {
				return v, ErrPersonaInput
			}
			for i, route := range routes {
				if route.AccountID < 0 {
					return v, ErrPersonaInput
				}
				kind := domain.RouteKind(route.Provider)
				if kind == "" || route.AllowPaidFallback && (i == 0 || kind != "api") {
					return v, ErrPersonaInput
				}
			}
		}
		v.Name = strings.TrimSpace(v.Name)
		if v.Name == "" || len(v.Name) > 120 {
			return v, ErrPersonaInput
		}
		switch v.Role {
		case "lead", "arch", "engineer", "qa":
		default:
			return v, ErrPersonaInput
		}
		switch m.Action {
		case "create":
			if m.ID != 0 || m.Revision != 0 {
				return v, ErrPersonaInput
			}
			if e := tx.QueryRow("INSERT INTO personas(project_id,role) VALUES(?,?) RETURNING id", m.Project, v.Role).Scan(&v.ID); e != nil {
				return v, e
			}
		case "edit":
			var latest int
			e := tx.QueryRow(`SELECT coalesce(max(revision),0) FROM personas JOIN persona_versions ON persona_id=id WHERE project_id=? AND id=? AND role=? AND archived=0`, m.Project, m.ID, v.Role).Scan(&latest)
			if e != nil {
				return v, e
			}
			if latest == 0 || latest != m.Revision {
				return v, ErrPersonaConflict
			}
		default:
			return v, ErrPersonaInput
		}
		v.Revision++
		raw, e := json.Marshal(v.PersonaProfile)
		if e != nil {
			return v, e
		}
		_, e = tx.Exec("INSERT INTO persona_versions(persona_id,revision,profile) VALUES(?,?,?)", v.ID, v.Revision, string(raw))
		return v, e
	})
}

func (s *Store) Personas(project int64) ([]domain.Persona, error) {
	rows, e := s.DB.Query(`SELECT p.id,v.revision,v.profile,a.persona_id IS NOT NULL
 FROM personas p JOIN persona_versions v ON v.persona_id=p.id
 LEFT JOIN project_personas a ON a.persona_id=p.id AND a.revision=v.revision
 WHERE p.project_id=? AND p.archived=0 ORDER BY p.id,v.revision DESC`, project)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []domain.Persona{}
	for rows.Next() {
		var v domain.Persona
		var raw []byte
		if e = rows.Scan(&v.ID, &v.Revision, &raw, &v.Active); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(raw, &v.PersonaProfile); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
