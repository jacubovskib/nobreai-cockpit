package agy

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
	"github.com/nobretech/nobreai-cockpit/internal/launch"
)

// Paths são os caminhos que o adaptador lê e escreve. Tudo é injetável para os
// testes apontarem para pastas temporárias, nunca para o ~/.gemini real.
type Paths struct {
	PluginDir    string // ~/.gemini/config/plugins/nobreai-cockpit
	ManifestFile string // <PluginDir>/plugin.json
	HooksFile    string // <PluginDir>/hooks.json
	RulesFile    string // <PluginDir>/rules/AGENTS.md
	NobreBin     string // caminho absoluto do nobre gravado nos hooks
	AgyBin       string // binário agy; vazio = procurar no PATH e em ~/.local/bin
	SearchPATH   func() string
	Version      func(bin string) string
}

// DefaultPaths usa o diretório do usuário atual.
func DefaultPaths() Paths {
	p := Paths{Version: cliVersion}
	if home, err := os.UserHomeDir(); err == nil {
		p.PluginDir = filepath.Join(home, ".gemini", "config", "plugins", "nobreai-cockpit")
		p.ManifestFile = filepath.Join(p.PluginDir, "plugin.json")
		p.HooksFile = filepath.Join(p.PluginDir, "hooks.json")
		p.RulesFile = filepath.Join(p.PluginDir, "rules", "AGENTS.md")
	}
	p.NobreBin = findNobre(nil)
	return p
}

// SetPaths troca os caminhos do adaptador (testes e configuração do daemon).
func (a *Adapter) SetPaths(p Paths) {
	a.nobreMu.Lock()
	defer a.nobreMu.Unlock()
	if p.PluginDir != "" {
		if p.ManifestFile == "" {
			p.ManifestFile = filepath.Join(p.PluginDir, "plugin.json")
		}
		if p.HooksFile == "" {
			p.HooksFile = filepath.Join(p.PluginDir, "hooks.json")
		}
		if p.RulesFile == "" {
			p.RulesFile = filepath.Join(p.PluginDir, "rules", "AGENTS.md")
		}
	}
	a.paths = p
}

func findNobre(searchPATH func() string) string {
	if exe, err := os.Executable(); err == nil {
		if real, err := filepath.EvalSymlinks(exe); err == nil {
			exe = real
		}
		sib := filepath.Join(filepath.Dir(exe), "nobre")
		if st, err := os.Stat(sib); err == nil && !st.IsDir() {
			return resolveLinks(sib)
		}
	}
	path := os.Getenv("PATH")
	if searchPATH != nil {
		path = searchPATH()
	}
	if lp := launch.LookPathIn("nobre", path); lp != "" {
		if abs, err := filepath.Abs(lp); err == nil {
			return resolveLinks(abs)
		}
	}
	return ""
}

