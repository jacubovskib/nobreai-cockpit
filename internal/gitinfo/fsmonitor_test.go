package gitinfo

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// Um repositório preparado com core.fsmonitor apontando para um programa não
// pode fazer o Cockpit executá-lo: diff e status leem o índice, e é aí que o
// git chamaria o programa.
func TestGitNuncaExecutaFsmonitorDoRepositorio(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("script de shell")
	}
	repo := t.TempDir()
	marker := filepath.Join(t.TempDir(), "executou")
	script := filepath.Join(t.TempDir(), "fsmonitor.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ntouch '"+marker+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "core.fsmonitor=false"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init", "-q")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("um\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "a.txt")
	run("commit", "-q", "-m", "início")
	run("config", "core.fsmonitor", script)
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("dois\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Controle: sem a proteção, o git executa o programa (senão o teste não prova nada).
	if out, err := exec.Command("git", "-C", repo, "status", "--porcelain").CombinedOutput(); err != nil {
		t.Fatalf("controle: %v: %s", err, out)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Skip("este git não executa core.fsmonitor como programa; nada a provar")
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}

	if _, err := git(repo, "diff", "--stat", "HEAD", "--"); err != nil {
		t.Fatal(err)
	}
	if _, err := gitRO(repo, "status", "--porcelain"); err != nil {
		t.Fatal(err)
	}
	if _, err := gitWrite(repo, "status", "--porcelain"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("o Cockpit executou o core.fsmonitor do repositório")
	}
}
