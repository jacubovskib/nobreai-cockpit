package agy

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
)

// hookEvents são os eventos do agy que o Cockpit escuta.
var hookEvents = []string{"SessionStart", "PreInvocation", "PreToolUse", "PostToolUse", "Stop"}

const (
	hookTimeout   = 10
	hookGroupName = "nobreai-cockpit"
	msgNoPaths    = "caminhos não configurados"
	msgNoNobre    = "não achei o binário nobre (coloque-o ao lado do nobred ou no PATH)"
)

// rulesContent são as instruções embutidas do Cockpit instaladas em
// ~/.gemini/config/plugins/nobreai-cockpit/rules/AGENTS.md.
//
//go:embed rules.md
var rulesContent string

type hookHandler struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
}

type hookMatcherGroup struct {
	Matcher string        `json:"matcher"`
	Hooks   []hookHandler `json:"hooks"`
}

type hookSpec struct {
	SessionStart  []hookHandler      `json:"SessionStart,omitempty"`
	PreInvocation []hookHandler      `json:"PreInvocation,omitempty"`
	PreToolUse    []hookMatcherGroup `json:"PreToolUse,omitempty"`
	PostToolUse   []hookMatcherGroup `json:"PostToolUse,omitempty"`
	Stop          []hookHandler      `json:"Stop,omitempty"`
}

type pluginManifest struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

func quoteBin(b string) string {
	if b != "" && strings.Trim(b, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_/.+-:@,%=~") == "" {
		return b
	}
	return "'" + strings.ReplaceAll(b, "'", `'\''`) + "'"
}

func unquoteBin(s string) string {
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return strings.ReplaceAll(s[1:len(s)-1], `'\''`, "'")
	}
	return s
}

func manifestContent() []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(pluginManifest{Name: hookGroupName, Version: "1.0.0"})
	return buf.Bytes()
}

func hooksContent(nobreBin string) []byte {
	handler := func(ev string) hookHandler {
		return hookHandler{
			Type:    "command",
			Command: quoteBin(nobreBin) + " hook agy " + ev,
			Timeout: hookTimeout,
		}
	}
	spec := hookSpec{
		SessionStart:  []hookHandler{handler("SessionStart")},
		PreInvocation: []hookHandler{handler("PreInvocation")},
		PreToolUse:    []hookMatcherGroup{{Matcher: "*", Hooks: []hookHandler{handler("PreToolUse")}}},
		PostToolUse:   []hookMatcherGroup{{Matcher: "*", Hooks: []hookHandler{handler("PostToolUse")}}},
		Stop:          []hookHandler{handler("Stop")},
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(map[string]hookSpec{hookGroupName: spec})
	return buf.Bytes()
}

// inspectHooks confere o hooks.json do plugin: eventos faltando, entradas
// inesperadas ou repetidas e os binários nobre citados (sem repetição).
func inspectHooks(raw []byte) (missing []string, extra bool, bins []string, err error) {
	var root map[string]hookSpec
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, false, nil, err
	}
	if len(root) != 1 {
		extra = true
	}
	spec, ok := root[hookGroupName]
	if !ok {
		return append([]string(nil), hookEvents...), extra, nil, nil
	}
	seen := map[string]bool{}
	seenBin := map[string]bool{}
	check := func(ev string, hs []hookHandler) {
		for _, h := range hs {
			bin, gotEv, cut := strings.Cut(h.Command, " hook agy ")
			if !cut || gotEv != ev || seen[ev] {
				extra = true
				continue
			}
			seen[ev] = true
			if b := unquoteBin(bin); !seenBin[b] {
				seenBin[b] = true
				bins = append(bins, b)
			}
		}
	}
	check("SessionStart", spec.SessionStart)
	check("PreInvocation", spec.PreInvocation)
	check("Stop", spec.Stop)
	for _, g := range spec.PreToolUse {
		if g.Matcher != "*" {
			extra = true
			continue
		}
		check("PreToolUse", g.Hooks)
	}
	for _, g := range spec.PostToolUse {
		if g.Matcher != "*" {
			extra = true
			continue
		}
		check("PostToolUse", g.Hooks)
	}
	for _, ev := range hookEvents {
		if !seen[ev] {
			missing = append(missing, ev)
		}
	}
	return missing, extra, bins, nil
}

func (a *Adapter) resolveNobre() string {
	a.nobreMu.Lock()
	defer a.nobreMu.Unlock()
	if cur := a.paths.NobreBin; cur != "" {
		if st, err := os.Stat(cur); err == nil && !st.IsDir() {
			return cur
		}
	}
	if found := findNobre(a.paths.SearchPATH); found != "" {
		a.paths.NobreBin = found
		return found
	}
	return ""
}

// NobreBinary devolve o binário nobre atual em disco ("" = não achou).
func (a *Adapter) NobreBinary() string { return a.resolveNobre() }

