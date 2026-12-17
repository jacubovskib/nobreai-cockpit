package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
)

// inst é um adaptador sem banco com a casa do Codex, o codex e o nobre falsos
// numa pasta temporária. run nunca executa o codex de verdade.
type inst struct {
	a      *Adapter
	base   string
	home   string
	binDir string
	nobre  string
	codex  string

	mu    sync.Mutex
	clock time.Time
	runs  []string
	login string
}

var installAt = time.Date(2026, 12, 17, 15, 0, 0, 0, time.UTC)

func newInst(t *testing.T) *inst {
	t.Helper()
	base := t.TempDir()
	t.Setenv("HOME", base)
	t.Setenv("USERPROFILE", base)
	t.Setenv("CODEX_HOME", filepath.Join(base, "codex-home"))
	i := &inst{base: base, home: filepath.Join(base, "codex-home"), binDir: filepath.Join(base, "bin"),
		clock: installAt, login: "Logged in using ChatGPT\n"}
	for _, d := range []string{i.home, i.binDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	i.nobre = fakeExe(t, i.binDir, "nobre")
	i.codex = fakeExe(t, i.binDir, "codex")
	i.a = New(nil, adapter.Deps{Now: func() time.Time {
		i.mu.Lock()
		defer i.mu.Unlock()
		return i.clock
	}})
	i.a.run = func(ctx context.Context, bin string, args ...string) ([]byte, error) {
		i.mu.Lock()
		defer i.mu.Unlock()
		i.runs = append(i.runs, strings.Join(args, " "))
		switch strings.Join(args, " ") {
		case "--version":
			return []byte("codex-cli 0.178.0\n"), nil
		case "login status":
			return []byte(i.login), nil
		}
		return nil, os.ErrInvalid
	}
	i.a.SetPaths(Paths{Home: i.home, SearchPATH: func() string { return i.binDir }, Nobre: i.nobre})
	return i
}

func fakeExe(t *testing.T, dir, name string) string {
	t.Helper()
	p := filepath.Join(dir, adapter.ExeName(name))
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func (i *inst) path(rel string) string { return filepath.Join(i.home, filepath.FromSlash(rel)) }

func (i *inst) read(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(i.path(rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (i *inst) write(t *testing.T, rel, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(i.path(rel)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(i.path(rel), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (i *inst) exists(rel string) bool {
	_, err := os.Lstat(i.path(rel))
	return err == nil
}

func (i *inst) install(t *testing.T) adapter.InstallReport {
	t.Helper()
	rep, err := i.a.Install()
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

// snapshot é o conteúdo de todos os arquivos da casa do Codex.
func (i *inst) snapshot(t *testing.T) map[string]string {
	t.Helper()
	m := map[string]string{}
	err := filepath.Walk(i.home, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(i.home, p)
		if info.IsDir() {
			m[rel+"/"] = ""
			return nil
		}
		b, err := os.ReadFile(p)
		m[rel] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// hooksOf lê o hooks.json da casa.
func (i *inst) hooksOf(t *testing.T) map[string]any {
	t.Helper()
	var root map[string]any
	if err := json.Unmarshal([]byte(i.read(t, "hooks.json")), &root); err != nil {
		t.Fatal(err)
	}
	return root
}

// commandsOf lista os comandos do evento ev no hooks.json, na ordem.
func commandsOf(root map[string]any, ev string) []string {
	hooks, _ := root["hooks"].(map[string]any)
	entries, _ := hooks[ev].([]any)
	var out []string
	for _, e := range entries {
		m, _ := e.(map[string]any)
		hs, _ := m["hooks"].([]any)
		for _, h := range hs {
			hm, _ := h.(map[string]any)
			c, _ := hm["command"].(string)
			out = append(out, c)
		}
	}
	return out
}

func canon(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func hasMessage(rep adapter.InstallReport, sub string) bool {
	for _, m := range rep.Messages {
		if strings.Contains(m, sub) {
			return true
		}
	}
	return false
}

// wantHooksFile é o hooks.json exato de uma casa vazia: as chaves saem em
// ordem alfabética e cada entrada tem só type e command.
func wantHooksFile(nobre string) string {
	evs := append([]string(nil), hookEvents...)
	sort.Strings(evs)
	var b strings.Builder
	b.WriteString("{\n  \"hooks\": {\n")
	for n, ev := range evs {
		b.WriteString("    \"" + ev + "\": [\n      {\n        \"hooks\": [\n          {\n")
		b.WriteString("            \"command\": \"" + nobre + " hook codex " + ev + "\",\n")
		b.WriteString("            \"type\": \"command\"\n          }\n        ]\n      }\n    ]")
		if n < len(evs)-1 {
			b.WriteString(",")
		}
		b.WriteString("\n")
	}
	b.WriteString("  }\n}\n")
	return b.String()
}

func TestInstallEmptyHome(t *testing.T) {
	i := newInst(t)
	rep := i.install(t)
	if want := []string{"hooks", "rules", "instructions"}; !reflect.DeepEqual(rep.Changed, want) {
		t.Fatalf("Changed = %v, quer %v", rep.Changed, want)
	}
	if got := i.read(t, "hooks.json"); got != wantHooksFile(i.nobre) {
		t.Fatalf("hooks.json:\n%s\nquer:\n%s", got, wantHooksFile(i.nobre))
	}
	root := i.hooksOf(t)
	for _, ev := range hookEvents {
		if got := commandsOf(root, ev); !reflect.DeepEqual(got, []string{i.nobre + " hook codex " + ev}) {
			t.Fatalf("%s: %v", ev, got)
		}
	}
	wantRule := "# NobreAI Cockpit: libera fora da área restrita só os subcomandos do nobre que registram o trabalho no card.\n" +
		`prefix_rule(pattern=["nobre", ["answer", "app", "ask", "block", "blocos", "branch", "card", "decide", "done", "file", ` +
		`"note", "plan", "project", "resume", "start", "status", "task", "test", "todo"]], decision="allow")` + "\n"
	if got := i.read(t, "rules/nobreai-cockpit.rules"); got != wantRule {
		t.Fatalf("regra = %q", got)
	}
	agents := i.read(t, "AGENTS.md")
	if agents != instructionsBlock() {
		t.Fatalf("AGENTS.md = %q", agents)
	}
	if !strings.HasPrefix(agents, "<!-- nobreai-cockpit:início -->\n") || !strings.HasSuffix(agents, "<!-- nobreai-cockpit:fim -->\n") ||
		!strings.Contains(agents, "Codex") {
		t.Fatalf("bloco sem os marcadores ou sem o nome do Codex: %q", agents)
	}
	if last := rep.Messages[len(rep.Messages)-1]; last != "Abra o codex e rode /hooks para aprovar os ganchos do Cockpit." {
		t.Fatalf("mensagem final = %q", last)
	}
	if rep.Backup != "" {
		t.Fatalf("backup sem arquivo anterior: %q", rep.Backup)
	}
	if i.exists("AGENTS.override.md") {
		t.Fatal("AGENTS.override.md criado")
	}
}

func TestInstallPreservesUserHooks(t *testing.T) {
	i := newInst(t)
	user := `{
  "extra": {"keep": true},
  "hooks": {
    "PreToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "/opt/meu-gancho.sh", "timeout": 5}]}],
    "PermissionRequest": [{"hooks": [{"type": "command", "command": "echo perm"}]}]
  }
}`
	i.write(t, "hooks.json", user)
	var before map[string]any
	if err := json.Unmarshal([]byte(user), &before); err != nil {
		t.Fatal(err)
	}
	rep := i.install(t)
	after := i.hooksOf(t)
	if canon(t, after["extra"]) != canon(t, before["extra"]) {
		t.Fatalf("chave do usuário mudou: %v", after["extra"])
	}
	bh, ah := before["hooks"].(map[string]any), after["hooks"].(map[string]any)
	if canon(t, ah["PermissionRequest"]) != canon(t, bh["PermissionRequest"]) {
		t.Fatalf("evento do usuário mudou: %v", ah["PermissionRequest"])
	}
	pre := ah["PreToolUse"].([]any)
	if len(pre) != 2 || canon(t, pre[0]) != canon(t, bh["PreToolUse"].([]any)[0]) {
		t.Fatalf("PreToolUse = %s", canon(t, pre))
	}
	if got := commandsOf(after, "PreToolUse"); !reflect.DeepEqual(got, []string{"/opt/meu-gancho.sh", i.nobre + " hook codex PreToolUse"}) {
		t.Fatalf("comandos do PreToolUse = %v", got)
	}
	// Backup do arquivo anterior, byte a byte.
	if rep.Backup == "" || !strings.HasPrefix(rep.Backup, i.path("hooks.json.bak-")) {
		t.Fatalf("backup = %q", rep.Backup)
	}
	if b, _ := os.ReadFile(rep.Backup); string(b) != user {
		t.Fatalf("backup = %q", b)
	}
}

func TestInstallTwiceIsIdempotent(t *testing.T) {
	i := newInst(t)
	i.install(t)
	old := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, rel := range []string{"hooks.json", "rules/nobreai-cockpit.rules", "AGENTS.md"} {
		if err := os.Chtimes(i.path(rel), old, old); err != nil {
			t.Fatal(err)
		}
	}
	before := i.snapshot(t)
	rep := i.install(t)
	if len(rep.Changed) != 0 || rep.Backup != "" {
		t.Fatalf("segunda instalação mudou algo: %+v", rep)
	}
	if after := i.snapshot(t); !reflect.DeepEqual(before, after) {
		t.Fatalf("arquivos mudaram:\n%v\n%v", before, after)
	}
	// O mtime do hooks.json é a base da confiança: nada pode regravá-lo.
	if st, _ := os.Stat(i.path("hooks.json")); !st.ModTime().Equal(old) {
		t.Fatalf("hooks.json regravado: mtime %v", st.ModTime())
	}
	if !hasMessage(rep, "/hooks") {
		t.Fatalf("sem o lembrete do /hooks: %v", rep.Messages)
	}
}

func TestInstallKeepsOurEntryWithExtraFields(t *testing.T) {
	i := newInst(t)
	// O usuário acrescentou um timeout ao nosso gancho: o comando é o mesmo,
	// então a entrada não é reescrita.
	cmd := i.nobre + " hook codex Stop"
	i.write(t, "hooks.json", `{"hooks": {"Stop": [{"hooks": [{"type": "command", "command": "`+cmd+`", "timeout": 30}]}]}}`)
	i.install(t)
	stop := i.hooksOf(t)["hooks"].(map[string]any)["Stop"].([]any)
	if len(stop) != 1 || !strings.Contains(canon(t, stop[0]), `"timeout":30`) {
		t.Fatalf("Stop = %s", canon(t, stop))
	}
}

func TestInstallInvalidHooksWritesNothing(t *testing.T) {
	for name, content := range map[string]string{
		"json quebrado":         `{"hooks": `,
		"hooks não é objeto":    `{"hooks": []}`,
		"evento não é lista":    `{"hooks": {"Stop": {}}}`,
		"raiz não é objeto":     `[1, 2]`,
		"dois objetos seguidos": `{} {}`,
	} {
		t.Run(name, func(t *testing.T) {
			i := newInst(t)
			i.write(t, "hooks.json", content)
			i.write(t, "AGENTS.md", "meu texto\n")
			before := i.snapshot(t)
			_, err := i.a.Install()
			if err == nil || !strings.Contains(err.Error(), i.path("hooks.json")) {
				t.Fatalf("erro = %v", err)
			}
			if after := i.snapshot(t); !reflect.DeepEqual(before, after) {
				t.Fatalf("algo foi escrito:\n%v\n%v", before, after)
			}
			if _, err := i.a.PlanInstall(); err == nil {
				t.Fatal("PlanInstall sem erro")
			}
		})
	}
}

func TestInstallUsesNonEmptyOverride(t *testing.T) {
	i := newInst(t)
	i.write(t, "AGENTS.override.md", "regras minhas\n")
	i.install(t)
	if i.exists("AGENTS.md") {
		t.Fatal("AGENTS.md foi tocado")
	}
	if got := i.read(t, "AGENTS.override.md"); got != "regras minhas\n\n"+instructionsBlock() {
		t.Fatalf("override = %q", got)
	}

	// Override só com espaços conta como vazio: vale o AGENTS.md.
	j := newInst(t)
	j.write(t, "AGENTS.override.md", " \n")
	j.install(t)
	if got := j.read(t, "AGENTS.override.md"); got != " \n" {
		t.Fatalf("override vazio mudou: %q", got)
	}
	if got := j.read(t, "AGENTS.md"); got != instructionsBlock() {
		t.Fatalf("AGENTS.md = %q", got)
	}
}

func TestInstallAgentsBlock(t *testing.T) {
	i := newInst(t)
	i.write(t, "AGENTS.md", "# Minhas regras\n\nuse tabs")
	i.install(t)
	want := "# Minhas regras\n\nuse tabs\n\n" + instructionsBlock()
	if got := i.read(t, "AGENTS.md"); got != want {
		t.Fatalf("AGENTS.md = %q", got)
	}

	// Bloco antigo no meio do texto: só o que está entre os marcadores muda.
	old := "antes\n" + markStart + "\ninstruções velhas\n" + markEnd + "\ndepois\n"
	i.write(t, "AGENTS.md", old)
	rep := i.install(t)
	if got := i.read(t, "AGENTS.md"); got != "antes\n"+instructionsBlock()+"depois\n" {
		t.Fatalf("AGENTS.md = %q", got)
	}
	if !reflect.DeepEqual(rep.Changed, []string{"instructions"}) {
		t.Fatalf("Changed = %v", rep.Changed)
	}

	// Marcador de início sem o de fim: erro, nada escrito.
	broken := "texto\n" + markStart + "\nsem fim\n"
	i.write(t, "AGENTS.md", broken)
	if err := os.Remove(i.path("rules/nobreai-cockpit.rules")); err != nil {
		t.Fatal(err)
	}
	before := i.snapshot(t)
	if _, err := i.a.Install(); err == nil || !strings.Contains(err.Error(), i.path("AGENTS.md")) {
		t.Fatalf("erro = %v", err)
	}
	if after := i.snapshot(t); !reflect.DeepEqual(before, after) {
		t.Fatal("algo foi escrito com o bloco quebrado")
	}
}

func TestInstallNobreMoved(t *testing.T) {
	i := newInst(t)
	i.install(t)
	// O usuário acrescenta um gancho próprio no Stop.
	root := i.hooksOf(t)
	hooks := root["hooks"].(map[string]any)
	hooks["Stop"] = append([]any{map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "/opt/meu.sh"}}}}, hooks["Stop"].([]any)...)
	b, _ := json.Marshal(root)
	i.write(t, "hooks.json", string(b))

	newDir := filepath.Join(i.base, "outro bin")
	if err := os.MkdirAll(newDir, 0o755); err != nil {
		t.Fatal(err)
	}
	moved := fakeExe(t, newDir, "nobre")
	rep, err := i.a.SetupInstall(moved, false)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rep.Changed, []string{"hooks"}) {
		t.Fatalf("Changed = %v", rep.Changed)
	}
	after := i.hooksOf(t)
	q := adapter.QuoteCommandBin(moved)
	for _, ev := range hookEvents {
		want := []string{q + " hook codex " + ev}
		if ev == "Stop" {
			want = append([]string{"/opt/meu.sh"}, want...)
		}
		if got := commandsOf(after, ev); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s = %v, quer %v", ev, got, want)
		}
	}
	if runtime.GOOS != "windows" && !strings.HasPrefix(q, "'") {
		t.Fatalf("caminho com espaço sem aspas: %q", q)
	}
}

func TestPlanInstallWritesNothing(t *testing.T) {
	i := newInst(t)
	i.write(t, "AGENTS.md", "meu\n")
	before := i.snapshot(t)
	plan, err := i.a.PlanInstall()
	if err != nil {
		t.Fatal(err)
	}
	if after := i.snapshot(t); !reflect.DeepEqual(before, after) {
		t.Fatalf("PlanInstall escreveu:\n%v\n%v", before, after)
	}
	dry, err := i.a.SetupInstall("", true)
	if err != nil || !reflect.DeepEqual(dry.Changed, plan.Changed) {
		t.Fatalf("dry = %+v, %v", dry, err)
	}
	rep := i.install(t)
	if !reflect.DeepEqual(plan.Changed, rep.Changed) {
		t.Fatalf("plano %v ≠ instalação %v", plan.Changed, rep.Changed)
	}
}

func TestInstallWithoutCodexSkips(t *testing.T) {
	i := newInst(t)
	if err := os.Remove(i.codex); err != nil {
		t.Fatal(err)
	}
	if i.a.Binary() != "" {
		t.Fatalf("Binary = %q", i.a.Binary())
	}
	for name, f := range map[string]func() (adapter.InstallReport, error){
		"SetupInstall": func() (adapter.InstallReport, error) { return i.a.SetupInstall(i.nobre, false) },
		"Install":      i.a.Install,
		"PlanInstall":  i.a.PlanInstall,
	} {
		rep, err := f()
		if err != nil || len(rep.Changed) != 0 || len(rep.Messages) != 1 || !strings.Contains(rep.Messages[0], "pulei") {
			t.Fatalf("%s: %+v, %v", name, rep, err)
		}
	}
	if snap := i.snapshot(t); len(snap) != 1 {
		t.Fatalf("algo foi escrito: %v", snap)
	}
}

func TestInstallWithoutNobre(t *testing.T) {
	i := newInst(t)
	if err := os.Remove(i.nobre); err != nil {
		t.Fatal(err)
	}
	if _, err := i.a.Install(); err == nil || !strings.Contains(err.Error(), "nobre") {
		t.Fatalf("erro = %v", err)
	}
}

func TestUninstall(t *testing.T) {
	i := newInst(t)
	i.write(t, "AGENTS.md", "# Minhas regras\n")
	i.install(t)
	root := i.hooksOf(t)
	hooks := root["hooks"].(map[string]any)
	userEntry := map[string]any{"matcher": "Bash", "hooks": []any{map[string]any{"type": "command", "command": "/opt/meu.sh"}}}
	hooks["PreToolUse"] = append(hooks["PreToolUse"].([]any), userEntry)
	b, _ := json.Marshal(root)
	i.write(t, "hooks.json", string(b))

	// dry: diz o que tiraria e não mexe em nada.
	before := i.snapshot(t)
	dry, err := i.a.SetupUninstall(true)
	if err != nil || !reflect.DeepEqual(dry.Changed, []string{"hooks", "rules", "instructions"}) {
		t.Fatalf("dry = %+v, %v", dry, err)
	}
	if after := i.snapshot(t); !reflect.DeepEqual(before, after) {
		t.Fatal("dry mexeu nos arquivos")
	}

	rep, err := i.a.Uninstall(false)
	if err != nil || !reflect.DeepEqual(rep.Changed, []string{"hooks", "rules", "instructions"}) {
		t.Fatalf("Uninstall = %+v, %v", rep, err)
	}
	after := i.hooksOf(t)
	ah := after["hooks"].(map[string]any)
	if len(ah) != 1 || canon(t, ah["PreToolUse"]) != canon(t, []any{userEntry}) {
		t.Fatalf("hooks depois da remoção = %s", canon(t, ah))
	}
	if i.exists("rules/nobreai-cockpit.rules") {
		t.Fatal("regra não removida")
	}
	if got := i.read(t, "AGENTS.md"); got != "# Minhas regras\n" {
		t.Fatalf("AGENTS.md = %q", got)
	}
	if rep.Backup == "" {
		t.Fatal("sem backup do hooks.json")
	}

	// De novo: nada a remover.
	again, err := i.a.Uninstall(false)
	if err != nil || len(again.Changed) != 0 {
		t.Fatalf("segunda remoção = %+v, %v", again, err)
	}
}

func TestUninstallOnlyCockpit(t *testing.T) {
	i := newInst(t)
	i.install(t)
	// O bloco também no override (o arquivo ativo pode ter mudado).
	i.write(t, "AGENTS.override.md", "minhas\n\n"+instructionsBlock())
	if _, err := i.a.Uninstall(false); err != nil {
		t.Fatal(err)
	}
	// hooks.json só com o Cockpit: sem nenhum evento sobra nada, e o arquivo sai.
	if i.exists("hooks.json") {
		t.Fatalf("hooks.json ficou: %q", i.read(t, "hooks.json"))
	}
	if i.exists("AGENTS.md") {
		t.Fatalf("AGENTS.md que só tinha o bloco ficou: %q", i.read(t, "AGENTS.md"))
	}
	if got := i.read(t, "AGENTS.override.md"); got != "minhas\n" {
		t.Fatalf("override = %q", got)
	}
}

func TestUninstallInvalidHooksWritesNothing(t *testing.T) {
	i := newInst(t)
	i.install(t)
	i.write(t, "hooks.json", "{quebrado")
	before := i.snapshot(t)
	if _, err := i.a.Uninstall(false); err == nil || !strings.Contains(err.Error(), i.path("hooks.json")) {
		t.Fatalf("erro = %v", err)
	}
	if after := i.snapshot(t); !reflect.DeepEqual(before, after) {
		t.Fatal("algo foi removido com o hooks.json inválido")
	}
}

func TestDefaultPaths(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CODEX_HOME", dir)
	p := DefaultPaths()
	if p.Home != dir || p.HooksFile != filepath.Join(dir, "hooks.json") ||
		p.RulesFile != filepath.Join(dir, "rules", "nobreai-cockpit.rules") ||
		p.AgentsFile != filepath.Join(dir, "AGENTS.md") || p.AgentsOverride != filepath.Join(dir, "AGENTS.override.md") {
		t.Fatalf("com CODEX_HOME: %+v", p)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", "")
	if p := DefaultPaths(); p.Home != filepath.Join(home, ".codex") {
		t.Fatalf("sem CODEX_HOME: %q", p.Home)
	}
}

func TestWatchedFiles(t *testing.T) {
	i := newInst(t)
	got := i.a.WatchedFiles()
	want := []string{i.path("hooks.json"), i.path("rules/nobreai-cockpit.rules"), i.path("AGENTS.md"), i.path("AGENTS.override.md"), i.nobre}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("WatchedFiles = %v", got)
	}
	if !bytes.Equal([]byte(i.a.NobreBinary()), []byte(i.nobre)) {
		t.Fatalf("NobreBinary = %q", i.a.NobreBinary())
	}
}

// linkTo troca rel por um link simbólico para um arquivo fora da casa do
// Codex (como num repositório de dotfiles) e devolve o destino.
func (i *inst) linkTo(t *testing.T, rel, content string) string {
	t.Helper()
	target := filepath.Join(i.base, "dotfiles", filepath.Base(rel))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(i.path(rel))
	if err := os.Symlink(target, i.path(rel)); err != nil {
		t.Skip("sem symlink:", err)
	}
	return target
}

func (i *inst) assertLink(t *testing.T, rel, target string) {
	t.Helper()
	st, err := os.Lstat(i.path(rel))
	if err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("%s deixou de ser link: %v", rel, err)
	}
	if got, err := os.Readlink(i.path(rel)); err != nil || got != target {
		t.Fatalf("%s aponta para %q (%v), quer %q", rel, got, err, target)
	}
}

// A remoção não apaga o link simbólico do usuário: o que sobra é gravado
// pelo link, e o destino fica sem nada do Cockpit.
func TestUninstallKeepsSymlinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink pede privilégio no Windows")
	}
	i := newInst(t)
	i.install(t)
	hooksTarget := i.linkTo(t, "hooks.json", i.read(t, "hooks.json"))
	agentsTarget := i.linkTo(t, "AGENTS.md", instructionsBlock())
	ruleTarget := i.linkTo(t, "rules/nobreai-cockpit.rules", rulesContent)

	rep, err := i.a.Uninstall(false)
	if err != nil || !reflect.DeepEqual(rep.Changed, []string{"hooks", "rules", "instructions"}) {
		t.Fatalf("Uninstall = %+v, %v", rep, err)
	}
	i.assertLink(t, "hooks.json", hooksTarget)
	i.assertLink(t, "AGENTS.md", agentsTarget)
	hb, _ := os.ReadFile(hooksTarget)
	if strings.Contains(string(hb), "hook codex") || strings.TrimSpace(string(hb)) != "{}" {
		t.Fatalf("destino do hooks.json = %q", hb)
	}
	if ab, _ := os.ReadFile(agentsTarget); string(ab) != "" {
		t.Fatalf("destino do AGENTS.md = %q", ab)
	}
	if hasMessage(rep, "Removido: "+i.path("hooks.json")) || hasMessage(rep, "Removido: "+i.path("AGENTS.md")) {
		t.Fatalf("mensagem diz que removeu o link: %v", rep.Messages)
	}
	// O arquivo de regra tem o nosso nome: o link sai, o destino fica.
	if i.exists("rules/nobreai-cockpit.rules") {
		t.Fatal("link da regra ficou")
	}
	if _, err := os.Stat(ruleTarget); err != nil {
		t.Fatalf("destino da regra sumiu: %v", err)
	}
	// De novo: nada mais do Cockpit.
	again, err := i.a.Uninstall(false)
	if err != nil || len(again.Changed) != 0 {
		t.Fatalf("segunda remoção = %+v, %v", again, err)
	}
}

// O AGENTS.md com conteúdo do usuário ganha cópia antes da instalação e da
// remoção, como o hooks.json; o que só tinha o bloco do Cockpit, não.
func TestAgentsFileBackup(t *testing.T) {
	i := newInst(t)
	const user = "# Minhas regras\n"
	i.write(t, "AGENTS.md", user)
	rep := i.install(t)
	bak := i.path("AGENTS.md.bak-20261217150000")
	if b, err := os.ReadFile(bak); err != nil || string(b) != user {
		t.Fatalf("backup do AGENTS.md = %q, %v", b, err)
	}
	if !slices.Contains(rep.Messages, "Backup: "+bak) {
		t.Fatalf("mensagens sem o backup do AGENTS.md: %v", rep.Messages)
	}

	// Bloco desatualizado num arquivo que só tem o bloco: sem cópia.
	j := newInst(t)
	j.write(t, "AGENTS.md", markStart+"\nvelho\n"+markEnd+"\n")
	if rep := j.install(t); rep.Backup != "" || j.exists("AGENTS.md.bak-20261217150000") {
		t.Fatalf("backup de arquivo só com o bloco: %+v", rep)
	}

	// Remoção: o AGENTS.md com conteúdo do usuário também ganha cópia.
	i.mu.Lock()
	i.clock = installAt.Add(time.Hour)
	i.mu.Unlock()
	withBlock := i.read(t, "AGENTS.md")
	rem, err := i.a.Uninstall(false)
	if err != nil {
		t.Fatal(err)
	}
	bak = i.path("AGENTS.md.bak-20261217160000")
	if b, err := os.ReadFile(bak); err != nil || string(b) != withBlock {
		t.Fatalf("backup do AGENTS.md na remoção = %q, %v", b, err)
	}
	if !slices.Contains(rem.Messages, "Backup: "+bak) || !strings.HasPrefix(rem.Backup, i.path("hooks.json.bak-")) {
		t.Fatalf("remoção: backup %q, mensagens %v", rem.Backup, rem.Messages)
	}
}
