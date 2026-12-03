package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/blocks"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

func TestChooseAgent(t *testing.T) {
	setKiroAsks(t, false)
	cases := []struct {
		setting, claude, kiro string
		name, bin             string
	}{
		{"auto", "/c", "/k", "claude", "/c"},
		{"auto", "/c", "", "claude", "/c"},
		{"auto", "", "/k", "", ""},
		{"kiro", "/c", "/k", "", ""},
		{"claude", "/c", "/k", "claude", "/c"},
		{"claude", "", "/k", "", ""},
		{"auto", "", "", "", ""},
	}
	for _, c := range cases {
		name, bin, err := ChooseAgent(c.setting, c.claude, c.kiro)
		if name != c.name || bin != c.bin || (c.name == "") != errors.Is(err, ErrNoAgent) {
			t.Fatalf("ChooseAgent(%q, %q, %q) = %q, %q, %v", c.setting, c.claude, c.kiro, name, bin, err)
		}
	}
	setKiroAsks(t, true)
	for _, c := range []struct{ setting, claude, kiro, name string }{
		{"auto", "", "/k", "kiro"},
		{"auto", "/c", "/k", "claude"},
		{"kiro", "/c", "/k", "kiro"},
		{"kiro", "/c", "", ""},
	} {
		if name, _, _ := ChooseAgent(c.setting, c.claude, c.kiro); name != c.name {
			t.Fatalf("KiroAsks: ChooseAgent(%q, %q, %q) = %q", c.setting, c.claude, c.kiro, name)
		}
	}
	if ErrNoAgent.Error() != "precisa do Claude Code ou do Kiro" {
		t.Fatal(ErrNoAgent)
	}
}

// setKiroAsks troca a variável do pacote e a devolve no fim do teste (os
// testes que a usam não rodam em paralelo).
func setKiroAsks(t *testing.T, v bool) {
	old := KiroAsks
	KiroAsks = v
	t.Cleanup(func() { KiroAsks = old })
}

// --- Ambiente da pergunta ----------------------------------------------------

type runCall struct {
	ctx  context.Context
	argv []string
	dir  string
	env  []string
}

// fakeRunner é o executor falso: guarda as chamadas e responde com reply
// (padrão: o Claude citando o primeiro bloco do prompt). Com hold, espera o
// ctx acabar, como um agente parado.
type fakeRunner struct {
	mu      sync.Mutex
	calls   []runCall
	hold    bool
	started chan struct{}
	reply   func(argv []string) (stdout, stderr []byte, exit int)
}

var firstBlock = regexp.MustCompile(`(?m)^\[(b\d+)\]`)

func (f *fakeRunner) Run(ctx context.Context, argv []string, dir string, env []string) ([]byte, []byte, int, error) {
	f.mu.Lock()
	f.calls = append(f.calls, runCall{ctx, argv, dir, env})
	hold, reply, started := f.hold, f.reply, f.started
	f.mu.Unlock()
	if started != nil {
		started <- struct{}{}
	}
	if hold {
		<-ctx.Done()
		return nil, nil, -1, ctx.Err()
	}
	if reply != nil {
		out, errOut, exit := reply(argv)
		return out, errOut, exit, nil
	}
	id := ""
	if m := firstBlock.FindStringSubmatch(argv[2]); m != nil {
		id = m[1]
	}
	return []byte(`{"is_error":false,"modelUsage":{"m":{"inputTokens":1000,"outputTokens":234}},"structured_output":` +
		`{"situacao":"ok","resposta":"Resposta [1].","citacoes":[{"n":1,"bloco":"` + id + `"}]}}`), nil, 0, nil
}

func (f *fakeRunner) last() runCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) == 0 {
		return runCall{}
	}
	return f.calls[len(f.calls)-1]
}

func (f *fakeRunner) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

type askEnv struct {
	t      *testing.T
	st     *store.Store
	src    int64
	a      *Asker
	run    *fakeRunner
	mu     sync.Mutex
	topics []string
	n      int
}

func newAskEnv(t *testing.T) *askEnv {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "cockpit.db"))
	if err != nil {
		t.Fatal(err)
	}
	src, err := st.EnsureKnowledgeSource("https://exemplo.atlassian.net", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	kdir, err := EnsureDir(Dir(filepath.Join(dir, "cockpit.db")))
	if err != nil {
		t.Fatal(err)
	}
	e := &askEnv{t: t, st: st, src: src, run: &fakeRunner{}}
	e.a = &Asker{
		St: st, Run: e.run, Dir: kdir,
		Env: func() []string {
			return AgentEnv([]string{"HOME=/h", "NOBRE_AGENT_PID=7", "PATH=/velho"}, "/usr/bin:/bin")
		},
		Bins:    func() (string, string) { return "/x/claude", "/x/kiro-cli" },
		Now:     time.Now,
		Publish: func(topic string) { e.mu.Lock(); e.topics = append(e.topics, topic); e.mu.Unlock() },
		Logf:    t.Logf,
	}
	// Close antes do st.Close (Cleanup roda em ordem inversa).
	t.Cleanup(func() { st.Close() })
	t.Cleanup(e.a.Close)
	return e
}

// page grava uma página com um bloco por texto. origin base = Verificada,
// ligada a um item pagina (global com projectID nil); busca = Para revisar.
func (e *askEnv) page(title, origin string, projectID *int64, texts ...string) []domain.KnowledgeBlock {
	e.t.Helper()
	e.n++
	ext := fmt.Sprint(1000 + e.n)
	var interests []int64
	if origin == "base" {
		in, err := e.st.AddInterest(domain.KnowledgeInterest{SourceID: e.src, ProjectID: projectID, Kind: "pagina", Value: ext, Origin: "base"}, time.Now())
		if err != nil {
			e.t.Fatal(err)
		}
		interests = append(interests, in.ID)
	}
	bs := make([]blocks.Block, len(texts))
	for i, s := range texts {
		bs[i] = blocks.Block{SectionPath: blocks.StartSection, Ordinal: i, Text: s, Hash: blocks.Hash(s)}
	}
	id, _, err := e.st.ApplyPage(store.PageInput{SourceID: e.src, ExternalID: ext, Title: title, SpaceKey: "ENG",
		URL: "https://exemplo.atlassian.net/wiki/spaces/ENG/pages/" + ext, Version: 1, ModifiedAt: time.Now(),
		Blocks: bs, InterestIDs: interests, Origin: origin}, time.Now())
	if err != nil {
		e.t.Fatal(err)
	}
	_, cur, _, err := e.st.GetDocument(id)
	if err != nil {
		e.t.Fatal(err)
	}
	return cur
}

