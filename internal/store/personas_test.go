package store

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

func TestPersonaUpgradeAndConcurrentRevision(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db")
	old, e := openUpTo(path, 39)
	if e != nil {
		t.Fatal(e)
	}
	p, e := old.CreateProject("app", t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	old.Close()
	s, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	st, e := s.GetSettings()
	if e != nil || st.Orchestration {
		t.Fatal(e)
	}
	st.Orchestration = true
	if e = s.PutSettings(st); e != nil {
		t.Fatal(e)
	}
	m := PersonaChange{Project: p.ID, Action: "create", Profile: domain.PersonaProfile{Name: "Maia", Role: "lead"}}
	v, e := s.ChangePersona("create", m)
	if e != nil {
		t.Fatal(e)
	}
	if again, e := s.ChangePersona("create", m); e != nil || again.ID != v.ID {
		t.Fatal(again, e)
	}
	a := PersonaChange{Action: "activate", Project: p.ID, ID: v.ID, Revision: 1, Role: "lead"}
	if _, e = s.ChangePersona("activate", a); e != nil {
		t.Fatal(e)
	}
	if _, e = s.ChangePersona("stale", a); !errors.Is(e, ErrPersonaConflict) {
		t.Fatal("ativação sem versão esperada", e)
	}
	other, e := s.CreateProject("other", t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	a.Project = other.ID
	if _, e = s.ChangePersona("cross", a); !errors.Is(e, ErrPersonaConflict) {
		t.Fatal(e)
	}
	m.ID = v.ID
	m.Revision = 1
	m.Action = "edit"
	m.Profile.Name = "Nova"
	results := make(chan error, 2)
	for _, k := range []string{"one", "two"} {
		go func() { _, e := s.ChangePersona(k, m); results <- e }()
	}
	x, y := <-results, <-results
	if !(x == nil && errors.Is(y, ErrPersonaConflict) || y == nil && errors.Is(x, ErrPersonaConflict)) {
		t.Fatal(x, y)
	}
	m.Action = "archive"
	m.Revision = 2
	if _, e = s.ChangePersona("archive", m); !errors.Is(e, ErrPersonaConflict) {
		t.Fatal(e)
	}
	s2, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer s2.Close()
	vs, e := s2.Personas(p.ID)
	if e != nil || len(vs) != 2 || vs[0].Active || !vs[1].Active || vs[1].Name != "Maia" {
		t.Fatal(vs, e)
	}
	if st, e = s2.GetSettings(); e != nil || !st.Orchestration {
		t.Fatal(e)
	}
}
