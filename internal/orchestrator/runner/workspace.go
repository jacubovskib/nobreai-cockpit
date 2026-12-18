package runner

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/nobretech/nobreai-cockpit/internal/orchestrator"
)

// Scope relaciona arquivos explicitamente autorizados pelo operador à área de escrita.
type Scope map[string]string

var ErrTree = errors.New("arquivos divergentes ou fora do escopo aprovado")

func (scope Scope) Valid() bool {
	if len(scope) == 0 || len(scope) > 40 {
		return false
	}
	for path, area := range scope {
		if area != "front" && area != "back" && area != "read" {
			return false
		}
		if !fs.ValidPath(path) || !filepath.IsLocal(path) || strings.ContainsAny(path, "\\:") {
			return false
		}
		for _, part := range strings.Split(path, "/") {
			if strings.HasPrefix(part, ".") {
				return false
			}
		}
	}
	return true
}
func (scope Scope) Read(dir string) (map[string]string, string, error) {
	if !scope.Valid() {
		return nil, "", ErrTree
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		return nil, "", e
	}
	defer root.Close()
	files := map[string]string{}
	remaining := int64(128 << 10)
	for path := range scope {
		for parent := filepath.Dir(path); parent != "."; parent = filepath.Dir(parent) {
			dirInfo, err := root.Lstat(parent)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil || !dirInfo.IsDir() {
				return nil, "", ErrTree
			}
		}
		info, e := root.Lstat(path)
		if errors.Is(e, fs.ErrNotExist) {
			continue
		}
		if e != nil || !info.Mode().IsRegular() || info.Size() > remaining {
			return nil, "", ErrTree
		}
		h, e := root.Open(path)
		if e != nil {
			return nil, "", e
		}
		data, e := io.ReadAll(io.LimitReader(h, remaining+1))
		h.Close()
		if e != nil || !utf8.Valid(data) || int64(len(data)) > remaining {
			return nil, "", ErrTree
		}
		remaining -= int64(len(data))
		files[path] = string(data)
	}
	data, e := json.Marshal(files)
	return files, fmt.Sprintf("%x", sha256.Sum256(data)), e
}
func (scope Scope) Apply(f orchestrator.Flow, changes map[string]string) (string, error) {
	_, actual, e := scope.Read(f.Worktree)
	if e != nil || actual != f.Tree {
		return "", ErrTree
	}
	for name, value := range changes {
		if scope[name] != f.Current().ID || len(value) > 128<<10 {
			return "", ErrTree
		}
	}
	root, e := os.OpenRoot(f.Worktree)
	if e != nil {
		return "", e
	}
	defer root.Close()
	for name, value := range changes {
		if e = root.MkdirAll(filepath.Dir(name), 0755); e != nil {
			return "", e
		}
		// A substituição por rename preserva o arquivo anterior se a escrita falhar.
		tmp := name + ".nobre-stage"
		mode := fs.FileMode(0644)
		if info, err := root.Lstat(name); err == nil {
			mode = info.Mode().Perm()
		}
		h, e := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if e != nil {
			return "", e
		}
		_, e = h.WriteString(value)
		closeErr := h.Close()
		if e != nil || closeErr != nil {
			return "", errors.Join(e, closeErr)
		}
		if e = root.Rename(tmp, name); e != nil {
			return "", e
		}
	}
	_, hash, e := scope.Read(f.Worktree)
	return hash, e
}