// wait espera a pergunta sair de buscando.
func (e *askEnv) wait(id int64) domain.KnowledgeAsk {
	e.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		a, err := e.st.GetAsk(id)
		if err != nil {
			e.t.Fatal(err)
		}
		if a.Status != "buscando" {
			return a
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("a pergunta %d não terminou", id)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (e *askEnv) published() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.topics)
}

func (e *askEnv) start(req AskRequest) (domain.KnowledgeAsk, []domain.KnowledgeBlock) {
	e.t.Helper()
	ask, hits, err := e.a.Start(context.Background(), req)
	if err != nil {
		e.t.Fatal(err)
	}
	return ask, hits
}

func TestAskQuestionLength(t *testing.T) {
	e := newAskEnv(t)
	for _, q := range []string{"", "  ab  ", strings.Repeat("é", 501)} {
		if _, _, err := e.a.Start(context.Background(), AskRequest{Question: q}); !errors.Is(err, store.ErrKnowledge) {
			t.Fatalf("%q: err = %v", q, err)
		}
	}
	e.page("Deploy", "base", nil, "deploy toda sexta")
	ask, _ := e.start(AskRequest{Question: "  " + strings.Repeat("é", 493) + " deploy  "})
	if e.wait(ask.ID).Status != "pronta" {
		t.Fatal("pergunta de 500 caracteres")
	}
}

func TestAskFinishPublishes(t *testing.T) {
	e := newAskEnv(t)
	bs := e.page("Rotina", "base", nil, "abertura da página", "o deploy roda toda sexta", "rodapé")
	ask, hits := e.start(AskRequest{Question: "quando é o deploy?"})
	if ask.Status != "buscando" || ask.Agent != "claude" || ask.Question != "quando é o deploy?" || len(hits) != 1 || hits[0].ID != bs[1].ID {
		t.Fatalf("na hora: %+v, %+v", ask, hits)
	}
	got := e.wait(ask.ID)
	if got.Status != "pronta" || got.Answer != "Resposta [1]." || got.Cost != "1.234 tokens" || got.Error != "" || got.FinishedAt == nil {
		t.Fatalf("no fim: %+v", got)
	}
	if !slices.Equal(got.Citations, []domain.AskCitation{{N: 1, BlockID: bs[1].ID}}) || !slices.Equal(got.BlockIDs, []int64{bs[1].ID}) {
		t.Fatalf("citações %+v, blocos %v", got.Citations, got.BlockIDs)
	}
	if topics := e.published(); len(topics) < 2 || topics[0] != "knowledge" || topics[len(topics)-1] != "knowledge" {
		t.Fatalf("tópicos = %v", topics)
	}
	// O prompt leva o bloco com os vizinhos, e o argv é o do Claude.
	argv := e.run.last().argv
	if argv[0] != "/x/claude" || argv[1] != "-p" || !strings.HasPrefix(argv[2], "Pergunta: quando é o deploy?") {
		t.Fatalf("argv = %q", argv[:3])
	}
	for _, s := range []string{"[b" + fmt.Sprint(bs[1].ID) + "] Rotina › ", "o deploy roda toda sexta", "abertura da página", "rodapé"} {
		if !strings.Contains(argv[2], s) {
			t.Fatalf("prompt sem %q:\n%s", s, argv[2])
		}
	}
	if strings.Contains(argv[2], "[b"+fmt.Sprint(bs[0].ID)+"]") {
		t.Fatal("o vizinho não ganha id que possa ser citado")
	}
}

func TestAskRunsInKnowledgeDir(t *testing.T) {
	e := newAskEnv(t)
	e.page("Deploy", "base", nil, "deploy toda sexta")
	ask, _ := e.start(AskRequest{Question: "deploy"})
	e.wait(ask.ID)
	c := e.run.last()
	if c.dir != e.a.Dir || c.dir == "" {
		t.Fatalf("dir = %q, quero %q", c.dir, e.a.Dir)
	}
	if !slices.Contains(c.env, "PATH=/usr/bin:/bin") || slices.Contains(c.env, "PATH=/velho") {
		t.Fatalf("env = %q", c.env)
	}
	for _, kv := range c.env {
		if strings.HasPrefix(kv, "NOBRE_AGENT_PID=") {
			t.Fatalf("env com %q", kv)
		}
	}
}

func TestAskOneAtATime(t *testing.T) {
	e := newAskEnv(t)
	e.page("Deploy", "base", nil, "deploy toda sexta")
	e.run.hold = true
	e.run.started = make(chan struct{}, 1)
	ask, _ := e.start(AskRequest{Question: "deploy"})
	<-e.run.started
	if _, _, err := e.a.Start(context.Background(), AskRequest{Question: "deploy de novo"}); !errors.Is(err, ErrAskRunning) ||
		err.Error() != "já há uma pergunta em andamento" {
		t.Fatalf("segunda pergunta: %v", err)
	}
	if !e.a.Cancel(ask.ID) {
		t.Fatal("Cancel da pergunta em andamento")
	}
	// Depois do fim, a próxima pergunta roda.
	e.run.mu.Lock()
	e.run.hold, e.run.started = false, nil
	e.run.mu.Unlock()
	next, _ := e.start(AskRequest{Question: "deploy de novo"})
	if e.wait(next.ID).Status != "pronta" {
		t.Fatal("a pergunta seguinte")
	}
}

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

