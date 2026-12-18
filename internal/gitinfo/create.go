package gitinfo

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// WorktreeCreator cria novos worktrees git.
type WorktreeCreator interface {
	// AddWorktree cria um worktree em path para branch. Se branch já existe
	// localmente, faz checkout dela; senão cria nova branch a partir de base
	// (vazio = HEAD atual).
	AddWorktree(repo, path, branch, base string) error
}

// DiffReader lê o diff de um arquivo dentro de um worktree.
type DiffReader interface {
	FileDiff(worktreePath, filePath string) (string, error)
	BranchFileDiff(worktreePath, base, filePath string) (string, error)
}

var (
	_ WorktreeCreator = Exec{}
	_ DiffReader      = Exec{}
)

const maxDiffBytes = 64 * 1024

// AddWorktree executa git worktree add em repo.
func (Exec) AddWorktree(repo, path, branch, base string) error {
	if path == "" || strings.HasPrefix(path, "-") {
		return errors.New("caminho de worktree inválido")
	}
	if branch == "" || strings.HasPrefix(branch, "-") {
		return errors.New("nome de branch inválido")
	}
	if _, err := gitWrite(repo, "check-ref-format", "--branch", branch); err != nil {
		return errors.New("nome de branch inválido: " + branch)
	}
	if base != "" && strings.HasPrefix(base, "-") {
		return errors.New("branch base inválida")
	}
	// Verifica se a branch já existe localmente.
	exists := exec.Command("git", gitArgs(repo, nil, "show-ref", "--verify", "--quiet", "refs/heads/"+branch)...).Run() == nil
	var args []string
	if exists {
		args = []string{"worktree", "add", "--", path, branch}
	} else {
		args = []string{"worktree", "add", "-b", branch, "--", path}
		if base != "" {
			args = append(args, base)
		}
	}
	_, err := gitWrite(repo, args...)
	return err
}

// FileDiff devolve o diff unificado de filePath em worktreePath (ou prévia do
// arquivo se for untracked), limitado a 64 KB.
func (Exec) FileDiff(worktreePath, filePath string) (string, error) {
	if filePath == "" || strings.HasPrefix(filePath, "-") || filepath.IsAbs(filePath) {
		return "", errors.New("arquivo inválido")
	}
	clean := filepath.Clean(filePath)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", errors.New("arquivo fora do worktree")
	}
	cmd := exec.Command("git", gitArgs(worktreePath, nil, "diff", "HEAD", "--", clean)...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err == nil && len(out) > 0 {
		return capDiff(string(out)), nil
	}
	// Tenta staged quando não há HEAD ou só está no índice.
	cmd2 := exec.Command("git", gitArgs(worktreePath, nil, "diff", "--cached", "--", clean)...)
	cmd2.Env = append(os.Environ(), "LC_ALL=C")
	if out2, err2 := cmd2.Output(); err2 == nil && len(out2) > 0 {
		return capDiff(string(out2)), nil
	}
	// Arquivo novo (untracked): lê o conteúdo diretamente.
	full := filepath.Join(worktreePath, clean)
	raw, err := os.ReadFile(full)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("+++ " + clean + " (arquivo novo)\n")
	for line := range strings.SplitSeq(string(raw), "\n") {
		b.WriteString("+" + line + "\n")
		if b.Len() > maxDiffBytes {
			break
		}
	}
	return capDiff(b.String()), nil
}

// BranchFileDiff devolve o diff de filePath entre base e HEAD (git diff base...HEAD).
func (Exec) BranchFileDiff(worktreePath, base, filePath string) (string, error) {
	if filePath == "" || strings.HasPrefix(filePath, "-") || filepath.IsAbs(filePath) {
		return "", errors.New("arquivo inválido")
	}
	clean := filepath.Clean(filePath)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", errors.New("arquivo fora do worktree")
	}
	if !validBranch(worktreePath, base) {
		return "", errors.New("branch base inválida")
	}
	cmd := exec.Command("git", gitArgs(worktreePath, []string{"--no-optional-locks"}, "diff", "refs/heads/"+base+"...HEAD", "--", clean)...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return capDiff(string(out)), nil
}

func capDiff(s string) string {
	if len(s) <= maxDiffBytes {
		return s
	}
	return s[:maxDiffBytes] + "\n… (diff truncado em 64 KB)"
}
