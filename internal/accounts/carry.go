package accounts

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ErrNoConversation indica que o terminal ainda não tem arquivo .jsonl salvo em disco.
var ErrNoConversation = errors.New("a conversa deste terminal ainda não existe no disco")

// CarryFile descreve um arquivo .jsonl copiado entre contas (principal ou subagente).
type CarryFile struct {
	From     string
	To       string
	FromSize int64
	ToSize   int64
}

// Carry controla o preparo, a confirmação e o desfazimento da cópia da conversa.
type Carry struct {
	Files []CarryFile

	sessionID     string
	srcFile       string
	dstFile       string
	srcAuxDir     string
	dstAuxDir     string
	tmpFile       string
	backupFile    string
	backupAuxDir  string
	srcSize       int64
	srcModTime    time.Time
	dstSize       int64
	now           time.Time
	committedFile bool
	committedAux  bool
}

// ProjectSlug transforma o caminho do diretório no nome de pasta usado pelo Claude Code.
// Todo caractere fora de [a-zA-Z0-9] vira '-'; devolve false para caminho vazio
// ou slug com mais de 200 caracteres (onde o Claude trunca com hash).
func ProjectSlug(dir string) (string, bool) {
	if dir == "" {
		return "", false
	}
	var b strings.Builder
	b.Grow(len(dir))
	for _, r := range dir {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	slug := b.String()
	if len(slug) > 200 {
		return "", false
	}
	return slug, true
}

// FindConversation procura <configDir>/projects/*/<sessionID>.jsonl e devolve
// o de mtime mais recente.
func FindConversation(configDir, sessionID string) (string, bool, error) {
	if configDir == "" {
		return "", false, errors.New("pasta da conta vazia")
	}
	if err := validateSessionID(sessionID); err != nil {
		return "", false, err
	}
	projectsDir := filepath.Join(configDir, "projects")
	entries, err := os.ReadDir(projectsDir)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}

	var bestPath string
	var bestMod time.Time
	fileName := sessionID + ".jsonl"
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		candidate := filepath.Join(projectsDir, e.Name(), fileName)
		st, err := os.Stat(candidate)
		if err != nil || st.IsDir() {
			continue
		}
		if bestPath == "" || st.ModTime().After(bestMod) {
			bestPath = candidate
			bestMod = st.ModTime()
		}
	}
	if bestPath == "" {
		return "", false, nil
	}
	return bestPath, true, nil
}

// ConversationDir encontra o diretório de trabalho correspondente à pasta de path:
// primeiro tenta os candidates (o primeiro existente cujo ProjectSlug bate com a
// pasta de path); depois lê o campo cwd das linhas de path do fim para o começo.
func ConversationDir(path string, candidates ...string) (string, bool) {
	slug := filepath.Base(filepath.Dir(path))
	if slug == "" || slug == "." || slug == string(filepath.Separator) {
		return "", false
	}
	matches := func(dir string) bool {
		if dir == "" {
			return false
		}
		st, err := os.Stat(dir)
		if err != nil || !st.IsDir() {
			return false
		}
		s, ok := ProjectSlug(dir)
		return ok && s == slug
	}

	for _, cand := range candidates {
		if matches(cand) {
			return cand, true
		}
		if clean := filepath.Clean(cand); clean != cand && matches(clean) {
			return clean, true
		}
	}

	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()

	var cwds []string
	br := bufio.NewReader(f)
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			trimmed := bytes.TrimSpace(line)
			if len(trimmed) > 0 && trimmed[0] == '{' {
				var row struct {
					Cwd string `json:"cwd"`
				}
				if json.Unmarshal(trimmed, &row) == nil && row.Cwd != "" {
					cwds = append(cwds, row.Cwd)
				}
			}
		}
		if err != nil {
			break
		}
	}
	for i := len(cwds) - 1; i >= 0; i-- {
		if matches(cwds[i]) {
			return cwds[i], true
		}
	}
	return "", false
}

// PrepareCarry localiza a conversa em srcConfig e grava uma cópia tratada em
// arquivo temporário ao lado do destino em dstConfig, sem alterar a origem nem
// o destino final ainda.
func PrepareCarry(srcConfig, dstConfig, sessionID string, now time.Time) (*Carry, error) {
	if srcConfig == "" || dstConfig == "" {
		return nil, errors.New("pasta da conta de origem ou destino vazia")
	}
	if SameDir(srcConfig, dstConfig) {
		return nil, errors.New("origem e destino apontam para a mesma pasta de conta")
	}
	srcFile, found, err := FindConversation(srcConfig, sessionID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrNoConversation
	}

	srcDir := filepath.Dir(srcFile)
	slug := filepath.Base(srcDir)
	dstDir := filepath.Join(dstConfig, "projects", slug)
	if err := os.MkdirAll(dstDir, 0o700); err != nil {
		return nil, fmt.Errorf("preparar pasta do projeto no destino: %w", err)
	}

	if now.IsZero() {
		now = time.Now()
	}

	c := &Carry{
		sessionID: sessionID,
		srcFile:   srcFile,
		dstFile:   filepath.Join(dstDir, sessionID+".jsonl"),
		srcAuxDir: filepath.Join(srcDir, sessionID),
		dstAuxDir: filepath.Join(dstDir, sessionID),
		now:       now,
	}

	if err := c.treatToTemp(dstDir); err != nil {
		return nil, err
	}
	c.Files = []CarryFile{{
		From:     c.srcFile,
		To:       c.dstFile,
		FromSize: c.srcSize,
		ToSize:   c.dstSize,
	}}
	return c, nil
}