func TestAskTimeout(t *testing.T) {
	e := newAskEnv(t)
	e.page("Deploy", "base", nil, "deploy toda sexta")
	e.run.hold = true
	e.a.limit = 50 * time.Millisecond
	ask, _ := e.start(AskRequest{Question: "deploy"})
	got := e.wait(ask.ID)
	if got.Status != "erro" || got.Error != "demorou mais de 2 minutos" {
		t.Fatalf("tempo esgotado: %+v", got)
	}
	if err := timeoutErr(askSourceTimeout); !errors.Is(err, ErrTimeout) || err.Error() != "demorou mais de 3 minutos" {
		t.Fatalf("com ida à fonte: %v", err)
	}
}

func TestAskCloseStops(t *testing.T) {
	e := newAskEnv(t)
	e.page("Deploy", "base", nil, "deploy toda sexta")
	e.run.hold = true
	e.run.started = make(chan struct{}, 1)
	ask, _ := e.start(AskRequest{Question: "deploy"})
	<-e.run.started
	e.a.Close()
	got, err := e.st.GetAsk(ask.ID)
	if err != nil || got.Status != "erro" || got.Error != stoppedMessage {
		t.Fatalf("depois do Close: %+v (%v)", got, err)
	}
	if _, _, err := e.a.Start(context.Background(), AskRequest{Question: "deploy"}); err == nil {
		t.Fatal("Start depois do Close")
	}
}

// Os erros do Claude e da execução viram a mensagem da pergunta.
func TestAskErrors(t *testing.T) {
	cases := []struct {
		name    string
		out     string
		errOut  string
		exit    int
		wantErr string
		cost    string
	}{
		{"orçamento", string(readFixture(t, "claude_budget.json")), "", 1, "a pergunta passou do limite de custo (Configuração)", "123.000 tokens"},
		{"outro erro", string(readFixture(t, "claude_error.json")), "", 1, "error_during_execution: API Error: 529 overloaded", ""},
		{"sem JSON e stderr", "", "Error: unknown option '--json-schema'\nmais", 1, "Error: unknown option '--json-schema'", ""},
		{"sem JSON", "olá", "", 0, "resposta fora do formato", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newAskEnv(t)
			e.page("Deploy", "base", nil, "deploy toda sexta")
			e.run.reply = func([]string) ([]byte, []byte, int) { return []byte(c.out), []byte(c.errOut), c.exit }
			ask, _ := e.start(AskRequest{Question: "deploy"})
			got := e.wait(ask.ID)
			if got.Status != "erro" || got.Error != c.wantErr || got.Cost != c.cost {
				t.Fatalf("%+v", got)
			}
		})
	}
}

