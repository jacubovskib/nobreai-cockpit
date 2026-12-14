package accounts

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// MemoryDir liga o nome da conta à sua pasta de memória do projeto
// (<config>/projects/<slug>/memory).
type MemoryDir struct {
	Account string
	Dir     string
}

// MemoryReport resume o resultado do compartilhamento por conta.
type MemoryReport struct {
	Linked  []string
	Copied  []string
	Skipped []string
}

// ShareMemory junta a memória das contas em canonical e faz cada membro
// apontar para ela (ou receber uma cópia se symlink falhar). Ligações que já
// apontam para outro lugar ficam intactas (Skipped). Pastas reais são copiadas
// para backupDir antes de qualquer mudança.
func ShareMemory(canonical, backupDir string, members []MemoryDir, symlink func(target, link string) error, now time.Time) (MemoryReport, error) {
	var rep MemoryReport
	if canonical == "" {
		return rep, errors.New("pasta canônica de memória vazia")
	}
	if symlink == nil {
		symlink = os.Symlink
	}
	if now.IsZero() {
		now = time.Now()
	}
	if err := os.MkdirAll(canonical, 0o700); err != nil {
		return rep, fmt.Errorf("criar pasta canônica de memória: %w", err)
	}

	syncPath := canonical + ".sync.json"
	syncState := loadMemorySync(syncPath)
	stamp := now.Format("20060102-150405")

	type memberKind int
	const (
		kindLinked memberKind = iota
		kindSkipped
		kindMissing
		kindRealDir
	)
	kinds := make([]memberKind, len(members))

	// Passada 1: inspeciona cada membro, faz backup e mescla pastas reais em canonical.
	for i, m := range members {
		if m.Dir == "" {
			kinds[i] = kindSkipped
			rep.Skipped = append(rep.Skipped, m.Account)
			continue
		}
		st, err := os.Lstat(m.Dir)
		if errors.Is(err, fs.ErrNotExist) {
			kinds[i] = kindMissing
			continue
		}
		if err != nil {
			return rep, err
		}
		if st.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(m.Dir)
			if err != nil {
				return rep, err
			}
			if !filepath.IsAbs(target) {
				target = filepath.Join(filepath.Dir(m.Dir), target)
			}
			if SameDir(target, canonical) {
				kinds[i] = kindLinked
				rep.Linked = append(rep.Linked, m.Account)
			} else {
				kinds[i] = kindSkipped
				rep.Skipped = append(rep.Skipped, m.Account)
			}
			continue
		}
		if !st.IsDir() {
			kinds[i] = kindSkipped
			rep.Skipped = append(rep.Skipped, m.Account)
			continue
		}

		kinds[i] = kindRealDir
		if backupDir != "" {
			if err := os.MkdirAll(backupDir, 0o700); err != nil {
				return rep, fmt.Errorf("criar pasta de backup da memória: %w", err)
			}
			bakTarget := uniqueDirPath(filepath.Join(backupDir, sanitizeAccountToken(m.Account)+"-"+stamp))
			if err := copyCarryDir(m.Dir, bakTarget); err != nil {
				return rep, fmt.Errorf("guardar cópia da memória de %s: %w", m.Account, err)
			}
		}
		if err := mergeMemoryDir(canonical, m.Dir, m.Account, syncState[m.Account]); err != nil {
			return rep, fmt.Errorf("juntar memória de %s: %w", m.Account, err)
		}
	}

	// Passada 2: liga ou copia canonical de volta para cada membro elegível.
	canHashes, err := hashDirFiles(canonical)
	if err != nil {
		return rep, err
	}
	usedCopy := false
	for i, m := range members {
		if kinds[i] == kindLinked || kinds[i] == kindSkipped {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(m.Dir), 0o700); err != nil {
			return rep, err
		}

		var oldTmp string
		if kinds[i] == kindRealDir {
			oldTmp = uniqueDirPath(m.Dir + ".troca-old")
			if err := os.Rename(m.Dir, oldTmp); err != nil {
				return rep, err
			}
		}

		if err := symlink(canonical, m.Dir); err == nil {
			if oldTmp != "" {
				_ = os.RemoveAll(oldTmp)
			}
			delete(syncState, m.Account)
			rep.Linked = append(rep.Linked, m.Account)
			continue
		}

		// Ligação simbólica falhou: sincroniza por cópia.
		newTmp := uniqueDirPath(m.Dir + ".troca-new")
		if err := copyCarryDir(canonical, newTmp); err != nil {
			_ = os.RemoveAll(newTmp)
			if oldTmp != "" {
				_ = os.Rename(oldTmp, m.Dir)
			}
			return rep, fmt.Errorf("copiar memória para %s: %w", m.Account, err)
		}
		if err := os.Rename(newTmp, m.Dir); err != nil {
			_ = os.RemoveAll(newTmp)
			if oldTmp != "" {
				_ = os.Rename(oldTmp, m.Dir)
			}
			return rep, err
		}
		if oldTmp != "" {
			_ = os.RemoveAll(oldTmp)
		}
		syncState[m.Account] = cloneHashMap(canHashes)
		rep.Copied = append(rep.Copied, m.Account)
		usedCopy = true
	}

	if usedCopy || len(syncState) > 0 {
		if err := saveMemorySync(syncPath, syncState); err != nil {
			return rep, err
		}
	} else {
		_ = os.Remove(syncPath)
	}

	return rep, nil
}

