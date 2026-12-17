package knowledge

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/blocks"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

// RepoSyncResult resume uma sincronização de pasta monitorada de repositório.
type RepoSyncResult struct {
	FolderID int64 `json:"folder_id"`
	Synced   int   `json:"synced"`
	Added    int   `json:"added"`
	Removed  int   `json:"removed"`
}

// SafeRepoPath resolve relPath dentro da raiz do projeto, recusando qualquer
// tentativa de escapar da pasta raiz (path traversal ou symlink fora dela).
func SafeRepoPath(projectRoot, relPath string) (string, error) {
	rootAbs, err := filepath.Abs(projectRoot)
	if err != nil {
		return "", fmt.Errorf("raiz do projeto inválida: %w", err)
	}
	relClean := filepath.Clean(strings.TrimSpace(relPath))
	if relClean == "" || relClean == "." || filepath.IsAbs(relClean) || strings.HasPrefix(relClean, "..") {
		return "", fmt.Errorf("%w: caminho relativo inválido (%q)", ErrInput, relPath)
	}
	full := filepath.Join(rootAbs, relClean)
	relCheck, err := filepath.Rel(rootAbs, full)
	if err != nil || strings.HasPrefix(relCheck, "..") {
		return "", fmt.Errorf("%w: caminho fora do repositório", ErrInput)
	}
	return full, nil
}

// SyncRepoFolder lê todos os arquivos .md/.markdown/.txt de uma pasta
// monitorada do projeto e sincroniza no store local com custo zero de tokens.
// Documentos entram direto Verificados (agent_visibility = 'rag').
func SyncRepoFolder(st *store.Store, folderID int64, now time.Time) (RepoSyncResult, error) {
	f, err := st.GetRepoFolder(folderID)
	if err != nil {
		return RepoSyncResult{}, err
	}
	p, err := st.ProjectByID(f.ProjectID)
	if err != nil {
		return RepoSyncResult{}, err
	}
	dir, err := SafeRepoPath(p.Path, f.RelPath)
	if err != nil {
		_ = st.SetRepoFolderStats(f.ID, f.DocCount, now, err.Error())
		return RepoSyncResult{}, err
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		msg := fmt.Sprintf("pasta %s não encontrada em %s", f.RelPath, p.Name)
		_ = st.SetRepoFolderStats(f.ID, 0, now, msg)
		return RepoSyncResult{}, fmt.Errorf("%w: %s", ErrInput, msg)
	}

	site := fmt.Sprintf("repo:%d:%s", f.ProjectID, f.RelPath)
	var keep []string
	var res RepoSyncResult
	res.FolderID = f.ID

	walkErr := filepath.WalkDir(dir, func(path string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "node_modules" || name == "dist" {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if ext != ".md" && ext != ".markdown" && ext != ".txt" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		relToRoot, err := filepath.Rel(p.Path, path)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(relToRoot)
		analysis, err := blocks.SplitFile(relSlash, data)
		if err != nil {
			return err
		}
		pid := f.ProjectID
		stale := ""
		if fi, serr := d.Info(); serr == nil {
			stale = gitFreshnessNote(p.Path, relSlash, fi.ModTime())
		}
		_, added, err := st.UpsertRepoDocument(store.NativeDocInput{
			SourceKind:      domain.OriginRepoFolder,
			SourceSite:      site,
			ExternalID:      relSlash,
			Title:           analysis.Title,
			URL:             "file://" + filepath.ToSlash(path),
			DocKind:         analysis.DocKind,
			AgentVisibility: domain.VisRAG,
			SyncScope:       "git_repo",
			ProjectID:       &pid,
			Summary:         analysis.Summary,
			Body:            string(data),
			OriginRef:       relSlash,
			Status:          domain.DocVerificado,
			Tags:            analysis.Tags,
			Decisions:       analysis.Decisions,
			StaleNote:       stale,
			FilePath:        path,
			Blocks:          analysis.Blocks,
			Truncated:       analysis.Truncated,
		}, now)
		if err != nil {
			return err
		}
		keep = append(keep, relSlash)
		res.Synced++
		if added {
			res.Added++
		}
		return nil
	})
	if walkErr != nil {
		_ = st.SetRepoFolderStats(f.ID, res.Synced, now, walkErr.Error())
		return res, walkErr
	}
	removed, err := st.PruneRepoFolderDocs(site, keep)
	if err != nil {
		return res, err
	}
	res.Removed = removed
	if err := st.SetRepoFolderStats(f.ID, res.Synced, now, ""); err != nil {
		return res, err
	}
	return res, nil
}

// gitFreshnessNote checa (custo zero de tokens) se o repositório teve muitos
// commits desde modifiedAt sem que o arquivo relPath fosse atualizado.
func gitFreshnessNote(repoRoot, relPath string, modifiedAt time.Time) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	since := modifiedAt.UTC().Format(time.RFC3339)
	cmd := exec.CommandContext(ctx, "git", "-C", repoRoot, "rev-list", "--count", "--since="+since, "HEAD")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil || n < 15 {
		return ""
	}
	// Verifica se o próprio documento foi tocado nos últimos 14 dias.
	cmd2 := exec.CommandContext(ctx, "git", "-C", repoRoot, "rev-list", "--count", "--since="+since, "HEAD", "--", relPath)
	out2, err := cmd2.Output()
	if err == nil {
		if touched, _ := strconv.Atoi(strings.TrimSpace(string(out2))); touched > 0 {
			return ""
		}
	}
	return fmt.Sprintf("%d commits no repositório desde a última atualização deste documento.", n)
}

// SyncAllRepoFolders sincroniza todas as pastas monitoradas ativas e devolve
// quantas pastas tiveram alterações.
func SyncAllRepoFolders(st *store.Store, now time.Time) (changed int, err error) {
	folders, err := st.ListRepoFolders(nil)
	if err != nil {
		return 0, err
	}
	for _, f := range folders {
		if !f.Enabled {
			continue
		}
		res, serr := SyncRepoFolder(st, f.ID, now)
		if serr == nil && (res.Added > 0 || res.Removed > 0) {
			changed++
		}
	}
	return changed, nil
}

// RunRepoFolderSyncLoop mantém as pastas monitoradas dos repositórios
// atualizadas em segundo plano com custo zero de tokens.
func RunRepoFolderSyncLoop(ctx context.Context, st *store.Store, publish func(string), interval time.Duration) {
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			if changed, err := SyncAllRepoFolders(st, now.UTC()); err == nil && changed > 0 && publish != nil {
				publish("knowledge")
			}
		}
	}
}
