package knowledge_test

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/confluencetest"
)

// Testes da ida à fonte: o Confluence simulado e o cliente de verdade
// (package knowledge_test, R3), com um executor falso no lugar do agente.

// msgSourceAuth é o aviso no fim da resposta quando o Confluence recusa o
// token na ida à fonte.
const msgSourceAuth = "(O Confluence recusou o token; a resposta usou só a curadoria.)"

var citeFirst = regexp.MustCompile(`(?m)^\[(b\d+)\]`)

// srcRunner é o agente falso: guarda os prompts e responde como o Claude,
// citando o primeiro bloco do prompt.
type srcRunner struct {
	mu      sync.Mutex
	prompts []string
	answer  string // "" = "Resposta [1]."
}

func (r *srcRunner) Run(ctx context.Context, argv []string, dir string, env []string) ([]byte, []byte, int, error) {
	prompt := argv[slices.Index(argv, "-p")+1]
	r.mu.Lock()
	r.prompts = append(r.prompts, prompt)
	answer := r.answer
	r.mu.Unlock()
	if answer == "" {
		answer = "Resposta [1]."
	}
	id := ""
	if m := citeFirst.FindStringSubmatch(prompt); m != nil {
		id = m[1]
	}
	return []byte(`{"is_error":false,"modelUsage":{"m":{"inputTokens":10,"outputTokens":5}},"structured_output":` +
		`{"situacao":"ok","resposta":"` + answer + `","citacoes":[{"n":1,"bloco":"` + id + `"}]}}`), nil, 0, nil
}

func (r *srcRunner) all() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.prompts)
}

// asker monta o Asker sobre a fonte compartilhada do ambiente, com a conexão
// ok (a ida à fonte automática só roda com ela).
func (e *sweepEnv) asker() (*knowledge.Asker, *srcRunner) {
	e.t.Helper()
	kdir, err := knowledge.EnsureDir(knowledge.Dir(filepath.Join(e.t.TempDir(), "cockpit.db")))
	if err != nil {
		e.t.Fatal(err)
	}
	r := &srcRunner{}
	a := &knowledge.Asker{St: e.st, Run: r, Dir: kdir,
		Env:    func() []string { return []string{"PATH=/usr/bin:/bin"} },
		Bins:   func() (string, string) { return "/x/claude", "" },
		Source: e.shared.Get, IfCurrent: e.shared.IfCurrent,
		Now: e.clk.Now, Publish: e.publish, Logf: e.logf}
	e.t.Cleanup(a.Close) // antes do st.Close, registrado antes
	e.setConn("ok")
	return a, r
}

func (e *sweepEnv) setConn(state string) {
	e.t.Helper()
	if err := e.st.PutKnowledgeConnection(domain.KnowledgeConnection{Site: e.f.URL(), Account: "Pessoa", State: state}); err != nil {
		e.t.Fatal(err)
	}
}