func (a *Adapter) installPaths() (Paths, error) {
	nobre := a.resolveNobre()
	a.nobreMu.Lock()
	p := a.paths
	a.nobreMu.Unlock()
	if p.ManifestFile == "" || p.HooksFile == "" || p.RulesFile == "" {
		return p, errors.New(msgNoPaths)
	}
	if nobre == "" {
		return p, errors.New(msgNoNobre)
	}
	p.NobreBin = nobre
	return p, nil
}

func fileNeeds(path string, want []byte) (bool, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return !bytes.Equal(b, want), nil
}

// PlanInstall calcula o que Install mudaria, sem escrever nada.
func (a *Adapter) PlanInstall() (adapter.InstallReport, error) { return a.install(false) }

// Install grava os arquivos do plugin do Cockpit em
// ~/.gemini/config/plugins/nobreai-cockpit. Nada dos arquivos do usuário é editado.
func (a *Adapter) Install() (adapter.InstallReport, error) { return a.install(true) }

func (a *Adapter) install(write bool) (adapter.InstallReport, error) {
	rep := adapter.InstallReport{Changed: []string{}, Messages: []string{}}
	p, err := a.installPaths()
	if err != nil {
		return rep, err
	}
	for _, f := range []struct {
		key, label, path string
		want             []byte
	}{
		{"manifest", "Manifesto do plugin Antigravity", p.ManifestFile, manifestContent()},
		{"hooks", "Hooks do Antigravity", p.HooksFile, hooksContent(p.NobreBin)},
		{"rules", "Regras do Antigravity", p.RulesFile, []byte(rulesContent)},
	} {
		need, err := fileNeeds(f.path, f.want)
		if err != nil {
			return rep, fmt.Errorf("%s: %w", f.label, err)
		}
		switch {
		case !need:
			rep.Messages = append(rep.Messages, f.label+" já instalados em "+f.path+"; nada a alterar.")
		case !write:
			rep.Changed = append(rep.Changed, f.key)
			rep.Messages = append(rep.Messages, f.label+" seriam gravados em "+f.path+".")
		default:
			if err := writeFileAtomic(f.path, f.want); err != nil {
				return rep, fmt.Errorf("%s: %w", f.label, err)
			}
			rep.Changed = append(rep.Changed, f.key)
			rep.Messages = append(rep.Messages, f.label+" gravados em "+f.path+".")
		}
	}
	return rep, nil
}

// SetupInstall é o passo do Antigravity no `nobre setup`. Sem `agy` na máquina,
// pula numa linha sem erro e sem gravar nada.
func (a *Adapter) SetupInstall(nobre string, dry bool) (adapter.InstallReport, error) {
	if nobre != "" {
		a.nobreMu.Lock()
		a.paths.NobreBin = nobre
		a.nobreMu.Unlock()
	}
	if a.Binary() == "" {
		return adapter.InstallReport{
			Changed:  []string{},
			Messages: []string{"Antigravity não encontrado (agy fora do PATH e de ~/.local/bin); pulei"},
		}, nil
	}
	return a.install(!dry)
}

// SetupUninstall é o passo do Antigravity no `nobre setup --remover`.
func (a *Adapter) SetupUninstall(dry bool) (adapter.InstallReport, error) { return a.Uninstall(dry) }

// Uninstall remove os arquivos instalados pelo Cockpit (e limpa as pastas se
// ficarem vazias).
func (a *Adapter) Uninstall(dry bool) (adapter.InstallReport, error) {
	rep := adapter.InstallReport{Changed: []string{}, Messages: []string{}}
	a.nobreMu.Lock()
	p := a.paths
	a.nobreMu.Unlock()
	if p.ManifestFile == "" || p.HooksFile == "" || p.RulesFile == "" {
		return rep, errors.New(msgNoPaths)
	}
	for _, f := range []struct{ key, label, path string }{
		{"hooks", "Hooks do Antigravity", p.HooksFile},
		{"rules", "Regras do Antigravity", p.RulesFile},
		{"manifest", "Manifesto do plugin Antigravity", p.ManifestFile},
	} {
		if _, err := os.Lstat(f.path); errors.Is(err, os.ErrNotExist) {
			rep.Messages = append(rep.Messages, f.label+" não instalados; nada a remover.")
			continue
		} else if err != nil {
			return rep, fmt.Errorf("%s: %w", f.label, err)
		}
		if dry {
			rep.Changed = append(rep.Changed, f.key)
			rep.Messages = append(rep.Messages, "Removeria "+f.path+".")
			continue
		}
		if err := os.Remove(f.path); err != nil {
			return rep, fmt.Errorf("%s: %w", f.label, err)
		}
		rep.Changed = append(rep.Changed, f.key)
		rep.Messages = append(rep.Messages, "Removido: "+f.path+".")
	}
	if !dry {
		_ = os.Remove(filepath.Dir(p.RulesFile))
		if p.PluginDir != "" {
			_ = os.Remove(p.PluginDir)
		}
	}
	return rep, nil
}

func writeFileAtomic(path string, data []byte) error {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".nobre-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
