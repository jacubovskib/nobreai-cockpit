package api

import (
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

func TestWorktreeCreateAndDiff(t *testing.T) {
	main, _ := gitRepoWithWorktree(t)
	a := worktreesAPI(t)
	p, err := a.st.CreateProject("demo", main)
	if err != nil {
		t.Fatal(err)
	}
	card, err := a.st.CreateCard(domain.Card{Title: "Nova feature", ProjectID: p.ID})
	if err != nil {
		t.Fatal(err)
	}

	wtDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	wtPath := filepath.Join(wtDir, "demo-feat-x")
	rec := a.do(t, "POST", "/api/worktrees", map[string]any{
		"project_id": p.ID,
		"branch":     "feat/x",
		"path":       wtPath,
		"card_key":   card.Key,
	}, 0)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/worktrees = %d: %s", rec.Code, rec.Body)
	}
	gotCard, _ := a.st.GetCard(card.Key)
	if gotCard.Branch != "feat/x" {
		t.Fatalf("card branch = %q, want feat/x", gotCard.Branch)
	}

	// Modifica arquivo no worktree e pede o diff.
	if err := os.WriteFile(filepath.Join(wtPath, "a.txt"), []byte("a\nworld\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	q := url.Values{"project": {strconv.FormatInt(p.ID, 10)}, "path": {wtPath}, "file": {"a.txt"}}
	rec2 := a.do(t, "GET", "/api/worktrees/diff?"+q.Encode(), nil, 0)
	if rec2.Code != http.StatusOK {
		t.Fatalf("GET /api/worktrees/diff = %d: %s", rec2.Code, rec2.Body)
	}
	body := decode[map[string]string](t, rec2)
	if !strings.Contains(body["diff"], "+world") {
		t.Fatalf("diff = %q, want +world", body["diff"])
	}
}

func TestWorktreeDuplicateAndBranchDiff(t *testing.T) {
	main, linked := gitRepoWithWorktree(t)
	a := worktreesAPI(t)
	p, err := a.st.CreateProject("demo", main)
	if err != nil {
		t.Fatal(err)
	}

	// Linked worktree está limpo no mesmo HEAD de main -> marcado como duplicate.
	rec := a.do(t, "GET", "/api/worktrees", nil, 0)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/worktrees = %d: %s", rec.Code, rec.Body)
	}
	projects := decode[[]ProjectWorktrees](t, rec)
	if len(projects) != 1 || len(projects[0].Worktrees) < 2 {
		t.Fatalf("unexpected projects/worktrees: %+v", projects)
	}
	var linkedView *WorktreeView
	for i := range projects[0].Worktrees {
		if projects[0].Worktrees[i].Path == linked {
			linkedView = &projects[0].Worktrees[i]
		}
	}
	if linkedView == nil || linkedView.GitSummary == nil {
		t.Fatalf("missing linked worktree or git_summary: %+v", projects[0].Worktrees)
	}
	if linkedView.GitSummary.CleanupReason != "duplicate" {
		t.Fatalf("cleanup_reason = %q, want duplicate", linkedView.GitSummary.CleanupReason)
	}
	if linkedView.GitSummary.DuplicateOf != filepath.Base(main) {
		t.Fatalf("duplicate_of = %q, want %q", linkedView.GitSummary.DuplicateOf, filepath.Base(main))
	}

	// Commita alteração no linked worktree e consulta diff da branch vs base (scope=branch).
	if err := os.WriteFile(filepath.Join(linked, "a.txt"), []byte("a\nbranch-change\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"-C", linked, "add", "a.txt"},
		{"-C", linked, "-c", "user.name=Test", "-c", "user.email=t@t", "commit", "-m", "branch change"},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	q := url.Values{"project": {strconv.FormatInt(p.ID, 10)}, "path": {linked}, "file": {"a.txt"}, "scope": {"branch"}}
	rec2 := a.do(t, "GET", "/api/worktrees/diff?"+q.Encode(), nil, 0)
	if rec2.Code != http.StatusOK {
		t.Fatalf("GET /api/worktrees/diff scope=branch = %d: %s", rec2.Code, rec2.Body)
	}
	body := decode[map[string]string](t, rec2)
	if !strings.Contains(body["diff"], "+branch-change") {
		t.Fatalf("branch diff = %q, want +branch-change", body["diff"])
	}
}