// Commit efetiva a cópia preparada com o agente antigo já encerrado: retrata se a
// origem mudou após o preparo, guarda cópia do arquivo anterior no destino se
// existir, move o temporário para o lugar final e copia a pasta <id>/ se houver.
func (c *Carry) Commit() error {
	if c == nil {
		return errors.New("cópia não preparada")
	}
	st, err := os.Stat(c.srcFile)
	if err != nil {
		return fmt.Errorf("ler origem na confirmação: %w", err)
	}
	if st.Size() != c.srcSize || !st.ModTime().Equal(c.srcModTime) || c.tmpFile == "" {
		if err := c.treatToTemp(filepath.Dir(c.dstFile)); err != nil {
			return err
		}
	}

	stamp := c.now.Format("20060102-150405")
	if _, err := os.Lstat(c.dstFile); err == nil {
		bak := uniqueBackupPath(c.dstFile, stamp)
		if err := os.Rename(c.dstFile, bak); err != nil {
			return fmt.Errorf("guardar conversa anterior no destino: %w", err)
		}
		c.backupFile = bak
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	if err := os.Rename(c.tmpFile, c.dstFile); err != nil {
		_ = c.Undo()
		return fmt.Errorf("gravar conversa no destino: %w", err)
	}
	c.tmpFile = ""
	_ = os.Chmod(c.dstFile, 0o600)
	c.committedFile = true

	srcAuxStat, srcAuxErr := os.Stat(c.srcAuxDir)
	hasSrcAux := srcAuxErr == nil && srcAuxStat.IsDir()

	if _, err := os.Lstat(c.dstAuxDir); err == nil {
		bak := uniqueBackupPath(c.dstAuxDir, stamp)
		if err := os.Rename(c.dstAuxDir, bak); err != nil {
			_ = c.Undo()
			return fmt.Errorf("guardar pasta auxiliar anterior no destino: %w", err)
		}
		c.backupAuxDir = bak
	} else if !errors.Is(err, fs.ErrNotExist) {
		_ = c.Undo()
		return err
	}

	if hasSrcAux {
		c.committedAux = true
		if err := copyCarryDir(c.srcAuxDir, c.dstAuxDir); err != nil {
			_ = c.Undo()
			return fmt.Errorf("copiar pasta auxiliar da conversa: %w", err)
		}
	}

	files := []CarryFile{{
		From:     c.srcFile,
		To:       c.dstFile,
		FromSize: c.srcSize,
		ToSize:   c.dstSize,
	}}
	if hasSrcAux {
		subDirSrc := filepath.Join(c.srcAuxDir, "subagents")
		subDirDst := filepath.Join(c.dstAuxDir, "subagents")
		if entries, err := os.ReadDir(subDirSrc); err == nil {
			names := make([]string, 0, len(entries))
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				name := e.Name()
				if strings.HasPrefix(name, "agent-") && strings.HasSuffix(name, ".jsonl") {
					names = append(names, name)
				}
			}
			sort.Strings(names)
			for _, name := range names {
				sf := filepath.Join(subDirSrc, name)
				df := filepath.Join(subDirDst, name)
				sst, serr := os.Stat(sf)
				dstSt, derr := os.Stat(df)
				if serr == nil && derr == nil {
					files = append(files, CarryFile{
						From:     sf,
						To:       df,
						FromSize: sst.Size(),
						ToSize:   dstSt.Size(),
					})
				}
			}
		}
	}
	c.Files = files
	return nil
}

// Undo remove o que Commit gravou e restaura os arquivos anteriores do destino.
func (c *Carry) Undo() error {
	if c == nil {
		return nil
	}
	c.Discard()

	var firstErr error
	record := func(err error) {
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}

	if c.committedFile {
		if err := os.Remove(c.dstFile); err != nil && !errors.Is(err, fs.ErrNotExist) {
			record(err)
		}
		c.committedFile = false
	}
	if c.backupFile != "" {
		if err := os.Rename(c.backupFile, c.dstFile); err != nil {
			record(err)
		} else {
			c.backupFile = ""
		}
	}

	if c.committedAux {
		if err := os.RemoveAll(c.dstAuxDir); err != nil {
			record(err)
		}
		c.committedAux = false
	}
	if c.backupAuxDir != "" {
		if err := os.Rename(c.backupAuxDir, c.dstAuxDir); err != nil {
			record(err)
		} else {
			c.backupAuxDir = ""
		}
	}
	return firstErr
}

// Discard apaga o arquivo temporário criado em PrepareCarry.
func (c *Carry) Discard() {
	if c == nil || c.tmpFile == "" {
		return
	}
	_ = os.Remove(c.tmpFile)
	c.tmpFile = ""
}

func (c *Carry) treatToTemp(dstDir string) error {
	c.Discard()

	st, err := os.Stat(c.srcFile)
	if err != nil {
		return err
	}
	in, err := os.Open(c.srcFile)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp, err := os.CreateTemp(dstDir, "."+c.sessionID+".jsonl.tmp*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}

	if _, err := TreatTranscript(tmp, in); err != nil {
		tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	tmpStat, err := os.Stat(tmpName)
	if err != nil {
		_ = os.Remove(tmpName)
		return err
	}

	c.tmpFile = tmpName
	c.srcSize = st.Size()
	c.srcModTime = st.ModTime()
	c.dstSize = tmpStat.Size()
	return nil
}

func validateSessionID(sessionID string) error {
	if sessionID == "" || sessionID == "." || sessionID == ".." ||
		strings.ContainsAny(sessionID, `/\`) || strings.Contains(sessionID, "..") {
		return fmt.Errorf("id de sessão inválido: %q", sessionID)
	}
	return nil
}

func uniqueBackupPath(target, stamp string) string {
	base := target + ".antes-da-troca-" + stamp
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

func copyCarryDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if d.Type()&os.ModeSymlink != 0 {
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		}
		return copyCarryFile(path, target)
	})
}

func copyCarryFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
