// Package accounts liga pastas de projeto a contas do Claude Code. Cada conta
// é uma pasta de configuração (CLAUDE_CONFIG_DIR); a do ~/.claude é a padrão e
// nunca recebe a variável.
//
// Versão mínima (NAC-101): o mapa é um arquivo escrito à mão, lido pelo daemon
// ao abrir terminais e pelo gancho do zsh (nobre shell-init zsh).
package accounts

import (
	"bufio"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// EnvVar é a variável com que o Claude Code troca de pasta de configuração.
const EnvVar = "CLAUDE_CONFIG_DIR"

// MapEntry liga uma pasta de projeto a uma pasta de conta. ConfigDir vazio é a
// conta padrão (~/.claude): a variável sai do ambiente.
type MapEntry struct {
	ProjectDir string
	ConfigDir  string
}

// DefaultMapPath é $XDG_CONFIG_HOME/nobreai-cockpit/contas.map (padrão
// ~/.config).
func DefaultMapPath() string {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = "."
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "nobreai-cockpit", "contas.map")
}

// ReadMap lê o mapa: uma linha "<pasta do projeto>\t<pasta da conta>" por
// projeto; linhas vazias e começadas por # são ignoradas, assim como as que
// não têm pasta de projeto absoluta. ~ no começo vira a home. Sem arquivo, o
// mapa é vazio e não há erro.
func ReadMap(path string) ([]MapEntry, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []MapEntry
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		proj, conf, _ := strings.Cut(line, "\t")
		proj, conf = clean(proj), clean(conf)
		if !filepath.IsAbs(proj) || (conf != "" && !filepath.IsAbs(conf)) {
			continue
		}
		out = append(out, MapEntry{ProjectDir: proj, ConfigDir: conf})
	}
	return out, sc.Err()
}

// clean expande ~ e limpa o caminho (sem barra final); vazio fica vazio.
func clean(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = home + p[1:]
		}
	}
	return filepath.Clean(p)
}

// Lookup acha a entrada cuja pasta de projeto é dir ou contém dir, com limite
// de diretório ("/w/a" não casa "/w/ab"); a mais funda vence.
func Lookup(entries []MapEntry, dir string) (MapEntry, bool) {
	dir = filepath.Clean(dir)
	var best MapEntry
	found := false
	for _, e := range entries {
		if dir != e.ProjectDir && !strings.HasPrefix(dir, strings.TrimSuffix(e.ProjectDir, "/")+"/") {
			continue
		}
		if !found || len(e.ProjectDir) > len(best.ProjectDir) {
			best, found = e, true
		}
	}
	return best, found
}

// Apply ajusta env para a conta de dir segundo o mapa em path: entrada com
// conta define CLAUDE_CONFIG_DIR; entrada da conta padrão tira a variável;
// sem entrada (ou path vazio, ou mapa ilegível) env volta como veio.
func Apply(env []string, path, dir string) []string {
	if path == "" {
		return env
	}
	entries, err := ReadMap(path)
	if err != nil {
		return env
	}
	e, ok := Lookup(entries, dir)
	if !ok {
		return env
	}
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if !strings.HasPrefix(kv, EnvVar+"=") {
			out = append(out, kv)
		}
	}
	if e.ConfigDir != "" {
		out = append(out, EnvVar+"="+e.ConfigDir)
	}
	return out
}

// EnvMap é Apply para os mapas de variáveis do Terminal externo: devolve o
// valor a definir (set) ou se a variável deve sair (unset).
func EnvMap(path, dir string) (value string, matched bool) {
	if path == "" {
		return "", false
	}
	entries, err := ReadMap(path)
	if err != nil {
		return "", false
	}
	e, ok := Lookup(entries, dir)
	return e.ConfigDir, ok
}
