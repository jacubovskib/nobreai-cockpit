package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestTerminalAttachAndFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "node_modules", "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "main.go"), []byte("package main"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "node_modules", "pkg", "index.js"), []byte("ignored"), 0o644); err != nil {
		t.Fatal(err)
	}

	env := newTermEnv(t, "/bin/sh")
	resp, info := env.create(t, map[string]any{"dir": dir})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create terminal status=%d", resp.StatusCode)
	}
	id := info.ID

	// 1. Upload pasted PNG via data URL
	pngHeader := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0}
	payload, _ := json.Marshal(map[string]any{
		"name":        "print tela.png",
		"mime":        "image/png",
		"data_base64": "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngHeader),
	})
	r1, err := http.Post(env.srv.URL+"/api/terminals/"+id+"/attachments", "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer r1.Body.Close()
	if r1.StatusCode != http.StatusCreated {
		t.Fatalf("attach status=%d", r1.StatusCode)
	}
	var att struct {
		Path string `json:"path"`
		Name string `json:"name"`
		Size int    `json:"size"`
		Mime string `json:"mime"`
		Kind string `json:"kind"`
	}
	if err := json.NewDecoder(r1.Body).Decode(&att); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(att.Path)
	if att.Kind != "image" || att.Mime != "image/png" || att.Size != len(pngHeader) {
		t.Fatalf("unexpected attachment: %+v", att)
	}
	gotBytes, err := os.ReadFile(att.Path)
	if err != nil || !bytes.Equal(gotBytes, pngHeader) {
		t.Fatalf("saved file mismatch: err=%v len=%d", err, len(gotBytes))
	}

	// 2. List files from terminal directory (filters by q)
	r2, err := http.Get(env.srv.URL + "/api/terminals/" + id + "/files?q=main")
	if err != nil {
		t.Fatal(err)
	}
	defer r2.Body.Close()
	if r2.StatusCode != http.StatusOK {
		t.Fatalf("files status=%d", r2.StatusCode)
	}
	var fl struct {
		Dir   string             `json:"dir"`
		Files []terminalFileItem `json:"files"`
	}
	if err := json.NewDecoder(r2.Body).Decode(&fl); err != nil {
		t.Fatal(err)
	}
	if len(fl.Files) != 1 || fl.Files[0].Rel != "src/main.go" {
		t.Fatalf("unexpected files for q=main: %+v", fl.Files)
	}

	// 3. List all files skips node_modules
	r3, err := http.Get(env.srv.URL + "/api/terminals/" + id + "/files")
	if err != nil {
		t.Fatal(err)
	}
	defer r3.Body.Close()
	if err := json.NewDecoder(r3.Body).Decode(&fl); err != nil {
		t.Fatal(err)
	}
	if len(fl.Files) != 2 {
		t.Fatalf("expected 2 files (skipping node_modules), got %+v", fl.Files)
	}

	// 4. Missing terminal returns 404
	r4, err := http.Get(env.srv.URL + "/api/terminals/nope/files")
	if err != nil {
		t.Fatal(err)
	}
	defer r4.Body.Close()
	if r4.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", r4.StatusCode)
	}
}
