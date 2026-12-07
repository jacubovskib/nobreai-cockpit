package api

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	maxAttachmentBytes     = 15 << 20 // 15 MiB decodificado
	maxAttachmentBodyBytes = 22 << 20 // folga para JSON + base64
	defaultFileListLimit   = 40
	maxFileListLimit       = 100
	maxFilesWalked         = 4000
)

// skippedFileDirs são diretórios grandes ou internos ignorados na busca rápida
// de arquivos do terminal.
var skippedFileDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"dist":         true,
	"build":        true,
	".worktrees":   true,
	".next":        true,
	".nuxt":        true,
	"vendor":       true,
	"__pycache__":  true,
	".venv":        true,
	"venv":         true,
	"target":       true,
}

var mimeExtensions = map[string]string{
	"image/png":        ".png",
	"image/jpeg":       ".jpg",
	"image/jpg":        ".jpg",
	"image/webp":       ".webp",
	"image/gif":        ".gif",
	"image/svg+xml":    ".svg",
	"application/pdf":  ".pdf",
	"text/plain":       ".txt",
	"text/markdown":    ".md",
	"application/json": ".json",
	"text/csv":         ".csv",
}

func attachmentBaseDir() string {
	return filepath.Join(os.TempDir(), "nobreai-cockpit-attachments")
}

func sanitizeAttachmentName(name, mimeType string) string {
	base := filepath.Base(strings.TrimSpace(name))
	if base == "" || base == "." || base == string(filepath.Separator) {
		base = "anexo"
	}
	var b strings.Builder
	for _, r := range base {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	clean := strings.Trim(b.String(), "._")
	if clean == "" {
		clean = "anexo"
	}
	if len(clean) > 80 {
		ext := filepath.Ext(clean)
		stem := strings.TrimSuffix(clean, ext)
		if len(stem) > 64 {
			stem = stem[:64]
		}
		clean = stem + ext
	}
	if filepath.Ext(clean) == "" {
		if ext, ok := mimeExtensions[strings.ToLower(strings.TrimSpace(mimeType))]; ok {
			clean += ext
		}
	}
	return clean
}

func randomHex(n int) string {
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

// terminalAttach: POST /api/terminals/{id}/attachments grava uma imagem colada
// ou arquivo selecionado localmente e devolve o caminho no disco para enviar ao agente.
func (s *server) terminalAttach(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.deps.Terminals.Get(id); !ok {
		writeError(w, http.StatusNotFound, msgTerminalMissing)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxAttachmentBodyBytes)
	var in struct {
		Name       string `json:"name"`
		Mime       string `json:"mime"`
		DataBase64 string `json:"data_base64"`
	}
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&in); err != nil {
		var maxErr *http.MaxBytesError
		if err != nil && strings.Contains(err.Error(), "http: request body too large") || isMaxBytesErr(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "arquivo grande demais (máximo 15 MB)")
			return
		}
		writeError(w, http.StatusBadRequest, "json inválido")
		return
	}
	rawB64 := strings.TrimSpace(in.DataBase64)
	if rawB64 == "" {
		writeError(w, http.StatusBadRequest, "data_base64 obrigatório")
		return
	}
	// Aceita data URL (data:image/png;base64,...) ou base64 puro.
	if strings.HasPrefix(rawB64, "data:") {
		if idx := strings.Index(rawB64, ","); idx > 0 {
			meta := rawB64[5:idx]
			if in.Mime == "" {
				if semi := strings.Index(meta, ";"); semi > 0 {
					in.Mime = meta[:semi]
				}
			}
			rawB64 = rawB64[idx+1:]
		}
	}
	data, err := base64.StdEncoding.DecodeString(rawB64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "base64 inválido")
		return
	}
	if len(data) == 0 {
		writeError(w, http.StatusBadRequest, "arquivo vazio")
		return
	}
	if len(data) > maxAttachmentBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "arquivo grande demais (máximo 15 MB)")
		return
	}
	mimeType := strings.ToLower(strings.TrimSpace(in.Mime))
	if mimeType == "" {
		mimeType = http.DetectContentType(data)
		if semi := strings.Index(mimeType, ";"); semi > 0 {
			mimeType = strings.TrimSpace(mimeType[:semi])
		}
	}
	safeName := sanitizeAttachmentName(in.Name, mimeType)
	dir := filepath.Join(attachmentBaseDir(), sanitizeAttachmentName(id, ""))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		writeError(w, http.StatusInternalServerError, "não foi possível salvar o anexo")
		return
	}
	filename := fmt.Sprintf("%s-%s-%s", time.Now().UTC().Format("20060102-150405"), randomHex(3), safeName)
	fullPath := filepath.Join(dir, filename)
	if err := os.WriteFile(fullPath, data, 0o600); err != nil {
		writeError(w, http.StatusInternalServerError, "não foi possível gravar o anexo")
		return
	}
	kind := "file"
	if strings.HasPrefix(mimeType, "image/") {
		kind = "image"
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"path": fullPath,
		"name": safeName,
		"size": len(data),
		"mime": mimeType,
		"kind": kind,
	})
}

func isMaxBytesErr(err error, target **http.MaxBytesError) bool {
	if err == nil {
		return false
	}
	if m, ok := err.(*http.MaxBytesError); ok {
		*target = m
		return true
	}
	return false
}

type terminalFileItem struct {
	Rel  string `json:"rel"`
	Path string `json:"path"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// terminalFiles: GET /api/terminals/{id}/files?q=&limit= lista arquivos do
// diretório do terminal para selecionar e enviar ao agente.
func (s *server) terminalFiles(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	tm, ok := s.deps.Terminals.Get(id)
	if !ok {
		writeError(w, http.StatusNotFound, msgTerminalMissing)
		return
	}
	dir := strings.TrimSpace(tm.Info().Dir)
	if dir == "" {
		writeJSON(w, http.StatusOK, map[string]any{"dir": "", "files": []terminalFileItem{}})
		return
	}
	fi, err := os.Stat(dir)
	if err != nil || !fi.IsDir() {
		writeJSON(w, http.StatusOK, map[string]any{"dir": dir, "files": []terminalFileItem{}})
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	limit := defaultFileListLimit
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = min(n, maxFileListLimit)
		}
	}

	type scored struct {
		item  terminalFileItem
		score int
	}
	var matches []scored
	walked := 0
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if path == dir {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if skippedFileDirs[name] {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		walked++
		if walked > maxFilesWalked {
			return filepath.SkipAll
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		score := 2
		if q != "" {
			lowRel := strings.ToLower(relSlash)
			lowName := strings.ToLower(name)
			if lowName == q {
				score = 0
			} else if strings.Contains(lowName, q) {
				score = 1
			} else if strings.Contains(lowRel, q) {
				score = 2
			} else {
				return nil
			}
		}
		var sz int64
		if info, err := d.Info(); err == nil {
			sz = info.Size()
		}
		matches = append(matches, scored{
			item: terminalFileItem{
				Rel:  relSlash,
				Path: path,
				Name: name,
				Size: sz,
			},
			score: score,
		})
		return nil
	})

	sort.Slice(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score < matches[j].score
		}
		if len(matches[i].item.Rel) != len(matches[j].item.Rel) {
			return len(matches[i].item.Rel) < len(matches[j].item.Rel)
		}
		return matches[i].item.Rel < matches[j].item.Rel
	})
	if len(matches) > limit {
		matches = matches[:limit]
	}
	out := make([]terminalFileItem, len(matches))
	for i, m := range matches {
		out[i] = m.item
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"dir":   dir,
		"files": out,
	})
}