// O token do login nunca vai para o erro gravado nem para o log.
func TestAskErrorScrubsToken(t *testing.T) {
	e := newAskEnv(t)
	e.page("Deploy", "base", nil, "deploy toda sexta")
	const token = "TOKEN-SECRETO-123"
	e.a.Source = func() (Source, Creds, error) {
		return nil, Creds{Site: "https://exemplo.atlassian.net", Email: "pessoa@exemplo.com", Token: token}, nil
	}
	var logs []string
	var mu sync.Mutex
	e.a.Logf = func(f string, args ...any) { mu.Lock(); logs = append(logs, fmt.Sprintf(f, args...)); mu.Unlock() }
	e.run.reply = func([]string) ([]byte, []byte, int) {
		return []byte(`{"is_error":true,"subtype":"error_during_execution","errors":["falhou com ` + token + `"]}`), []byte("stderr " + token), 1
	}
	ask, _ := e.start(AskRequest{Question: "deploy"})
	got := e.wait(ask.ID)
	if got.Status != "erro" || strings.Contains(got.Error, token) || !strings.Contains(got.Error, "***") {
		t.Fatalf("erro gravado: %q", got.Error)
	}
	// Nem o argv nem o ambiente do agente levam o token.
	c := e.run.last()
	if strings.Contains(strings.Join(c.argv, "\n"), token) || strings.Contains(strings.Join(c.env, "\n"), token) {
		t.Fatal("argv ou env com o token")
	}
	// A resposta guardada também passa pela limpeza.
	e.run.reply = func(argv []string) ([]byte, []byte, int) {
		id := firstBlock.FindStringSubmatch(argv[2])[1]
		return []byte(`{"is_error":false,"structured_output":{"situacao":"ok","resposta":"o token é ` + token + ` [1]","citacoes":[{"n":1,"bloco":"` + id + `"}]}}`), nil, 0
	}
	ask, _ = e.start(AskRequest{Question: "deploy"})
	if got := e.wait(ask.ID); got.Status != "pronta" || strings.Contains(got.Answer, token) || got.Answer != "o token é *** [1]" {
		t.Fatalf("resposta gravada: %q", got.Answer)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, l := range logs {
		if strings.Contains(l, token) {
			t.Fatalf("log com o token: %q", l)
		}
	}
}

// A resposta ok sem citação válida não guarda o texto; a sem_resultado guarda.
func TestAskNoCitationAndNoResult(t *testing.T) {
	e := newAskEnv(t)
	e.page("Deploy", "base", nil, "deploy toda sexta")
	e.run.reply = func([]string) ([]byte, []byte, int) {
		return []byte(`{"is_error":false,"structured_output":{"situacao":"ok","resposta":"inventado [1]","citacoes":[{"n":1,"bloco":"b999999"}]}}`), nil, 0
	}
	ask, _ := e.start(AskRequest{Question: "deploy"})
	if got := e.wait(ask.ID); got.Status != "pronta" || got.Answer != "" || len(got.Citations) != 0 {
		t.Fatalf("sem citação: %+v", got)
	}
	e.run.reply = func([]string) ([]byte, []byte, int) {
		return []byte(`{"is_error":false,"structured_output":{"situacao":"sem_resultado","resposta":"Os blocos não falam disso.","citacoes":[]}}`), nil, 0
	}
	ask, _ = e.start(AskRequest{Question: "deploy"})
	if got := e.wait(ask.ID); got.Status != "pronta" || got.Answer != "Os blocos não falam disso." {
		t.Fatalf("sem_resultado: %+v", got)
	}
}

// Sem bloco nenhum, o agente não roda.
func TestAskNoBlocksSkipsAgent(t *testing.T) {
	e := newAskEnv(t)
	e.page("Deploy", "base", nil, "deploy toda sexta")
	ask, hits := e.start(AskRequest{Question: "orçamento anual"})
	got := e.wait(ask.ID)
	if len(hits) != 0 || got.Status != "pronta" || got.Answer != msgNoBlocks || e.run.count() != 0 {
		t.Fatalf("sem blocos: %+v, %d execuções", got, e.run.count())
	}
}

// Só Verificados: o texto Para revisar nunca chega ao agente. Sem a opção,
// chega.
func TestAskOnlyVerifiedNeverSendsReview(t *testing.T) {
	e := newAskEnv(t)
	e.page("Rotina", "base", nil, "deploy verificado sexta")
	e.page("Rotina antiga", "busca", nil, "deploy revisar segunda", "vizinho revisar")
	ask, hits := e.start(AskRequest{Question: "deploy", OnlyVerified: true})
	e.wait(ask.ID)
	if len(hits) != 1 {
		t.Fatalf("blocos achados: %+v", hits)
	}
	if p := strings.Join(e.run.last().argv, "\n"); strings.Contains(p, "revisar") || !strings.Contains(p, "deploy verificado sexta") {
		t.Fatalf("argv com Para revisar:\n%s", p)
	}
	ask, hits = e.start(AskRequest{Question: "deploy"})
	e.wait(ask.ID)
	if p := strings.Join(e.run.last().argv, "\n"); len(hits) != 2 || !strings.Contains(p, "deploy revisar segunda") {
		t.Fatalf("sem a opção, o Para revisar entra: %d blocos", len(hits))
	}
}

// Com o projeto Q, nada do projeto P chega ao agente, nem como vizinho; os
// globais chegam. Sem projeto (a web sem filtro), tudo.
func TestAskProjectScope(t *testing.T) {
	e := newAskEnv(t)
	p, err := e.st.CreateProject("P", "")
	if err != nil {
		t.Fatal(err)
	}
	q, err := e.st.CreateProject("Q", "")
	if err != nil {
		t.Fatal(err)
	}
	e.page("Global", "base", nil, "deploy global")
	e.page("De P", "base", &p.ID, "segredo de P antes", "deploy de P", "segredo de P depois")
	e.page("De Q", "base", &q.ID, "deploy de Q")
	ask, hits := e.start(AskRequest{Question: "deploy", ProjectID: &q.ID})
	e.wait(ask.ID)
	argv := strings.Join(e.run.last().argv, "\n")
	if len(hits) != 2 || strings.Contains(argv, "de P") || !strings.Contains(argv, "deploy de Q") || !strings.Contains(argv, "deploy global") {
		t.Fatalf("escopo Q: %d blocos\n%s", len(hits), argv)
	}
	ask, hits = e.start(AskRequest{Question: "deploy", AllScopes: true})
	e.wait(ask.ID)
	if len(hits) != 3 || !strings.Contains(strings.Join(e.run.last().argv, "\n"), "segredo de P antes") {
		t.Fatalf("sem filtro: %d blocos", len(hits))
	}
	// Sem projeto e sem AllScopes: só os globais (nil nunca é "tudo").
	ask, hits = e.start(AskRequest{Question: "deploy"})
	e.wait(ask.ID)
	argv = strings.Join(e.run.last().argv, "\n")
	if len(hits) != 1 || hits[0].DocTitle != "Global" || strings.Contains(argv, "de P") || strings.Contains(argv, "de Q") {
		t.Fatalf("sem projeto: %d blocos\n%s", len(hits), argv)
	}
	// Com projeto, AllScopes não alarga o escopo.
	ask, hits = e.start(AskRequest{Question: "deploy", ProjectID: &q.ID, AllScopes: true})
	e.wait(ask.ID)
	if len(hits) != 2 {
		t.Fatalf("projeto com AllScopes: %d blocos", len(hits))
	}
}

// O Kiro: argv com o agente sem ferramentas e o stream-json, prompt com as
// regras, o agente gravado na pasta, a resposta da runFinished, os créditos
// e o erro pela primeira linha do stderr.
func TestAskKiro(t *testing.T) {
	e := newAskEnv(t)
	bs := e.page("Deploy", "base", nil, "deploy toda sexta")
	if err := e.st.PutSettings(withAgent(t, e.st, "kiro")); err != nil {
		t.Fatal(err)
	}
	e.run.reply = func(argv []string) ([]byte, []byte, int) {
		id := firstBlock.FindStringSubmatch(argv[len(argv)-1])[1]
		return []byte(kiroStream(id, 0.0358)), nil, 0
	}
	ask, _ := e.start(AskRequest{Question: "deploy"})
	got := e.wait(ask.ID)
	if got.Agent != "kiro" || got.Status != "pronta" || got.Answer != "Sexta [1]." || len(got.Citations) != 1 ||
		got.Citations[0].BlockID != bs[0].ID || got.Cost != "0,04 crédito" {
		t.Fatalf("Kiro: %+v", got)
	}
	argv := e.run.last().argv
	if !slices.Equal(argv[:8], []string{"/x/kiro-cli", "chat", "--v3", "--no-interactive", "--agent", "nobre-pergunta", "--output-format", "stream-json"}) ||
		!strings.HasPrefix(argv[len(argv)-1], "Regras:") {
		t.Fatalf("argv do Kiro = %q", argv[:8])
	}
	agentFile := filepath.Join(e.a.Dir, ".kiro", "agents", "nobre-pergunta.json")
	if b, err := os.ReadFile(agentFile); err != nil || string(b) != kiroAgentJSON {
		t.Fatalf("agente do Kiro = %q, %v", b, err)
	}
	e.run.reply = func([]string) ([]byte, []byte, int) { return nil, []byte("\nerro: sem login no Kiro\ndetalhe"), 2 }
	ask, _ = e.start(AskRequest{Question: "deploy"})
	if got := e.wait(ask.ID); got.Status != "erro" || got.Error != "erro: sem login no Kiro" {
		t.Fatalf("Kiro com saída 2: %+v", got)
	}
	e.run.reply = func([]string) ([]byte, []byte, int) { return nil, nil, 2 }
	ask, _ = e.start(AskRequest{Question: "deploy"})
	if got := e.wait(ask.ID); got.Status != "erro" || got.Error != "o Kiro saiu com o código 2" {
		t.Fatalf("Kiro sem stderr: %+v", got)
	}
	// runFinished sem sucesso: erro com o motivo, e os créditos ficam.
	e.run.reply = func([]string) ([]byte, []byte, int) {
		meta := `{"type":"metadata","data":{"meteringUsage":[{"value":0.012,"unit":"credit"}]}}`
		fin := `{"type":"runFinished","data":{"status":"error","stopReason":"max_tokens","finalText":"","finalTextTruncated":false}}`
		return []byte(meta + "\n" + fin + "\n"), nil, 0
	}
	ask, _ = e.start(AskRequest{Question: "deploy"})
	if got := e.wait(ask.ID); got.Status != "erro" || !strings.Contains(got.Error, "max_tokens") || got.Cost != "0,01 crédito" {
		t.Fatalf("Kiro sem sucesso: %+v", got)
	}
	// A saída em texto (gravações antigas) continua sendo lida, sem créditos.
	e.run.reply = func(argv []string) ([]byte, []byte, int) {
		id := firstBlock.FindStringSubmatch(argv[len(argv)-1])[1]
		return []byte("Resposta:\n```json\n{\"situacao\":\"ok\",\"resposta\":\"Sexta [1].\",\"citacoes\":[{\"n\":1,\"bloco\":\"" + id + "\"}]}\n```\n"), nil, 0
	}
	ask, _ = e.start(AskRequest{Question: "deploy"})
	if got := e.wait(ask.ID); got.Status != "pronta" || got.Answer != "Sexta [1]." || got.Cost != "" {
		t.Fatalf("Kiro em texto: %+v", got)
	}
}

// kiroStream é uma saída stream-json do Kiro que cita o bloco id.
func kiroStream(id string, credits float64) string {
	text := "Sexta.\n```json\n{\"situacao\":\"ok\",\"resposta\":\"Sexta [1].\",\"citacoes\":[{\"n\":1,\"bloco\":\"" + id + "\"}]}\n```"
	meta, _ := json.Marshal(map[string]any{"type": "metadata", "data": map[string]any{
		"meteringUsage": []any{map[string]any{"value": credits, "unit": "credit", "unitPlural": "credits"}}}})
	fin, _ := json.Marshal(map[string]any{"type": "runFinished", "data": map[string]any{
		"status": "success", "stopReason": "end_turn", "finalText": text, "finalTextTruncated": false}})
	return `{"type":"runStarted","data":{"engine":"v3"}}` + "\n" + string(meta) + "\n" + string(fin) + "\n"
}

// O agente do Kiro só é regravado quando o conteúdo difere.
func TestKiroAgentFileIdempotent(t *testing.T) {
	dir := t.TempDir()
	if err := writeKiroAgent(dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, ".kiro", "agents", "nobre-pergunta.json")
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if err := writeKiroAgent(dir); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || !info.ModTime().Equal(old) {
		t.Fatalf("regravou o agente igual: %v %v", info.ModTime(), err)
	}
	// Outro conteúdo (um arquivo velho ou mexido à mão) volta ao nosso.
	if err := os.WriteFile(path, []byte(`{"name":"nobre-pergunta"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeKiroAgent(dir); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != kiroAgentJSON {
		t.Fatalf("agente = %s", b)
	}
	// O conteúdo é, byte a byte, o que o kiro-cli 3.6.2 deixa estável.
	want, err := os.ReadFile("testdata/kiro_agent.json")
	if err != nil {
		t.Fatal(err)
	}
	if kiroAgentJSON != string(want) {
		t.Fatalf("kiroAgentJSON difere de testdata/kiro_agent.json:\n%s", kiroAgentJSON)
	}
	var agent map[string]any
	if err := json.Unmarshal(want, &agent); err != nil {
		t.Fatal(err)
	}
	if len(agent["tools"].([]any)) != 0 || len(agent["allowedTools"].([]any)) != 0 || len(agent["resources"].([]any)) != 0 ||
		len(agent["mcpServers"].(map[string]any)) != 0 || agent["name"] != "nobre-pergunta" {
		t.Fatalf("o agente tem ferramenta, recurso ou MCP: %s", want)
	}
}

// Sem conseguir gravar o agente, a pergunta pelo Kiro falha antes de rodar.
func TestAskKiroAgentFileError(t *testing.T) {
	e := newAskEnv(t)
	e.page("Deploy", "base", nil, "deploy toda sexta")
	if err := e.st.PutSettings(withAgent(t, e.st, "kiro")); err != nil {
		t.Fatal(err)
	}
	// .kiro como arquivo: a pasta dos agentes não pode ser criada.
	if err := os.WriteFile(filepath.Join(e.a.Dir, ".kiro"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	ask, _ := e.start(AskRequest{Question: "deploy"})
	if got := e.wait(ask.ID); got.Status != "erro" || !strings.HasPrefix(got.Error, "não consegui gravar o agente do Kiro") {
		t.Fatalf("pergunta = %+v", got)
	}
	if n := e.run.count(); n != 0 {
		t.Fatalf("o Kiro rodou %d vez(es)", n)
	}
}

// ModelRegistryUnavailableError (visto na Tarefa 15) é passageiro: o Kiro
// roda de novo uma vez, no mesmo prazo.
func TestAskKiroRetriesModelRegistry(t *testing.T) {
	e := newAskEnv(t)
	e.page("Deploy", "base", nil, "deploy toda sexta")
	if err := e.st.PutSettings(withAgent(t, e.st, "kiro")); err != nil {
		t.Fatal(err)
	}
	const transient = "Error: Kiro could not load the available models. Please try again. (code -32000): {\"errorType\":\"ModelRegistryUnavailableError\"}"
	calls := 0
	e.run.reply = func(argv []string) ([]byte, []byte, int) {
		calls++
		if calls == 1 {
			return nil, []byte(transient), 1
		}
		return []byte(kiroStream(firstBlock.FindStringSubmatch(argv[len(argv)-1])[1], 0.05)), nil, 0
	}
	ask, _ := e.start(AskRequest{Question: "deploy"})
	if got := e.wait(ask.ID); got.Status != "pronta" || got.Answer != "Sexta [1]." || e.run.count() != 2 {
		t.Fatalf("pergunta = %+v, chamadas %d", got, e.run.count())
	}
	e.run.mu.Lock()
	first, second := e.run.calls[0], e.run.calls[1]
	e.run.mu.Unlock()
	d1, _ := first.ctx.Deadline()
	d2, _ := second.ctx.Deadline()
	if !d1.Equal(d2) {
		t.Fatalf("a segunda tentativa ganhou outro prazo: %v x %v", d1, d2)
	}
	// Duas vezes seguidas: só uma nova tentativa, e o erro é o do stderr.
	e.run.reply = func([]string) ([]byte, []byte, int) { return nil, []byte(transient), 1 }
	ask, _ = e.start(AskRequest{Question: "deploy"})
	if got := e.wait(ask.ID); got.Status != "erro" || !strings.Contains(got.Error, "could not load the available models") || e.run.count() != 4 {
		t.Fatalf("pergunta = %+v, chamadas %d", got, e.run.count())
	}
	// Outro erro não é repetido.
	e.run.reply = func([]string) ([]byte, []byte, int) { return nil, []byte("erro: sem login"), 1 }
	ask, _ = e.start(AskRequest{Question: "deploy"})
	if got := e.wait(ask.ID); got.Status != "erro" || e.run.count() != 5 {
		t.Fatalf("pergunta = %+v, chamadas %d", got, e.run.count())
	}
}

// Depois da Tarefa 15 (R19), o Kiro responde perguntas.
func TestKiroAsksOn(t *testing.T) {
	if !KiroAsks {
		t.Fatal("KiroAsks devia ser true depois do portão da Tarefa 15")
	}
}

func withAgent(t *testing.T, st *store.Store, agent string) domain.Settings {
	t.Helper()
	set, err := st.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	set.KnowledgeAgent = agent
	return set
}

func TestAskNoAgent(t *testing.T) {
	setKiroAsks(t, false)
	e := newAskEnv(t)
	e.a.Bins = func() (string, string) { return "", "/x/kiro-cli" }
	if _, _, err := e.a.Start(context.Background(), AskRequest{Question: "deploy"}); !errors.Is(err, ErrNoAgent) {
		t.Fatalf("err = %v", err)
	}
	agent, bin, installed := e.a.Agents()
	if agent != "" || bin != "" || !slices.Equal(installed, []string{"kiro"}) {
		t.Fatalf("Agents = %q, %q, %q", agent, bin, installed)
	}
}

func TestServiceStatusAgents(t *testing.T) {
	setKiroAsks(t, false)
	e := newAskEnv(t)
	svc := &Service{St: e.st, Shared: &SharedSource{CredsPath: filepath.Join(t.TempDir(), "confluence.json")}}
	st, err := svc.Status()
	if err != nil || st.Agent != "" || st.Installed == nil || len(st.Installed) != 0 || st.KiroAsks {
		t.Fatalf("sem Asker: %+v (%v)", st, err)
	}
	svc.Asker = e.a
	setKiroAsks(t, true)
	st, err = svc.Status()
	if err != nil || st.Agent != "claude" || st.AgentBin != "/x/claude" || !slices.Equal(st.Installed, []string{"claude", "kiro"}) || !st.KiroAsks {
		t.Fatalf("com Asker: %+v (%v)", st, err)
	}
}

// Sem Env, o agente recebe o ambiente do daemon já filtrado, nunca o cru.
func TestAskEnvDefault(t *testing.T) {
	t.Setenv("NOBRE_AGENT_PID", "9")
	t.Setenv("NOBRE_RESUME", "NAC-1")
	e := newAskEnv(t)
	e.page("Deploy", "base", nil, "deploy toda sexta")
	e.a.Env = nil
	ask, _ := e.start(AskRequest{Question: "deploy"})
	e.wait(ask.ID)
	env := e.run.last().env
	if !slices.Contains(env, "PATH="+os.Getenv("PATH")) {
		t.Fatalf("sem PATH: %q", env)
	}
	for _, kv := range env {
		if strings.HasPrefix(kv, "NOBRE_AGENT_PID=") || strings.HasPrefix(kv, "NOBRE_RESUME=") {
			t.Fatalf("env com %q", kv)
		}
	}
}

// finishStore troca o FinishAsk do store, para os testes do fim da pergunta.
type finishStore struct {
	*store.Store
	finish func(a domain.KnowledgeAsk) error
}

func (f finishStore) FinishAsk(a domain.KnowledgeAsk) error { return f.finish(a) }

func (e *askEnv) logs() (func(string, ...any), func() []string) {
	var mu sync.Mutex
	var out []string
	return func(f string, args ...any) { mu.Lock(); out = append(out, fmt.Sprintf(f, args...)); mu.Unlock() },
		func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(out) }
}

// O FinishAsk que falha uma vez é repetido; se falha de novo, a pergunta
// fecha com erro numa gravação à parte, e a falha vai para o log.
func TestAskFinishFailure(t *testing.T) {
	e := newAskEnv(t)
	e.page("Deploy", "base", nil, "deploy toda sexta")
	fails := 1
	e.a.St = finishStore{e.st, func(a domain.KnowledgeAsk) error {
		if fails > 0 {
			fails--
			return errors.New("database is locked")
		}
		return e.st.FinishAsk(a)
	}}
	ask, _ := e.start(AskRequest{Question: "deploy"})
	if got := e.wait(ask.ID); got.Status != "pronta" {
		t.Fatalf("depois de repetir: %+v", got)
	}
	logf, logs := e.logs()
	e.a.Logf = logf
	e.a.St = finishStore{e.st, func(domain.KnowledgeAsk) error { return errors.New("database is locked") }}
	ask, _ = e.start(AskRequest{Question: "deploy"})
	got := e.wait(ask.ID)
	if got.Status != "erro" || got.Error != msgFinishFailed {
		t.Fatalf("falhou duas vezes: %+v", got)
	}
	if l := strings.Join(logs(), "\n"); !strings.Contains(l, "database is locked") {
		t.Fatalf("log = %q", l)
	}
	// A vaga foi liberada.
	e.a.St = e.st
	ask, _ = e.start(AskRequest{Question: "deploy"})
	if e.wait(ask.ID).Status != "pronta" {
		t.Fatal("a pergunta seguinte")
	}
}

// A pergunta apagada enquanto rodava (ErrNotFound no fim) termina sem erro
// no log e sem ser recriada.
func TestAskDeletedWhileRunning(t *testing.T) {
	e := newAskEnv(t)
	e.page("Deploy", "base", nil, "deploy toda sexta")
	logf, logs := e.logs()
	e.a.Logf = logf
	e.run.hold = true
	e.run.started = make(chan struct{}, 1)
	ask, _ := e.start(AskRequest{Question: "deploy"})
	<-e.run.started
	if err := e.st.DeleteAsk(ask.ID); err != nil {
		t.Fatal(err)
	}
	e.a.Cancel(ask.ID)
	if _, err := e.st.GetAsk(ask.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a pergunta voltou: %v", err)
	}
	if l := logs(); len(l) != 0 {
		t.Fatalf("log = %q", l)
	}
	e.run.mu.Lock()
	e.run.hold, e.run.started = false, nil
	e.run.mu.Unlock()
	next, _ := e.start(AskRequest{Question: "deploy"})
	if e.wait(next.ID).Status != "pronta" {
		t.Fatal("a pergunta seguinte")
	}
}

// O Cancel que chega depois de decidido o fim devolve false, e a pergunta
// fica pronta.
func TestAskCancelAfterDecision(t *testing.T) {
	e := newAskEnv(t)
	e.page("Deploy", "base", nil, "deploy toda sexta")
	var canceled *bool
	e.a.St = finishStore{e.st, func(a domain.KnowledgeAsk) error {
		c := e.a.Cancel(a.ID)
		canceled = &c
		return e.st.FinishAsk(a)
	}}
	ask, _ := e.start(AskRequest{Question: "deploy"})
	got := e.wait(ask.ID)
	if canceled == nil || *canceled || got.Status != "pronta" {
		t.Fatalf("Cancel = %v, pergunta %+v", canceled, got)
	}
}

// O Cancel que chega depois de o agente responder, mas antes do fim
// decidido, vence: a pergunta fica cancelada e o Cancel devolve true.
func TestAskCancelAfterRunBeforeDecision(t *testing.T) {
	e := newAskEnv(t)
	e.page("Deploy", "base", nil, "deploy toda sexta")
	result := make(chan bool, 1)
	var once sync.Once
	// O Source é lido pela limpeza da resposta, depois da execução e antes
	// da decisão: o Cancel entra aí, e o teste só segue quando o ctx da
	// execução acabou (o Cancel já chamou o cancel).
	e.a.Source = func() (Source, Creds, error) {
		once.Do(func() {
			go func() {
				e.a.mu.Lock()
				id := e.a.cur.id
				e.a.mu.Unlock()
				result <- e.a.Cancel(id)
			}()
			<-e.run.last().ctx.Done()
		})
		return nil, Creds{}, ErrNoCreds
	}
	ask, _ := e.start(AskRequest{Question: "deploy"})
	if !<-result {
		t.Fatal("Cancel devolveu false")
	}
	if got := e.wait(ask.ID); got.Status != "cancelada" || got.Answer != "" || len(got.Citations) != 0 || got.Error != "" {
		t.Fatalf("pergunta = %+v", got)
	}
}

// stubSource é uma fonte de mentira com uma página que casa com qualquer
// busca de texto.
type stubSource struct {
	Source
	searches    atomic.Int32
	noPageSpace bool // a leitura da página vem sem a chave do espaço
}

func (s *stubSource) Search(ctx context.Context, cql, cursor string) (SearchPage, error) {
	s.searches.Add(1)
	return SearchPage{Results: []PageRef{{ID: "900", Title: "Achada", SpaceKey: "OPS", Version: 1}}}, nil
}

func (s *stubSource) Page(ctx context.Context, id string) (Page, error) {
	body := `{"version":1,"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"rodizio de plantao achado"}]}]}`
	space := "OPS"
	if s.noPageSpace {
		space = ""
	}
	return Page{PageRef: PageRef{ID: id, Title: "Achada", SpaceKey: space, Version: 1, ModifiedAt: time.Now()},
		URL: "https://exemplo.atlassian.net/wiki/spaces/OPS/pages/" + id, Body: []byte(body)}, nil
}

// Com a ida à fonte, o tempo limite da pergunta é 180 s; sem ela, 120 s.
func TestAskSourceTimeout(t *testing.T) {
	e := newAskEnv(t)
	e.page("Guia", "base", nil, "rodizio de plantao verificado")
	src := &stubSource{}
	e.a.Source = func() (Source, Creds, error) {
		return src, Creds{Site: "https://exemplo.atlassian.net", Email: "pessoa@exemplo.com", Token: "tok-x"}, nil
	}
	if err := e.st.PutKnowledgeConnection(domain.KnowledgeConnection{Site: "https://exemplo.atlassian.net", State: "ok"}); err != nil {
		t.Fatal(err)
	}
	remaining := func(req AskRequest) time.Duration {
		t.Helper()
		ask, _ := e.start(req)
		got := e.wait(ask.ID)
		if got.Status != "pronta" {
			t.Fatalf("pergunta = %+v", got)
		}
		call := e.run.last()
		dl, ok := call.ctx.Deadline()
		if !ok {
			t.Fatal("sem prazo")
		}
		return dl.Sub(got.StartedAt)
	}
	if d := remaining(AskRequest{Question: "rodizio de plantao", AllScopes: true}); d < 170*time.Second || d > 181*time.Second || src.searches.Load() != 1 {
		t.Fatalf("com a ida à fonte: prazo %v, buscas %d", d, src.searches.Load())
	}
	if d := remaining(AskRequest{Question: "rodizio de plantao", AllScopes: true, OnlyVerified: true}); d < 110*time.Second || d > 121*time.Second || src.searches.Load() != 1 {
		t.Fatalf("sem a ida à fonte: prazo %v, buscas %d", d, src.searches.Load())
	}
	if timeoutErr(askSourceTimeout).Error() != "demorou mais de 3 minutos" {
		t.Fatal(timeoutErr(askSourceTimeout))
	}
}

// A Store da pergunta (e de toda a pasta knowledge, que serve agentes) não
// tem como ler blocos sem a regra Verificado (R16).
func TestStoreHasNoUnverifiedReader(t *testing.T) {
	typ := reflect.TypeOf((*Store)(nil)).Elem()
	if _, ok := typ.MethodByName("BlocksByID"); ok {
		t.Fatal("knowledge.Store expõe BlocksByID, que ignora a regra Verificado")
	}
}

// Se a leitura vem sem a chave do espaço, vale a da busca: a mesma que
// decidiu a cobertura vai para o documento.
func TestSourceSpaceKeyFallback(t *testing.T) {
	e := newAskEnv(t)
	src := &stubSource{noPageSpace: true}
	e.a.Source = func() (Source, Creds, error) {
		return src, Creds{Site: "https://exemplo.atlassian.net", Email: "pessoa@exemplo.com", Token: "tok-x"}, nil
	}
	if err := e.st.PutKnowledgeConnection(domain.KnowledgeConnection{Site: "https://exemplo.atlassian.net", State: "ok"}); err != nil {
		t.Fatal(err)
	}
	in, err := e.st.AddInterest(domain.KnowledgeInterest{SourceID: e.src, Kind: "espaco", Value: "OPS"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	ask, _ := e.start(AskRequest{Question: "rodizio de plantao", AllScopes: true})
	e.wait(ask.ID)
	docs, err := e.st.ListDocuments(store.DocFilter{AllScopes: true})
	if err != nil || len(docs) != 1 {
		t.Fatalf("documentos = %+v, %v", docs, err)
	}
	if d := docs[0]; d.SpaceKey != "OPS" || d.Status != domain.DocVerificado || d.Origin != "base" {
		t.Fatalf("documento = %+v (item %d)", d, in.ID)
	}
}

// Cancelar, ou o tempo acabar, entre as duas tentativas do Kiro: a segunda
// não roda.
func TestAskKiroNoRetryAfterStop(t *testing.T) {
	const transient = `Error: {"errorType":"ModelRegistryUnavailableError"}`
	for _, mode := range []string{"cancelada", "tempo"} {
		t.Run(mode, func(t *testing.T) {
			e := newAskEnv(t)
			e.page("Deploy", "base", nil, "deploy toda sexta")
			if err := e.st.PutSettings(withAgent(t, e.st, "kiro")); err != nil {
				t.Fatal(err)
			}
			if mode == "tempo" {
				e.a.limit = 100 * time.Millisecond
			}
			ids := make(chan int64, 1)
			calls := 0
			e.run.reply = func([]string) ([]byte, []byte, int) {
				calls++
				if calls > 1 {
					return nil, []byte(transient), 1 // a segunda tentativa, se rodar, volta na hora
				}
				ctx := e.run.last().ctx
				if mode == "cancelada" {
					go e.a.Cancel(<-ids)
				}
				<-ctx.Done() // o fim chega antes de a primeira tentativa voltar
				return nil, []byte(transient), 1
			}
			ask, _ := e.start(AskRequest{Question: "deploy"})
			ids <- ask.ID
			got := e.wait(ask.ID)
			want := "cancelada"
			if mode == "tempo" {
				want = "erro"
			}
			if got.Status != want || e.run.count() != 1 {
				t.Fatalf("pergunta = %+v, chamadas %d", got, e.run.count())
			}
			if mode == "tempo" && got.Error != "demorou mais de 2 minutos" {
				t.Fatalf("erro = %q", got.Error)
			}
		})
	}
}

// .kiro ou .kiro/agents como symlink: a gravação é recusada, e a pergunta
// falha sem rodar o Kiro nem escrever fora da pasta.
func TestKiroAgentRefusesSymlink(t *testing.T) {
	for _, which := range []string{".kiro", "agents"} {
		t.Run(which, func(t *testing.T) {
			dir, outside := t.TempDir(), t.TempDir()
			link := filepath.Join(dir, ".kiro")
			if which == "agents" {
				if err := os.Mkdir(link, 0o755); err != nil {
					t.Fatal(err)
				}
				link = filepath.Join(link, "agents")
			}
			if err := os.Symlink(outside, link); err != nil {
				t.Fatal(err)
			}
			err := writeKiroAgent(dir)
			if err == nil || !strings.Contains(err.Error(), "não é uma pasta") {
				t.Fatalf("err = %v", err)
			}
			if ents, _ := os.ReadDir(outside); len(ents) != 0 {
				t.Fatalf("gravou fora da pasta: %v", ents)
			}
		})
	}
	e := newAskEnv(t)
	e.page("Deploy", "base", nil, "deploy toda sexta")
	if err := e.st.PutSettings(withAgent(t, e.st, "kiro")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(e.a.Dir, ".kiro")); err != nil {
		t.Fatal(err)
	}
	ask, _ := e.start(AskRequest{Question: "deploy"})
	if got := e.wait(ask.ID); got.Status != "erro" || !strings.HasPrefix(got.Error, "não consegui gravar o agente do Kiro") ||
		!strings.Contains(got.Error, "não é uma pasta") || e.run.count() != 0 {
		t.Fatalf("pergunta = %+v, chamadas %d", got, e.run.count())
	}
}
