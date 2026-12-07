package accounts

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Copyable é o que a conta de origem tem para copiar: CLAUDE.md e
// settings.json existem ou não; skills, agents, commands e plugins vêm item a
// item (plugins pela chave nome@marketplace).
type Copyable struct {
	ClaudeMD bool     `json:"claude_md"`
	Settings bool     `json:"settings"`
	Skills   []string `json:"skills"`
	Agents   []string `json:"agents"`
	Commands []string `json:"commands"`
	Plugins  []string `json:"plugins"`
}

// Selection é o que o usuário marcou (mesmo formato de Copyable).
type Selection = Copyable

// CopyReport diz o que foi copiado e o que já existia no destino (nunca
// sobrescrito).
type CopyReport struct {
	Copied  []string `json:"copied"`
	Skipped []string `json:"skipped"`
}

// ListCopyable lê a pasta de origem. Login, histórico e caches nunca aparecem.
func ListCopyable(src string) (Copyable, error) {
	var c Copyable
	c.ClaudeMD = isFile(filepath.Join(src, "CLAUDE.md"))
	c.Settings = isFile(filepath.Join(src, "settings.json"))
	var err error
	if c.Skills, err = entries(filepath.Join(src, "skills"), true); err != nil {
		return c, err
	}
	if c.Agents, err = entries(filepath.Join(src, "agents"), false); err != nil {
		return c, err
	}
	if c.Commands, err = entries(filepath.Join(src, "commands"), false); err != nil {
		return c, err
	}
	inst, err := readJSON(filepath.Join(src, "plugins", "installed_plugins.json"))
	if err != nil {
		return c, err
	}
	if ps, ok := inst["plugins"].(map[string]any); ok {
		for k := range ps {
			c.Plugins = append(c.Plugins, k)
		}
		sort.Strings(c.Plugins)
	}
	return c, nil
}

// entries lista os itens de uma pasta: pastas (skills) ou arquivos e pastas
// (agents, commands), sem os ocultos. Pasta ausente = nenhum.
func entries(dir string, dirsOnly bool) ([]string, error) {
	des, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, d := range des {
		if strings.HasPrefix(d.Name(), ".") || (dirsOnly && !d.IsDir()) {
			continue
		}
		out = append(out, d.Name())
	}
	return out, nil
}

// Copy copia de src para dst o que sel marcou. stripOurs, se não for nil,
// limpa o settings.json copiado (as entradas do Cockpit são reinstaladas
// depois). Um plugin copiado leva o marketplace dele, tem os caminhos de src
// trocados por dst e fica ligado em enabledPlugins do settings.json do destino.
func Copy(src, dst string, sel Selection, stripOurs func(map[string]any)) (CopyReport, error) {
	var rep CopyReport
	if err := os.MkdirAll(dst, 0o700); err != nil {
		return rep, err
	}
	have, err := ListCopyable(src)
	if err != nil {
		return rep, err
	}
	if sel.ClaudeMD && have.ClaudeMD {
		if err := copyItem(src, dst, "CLAUDE.md", &rep); err != nil {
			return rep, err
		}
	}
	if sel.Settings && have.Settings {
		if err := copySettings(src, dst, stripOurs, &rep); err != nil {
			return rep, err
		}
	}
	for _, g := range []struct {
		dir       string
		want, has []string
	}{{"skills", sel.Skills, have.Skills}, {"agents", sel.Agents, have.Agents}, {"commands", sel.Commands, have.Commands}} {
		for _, name := range g.want {
			if !contains(g.has, name) {
				continue
			}
			if err := copyItem(src, dst, filepath.Join(g.dir, name), &rep); err != nil {
				return rep, err
			}
		}
	}
	var plugins []string
	for _, p := range sel.Plugins {
		if contains(have.Plugins, p) {
			plugins = append(plugins, p)
		}
	}
	if len(plugins) > 0 {
		if err := copyPlugins(src, dst, plugins, &rep); err != nil {
			return rep, err
		}
	}
	return rep, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// copyItem copia o arquivo ou a pasta rel de src para dst, sem sobrescrever.
func copyItem(src, dst, rel string, rep *CopyReport) error {
	to := filepath.Join(dst, rel)
	label := filepath.ToSlash(rel) // o relatório vai para a tela, sempre com "/"
	if _, err := os.Lstat(to); err == nil {
		rep.Skipped = append(rep.Skipped, label)
		return nil
	}
	if err := copyTree(filepath.Join(src, rel), to); err != nil {
		return err
	}
	rep.Copied = append(rep.Copied, label)
	return nil
}

// copyTree copia arquivo, pasta ou link simbólico (o link é recriado).
func copyTree(from, to string) error {
	return filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		target := filepath.Join(to, rel)
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
				return err
			}
			return os.Symlink(link, target)
		case info.IsDir():
			return os.MkdirAll(target, 0o700)
		case info.Mode().IsRegular():
			return copyFile(p, target, info.Mode().Perm())
		}
		return nil // socket, fifo: ignorados
	})
}

