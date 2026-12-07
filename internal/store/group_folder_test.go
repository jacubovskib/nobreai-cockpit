package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/testpath"
)

func TestMigrationMarksPathlessGroups(t *testing.T) {
	path := t.TempDir() + "/cockpit.db"
	s, err := openUpTo(path, 12)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`INSERT INTO projects(name, path) VALUES ('g', NULL), ('r', '/w/r')`); err != nil {
		t.Fatal(err)
	}
	if err := s.migrateUpTo(1 << 30); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ps, err := s.ListProjects()
	if err != nil || len(ps) != 2 {
		t.Fatalf("%+v %v", ps, err)
	}
	if ps[0].Kind != "group" || !ps[0].IsGroup() || ps[1].Kind != "repo" || ps[1].IsGroup() {
		t.Errorf("kinds: %+v", ps)
	}
}

func TestCreateGroupAtRules(t *testing.T) {
	setHome(t, t.TempDir())
	s := newTestStore(t)
	g, err := s.CreateGroupAt("bravonix", testpath.Abs("/w/bravonix"))
	if err != nil || g.Kind != "group" || g.Path != testpath.Abs("/w/bravonix") {
		t.Fatalf("%+v %v", g, err)
	}
	home, _ := os.UserHomeDir()
	for _, bad := range []string{home, testpath.Abs("/"), "relativo/x"} {
		if _, err := s.CreateGroupAt("x", bad); !errors.Is(err, ErrFamily) {
			t.Errorf("%q: esperava ErrFamily, veio %v", bad, err)
		}
	}
	mustProject(t, s, "repo", testpath.Abs("/w/repo"))
	_, err = s.CreateGroupAt("y", testpath.Abs("/w/repo/sub"))
	if !errors.Is(err, ErrFamily) || !strings.Contains(err.Error(), "a pasta do grupo fica dentro do projeto repo") {
		t.Errorf("dentro de projeto: %v", err)
	}
	// grupo sem pasta continua existindo e com kind group
	g2, err := s.CreateGroup("solto")
	if err != nil || g2.Kind != "group" {
		t.Errorf("%+v %v", g2, err)
	}
	r := mustProject(t, s, "r2", testpath.Abs("/w/r2"))
	if r.Kind != "repo" {
		t.Errorf("repo kind = %q", r.Kind)
	}
}