func resolveLinks(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

func cliVersion(bin string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "--version").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// Binary devolve o caminho absoluto do agy (Paths.AgyBin, PATH ou
// ~/.local/bin/agy), sem resolver symlinks. "" = não encontrado.
func (a *Adapter) Binary() string {
	a.nobreMu.Lock()
	p := a.paths
	a.nobreMu.Unlock()
	if p.AgyBin != "" {
		if st, err := os.Stat(p.AgyBin); err == nil && !st.IsDir() {
			return p.AgyBin
		}
		return ""
	}
	path := os.Getenv("PATH")
	if p.SearchPATH != nil {
		path = p.SearchPATH()
	}
	if lp := launch.LookPathIn("agy", path); lp != "" {
		if abs, err := filepath.Abs(lp); err == nil {
			return abs
		}
	}
	home, _ := os.UserHomeDir()
	if home == "" {
		return ""
	}
	lb := filepath.Join(home, ".local", "bin", "agy")
	if st, err := os.Stat(lb); err == nil && !st.IsDir() && st.Mode().Perm()&0o111 != 0 {
		return lb
	}
	return ""
}

func binaryExists(b string) bool {
	if !strings.Contains(b, "/") {
		_, err := exec.LookPath(b)
		return err == nil
	}
	st, err := os.Stat(b)
	return err == nil && !st.IsDir()
}

// Detect monta o checklist de saúde do Antigravity CLI.
func (a *Adapter) Detect() adapter.Detection {
	d := adapter.Detection{Checks: []adapter.Check{}}
	bin := a.Binary()
	d.Found = bin != ""
	d.Path = bin
	a.nobreMu.Lock()
	version := a.paths.Version
	a.nobreMu.Unlock()
	if d.Found && version != nil {
		d.Version = version(bin)
	}
	cs := a.checks(bin, d.Version)
	last := adapter.Check{Key: "last_event", Label: "Recebendo eventos", Detail: "nenhum evento recebido ainda"}
	if t, ok := a.lastEvent(); ok {
		last.OK = true
		last.Detail = "último " + ago(a.now().Sub(t))
	}
	d.Checks = append(cs, last)
	return d
}

// Health é o checklist barato do monitor.
func (a *Adapter) Health() []adapter.Check { return a.checks(a.Binary(), "") }

// WatchedFiles são os arquivos cuja mudança pede uma conferência completa.
func (a *Adapter) WatchedFiles() []string {
	a.nobreMu.Lock()
	p := a.paths
	a.nobreMu.Unlock()
	var fs []string
	for _, f := range []string{p.ManifestFile, p.HooksFile, p.RulesFile, p.NobreBin} {
		if f != "" {
			fs = append(fs, f)
		}
	}
	return fs
}

func (a *Adapter) checks(bin, version string) []adapter.Check {
	bc := adapter.Check{Key: "binary", Label: "agy encontrado", State: bin}
	if bin == "" {
		bc.Code = "not_found"
		bc.Detail = "agy não está no PATH nem em ~/.local/bin"
	} else {
		bc.OK = true
		bc.Detail = strings.TrimSpace(bin + " " + version)
	}
	a.nobreMu.Lock()
	p := a.paths
	a.nobreMu.Unlock()
	return []adapter.Check{bc, a.hooksCheck(p), a.rulesCheck(p)}
}

func (a *Adapter) hooksCheck(p Paths) adapter.Check {
	c := adapter.Check{Key: "hooks", Label: "Hooks instalados"}
	if _, err := os.Stat(p.ManifestFile); errors.Is(err, os.ErrNotExist) {
		c.Code = "missing"
		c.Detail = "plugin não encontrado em " + p.ManifestFile
		c.State = "missing"
		return c
	}
	b, err := os.ReadFile(p.HooksFile)
	if errors.Is(err, os.ErrNotExist) {
		c.Code = "missing"
		c.Detail = "não encontrados em " + p.HooksFile
		c.State = "missing"
		return c
	}
	if err != nil {
		c.Code = "unreadable"
		c.Detail = err.Error()
		return c
	}
	missing, extra, bins, err := inspectHooks(b)
	c.State = strings.Join(bins, ",")
	switch {
	case err != nil:
		c.Code = "unreadable"
		c.Detail = p.HooksFile + " não é um JSON válido de hooks: " + err.Error()
		return c
	case len(missing) > 0:
		c.Code = "missing"
		c.Detail = "faltam: " + strings.Join(missing, ", ")
		return c
	case extra:
		c.Code = "outdated"
		c.Detail = "o arquivo tem entradas a mais ou repetidas (desatualizado: rode nobre setup)"
		return c
	}
	cur := a.resolveNobre()
	for _, bin := range bins {
		switch {
		case cur != "" && bin != cur:
			c.Code = "outdated"
			c.Detail = "aponta para outro nobre: " + bin + " (atual: " + cur + ")"
			return c
		case !binaryExists(bin):
			c.Code = "dead_binary"
			c.Detail = "aponta para um binário que não existe: " + bin
			return c
		}
	}
	c.OK = true
	c.Detail = strings.Join(hookEvents, ", ") + " (plugin conferido)"
	return c
}

func (a *Adapter) rulesCheck(p Paths) adapter.Check {
	c := adapter.Check{Key: "rules", Label: "Regras do Cockpit instaladas", State: "missing"}
	if st, err := os.Stat(p.RulesFile); err == nil {
		c.State = fmt.Sprintf("%d-%d", st.ModTime().UnixNano(), st.Size())
	}
	b, err := os.ReadFile(p.RulesFile)
	switch {
	case errors.Is(err, os.ErrNotExist):
		c.Code = "missing"
		c.Detail = "não encontradas em " + p.RulesFile
	case err != nil:
		c.Code = "unreadable"
		c.Detail = err.Error()
	case string(b) != rulesContent:
		c.Code = "outdated"
		c.Detail = p.RulesFile + " (desatualizado: rode nobre setup)"
	default:
		c.OK = true
		c.Detail = p.RulesFile
	}
	return c
}

func (a *Adapter) lastEvent() (time.Time, bool) {
	if a.st == nil {
		return time.Time{}, false
	}
	ss, err := a.st.RecentSessions(100)
	if err != nil {
		return time.Time{}, false
	}
	var last time.Time
	for _, s := range ss {
		if s.Agent == "agy" && s.LastEventAt.After(last) {
			last = s.LastEventAt
		}
	}
	return last, !last.IsZero()
}

func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "há instantes"
	case d < time.Hour:
		return fmt.Sprintf("há %d min", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("há %d h", int(d.Hours()))
	default:
		return fmt.Sprintf("há %d dias", int(d.Hours()/24))
	}
}
