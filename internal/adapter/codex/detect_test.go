package codex

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

func checkOf(t *testing.T, cs []adapter.Check, key string) adapter.Check {
	t.Helper()
	for _, c := range cs {
		if c.Key == key {
			return c
		}
	}
	t.Fatalf("sem o item %q em %+v", key, cs)
	return adapter.Check{}
}

func keysOf(cs []adapter.Check) string {
	var ks []string
	for _, c := range cs {
		ks = append(ks, c.Key)
	}
	return strings.Join(ks, ",")
}

// installedAt instala e fixa o mtime do hooks.json em at.
func (i *inst) installedAt(t *testing.T, at time.Time) {
	t.Helper()
	i.install(t)
	i.touchHooks(t, at)
}

func (i *inst) touchHooks(t *testing.T, at time.Time) {
	t.Helper()
	if err := os.Chtimes(i.path("hooks.json"), at, at); err != nil {
		t.Fatal(err)
	}
}

func (i *inst) setClock(at time.Time) {
	i.mu.Lock()
	i.clock = at
	i.mu.Unlock()
}

func (i *inst) see(evs ...string) {
	for _, ev := range evs {
		i.a.noteHook(ev)
	}
}

func TestChecks(t *testing.T) {
	i := newInst(t)
	t0 := installAt
	i.installedAt(t, t0)
	i.setClock(t0.Add(time.Minute))

	d := i.a.Detect()
	if !d.Found || d.Path != i.codex || d.Version != "codex-cli 0.178.0" {
		t.Fatalf("Detect = %+v", d)
	}
	if got := keysOf(d.Checks); got != "binary,hooks,rules,instructions,login,hooks_trusted" {
		t.Fatalf("itens = %s", got)
	}
	for _, k := range []string{"binary", "hooks", "rules", "instructions", "login"} {
		if c := checkOf(t, d.Checks, k); !c.OK || c.Code != "" {
			t.Fatalf("%s = %+v", k, c)
		}
	}
	// Nenhum gancho recebido: pendente, com a instrução do /hooks.
	tr := checkOf(t, d.Checks, "hooks_trusted")
	if tr.OK || tr.Code != "pending" || !strings.Contains(tr.Detail, "/hooks") || !strings.Contains(tr.Detail, "sessão nova") {
		t.Fatalf("hooks_trusted = %+v", tr)
	}

	// Três dos quatro: continua pendente e diz qual falta.
	i.see("SessionStart", "UserPromptSubmit", "Stop", "PreToolUse")
	tr = checkOf(t, i.a.Health(), "hooks_trusted")
	if tr.OK || !strings.Contains(tr.Detail, "PostModelRequest") || strings.Contains(tr.Detail, "SessionStart") {
		t.Fatalf("hooks_trusted com 3 de 4 = %+v", tr)
	}

	// Os quatro depois do mtime: OK.
	i.see("PostModelRequest")
	if tr = checkOf(t, i.a.Health(), "hooks_trusted"); !tr.OK || tr.Code != "" {
		t.Fatalf("hooks_trusted com os 4 = %+v", tr)
	}

	// hooks.json regravado depois: volta a pendente.
	i.touchHooks(t, t0.Add(2*time.Minute))
	if tr = checkOf(t, i.a.Health(), "hooks_trusted"); tr.OK || !strings.Contains(tr.Detail, "/hooks") {
		t.Fatalf("hooks_trusted depois da regravação = %+v", tr)
	}

	// Regra ausente; bloco ausente.
	if err := os.Remove(i.path("rules/nobreai-cockpit.rules")); err != nil {
		t.Fatal(err)
	}
	i.write(t, "AGENTS.md", "só meu texto\n")
	hs := i.a.Health()
	if c := checkOf(t, hs, "rules"); c.OK || c.Code != "missing" {
		t.Fatalf("rules = %+v", c)
	}
	if c := checkOf(t, hs, "instructions"); c.OK || c.Code != "missing" {
		t.Fatalf("instructions = %+v", c)
	}
}

