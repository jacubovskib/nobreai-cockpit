package accounts

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/testpath"
)

func put(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// origem monta uma pasta de conta falsa.
func origem(t *testing.T) string {
	t.Helper()
	src := t.TempDir()
	put(t, src+"/CLAUDE.md", "global")
	put(t, src+"/settings.json", `{"hooks":{"Stop":[{"x":1}]},"model":"opus","enabledPlugins":{"p1@mk":true}}`)
	put(t, src+"/skills/a/SKILL.md", "a")
	put(t, src+"/skills/b/SKILL.md", "b")
	put(t, src+"/agents/x.md", "x")
	put(t, src+"/commands/y.md", "y")
	put(t, src+"/.credentials.json", "segredo")
	put(t, src+"/projects/p/s.jsonl", "historico")
	put(t, src+"/plugins/cache/mk/p1/1.0/plugin.json", "{}")
	put(t, src+"/plugins/marketplaces/mk/README", "mk")
	put(t, src+"/plugins/installed_plugins.json", `{"version":2,"plugins":{"p1@mk":[{"scope":"user","installPath":"`+testpath.Esc(src)+`/plugins/cache/mk/p1/1.0"}],"p2@mk":[]}}`)
	put(t, src+"/plugins/known_marketplaces.json", `{"mk":{"source":{"source":"github"},"installLocation":"`+testpath.Esc(src)+`/plugins/marketplaces/mk"}}`)
	return src
}

func readMap(t *testing.T, p string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]any{}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestListCopyable(t *testing.T) {
	c, err := ListCopyable(origem(t))
	if err != nil {
		t.Fatal(err)
	}
	if !c.ClaudeMD || !c.Settings || !slices.Equal(c.Skills, []string{"a", "b"}) || !slices.Equal(c.Agents, []string{"x.md"}) ||
		!slices.Equal(c.Commands, []string{"y.md"}) || !slices.Equal(c.Plugins, []string{"p1@mk", "p2@mk"}) {
		t.Fatalf("got %+v", c)
	}
}

func TestCopyNuncaLevaLoginNemHistorico(t *testing.T) {
	src, dst := origem(t), filepath.Join(t.TempDir(), "nova")
	all, _ := ListCopyable(src)
	if _, err := Copy(src, dst, all, nil); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{".credentials.json", "projects"} {
		if _, err := os.Lstat(filepath.Join(dst, p)); err == nil {
			t.Fatalf("%s foi copiado", p)
		}
	}
	if fi, _ := os.Stat(dst); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o700 {
		t.Fatalf("perm da pasta %v", fi.Mode().Perm())
	}
}

func TestCopySkillsUmaAUmaENaoSobrescreve(t *testing.T) {
	src, dst := origem(t), t.TempDir()
	put(t, dst+"/CLAUDE.md", "meu")
	rep, err := Copy(src, dst, Selection{ClaudeMD: true, Skills: []string{"a", "nao-existe"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dst + "/skills/b"); err == nil {
		t.Fatal("skill b não foi pedida")
	}
	if b, _ := os.ReadFile(dst + "/CLAUDE.md"); string(b) != "meu" {
		t.Fatal("sobrescreveu o CLAUDE.md")
	}
	if !slices.Equal(rep.Copied, []string{"skills/a"}) || !slices.Equal(rep.Skipped, []string{"CLAUDE.md"}) {
		t.Fatalf("rep %+v", rep)
	}
}

func TestCopySettingsPassaPeloStrip(t *testing.T) {
	src, dst := origem(t), t.TempDir()
	if _, err := Copy(src, dst, Selection{Settings: true}, func(m map[string]any) { delete(m, "hooks") }); err != nil {
		t.Fatal(err)
	}
	m := readMap(t, dst+"/settings.json")
	if _, ok := m["hooks"]; ok || m["model"] != "opus" {
		t.Fatalf("settings %v", m)
	}
}

func TestCopyPluginReescreveCaminhosELiga(t *testing.T) {
	src, dst := origem(t), t.TempDir()
	if _, err := Copy(src, dst, Selection{Plugins: []string{"p1@mk"}}, nil); err != nil {
		t.Fatal(err)
	}
	inst := readMap(t, dst+"/plugins/installed_plugins.json")
	p1 := inst["plugins"].(map[string]any)["p1@mk"].([]any)[0].(map[string]any)
	if p1["installPath"] != filepath.Join(dst, "plugins", "cache", "mk", "p1", "1.0") {
		t.Fatalf("installPath %v", p1["installPath"])
	}
	if _, err := os.Stat(dst + "/plugins/cache/mk/p1/1.0/plugin.json"); err != nil {
		t.Fatal("cache do plugin não copiado")
	}
	mk := readMap(t, dst+"/plugins/known_marketplaces.json")["mk"].(map[string]any)
	if mk["installLocation"] != filepath.Join(dst, "plugins", "marketplaces", "mk") {
		t.Fatalf("marketplace %v", mk)
	}
	if _, err := os.Stat(dst + "/plugins/marketplaces/mk/README"); err != nil {
		t.Fatal("marketplace não copiado")
	}
	if readMap(t, dst+"/settings.json")["enabledPlugins"].(map[string]any)["p1@mk"] != true {
		t.Fatal("plugin não ligado")
	}
	b, _ := os.ReadFile(dst + "/plugins/installed_plugins.json")
	if strings.Contains(string(b), testpath.Esc(src)) {
		t.Fatal("sobrou caminho da origem")
	}
}

func TestStripSecrets(t *testing.T) {
	m := map[string]any{"apiKeyHelper": "x", "model": "opus", "env": map[string]any{"ANTHROPIC_API_KEY": "k", "GH_TOKEN": "t", "DISABLE_TELEMETRY": "1"}}
	StripSecrets(m)
	env := m["env"].(map[string]any)
	if _, ok := m["apiKeyHelper"]; ok || m["model"] != "opus" || len(env) != 1 || env["DISABLE_TELEMETRY"] != "1" {
		t.Fatalf("got %v", m)
	}
}
