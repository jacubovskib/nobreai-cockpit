//go:build unix

package knowledge

import (
	"os"
	"path/filepath"
	"testing"
)

// Cancel com o executor de verdade: a pergunta fica cancelada e o grupo do
// processo morre.
func TestAskCancel(t *testing.T) {
	e := newAskEnv(t)
	e.page("Deploy", "base", nil, "deploy toda sexta")
	pidFile := filepath.Join(t.TempDir(), "pid")
	fake, err := filepath.Abs("testdata/fake-claude.sh")
	if err != nil {
		t.Fatal(err)
	}
	e.a.Run = ExecRunner{}
	e.a.Bins = func() (string, string) { return fake, "" }
	e.a.Env = func() []string {
		return AgentEnv(isolatedEnv(t, "FAKE_CLAUDE_MODE=sleep", "FAKE_CLAUDE_PIDFILE="+pidFile), os.Getenv("PATH"))
	}
	ask, _ := e.start(AskRequest{Question: "deploy"})
	pgid := readPID(t, pidFile)
	if !e.a.Cancel(ask.ID) {
		t.Fatal("Cancel devolveu false")
	}
	got, err := e.st.GetAsk(ask.ID)
	if err != nil || got.Status != "cancelada" || got.Error != "" || got.FinishedAt == nil {
		t.Fatalf("depois do Cancel: %+v (%v)", got, err)
	}
	groupGone(t, pgid)
	if e.a.Cancel(ask.ID) {
		t.Fatal("Cancel de pergunta que já acabou devolveu true")
	}
}

func TestAskOutputCap(t *testing.T) {
	e := newAskEnv(t)
	e.page("Deploy", "base", nil, "deploy toda sexta")
	fake, _ := filepath.Abs("testdata/fake-claude.sh")
	e.a.Run = ExecRunner{}
	e.a.Bins = func() (string, string) { return fake, "" }
	bigEnv := isolatedEnv(t, "FAKE_CLAUDE_MODE=big")
	e.a.Env = func() []string { return AgentEnv(bigEnv, os.Getenv("PATH")) }
	ask, _ := e.start(AskRequest{Question: "deploy"})
	got := e.wait(ask.ID)
	if got.Status != "erro" || got.Error != "resposta fora do formato" {
		t.Fatalf("saída de 2 MB: %+v", got)
	}
}

// O fake-claude.sh de verdade, pelo ExecRunner: o caminho inteiro até pronta.
func TestAskWithFakeClaudeScript(t *testing.T) {
	e := newAskEnv(t)
	bs := e.page("Deploy", "base", nil, "deploy toda sexta")
	fake, _ := filepath.Abs("testdata/fake-claude.sh")
	e.a.Run = ExecRunner{}
	e.a.Bins = func() (string, string) { return fake, "" }
	okEnv := isolatedEnv(t)
	e.a.Env = func() []string { return AgentEnv(okEnv, os.Getenv("PATH")) }
	ask, _ := e.start(AskRequest{Question: "deploy"})
	got := e.wait(ask.ID)
	if got.Status != "pronta" || len(got.Citations) != 1 || got.Citations[0].BlockID != bs[0].ID || got.Cost != "1.234 tokens" {
		t.Fatalf("pergunta: %+v", got)
	}
}