func TestGroupFolderChildMustBeInside(t *testing.T) {
	s := newTestStore(t)
	g, _ := s.CreateGroupAt("bravonix", testpath.Abs("/w/bravonix"))
	if _, _, err := s.CreateChild("turing-back", testpath.Abs("/w/bravonix/turing-back"), g.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CreateChild("outro", testpath.Abs("/w/outro"), g.ID); !errors.Is(err, ErrFamily) {
		t.Errorf("esperava ErrFamily, veio %v", err)
	}
}

func TestProjectForPathGroupFolder(t *testing.T) {
	s := newTestStore(t)
	g, _ := s.CreateGroupAt("bravonix", testpath.Abs("/w/bravonix"))
	k := mustChild(t, s, "turing-back", testpath.Abs("/w/bravonix/turing-back"), g.ID)
	for cwd, want := range map[string]int64{
		testpath.Abs("/w/bravonix"):                 g.ID,
		testpath.Abs("/w/bravonix/docs"):            g.ID,
		testpath.Abs("/w/bravonix/turing-back/src"): k.ID,
	} {
		p, err := s.ProjectForPath(cwd)
		if err != nil || p == nil || p.ID != want {
			t.Errorf("%s: %+v %v, esperava %d", cwd, p, err, want)
		}
	}
	if p, _ := s.ProjectForPath(testpath.Abs("/w/fora")); p != nil {
		t.Errorf("/w/fora: %+v", p)
	}
	// grupo sem pasta continua fora
	if _, err := s.CreateGroup("semPasta"); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.ProjectForPath(testpath.Abs("/")); p != nil {
		t.Errorf("/: %+v", p)
	}
}

func TestProjectForLocationLinkedWorktreeBeatsGroup(t *testing.T) {
	s := newTestStore(t)
	g, _ := s.CreateGroupAt("bravonix", testpath.Abs("/w/bravonix"))
	k := mustChild(t, s, "turing-front-2", testpath.Abs("/w/bravonix/turing-front-2"), g.ID)
	l := SessionLocation{WorktreeLinked: true, Worktree: testpath.Abs("/w/bravonix/.worktrees/x"), Main: testpath.Abs("/w/bravonix/turing-front-2")}
	p, err := s.ProjectForLocation(testpath.Abs("/w/bravonix/.worktrees/x/src"), l)
	if err != nil || p == nil || p.ID != k.ID {
		t.Fatalf("%+v %v, esperava o filho", p, err)
	}
	// Main fora de qualquer projeto: fica o grupo.
	l.Main = testpath.Abs("/w/bravonix/nao-cadastrado")
	p, _ = s.ProjectForLocation(testpath.Abs("/w/bravonix/.worktrees/x/src"), l)
	if p == nil || p.ID != g.ID {
		t.Errorf("esperava o grupo: %+v", p)
	}
}

func TestGroupGainsFolder(t *testing.T) {
	s := newTestStore(t)
	g, _ := s.CreateGroup("g")
	mustChild(t, s, "x", testpath.Abs("/w/b/x"), g.ID)
	g.Path = testpath.Abs("/w/c")
	if err := s.UpdateProject(g); !errors.Is(err, ErrFamily) || !strings.Contains(err.Error(), "o sub-projeto x fica fora da pasta nova do grupo") {
		t.Fatalf("esperava recusa: %v", err)
	}
	g.Path = testpath.Abs("/w/b")
	if err := s.UpdateProject(g); err != nil {
		t.Fatal(err)
	}
	ps, _ := s.ListProjects()
	if ps[0].Path != testpath.Abs("/w/b") || ps[0].Kind != "group" {
		t.Errorf("%+v", ps[0])
	}
}

func TestRepoProjectOfGroupFolderChild(t *testing.T) {
	s := newTestStore(t)
	g, _ := s.CreateGroupAt("bravonix", testpath.Abs("/w/bravonix"))
	k := mustChild(t, s, "turing-back", testpath.Abs("/w/bravonix/turing-back"), g.ID)
	got, err := s.RepoProject(k)
	if err != nil || got.ID != k.ID {
		t.Errorf("%+v %v", got, err)
	}
}

func TestUpdateGroupFolderRules(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	s := newTestStore(t)
	mustProject(t, s, "repo", testpath.Abs("/w/repo"))
	g, _ := s.CreateGroup("g")
	for _, bad := range []string{"relativo/x", testpath.Abs("/"), home, testpath.Abs("/w/repo/sub"), testpath.Abs("/w/repo")} {
		g.Path = bad
		if err := s.UpdateProject(g); !errors.Is(err, ErrFamily) {
			t.Errorf("%q: esperava ErrFamily, veio %v", bad, err)
		}
	}
	g.Path = testpath.Abs("/w/g")
	if err := s.UpdateProject(g); err != nil {
		t.Fatal(err)
	}
	// o próprio grupo e os filhos não contam como sobreposição
	mustChild(t, s, "k", testpath.Abs("/w/g/k"), g.ID)
	g.Path = testpath.Abs("/w/g2")
	if err := s.UpdateProject(g); !errors.Is(err, ErrFamily) {
		t.Errorf("filho fora: %v", err)
	}
	g.Path = ""
	if err := s.UpdateProject(g); !errors.Is(err, ErrFamily) || !strings.Contains(err.Error(), "sem pasta") {
		t.Errorf("grupo com filhos sem pasta: %v", err)
	}
}

func TestCreateGroupAtResolvesSymlinkedHome(t *testing.T) {
	real := t.TempDir()
	link := t.TempDir() + "/link"
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	setHome(t, link)
	s := newTestStore(t)
	if _, err := s.CreateGroupAt("h", real); !errors.Is(err, ErrFamily) {
		t.Errorf("home pelo caminho real: %v", err)
	}
	if _, err := s.CreateGroupAt("h2", filepath.Dir(real)); !errors.Is(err, ErrFamily) {
		t.Errorf("ancestral da home: %v", err)
	}
}

func TestUpdateRepoWithoutPathRefused(t *testing.T) {
	s := newTestStore(t)
	r := mustProject(t, s, "r", testpath.Abs("/w/r"))
	r.Path = ""
	if err := s.UpdateProject(r); !errors.Is(err, ErrFamily) || !strings.Contains(err.Error(), "um repositório precisa de uma pasta") {
		t.Errorf("%v", err)
	}
}

func TestGroupCannotBeChild(t *testing.T) {
	s := newTestStore(t)
	p := mustProject(t, s, "p", testpath.Abs("/w/p"))
	g, _ := s.CreateGroupAt("g", testpath.Abs("/w/p2"))
	if _, err := s.SetParent(g.ID, &p.ID); !errors.Is(err, ErrFamily) {
		t.Errorf("%v", err)
	}
}

func TestProjectForLocationPlainRepoKeepsOwner(t *testing.T) {
	s := newTestStore(t)
	r := mustProject(t, s, "r", testpath.Abs("/w/r"))
	mustProject(t, s, "other", testpath.Abs("/w/other"))
	l := SessionLocation{WorktreeLinked: true, Worktree: testpath.Abs("/w/r/.worktrees/x"), Main: testpath.Abs("/w/other")}
	p, err := s.ProjectForLocation(testpath.Abs("/w/r/.worktrees/x/src"), l)
	if err != nil || p == nil || p.ID != r.ID {
		t.Errorf("%+v %v", p, err)
	}
}

func TestMoveHistoryFromGroupFolder(t *testing.T) {
	s := newTestStore(t)
	g, _ := s.CreateGroupAt("g", testpath.Abs("/w/g"))
	card, err := s.CreateCard(domain.Card{Title: "c", ProjectID: g.ID})
	if err != nil {
		t.Fatal(err)
	}
	cid := card.ID
	sessionIn(t, s, "claude:a", 1, g.ID, testpath.Abs("/w/g/k/src"), "", &cid)
	sessionIn(t, s, "claude:b", 2, g.ID, testpath.Abs("/w/g/docs"), "", nil)
	k, m, err := s.CreateChild("k", testpath.Abs("/w/g/k"), g.ID)
	if err != nil || m.Sessions != 1 || m.Cards != 1 {
		t.Fatalf("%+v %v", m, err)
	}
	if projectOf(t, s, "claude:a") != k.ID || projectOf(t, s, "claude:b") != g.ID {
		t.Error("sessões no projeto errado")
	}
}

// setHome troca a home do usuário: HOME no Unix, USERPROFILE no Windows.
func setHome(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
}