// ask faz a pergunta e espera o fim.
func (e *sweepEnv) ask(a *knowledge.Asker, req knowledge.AskRequest) domain.KnowledgeAsk {
	e.t.Helper()
	ask, _, err := a.Start(context.Background(), req)
	if err != nil {
		e.t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		got, err := e.st.GetAsk(ask.ID)
		if err != nil {
			e.t.Fatal(err)
		}
		if got.Status != "buscando" {
			return got
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("a pergunta %d não terminou", ask.ID)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// fakePage põe no simulado uma página com os textos dados.
func (e *sweepEnv) fakePage(id, title, space string, texts ...string) {
	e.f.AddPage(confluencetest.FakePage{ID: id, Title: title, SpaceKey: space, Modified: t0.Add(-time.Hour), ADF: adf(texts...)})
}

func (e *sweepEnv) doc(ext string) domain.KnowledgeDocument {
	e.t.Helper()
	d, ok := e.docs()[ext]
	if !ok {
		e.t.Fatalf("a página %s não está na curadoria", ext)
	}
	return d
}

func (e *sweepEnv) logText() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return strings.Join(e.logs, "\n")
}

func TestGoToSourceWhenFew(t *testing.T) {
	e := newSweepEnv(t)
	a, run := e.asker()
	e.fakePage("50", "Escala", "OPS", "Como o rodizio de plantao funciona por semana.")
	e.fakePage("51", "Outra", "OPS", "Nada a ver com a pergunta.")

	got := e.ask(a, knowledge.AskRequest{Question: "Como funciona o rodizio de plantao?", AllScopes: true})
	if !got.WentToSource || got.Status != "pronta" || got.Error != "" || got.Answer != "Resposta [1]." || len(got.Citations) != 1 {
		t.Fatalf("pergunta = %+v", got)
	}
	d := e.doc("50")
	if d.Status != domain.DocParaRevisar || d.ReviewReason != domain.ReviewForaDaBase || d.Origin != "busca" {
		t.Fatalf("a página de fora = %+v", d)
	}
	if _, ok := e.docs()["51"]; ok {
		t.Fatal("a página que a busca não achou entrou na curadoria")
	}
	prompts := run.all()
	if len(prompts) != 1 || !strings.Contains(prompts[0], "Como o rodizio de plantao funciona por semana.") {
		t.Fatalf("os blocos da página achada não foram ao agente: %q", prompts)
	}
	if cqls := e.f.CQLs(); len(cqls) != 1 || cqls[0] != `text ~ "como funciona plantao rodizio" AND type = page` {
		t.Fatalf("CQLs = %q", cqls)
	}
	// O bloco citado é o da página achada.
	if got.Citations[0].BlockID != got.BlockIDs[0] {
		t.Fatalf("citações = %+v, blocos = %v", got.Citations, got.BlockIDs)
	}
}

// Página de um espaço da base que ainda não estava na curadoria entra
// Verificada, ligada ao item; a de uma label (R16) entra como busca, e a
// próxima varredura a promove. As cobertas são lidas primeiro.
func TestGoToSourceBasePageVerified(t *testing.T) {
	e := newSweepEnv(t)
	a, run := e.asker()
	eng := e.space("ENG")
	e.interest(domain.KnowledgeInterest{Kind: "label", Value: "adr"})
	// Seis de fora antes, na ordem da busca: com o limite de 5, a da base só
	// entra se as cobertas vierem primeiro.
	for _, id := range []string{"70", "71", "72", "73", "74", "75"} {
		e.fakePage(id, "Fora "+id, "OPS", "deploy canario fora")
	}
	e.fakePage("60", "Guia", "ENG", "O deploy canario usa 5% do trafego.")
	e.f.AddPage(confluencetest.FakePage{ID: "61", Title: "ADR 7", SpaceKey: "OPS", Labels: []string{"adr"},
		Modified: t0.Add(-time.Hour), ADF: adf("deploy canario na ADR")})

	got := e.ask(a, knowledge.AskRequest{Question: "deploy canario", AllScopes: true})
	if !got.WentToSource || got.Status != "pronta" {
		t.Fatalf("pergunta = %+v", got)
	}
	if n := e.f.PageReads(); n != 5 {
		t.Fatalf("leituras de página = %d, quero 5", n)
	}
	d := e.doc("60")
	if d.Status != domain.DocVerificado || d.Origin != "base" || d.ReviewReason != "" || !d.Global {
		t.Fatalf("a página da base = %+v", d)
	}
	if n, err := e.st.RemoveInterest(eng.ID, true); err != nil || n != 1 {
		t.Fatalf("a página da base não ficou ligada ao item: %d %v", n, err)
	}
	// Na ordem da busca, a da label vinha depois das seis de fora: com as
	// cobertas na frente só a do espaço, a da label não coube.
	if _, ok := e.docs()["61"]; ok {
		t.Fatal("a página da label entrou antes das de fora")
	}
	if n := len(e.docs()); n != 5 {
		t.Fatalf("documentos = %d, quero 5", n)
	}
	if p := run.all(); len(p) != 1 || !strings.Contains(p[0], "5% do trafego") {
		t.Fatalf("prompt = %q", p)
	}
}

// R16: a página de uma label ou de uma árvore não conta como coberta; entra
// Para revisar (busca), e a varredura seguinte a promove a Verificada.
func TestGoToSourceLabelPageIsSearch(t *testing.T) {
	e := newSweepEnv(t)
	a, _ := e.asker()
	e.interest(domain.KnowledgeInterest{Kind: "label", Value: "adr"})
	e.f.AddPage(confluencetest.FakePage{ID: "61", Title: "ADR 7", SpaceKey: "OPS", Labels: []string{"adr"},
		Modified: t0.Add(-time.Hour), ADF: adf("filas de mensagens na ADR")})

	if got := e.ask(a, knowledge.AskRequest{Question: "filas de mensagens", AllScopes: true}); !got.WentToSource {
		t.Fatalf("pergunta = %+v", got)
	}
	if d := e.doc("61"); d.Origin != "busca" || d.Status != domain.DocParaRevisar {
		t.Fatalf("a página da label = %+v", d)
	}
	e.sweepOnce("")
	if d := e.doc("61"); d.Origin != "base" || d.Status != domain.DocVerificado {
		t.Fatalf("depois da varredura = %+v", d)
	}
}

// A página coberta por um item do projeto Q entra ligada a ele: a pergunta do
// projeto P não a vê, nem depois da ida à fonte.
func TestGoToSourceRespectsScope(t *testing.T) {
	e := newSweepEnv(t)
	a, run := e.asker()
	p, err := e.st.CreateProject("api", "/w/api")
	if err != nil {
		t.Fatal(err)
	}
	q, err := e.st.CreateProject("web", "/w/web")
	if err != nil {
		t.Fatal(err)
	}
	e.interest(domain.KnowledgeInterest{Kind: "espaco", Value: "QQQ", ProjectID: &q.ID})
	e.fakePage("80", "Segredo de Q", "QQQ", "cache distribuido exclusivo de Q")

	got := e.ask(a, knowledge.AskRequest{Question: "cache distribuido", ProjectID: &p.ID})
	if !got.WentToSource || got.Status != "pronta" || got.Answer != "Nenhum bloco da curadoria trata dessa pergunta." {
		t.Fatalf("pergunta = %+v", got)
	}
	if d := e.doc("80"); d.Status != domain.DocVerificado || d.Global || !slices.Equal(d.ProjectIDs, []int64{q.ID}) {
		t.Fatalf("a página de Q = %+v", d)
	}
	if n := len(run.all()); n != 0 {
		t.Fatalf("o agente rodou %d vez(es) com o bloco de outro projeto", n)
	}
}

func TestNoSourceWhenOnlyVerified(t *testing.T) {
	e := newSweepEnv(t)
	a, _ := e.asker()
	e.fakePage("50", "Escala", "OPS", "rodizio de plantao")
	for _, force := range []bool{false, true} {
		got := e.ask(a, knowledge.AskRequest{Question: "rodizio de plantao", AllScopes: true, OnlyVerified: true, ForceSource: force})
		if got.WentToSource || got.Status != "pronta" {
			t.Fatalf("force=%v: pergunta = %+v", force, got)
		}
	}
	if reqs := e.f.Requests(); len(reqs) != 0 {
		t.Fatalf("o Confluence recebeu %q", reqs)
	}
}

// Pergunta só de símbolos não tem o que buscar: nem com ForceSource ela é
// marcada como ida à fonte.
func TestNoSourceWithoutWords(t *testing.T) {
	e := newSweepEnv(t)
	a, _ := e.asker()
	if got := e.ask(a, knowledge.AskRequest{Question: "??? !!!", AllScopes: true, ForceSource: true}); got.WentToSource || got.Status != "pronta" {
		t.Fatalf("pergunta = %+v", got)
	}
	if reqs := e.f.Requests(); len(reqs) != 0 {
		t.Fatalf("o Confluence recebeu %q", reqs)
	}
}

func TestNoSourceWhenSettingOff(t *testing.T) {
	e := newSweepEnv(t)
	a, _ := e.asker()
	e.fakePage("50", "Escala", "OPS", "rodizio de plantao")
	set, err := e.st.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	set.KnowledgeGoToSource = false
	if err := e.st.PutSettings(set); err != nil {
		t.Fatal(err)
	}
	if got := e.ask(a, knowledge.AskRequest{Question: "rodizio de plantao", AllScopes: true}); got.WentToSource {
		t.Fatalf("pergunta = %+v", got)
	}
	if reqs := e.f.Requests(); len(reqs) != 0 {
		t.Fatalf("o Confluence recebeu %q", reqs)
	}
	// "Buscar também no Confluence" é pedido do usuário: vale mesmo com a
	// opção desligada.
	if got := e.ask(a, knowledge.AskRequest{Question: "rodizio de plantao", AllScopes: true, ForceSource: true}); !got.WentToSource {
		t.Fatalf("com ForceSource: %+v", got)
	}
	if _, ok := e.docs()["50"]; !ok {
		t.Fatal("com ForceSource a página não entrou")
	}
}

// Sem a conexão ok, a ida automática não roda; com 3 blocos ou mais na
// curadoria também não. ForceSource vai mesmo com 3 blocos, mas nunca com o
// token recusado.
func TestNoSourceWhenConnOrEnough(t *testing.T) {
	e := newSweepEnv(t)
	a, _ := e.asker()
	e.fakePage("50", "Escala", "OPS", "rodizio de plantao")
	for _, state := range []string{"sem_conexao", "token_recusado", "sem_credencial"} {
		e.setConn(state)
		if got := e.ask(a, knowledge.AskRequest{Question: "rodizio de plantao", AllScopes: true}); got.WentToSource {
			t.Fatalf("conexão %s: %+v", state, got)
		}
	}
	e.setConn("token_recusado")
	if got := e.ask(a, knowledge.AskRequest{Question: "rodizio de plantao", AllScopes: true, ForceSource: true}); got.WentToSource {
		t.Fatalf("ForceSource com o token recusado: %+v", got)
	}
	if reqs := e.f.Requests(); len(reqs) != 0 {
		t.Fatalf("o Confluence recebeu %q", reqs)
	}

	e.setConn("ok")
	e.space("ENG")
	e.fakePage("1", "Guia", "ENG", "rodizio um", "rodizio dois", "rodizio tres")
	e.sweepOnce("")
	before := len(e.f.Requests())
	if got := e.ask(a, knowledge.AskRequest{Question: "rodizio", AllScopes: true}); got.WentToSource {
		t.Fatalf("com 3 blocos: %+v", got)
	}
	if n := len(e.f.Requests()); n != before {
		t.Fatalf("com 3 blocos o Confluence recebeu %q", e.f.Requests()[before:])
	}
	if got := e.ask(a, knowledge.AskRequest{Question: "rodizio", AllScopes: true, ForceSource: true}); !got.WentToSource {
		t.Fatalf("ForceSource com 3 blocos: %+v", got)
	}
}

func TestSourceAuthFallsBack(t *testing.T) {
	e := newSweepEnv(t)
	a, run := e.asker()
	e.space("ENG")
	e.fakePage("1", "Guia", "ENG", "O rodizio de plantao muda toda semana.")
	e.sweepOnce("")
	e.setConn("ok")
	e.f.Auth(sEmail, "outro-token") // o token do login passa a dar 401

	got := e.ask(a, knowledge.AskRequest{Question: "rodizio de plantao", AllScopes: true})
	if got.Status != "pronta" || got.Error != "" || !got.WentToSource || len(got.Citations) != 1 {
		t.Fatalf("pergunta = %+v", got)
	}
	if want := "Resposta [1].\n\n" + msgSourceAuth; got.Answer != want {
		t.Fatalf("resposta = %q, quero %q", got.Answer, want)
	}
	if c := e.conn(); c.State != "token_recusado" {
		t.Fatalf("conexão = %+v", c)
	}
	if p := run.all(); len(p) != 1 || !strings.Contains(p[0], "rodizio de plantao muda") {
		t.Fatalf("a curadoria não foi ao agente: %q", p)
	}
	// Sem bloco nenhum, a resposta fixa também leva o aviso.
	e.setConn("ok")
	got = e.ask(a, knowledge.AskRequest{Question: "assunto inexistente", AllScopes: true})
	if got.Status != "pronta" || got.Error != "" || got.Answer != "Nenhum bloco da curadoria trata dessa pergunta.\n\n"+msgSourceAuth {
		t.Fatalf("sem blocos: %+v", got)
	}
	for _, s := range []string{got.Answer, got.Error, e.logText()} {
		if strings.Contains(s, sToken) || strings.Contains(s, "outro-token") {
			t.Fatalf("o token vazou: %q", s)
		}
	}
}

// Um login feito durante a ida à fonte vale mais: o 401 do token velho não
// grava token_recusado por cima (IfCurrent).
func TestSourceAuthKeepsNewLogin(t *testing.T) {
	e := newSweepEnv(t)
	a, _ := e.asker()
	e.fakePage("50", "Escala", "OPS", "rodizio de plantao")
	e.setOnPage(func(string) {
		// O login novo grava o arquivo no meio da leitura, e a leitura com o
		// token velho dá 401.
		if err := knowledge.SaveCreds(e.credsPath, knowledge.Creds{Site: e.f.URL(), Email: sEmail, Token: newToken,
			AccountName: "Pessoa"}); err != nil {
			t.Error(err)
		}
		e.f.FailNext(401, 0)
	})
	got := e.ask(a, knowledge.AskRequest{Question: "rodizio de plantao", AllScopes: true})
	if got.Status != "pronta" || got.Error != "" || !strings.HasSuffix(got.Answer, msgSourceAuth) {
		t.Fatalf("pergunta = %+v", got)
	}
	if c := e.conn(); c.State != "ok" {
		t.Fatalf("o 401 do token velho gravou por cima do login novo: %+v", c)
	}
}

// A ida à fonte que falha por rede responde com a curadoria, sem erro na
// pergunta e sem mexer na conexão.
func TestSourceOfflineAnswersFromCuradoria(t *testing.T) {
	e := newSweepEnv(t)
	a, run := e.asker()
	e.f.Close()
	got := e.ask(a, knowledge.AskRequest{Question: "rodizio de plantao", AllScopes: true})
	if got.Status != "pronta" || got.Error != "" || !got.WentToSource || got.Answer != "Nenhum bloco da curadoria trata dessa pergunta." {
		t.Fatalf("pergunta = %+v", got)
	}
	if c := e.conn(); c.State != "ok" {
		t.Fatalf("conexão = %+v", c)
	}
	if n := len(run.all()); n != 0 {
		t.Fatal("o agente rodou sem blocos")
	}
}

// Cancelar durante a ida à fonte encerra a pergunta cancelada, sem rodar o
// agente.
func TestSourceCancelSkipsAgent(t *testing.T) {
	e := newSweepEnv(t)
	a, run := e.asker()
	// Um bloco na curadoria: sem a conferência depois da ida à fonte, o
	// agente rodaria com ele.
	e.space("ENG")
	e.fakePage("1", "Guia", "ENG", "rodizio de plantao na base")
	e.sweepOnce("")
	e.setConn("ok")
	e.fakePage("50", "Escala", "OPS", "rodizio de plantao")
	ids := make(chan int64, 1)
	e.mu.Lock()
	e.onPageCtx = func(ctx context.Context, _ string) {
		id := <-ids
		go a.Cancel(id)
		<-ctx.Done()
	}
	e.mu.Unlock()
	ask, _, err := a.Start(context.Background(), knowledge.AskRequest{Question: "rodizio de plantao", AllScopes: true})
	if err != nil {
		t.Fatal(err)
	}
	ids <- ask.ID
	deadline := time.Now().Add(10 * time.Second)
	for {
		got, err := e.st.GetAsk(ask.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != "buscando" {
			if got.Status != "cancelada" || !got.WentToSource || got.Error != "" {
				t.Fatalf("pergunta = %+v", got)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("a pergunta não terminou")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if n := len(run.all()); n != 0 {
		t.Fatalf("o agente rodou %d vez(es) depois do cancelamento", n)
	}
}

// O aviso do token recusado cabe nos 4.000 caracteres: a resposta é cortada
// antes dele.
func TestSourceAuthNoticeFitsLimit(t *testing.T) {
	for _, fill := range []string{"a", "ç", "ã"} {
		t.Run(fill, func(t *testing.T) {
			e := newSweepEnv(t)
			a, run := e.asker()
			run.answer = strings.Repeat(fill, 3996) + " [1]."
			e.space("ENG")
			e.fakePage("1", "Guia", "ENG", "O rodizio de plantao muda toda semana.")
			e.sweepOnce("")
			e.setConn("ok")
			e.f.Auth(sEmail, "outro-token")
			got := e.ask(a, knowledge.AskRequest{Question: "rodizio de plantao", AllScopes: true})
			n := utf8.RuneCountInString(got.Answer)
			if got.Status != "pronta" || n != 4000 || !utf8.ValidString(got.Answer) || !strings.HasSuffix(got.Answer, "\n\n"+msgSourceAuth) ||
				!strings.HasPrefix(got.Answer, strings.Repeat(fill, 100)) {
				t.Fatalf("resposta com %d caracteres: %+v", n, got.Status)
			}
		})
	}
}

// Página recusada que a busca da ida à fonte devolve não é lida de novo e
// continua recusada.
func TestSourceSkipsRefusedPage(t *testing.T) {
	e := newSweepEnv(t)
	a, _ := e.asker()
	e.fakePage("50", "Escala", "OPS", "rodizio de plantao")
	e.ask(a, knowledge.AskRequest{Question: "rodizio de plantao", AllScopes: true})
	d := e.doc("50")
	if err := e.st.ReviewDocument(d.ID, "recusar", nil, t0); err != nil {
		t.Fatal(err)
	}
	reads := e.f.PageReads()
	if got := e.ask(a, knowledge.AskRequest{Question: "rodizio de plantao", AllScopes: true}); !got.WentToSource || got.Status != "pronta" {
		t.Fatalf("pergunta = %+v", got)
	}
	if n := e.f.PageReads(); n != reads {
		t.Fatalf("a recusada foi lida de novo: %d leituras, antes %d", n, reads)
	}
	if got, _, _, err := e.st.GetDocument(d.ID); err != nil || got.Status != domain.DocRecusado {
		t.Fatalf("a recusada = %+v, %v", got, err)
	}
}

// Um 429 durante a ida à fonte encerra a leitura: a pergunta responde com a
// curadoria, sem erro, e a conexão fica como estava.
func TestSourceRateLimitStops(t *testing.T) {
	e := newSweepEnv(t)
	a, _ := e.asker()
	for _, id := range []string{"50", "51", "52"} {
		e.fakePage(id, "Escala "+id, "OPS", "rodizio de plantao")
	}
	var once sync.Once
	e.setOnPage(func(string) { once.Do(func() { e.f.FailNext(429, 30*time.Second) }) })
	got := e.ask(a, knowledge.AskRequest{Question: "rodizio de plantao", AllScopes: true})
	if got.Status != "pronta" || got.Error != "" || !got.WentToSource {
		t.Fatalf("pergunta = %+v", got)
	}
	pageGets := 0
	for _, r := range e.f.Requests() {
		if strings.HasPrefix(r, "GET /wiki/api/v2/pages/") {
			pageGets++
		}
	}
	if pageGets != 1 {
		t.Fatalf("leituras de página depois do 429: %d, quero só a que falhou", pageGets)
	}
	if c := e.conn(); c.State != "ok" {
		t.Fatalf("conexão = %+v", c)
	}
	if n := len(e.docs()); n != 0 {
		t.Fatalf("documentos = %d", n)
	}
}

// Pergunta só de palavras vazias ("de a o") não vai à fonte, nem com
// ForceSource: buscaria o site inteiro por elas.
func TestNoSourceOnlyStopwords(t *testing.T) {
	e := newSweepEnv(t)
	a, _ := e.asker()
	e.fakePage("50", "De a o", "OPS", "de a o")
	if got := e.ask(a, knowledge.AskRequest{Question: "de a o", AllScopes: true, ForceSource: true}); got.WentToSource || got.Status != "pronta" {
		t.Fatalf("pergunta = %+v", got)
	}
	if reqs := e.f.Requests(); len(reqs) != 0 {
		t.Fatalf("o Confluence recebeu %q", reqs)
	}
}

// Apagar a curadoria durante a ida à fonte: a página lida antes some com o
// resto, a leitura em curso para e nada mais é lido nem gravado. A pergunta
// segue só com a curadoria (vazia).
func TestWipeDuringSourceTripLeavesNoSearchPages(t *testing.T) {
	e := newSweepEnv(t)
	a, _ := e.asker()
	svc := &knowledge.Service{St: e.st, Shared: e.shared, Sweeper: e.sw, Asker: a, AllowLoopbackHTTP: true, Now: e.clk.Now, Logf: e.logf}
	for _, id := range []string{"50", "51", "52"} {
		e.fakePage(id, "Escala "+id, "OPS", "rodizio de plantao "+id)
	}
	var reads, afterWipe int
	wiped := false
	e.mu.Lock()
	e.onPage = func(string) {
		reads++
		if wiped {
			afterWipe++
		}
		if reads == 2 && !wiped {
			wiped = true
			if err := svc.Wipe(); err != nil {
				t.Errorf("Wipe: %v", err)
			}
		}
	}
	e.mu.Unlock()
	if _, _, err := a.Start(context.Background(), knowledge.AskRequest{Question: "rodizio de plantao", AllScopes: true}); err != nil {
		t.Fatal(err)
	}
	// O Apagar leva a linha da pergunta junto: o fim dela é visto quando uma
	// pergunta nova (só Verificados, sem ida à fonte) consegue começar.
	deadline := time.Now().Add(10 * time.Second)
	for {
		_, _, err := a.Start(context.Background(), knowledge.AskRequest{Question: "outra pergunta", AllScopes: true, OnlyVerified: true})
		if err == nil {
			break
		}
		if !errors.Is(err, knowledge.ErrAskRunning) || time.Now().After(deadline) {
			t.Fatalf("esperando o fim da pergunta: %v", err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	a.Close()
	e.mu.Lock()
	defer e.mu.Unlock()
	if reads < 2 {
		t.Fatalf("leituras = %d, quer a ida à fonte com pelo menos 2", reads)
	}
	if docs := e.docs(); len(docs) != 0 {
		t.Fatalf("a curadoria apagada tem %d página(s) da busca: %v", len(docs), docs)
	}
	if afterWipe != 0 {
		t.Errorf("%d leitura(s) no Confluence depois do Apagar a curadoria", afterWipe)
	}
	for _, l := range e.logs {
		if strings.Contains(l, "gravando a página") {
			t.Errorf("a ida à fonte tentou gravar depois do Apagar: %s", l)
		}
	}
}

// Apagar a curadoria entre o começo da pergunta e a ida à fonte (aqui, na
// conferência do login que decide se ela vai): a ida à fonte não lê nem grava
// nada, porque vale o número de Halts do começo da pergunta.
func TestWipeBeforeSourceTripLeavesNoSearchPages(t *testing.T) {
	e := newSweepEnv(t)
	a, _ := e.asker()
	svc := &knowledge.Service{St: e.st, Shared: e.shared, Sweeper: e.sw, Asker: a, AllowLoopbackHTTP: true, Now: e.clk.Now, Logf: e.logf}
	e.fakePage("50", "Escala", "OPS", "rodizio de plantao")
	var once sync.Once
	a.Source = func() (knowledge.Source, knowledge.Creds, error) {
		once.Do(func() {
			if err := svc.Wipe(); err != nil {
				t.Errorf("Wipe: %v", err)
			}
		})
		return e.shared.Get()
	}
	reads := 0
	e.mu.Lock()
	e.onPage = func(string) { reads++ }
	e.mu.Unlock()
	if _, _, err := a.Start(context.Background(), knowledge.AskRequest{Question: "rodizio de plantao", AllScopes: true}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		_, _, err := a.Start(context.Background(), knowledge.AskRequest{Question: "outra pergunta", AllScopes: true, OnlyVerified: true})
		if err == nil {
			break
		}
		if !errors.Is(err, knowledge.ErrAskRunning) || time.Now().After(deadline) {
			t.Fatalf("esperando o fim da pergunta: %v", err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	a.Close()
	e.mu.Lock()
	defer e.mu.Unlock()
	if reads != 0 {
		t.Errorf("%d leitura(s) no Confluence depois do Apagar a curadoria", reads)
	}
	if docs := e.docs(); len(docs) != 0 {
		t.Errorf("a curadoria apagada tem %d página(s): %v", len(docs), docs)
	}
}