func TestHealthIsCheap(t *testing.T) {
	i := newInst(t)
	i.install(t)
	hs := i.a.Health()
	if got := keysOf(hs); got != "binary,hooks,rules,instructions,hooks_trusted" {
		t.Fatalf("itens = %s", got)
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if len(i.runs) != 0 {
		t.Fatalf("Health executou o codex: %v", i.runs)
	}
}

func TestChecksFailures(t *testing.T) {
	i := newInst(t)
	// Nada instalado.
	hs := i.a.Health()
	for _, k := range []string{"hooks", "rules", "instructions"} {
		if c := checkOf(t, hs, k); c.OK || c.Code != "missing" {
			t.Fatalf("%s sem instalar = %+v", k, c)
		}
	}
	if c := checkOf(t, hs, "hooks_trusted"); c.OK {
		t.Fatalf("hooks_trusted sem hooks.json = %+v", c)
	}

	i.install(t)
	// Regra e bloco com outro conteúdo: desatualizados.
	i.write(t, "rules/nobreai-cockpit.rules", "prefix_rule(pattern=[\"outro\"], decision=\"allow\")\n")
	i.write(t, "AGENTS.md", markStart+"\nvelho\n"+markEnd+"\n")
	hs = i.a.Health()
	if c := checkOf(t, hs, "rules"); c.OK || c.Code != "outdated" {
		t.Fatalf("rules = %+v", c)
	}
	if c := checkOf(t, hs, "instructions"); c.OK || c.Code != "outdated" {
		t.Fatalf("instructions = %+v", c)
	}

	// O bloco no AGENTS.md não vale quando o override não vazio é o ativo.
	i.install(t)
	i.write(t, "AGENTS.override.md", "minhas\n")
	if c := checkOf(t, i.a.Health(), "instructions"); c.OK || c.Code != "missing" || !strings.Contains(c.Detail, "AGENTS.override.md") {
		t.Fatalf("instructions com override = %+v", c)
	}

	// Ganchos de um nobre que não existe mais.
	dead := filepath.Join(i.base, "sumiu", "nobre")
	root := `{"hooks": {`
	for n, ev := range hookEvents {
		if n > 0 {
			root += ","
		}
		root += `"` + ev + `": [{"hooks": [{"type": "command", "command": "` + dead + ` hook codex ` + ev + `"}]}]`
	}
	i.write(t, "hooks.json", root+"}}")
	if c := checkOf(t, i.a.Health(), "hooks"); c.OK || c.Code != "outdated" || !strings.Contains(c.Detail, dead) {
		t.Fatalf("hooks de outro nobre = %+v", c)
	}
	// Um evento sem o gancho do Cockpit.
	i.install(t)
	i.write(t, "hooks.json", strings.Replace(i.read(t, "hooks.json"), " hook codex Stop", " hook outro Stop", 1))
	if c := checkOf(t, i.a.Health(), "hooks"); c.OK || c.Code != "missing" || !strings.Contains(c.Detail, "Stop") {
		t.Fatalf("hooks sem o Stop = %+v", c)
	}
	i.write(t, "hooks.json", "{quebrado")
	if c := checkOf(t, i.a.Health(), "hooks"); c.OK || c.Code != "unreadable" {
		t.Fatalf("hooks.json inválido = %+v", c)
	}
}

func TestLoginCheck(t *testing.T) {
	i := newInst(t)
	if c := checkOf(t, i.a.Detect().Checks, "login"); !c.OK || !strings.Contains(c.Detail, "Logged in") {
		t.Fatalf("login = %+v", c)
	}
	i.mu.Lock()
	i.login = "Not logged in\n"
	i.mu.Unlock()
	if c := checkOf(t, i.a.Detect().Checks, "login"); c.OK || c.Code == "" || !strings.Contains(c.Detail, "codex login") {
		t.Fatalf("sem login = %+v", c)
	}
	// O comando recebe um prazo.
	var deadline bool
	i.a.run = func(ctx context.Context, bin string, args ...string) ([]byte, error) {
		_, deadline = ctx.Deadline()
		return []byte("Logged in using an API key\n"), nil
	}
	if c := checkOf(t, i.a.Detect().Checks, "login"); !c.OK || !deadline {
		t.Fatalf("login com prazo = %+v (prazo %v)", c, deadline)
	}
	// Sem codex: nada é executado.
	if err := os.Remove(i.codex); err != nil {
		t.Fatal(err)
	}
	i.a.run = func(context.Context, string, ...string) ([]byte, error) {
		t.Fatal("executou sem codex")
		return nil, nil
	}
	d := i.a.Detect()
	if d.Found || checkOf(t, d.Checks, "login").OK || checkOf(t, d.Checks, "binary").Code != "not_found" {
		t.Fatalf("sem codex = %+v", d)
	}
}

// Os horários dos ganchos vão para o KV (no máximo uma escrita por evento por
// minuto) e voltam num adaptador novo sobre o mesmo banco.
func TestHooksSeenPersisted(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "cockpit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	var mu sync.Mutex
	clock := installAt
	now := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return clock
	}
	set := func(at time.Time) {
		mu.Lock()
		clock = at
		mu.Unlock()
	}
	a := New(st, adapter.Deps{Now: now})
	t.Cleanup(a.Wait)
	kv := func() map[string]time.Time {
		t.Helper()
		var m map[string]time.Time
		if _, err := st.GetKV(hooksSeenKey, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	a.noteHook("Stop")
	if got := kv()["Stop"]; !got.Equal(installAt) {
		t.Fatalf("KV Stop = %v", got)
	}
	// 30 s depois: só a memória muda.
	set(installAt.Add(30 * time.Second))
	a.noteHook("Stop")
	if got := kv()["Stop"]; !got.Equal(installAt) {
		t.Fatalf("KV regravado antes de um minuto: %v", got)
	}
	if got := a.hooksSeen()["Stop"]; !got.Equal(installAt.Add(30 * time.Second)) {
		t.Fatalf("memória Stop = %v", got)
	}
	// Outro evento grava na hora (e leva o Stop da memória junto).
	a.noteHook("SessionStart")
	if m := kv(); !m["SessionStart"].Equal(installAt.Add(30*time.Second)) || !m["Stop"].Equal(installAt.Add(30*time.Second)) {
		t.Fatalf("KV = %v", m)
	}
	set(installAt.Add(2 * time.Minute))
	a.noteHook("Stop")
	if got := kv()["Stop"]; !got.Equal(installAt.Add(2 * time.Minute)) {
		t.Fatalf("KV Stop depois de um minuto = %v", got)
	}
	// Evento desconhecido não entra.
	a.noteHook("Inventado")
	if _, ok := kv()["Inventado"]; ok {
		t.Fatal("evento desconhecido gravado")
	}

	b := New(st, adapter.Deps{Now: now})
	t.Cleanup(b.Wait)
	if got := b.hooksSeen(); !got["Stop"].Equal(installAt.Add(2*time.Minute)) || !got["SessionStart"].Equal(installAt.Add(30*time.Second)) {
		t.Fatalf("adaptador novo leu %v", got)
	}
}

// HandleHook registra a chegada do gancho antes de tratá-lo.
func TestHandleHookNotesEvent(t *testing.T) {
	o := newObs(t)
	if _, err := o.a.HandleHook(context.Background(), adapter.HookCall{Event: "Stop", Payload: readFixture(t, "Stop")}); err != nil {
		t.Fatal(err)
	}
	if got := o.a.hooksSeen()["Stop"]; !got.Equal(usageAt) {
		t.Fatalf("Stop visto em %v", got)
	}
	var m map[string]time.Time
	if ok, err := o.st.GetKV(hooksSeenKey, &m); err != nil || !ok || !m["Stop"].Equal(usageAt) {
		t.Fatalf("KV = %v (ok %v, %v)", m, ok, err)
	}
	// Sem banco (o `nobre`): só a memória, sem pânico.
	i := newInst(t)
	i.see("Stop")
	if got := i.a.hooksSeen()["Stop"]; !got.Equal(installAt) {
		t.Fatalf("sem banco: %v", got)
	}
}

// Sem o nome do evento no `nobre hook`, vale o hook_event_name do payload.
func TestHandleHookEventFromPayload(t *testing.T) {
	o := newObs(t)
	if _, err := o.a.HandleHook(context.Background(), adapter.HookCall{Payload: readFixture(t, "UserPromptSubmit")}); err != nil {
		t.Fatal(err)
	}
	if got := o.a.hooksSeen()["UserPromptSubmit"]; !got.Equal(usageAt) {
		t.Fatalf("UserPromptSubmit visto em %v", got)
	}
}
