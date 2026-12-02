package store

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCampos_MigracaoPreservaCards(t *testing.T) {
	path := filepath.Join(t.TempDir(), "team.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"001_init.sql", "002_sync.sql"} {
		body, err := migrationsFS.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(string(body)); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("PRAGMA user_version = " + string(rune('1'+i))); err != nil {
			t.Fatal(err)
		}
	}
	ts := fmtTime(t0)
	mustExec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`INSERT INTO members(email, name, role, password_hash, created_at) VALUES ('a@x.com','Ana','admin','h',?)`, ts)
	mustExec(`INSERT INTO projects(name, repo_url, created_at) VALUES ('App','github.com/o/a',?)`, ts)
	mustExec(`INSERT INTO devices(member_id, name, token_hash, created_at) VALUES (1,'pc','th',?)`, ts)
	ins := `INSERT INTO cards(key, project_id, title, title_at, title_by, title_origin, goal_at, goal_by, goal_origin,
 done_when_at, done_when_by, done_when_origin, created_by, created_origin, created_at, dev_json, owner_device_id, local_card_id)
 VALUES (?,1,?,?,1,'web',?,1,'web',?,1,'web',1,'web',?,?,?,?)`
	mustExec(ins, "APP-1", "web", ts, ts, ts, ts, `{}`, nil, nil)
	mustExec(ins, "APP-2", "dev", ts, ts, ts, ts, `{"summary":"x"}`, 1, 7)
	mustExec(`INSERT INTO card_changes(card_id, member_id, field, old, new, origin, at) VALUES (1,1,'title','a','b','web',?)`, ts)
	db.Close()

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, k := range []string{"APP-1", "APP-2"} {
		c, err := s.Card(k)
		if err != nil {
			t.Fatal(err)
		}
		if c.Type != "tarefa" || c.Priority != "media" || c.Points != nil || c.ParentID != nil || c.ParentKey != "" {
			t.Errorf("%s: padrões errados: %+v", k, c)
		}
		if !reflect.DeepEqual(c.Labels, []string{}) {
			t.Errorf("%s: labels = %#v, quero []string{}", k, c.Labels)
		}
	}
	var id, owner sql.NullInt64
	var dev string
	s.DB.QueryRow(`SELECT id, dev_json, owner_device_id FROM cards WHERE key = 'APP-2'`).Scan(&id, &dev, &owner)
	if id.Int64 != 2 || !strings.Contains(dev, `"summary"`) || owner.Int64 != 1 {
		t.Errorf("APP-2 mudou: id=%v dev=%s owner=%v", id, dev, owner)
	}
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM card_changes`).Scan(&n)
	if n != 1 {
		t.Errorf("card_changes = %d", n)
	}
}

func TestCampos_LeituraComEpico(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	e, err := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "Épico"}, m.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	f, err := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "Filha"}, m.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	x, err := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "Cancelada"}, m.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`UPDATE cards SET type='epico' WHERE id=?`,
	} {
		if _, err := s.DB.Exec(q, e.ID); err != nil {
			t.Fatal(err)
		}
	}
	s.DB.Exec(`UPDATE cards SET parent_id=?, points=3 WHERE id=?`, e.ID, f.ID)
	s.DB.Exec(`UPDATE cards SET parent_id=?, canceled_at=? WHERE id=?`, e.ID, fmtTime(t0), x.ID)
	s.DB.Exec(`INSERT INTO card_labels(card_id, label) VALUES (?, 'b'), (?, 'a')`, f.ID, f.ID)

	got, err := s.Card(f.Key)
	if err != nil {
		t.Fatal(err)
	}
	if got.ParentKey != e.Key || got.ParentID == nil || *got.ParentID != e.ID ||
		!reflect.DeepEqual(got.Labels, []string{"a", "b"}) || got.Points == nil || *got.Points != 3 {
		t.Errorf("filha: %+v", got)
	}
	if got.Children != nil {
		t.Errorf("filha não tem children")
	}
	ep, err := s.Card(e.Key)
	if err != nil {
		t.Fatal(err)
	}
	three := 3.0
	want := []Child{{Key: f.Key, Title: "Filha", Column: f.Column, Points: &three}}
	if !reflect.DeepEqual(ep.Children, want) {
		t.Errorf("children = %+v", ep.Children)
	}
	list, err := s.ListCards(CardFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.Children != nil {
			t.Errorf("%s: children na lista", c.Key)
		}
		if c.Key == f.Key && !reflect.DeepEqual(c.Labels, []string{"a", "b"}) {
			t.Errorf("labels na lista = %v", c.Labels)
		}
		if c.Labels == nil {
			t.Errorf("%s: labels nil na lista", c.Key)
		}
	}
}

func TestCampos_JSONComListaVazia(t *testing.T) {
	s := novo(t)
	m, p := base(t, s)
	c, err := s.CreateCard(NewCard{ProjectID: &p.ID, Title: "x"}, m.ID, "web", t0)
	if err != nil {
		t.Fatal(err)
	}
	c, _ = s.Card(c.Key)
	b, _ := json.Marshal(c)
	if !strings.Contains(string(b), `"labels":[]`) || strings.Contains(string(b), `"children"`) {
		t.Errorf("json = %s", b)
	}
}
