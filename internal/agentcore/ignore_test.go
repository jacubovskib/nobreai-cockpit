package agentcore

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
)

// ignoreEnv monta o núcleo com o driver de teste e IgnoreDir numa pasta
// <tmp>/conhecimento de verdade (resolvida, como o nobred a passa). Devolve
// também a pasta-mãe, para os vizinhos e o symlink.
func ignoreEnv(t *testing.T) (*env, *fakeDriver, string, string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(base, "conhecimento")
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	e, d := newFake(t)
	e.c.Deps().IgnoreDir = dir
	return e, d, dir, base
}

// sessionCount conta as sessões gravadas, sem filtro nenhum.
func sessionCount(t *testing.T, e *env) int {
	t.Helper()
	all, err := e.st.RecentSessions(1000)
	if err != nil {
		t.Fatal(err)
	}
	return len(all)
}

// ignoredKinds são os eventos que, vindos da pasta, não podem criar sessão.
var ignoredKinds = []Kind{Started, Prompt, ToolAfter, TurnEnd}

func handleRaw(t *testing.T, e *env, d *fakeDriver, ev Event) adapter.HookReply {
	t.Helper()
	d.next = ev
	r, err := e.c.Handle(context.Background(), adapter.HookCall{AgentPID: 4242})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestIgnoreDirNoSession(t *testing.T) {
	e, d, dir, _ := ignoreEnv(t)
	for _, k := range ignoredKinds {
		if r := e.handle(t, d, Event{Kind: k, Cwd: dir}); r != (adapter.HookReply{}) {
			t.Fatalf("evento %d da pasta respondeu %+v", k, r)
		}
	}
	if n := sessionCount(t, e); n != 0 {
		t.Fatalf("%d sessões criadas por hooks da pasta do conhecimento", n)
	}
	if len(d.replies) != 0 {
		t.Fatalf("o driver formatou %d respostas", len(d.replies))
	}
}

func TestIgnoreDirVariants(t *testing.T) {
	e, d, dir, base := ignoreEnv(t)
	link := filepath.Join(base, "atalho")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	cwds := []string{dir + "/", dir + "/sub", dir + "/sub/..", dir + "/inexistente", link, link + "/sub"}
	for i, cwd := range cwds {
		for _, k := range ignoredKinds {
			// Uma sessão do agente por variante: a trava vale pelo cwd, não
			// pela marca da sessão já ignorada.
			ev := Event{Kind: k, Cwd: cwd, ProviderSessionID: "v" + string(rune('a'+i))}
			if r := e.handle(t, d, ev); r != (adapter.HookReply{}) {
				t.Fatalf("cwd %q, evento %d respondeu %+v", cwd, k, r)
			}
		}
	}
	if n := sessionCount(t, e); n != 0 {
		t.Fatalf("%d sessões criadas por caminhos tortos da pasta", n)
	}
}

func TestIgnoreDirSiblingNotIgnored(t *testing.T) {
	e, d, _, base := ignoreEnv(t)
	sibling := filepath.Join(base, "conhecimento-outro")
	if err := os.Mkdir(sibling, 0o700); err != nil {
		t.Fatal(err)
	}
	e.handle(t, d, Event{Kind: Started, Cwd: sibling})
	if n := sessionCount(t, e); n != 1 {
		t.Fatalf("pasta vizinha: %d sessões, quer 1", n)
	}
}

func TestIgnoreDirSessionSticky(t *testing.T) {
	e, d, dir, base := ignoreEnv(t)
	handleRaw(t, e, d, Event{Kind: Started, Cwd: dir, ProviderSessionID: "s1"})
	// Sem cwd, ou com o cwd fora da pasta, a sessão do agente segue ignorada.
	for _, cwd := range []string{"", base} {
		for _, k := range []Kind{Prompt, ToolAfter, TurnEnd} {
			if r := handleRaw(t, e, d, Event{Kind: k, Cwd: cwd, ProviderSessionID: "s1"}); r != (adapter.HookReply{}) {
				t.Fatalf("cwd %q, evento %d respondeu %+v", cwd, k, r)
			}
		}
	}
	if n := sessionCount(t, e); n != 0 {
		t.Fatalf("%d sessões criadas pela sessão ignorada", n)
	}
	// O fim da sessão também é ignorado e apaga a marca: o mapa não cresce.
	if r := handleRaw(t, e, d, Event{Kind: Ended, ProviderSessionID: "s1"}); r != (adapter.HookReply{}) {
		t.Fatalf("fim da sessão ignorada respondeu %+v", r)
	}
	if _, ok := e.c.ignoredSessions.Load("s1"); ok {
		t.Fatal("a marca da sessão ignorada ficou depois do fim")
	}
	if n := sessionCount(t, e); n != 0 {
		t.Fatalf("%d sessões depois do fim", n)
	}
}

func TestIgnoreDirEmpty(t *testing.T) {
	e, d, dir, _ := ignoreEnv(t)
	e.c.Deps().IgnoreDir = ""
	e.handle(t, d, Event{Kind: Started, Cwd: dir})
	if n := sessionCount(t, e); n != 1 {
		t.Fatalf("sem IgnoreDir: %d sessões, quer 1", n)
	}
}