func copyFile(from, to string, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func copySettings(src, dst string, stripOurs func(map[string]any), rep *CopyReport) error {
	to := filepath.Join(dst, "settings.json")
	if isFile(to) {
		rep.Skipped = append(rep.Skipped, "settings.json")
		return nil
	}
	root, err := readJSON(filepath.Join(src, "settings.json"))
	if err != nil {
		return err
	}
	if stripOurs != nil {
		stripOurs(root)
	}
	if err := writeJSON(to, root); err != nil {
		return err
	}
	rep.Copied = append(rep.Copied, "settings.json")
	return nil
}

// copyPlugins copia as entradas de installed_plugins.json, as pastas de
// instalação e os marketplaces dos plugins pedidos, trocando src por dst em
// todos os caminhos, e liga os plugins no settings.json do destino.
func copyPlugins(src, dst string, keys []string, rep *CopyReport) error {
	srcInst, err := readJSON(filepath.Join(src, "plugins", "installed_plugins.json"))
	if err != nil {
		return err
	}
	dstInstPath := filepath.Join(dst, "plugins", "installed_plugins.json")
	dstInst, err := readJSON(dstInstPath)
	if err != nil {
		return err
	}
	if dstInst["version"] == nil {
		dstInst["version"] = srcInst["version"]
	}
	srcPlugins, _ := srcInst["plugins"].(map[string]any)
	dstPlugins, _ := dstInst["plugins"].(map[string]any)
	if dstPlugins == nil {
		dstPlugins = map[string]any{}
	}
	srcMk, err := readJSON(filepath.Join(src, "plugins", "known_marketplaces.json"))
	if err != nil {
		return err
	}
	dstMkPath := filepath.Join(dst, "plugins", "known_marketplaces.json")
	dstMk, err := readJSON(dstMkPath)
	if err != nil {
		return err
	}
	settingsPath := filepath.Join(dst, "settings.json")
	settings, err := readJSON(settingsPath)
	if err != nil {
		return err
	}
	enabled, _ := settings["enabledPlugins"].(map[string]any)
	if enabled == nil {
		enabled = map[string]any{}
	}
	for _, key := range keys {
		if _, ok := dstPlugins[key]; ok {
			rep.Skipped = append(rep.Skipped, "plugin:"+key)
			continue
		}
		installs, _ := srcPlugins[key].([]any)
		for _, in := range installs {
			if m, ok := in.(map[string]any); ok {
				if p, ok := m["installPath"].(string); ok && underDir(p, src) {
					if err := copyMissing(p, rebase(p, src, dst)); err != nil {
						return err
					}
				}
			}
		}
		dstPlugins[key] = rebaseAll(srcPlugins[key], src, dst)
		enabled[key] = true
		rep.Copied = append(rep.Copied, "plugin:"+key)
		if _, mk, ok := strings.Cut(key, "@"); ok {
			if _, have := dstMk[mk]; !have {
				if e, ok := srcMk[mk].(map[string]any); ok {
					if loc, ok := e["installLocation"].(string); ok && underDir(loc, src) {
						if err := copyMissing(loc, rebase(loc, src, dst)); err != nil {
							return err
						}
					}
					dstMk[mk] = rebaseAll(e, src, dst)
				}
			}
		}
	}
	dstInst["plugins"] = dstPlugins
	settings["enabledPlugins"] = enabled
	for _, w := range []struct {
		path string
		v    map[string]any
	}{{dstInstPath, dstInst}, {dstMkPath, dstMk}, {settingsPath, settings}} {
		if err := writeJSON(w.path, w.v); err != nil {
			return err
		}
	}
	return nil
}

// copyMissing copia a pasta se o destino ainda não existe.
func copyMissing(from, to string) error {
	if _, err := os.Lstat(to); err == nil {
		return nil
	}
	if _, err := os.Lstat(from); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return copyTree(from, to)
}

func underDir(p, dir string) bool {
	p, dir = filepath.Clean(p), filepath.Clean(dir)
	return p == dir || strings.HasPrefix(p, dir+string(filepath.Separator))
}

func rebase(p, src, dst string) string {
	if !underDir(p, src) {
		return p
	}
	return filepath.Join(dst, strings.TrimPrefix(filepath.Clean(p), filepath.Clean(src)))
}

// rebaseAll troca src por dst em toda string que é um caminho dentro de src.
func rebaseAll(v any, src, dst string) any {
	switch t := v.(type) {
	case string:
		return rebase(t, src, dst)
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = rebaseAll(x, src, dst)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			out[k] = rebaseAll(x, src, dst)
		}
		return out
	}
	return v
}

func isFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

// readJSON lê um objeto JSON; arquivo ausente = objeto vazio.
func readJSON(p string) (map[string]any, error) {
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, err
	}
	m := map[string]any{}
	if len(strings.TrimSpace(string(b))) == 0 {
		return m, nil
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, errors.New(p + " não é um JSON válido")
	}
	return m, nil
}

func writeJSON(p string, v map[string]any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(p, append(b, '\n'), 0o600)
}

// StripSecrets tira do settings.json copiado o que pode ser credencial:
// apiKeyHelper, os comandos de credencial da AWS e as variáveis de env com
// cara de segredo (KEY, TOKEN, SECRET, PASSWORD). O resto (modelo,
// permissões, env comum) vai como está.
func StripSecrets(m map[string]any) {
	for _, k := range []string{"apiKeyHelper", "awsAuthRefresh", "awsCredentialExport", "otelHeadersHelper"} {
		delete(m, k)
	}
	env, ok := m["env"].(map[string]any)
	if !ok {
		return
	}
	for k := range env {
		u := strings.ToUpper(k)
		for _, w := range []string{"KEY", "TOKEN", "SECRET", "PASSWORD", "CREDENTIAL"} {
			if strings.Contains(u, w) {
				delete(env, k)
				break
			}
		}
	}
}