// DetachMemory troca uma ligação simbólica apontando para canonical por uma
// cópia real da pasta. Se dir não existir ou não for ligação para canonical,
// não faz nada.
func DetachMemory(canonical, dir string) error {
	if canonical == "" || dir == "" {
		return nil
	}
	st, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if st.Mode()&os.ModeSymlink == 0 {
		return nil
	}
	target, err := os.Readlink(dir)
	if err != nil {
		return err
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(dir), target)
	}
	if !SameDir(target, canonical) {
		return nil
	}

	tmp := uniqueDirPath(dir + ".detach")
	if _, err := os.Stat(canonical); err == nil {
		if err := copyCarryDir(canonical, tmp); err != nil {
			_ = os.RemoveAll(tmp)
			return err
		}
	} else if err := os.MkdirAll(tmp, 0o700); err != nil {
		return err
	}
	if err := os.Remove(dir); err != nil {
		_ = os.RemoveAll(tmp)
		return err
	}
	if err := os.Rename(tmp, dir); err != nil {
		_ = os.Symlink(canonical, dir)
		_ = os.RemoveAll(tmp)
		return err
	}
	return nil
}

func mergeMemoryDir(canonical, srcDir, account string, baseHashes map[string]string) error {
	var rels []string
	err := filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		rels = append(rels, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return err
	}
	sort.Strings(rels)

	acctTok := sanitizeAccountToken(account)
	for _, rel := range rels {
		srcPath := filepath.Join(srcDir, filepath.FromSlash(rel))
		srcBytes, err := os.ReadFile(srcPath)
		if err != nil {
			return err
		}
		canPath := filepath.Join(canonical, filepath.FromSlash(rel))
		canBytes, err := os.ReadFile(canPath)
		if errors.Is(err, fs.ErrNotExist) {
			if err := writeMemoryFile(canPath, srcBytes); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if bytes.Equal(srcBytes, canBytes) {
			continue
		}
		if strings.EqualFold(rel, "MEMORY.md") {
			merged := mergeMemoryIndex(canBytes, srcBytes)
			if err := writeMemoryFile(canPath, merged); err != nil {
				return err
			}
			continue
		}

		// Sincronização em 3 vias quando veio de cópia sem ligação simbólica.
		if base := baseHashes[rel]; base != "" {
			srcHash := sha256Hex(srcBytes)
			canHash := sha256Hex(canBytes)
			if srcHash == base {
				continue
			}
			if canHash == base {
				if err := writeMemoryFile(canPath, srcBytes); err != nil {
					return err
				}
				continue
			}
		}

		// Conteúdos diferentes: cria variante <nome>.de-<conta><ext> se ainda não existe igual.
		if err := writeMemoryVariant(canPath, acctTok, srcBytes); err != nil {
			return err
		}
	}
	return nil
}

func mergeMemoryIndex(existing, incoming []byte) []byte {
	splitLines := func(b []byte) []string {
		s := strings.ReplaceAll(string(b), "\r\n", "\n")
		s = strings.TrimSuffix(s, "\n")
		if s == "" {
			return nil
		}
		return strings.Split(s, "\n")
	}
	lines := splitLines(existing)
	seen := make(map[string]bool, len(lines))
	for _, l := range lines {
		seen[l] = true
	}
	for _, l := range splitLines(incoming) {
		if !seen[l] {
			lines = append(lines, l)
			seen[l] = true
		}
	}
	if len(lines) == 0 {
		return nil
	}
	return []byte(strings.Join(lines, "\n") + "\n")
}

func writeMemoryVariant(canPath, acctTok string, content []byte) error {
	dir := filepath.Dir(canPath)
	base := filepath.Base(canPath)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	prefix := stem + ".de-" + acctTok

	// Evita duplicar se já existe variante com o mesmo conteúdo.
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if name == base || (strings.HasPrefix(name, prefix) && strings.HasSuffix(name, ext)) {
				if b, err := os.ReadFile(filepath.Join(dir, name)); err == nil && bytes.Equal(b, content) {
					return nil
				}
			}
		}
	}

	cand := filepath.Join(dir, prefix+ext)
	if _, err := os.Lstat(cand); errors.Is(err, fs.ErrNotExist) {
		return writeMemoryFile(cand, content)
	}
	for i := 2; ; i++ {
		cand = filepath.Join(dir, fmt.Sprintf("%s-%d%s", prefix, i, ext))
		if _, err := os.Lstat(cand); errors.Is(err, fs.ErrNotExist) {
			return writeMemoryFile(cand, content)
		}
	}
}

func writeMemoryFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

func sanitizeAccountToken(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return "conta"
	}
	var b strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "conta"
	}
	return out
}

func uniqueDirPath(base string) string {
	if _, err := os.Lstat(base); errors.Is(err, fs.ErrNotExist) {
		return base
	}
	for i := 1; ; i++ {
		cand := fmt.Sprintf("%s-%d", base, i)
		if _, err := os.Lstat(cand); errors.Is(err, fs.ErrNotExist) {
			return cand
		}
	}
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func hashDirFiles(dir string) (map[string]string, error) {
	out := make(map[string]string)
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = sha256Hex(b)
		return nil
	})
	return out, err
}

func cloneHashMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func loadMemorySync(path string) map[string]map[string]string {
	out := make(map[string]map[string]string)
	b, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	_ = json.Unmarshal(b, &out)
	return out
}

func saveMemorySync(path string, state map[string]map[string]string) error {
	b, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}
