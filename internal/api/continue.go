package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/gitinfo"
	"github.com/nobretech/nobreai-cockpit/internal/launch"
	"github.com/nobretech/nobreai-cockpit/internal/pty"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

const (
	msgModeUnavailable  = "modo ainda não disponível no piloto"
	msgAgentUnavailable = "agente indisponível no piloto"
	msgDirtyTree        = "O repositório tem mudanças não salvas; faça commit ou stash antes de continuar."
	// slugNone é o "prompt" que só entrega o pacote de retomada (via
	// NOBRE_RESUME e SessionStart), sem texto renderizado.
	slugNone        = "nenhum"
	msgPromptTooBig = `prompt grande demais para abrir no terminal; use "Nenhum"`
)

// maxArgBytes limita cada argumento do comando final (o prompt viaja nele).
var maxArgBytes = maxArgBytesOn(runtime.GOOS)

func maxArgBytesOn(goos string) int {
	if goos == "windows" {
		return 30000 // a linha de comando inteira do CreateProcess vai até 32767
	}
	return 128 << 10 // MAX_ARG_STRLEN do Linux é 131072
}

// noAgentBinMsg é o erro de CLI do agente ad não encontrado, com o comando
// dele (o primeiro nome de processo; sem nenhum, o nome do agente).
func noAgentBinMsg(ad adapter.Adapter) string {
	cmd := ad.Name()
	if ps := ad.ProcessNames(); len(ps) > 0 && ps[0] != "" {
		cmd = ps[0]
	}
	return "não encontrei o comando " + cmd + "; rode nobre setup de um terminal onde `" + cmd + "` funciona"
}

// continuePrompt monta o texto inicial que o Continuar envia ao agente: o
// prompt escolhido (slug), o padrão de handoff ("") ou nenhum ("nenhum").
// É o mesmo para o envio e para a prévia. Em erro já respondeu.
func (s *server) continuePrompt(w http.ResponseWriter, c domain.Card, slug string) (initial, usedSlug string, ok bool) {
	initial = "Continue o card " + c.Key + "."
	if slug == slugNone {
		return initial, "", true
	}
	var pr domain.Prompt
	var err error
	if slug == "" {
		pr, err = s.st.DefaultHandoffPrompt()
		if errors.Is(err, store.ErrNotFound) {
			pr, err = domain.Prompt{}, nil
		}
	} else {
		pr, err = s.st.GetPrompt(slug)
	}
	if err != nil {
		writeStoreError(w, err, msgPromptNotFound)
		return "", "", false
	}
	if pr.Slug == "" {
		return initial, "", true
	}
	// O pacote de retomada chega pelo SessionStart (NOBRE_RESUME); repeti-lo
	// no prompt só duplicaria o contexto: {{card.pacote}} fica vazio.
	text, ok := s.renderCardBody(w, nil, pr.Body, c.Key, false) // com card: o pedido não conta
	if !ok {
		return "", "", false
	}
	if text = strings.TrimRight(text, " \t\r\n"); text != "" {
		initial = text
	}
	// As mesmas recusas do envio: a prévia não mostra o que não iria.
	if strings.ContainsRune(initial, 0) || len(initial) >= maxArgBytes {
		writeError(w, http.StatusUnprocessableEntity, msgPromptTooBig)
		return "", "", false
	}
	return initial, pr.Slug, true
}

// continuePreview: POST /api/cards/{key}/continue/preview {prompt_slug}
// devolve o texto que o Continuar enviaria, sem abrir nada nem contar uso.
func (s *server) continuePreview(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PromptSlug string `json:"prompt_slug"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	c, err := s.st.GetCard(s.localKey(r.PathValue("key")))
	if err != nil {
		writeStoreError(w, err, msgCardNotFound)
		return
	}
	text, slug, ok := s.continuePrompt(w, c, in.PromptSlug)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"text": text, "prompt_slug": slug})
}

// continueCard: POST /api/cards/{key}/continue {agent, mode, prompt_slug, force}
// abre o agente no diretório do projeto, no branch do card, numa nova janela
// do terminal. Se o branch do card está aberto num worktree ligado, abre lá.
func (s *server) continueCard(w http.ResponseWriter, r *http.Request) {
	var in continueInput
	if !readJSON(w, r, &in) {
		return
	}
	s.continueKey(w, s.localKey(r.PathValue("key")), in)
}

// continueInput é o corpo do Continuar.
type continueInput struct {
	Agent      string `json:"agent"`
	Mode       string `json:"mode"`
	PromptSlug string `json:"prompt_slug"`
	Force      bool   `json:"force"`
	// Title só vale no modo background (título do terminal); vazio = automático.
	Title   string `json:"title"`
	Model   string `json:"model"`
	Effort  string `json:"effort"`
	Account string `json:"-"`
}

// continuePlan é tudo o que o Continuar decide antes de abrir o agente.
type continuePlan struct {
	in           continueInput
	c            domain.Card
	p            *domain.Project
	background   bool
	argv         []string
	dir          string
	inWorktree   bool
	skipCheckout bool
	path         string
	usedSlug     string
}

// continueKey é o núcleo do Continuar: valida, abre o agente do card key e
// responde em w.
func (s *server) continueKey(w http.ResponseWriter, key string, in continueInput) {
	title, ok := cleanTitle(in.Title)
	if !ok {
		writeError(w, http.StatusBadRequest, msgTitleInvalid)
		return
	}
	in.Title = title
	pl, ok := s.prepareContinue(w, key, in, true)
	if !ok {
		return
	}
	s.runContinue(w, pl, "")
}

// continueStart abre o Continuar do card key sem requisição HTTP (troca de
// conta): o mesmo núcleo de continueKey, com a resposta guardada em memória.
// Devolve o terminal aberto (modo background) ou o status e a mensagem de erro.
func (s *server) continueStart(key string, in continueInput) (terminalID string, code int, msg string) {
	var r continueReply
	s.continueKey(&r, key, in)
	return r.result()
}

// continueCheck roda só as validações do Continuar (prepareContinue, sem
// efeito colateral e sem checar sessão viva): status 200 e msg vazia = abriria.
func (s *server) continueCheck(key string, in continueInput) (code int, msg string) {
	var r continueReply
	if _, ok := s.prepareContinue(&r, key, in, false); ok {
		return http.StatusOK, ""
	}
	_, code, msg = r.result()
	return code, msg
}

// continueReply guarda em memória a resposta JSON que o Continuar escreveria,
// para quem o chama sem requisição HTTP. Não é um gravador de testes: só lê o
// status, o terminal_id e o error do corpo.
type continueReply struct {
	hdr  http.Header
	code int
	body bytes.Buffer
}

func (r *continueReply) Header() http.Header {
	if r.hdr == nil {
		r.hdr = http.Header{}
	}
	return r.hdr
}

func (r *continueReply) WriteHeader(code int) {
	if r.code == 0 {
		r.code = code
	}
}

func (r *continueReply) Write(b []byte) (int, error) {
	r.WriteHeader(http.StatusOK)
	return r.body.Write(b)
}

// result traduz a resposta: terminal_id no sucesso; status e mensagem no erro.
func (r *continueReply) result() (terminalID string, code int, msg string) {
	var out struct {
		TerminalID string `json:"terminal_id"`
		Error      string `json:"error"`
	}
	_ = json.Unmarshal(r.body.Bytes(), &out)
	code = r.code
	if code == 0 {
		code = http.StatusOK
	}
	if code >= http.StatusBadRequest {
		if out.Error == "" {
			out.Error = http.StatusText(code)
		}
		return "", code, out.Error
	}
	return out.TerminalID, code, ""
}

// prepareContinue faz as validações do Continuar que não têm efeito colateral
// (agente, modo, terminal, projeto, sessão viva se checkLive, prompt, argv,
// árvore suja e vaga no gerenciador de terminais). Em erro já respondeu e devolve false.
func (s *server) prepareContinue(w http.ResponseWriter, key string, in continueInput, checkLive bool) (continuePlan, bool) {
	var none continuePlan
	// Antes do resto: a recusa que importa é a do arquivamento, não a do
	// terminal ou do CLI.
	if c, err := s.st.GetCard(key); err == nil && c.ArchivedAt != nil {
		writeError(w, http.StatusConflict, resumeArchivedMessage(c.Key))
		return none, false
	}
	if in.Agent == "" {
		if all := s.deps.Agents.All(); len(all) > 0 {
			in.Agent = all[0].Name()
		}
	}
	ad, ok := s.deps.Agents.Get(in.Agent)
	if !ok {
		writeError(w, http.StatusBadRequest, msgAgentUnavailable)
		return none, false
	}
	set, err := s.st.GetSettings()
	if err != nil {
		writeStoreError(w, err, "")
		return none, false
	}
	mode := in.Mode
	if mode == "" || mode == "platform" {
		mode = set.LaunchMode
	}
	background := mode == "background"
	if mode != "terminal" && !background {
		writeError(w, http.StatusBadRequest, msgModeUnavailable)
		return none, false
	}
	if background {
		if s.deps.Terminals == nil {
			writeError(w, http.StatusServiceUnavailable, msgNoTerminals)
			return none, false
		}
	} else {
		if msg := validateLaunch(set.LaunchMode, set.TerminalCmd); msg != "" {
			writeError(w, http.StatusInternalServerError, "configuração do terminal inválida: "+msg)
			return none, false
		}
		if s.deps.Launcher == nil {
			writeError(w, http.StatusServiceUnavailable, "lançador indisponível")
			return none, false
		}
	}
	// PATH do usuário consultado agora: o adaptador procura o CLI nele (com
	// cache curto) e o terminal o recebe.
	path := s.sessionPATH(0)
	// Caminho absoluto: o terminal e o systemd não têm ~/.local/bin no PATH.
	bin := ad.Binary()
	if bin == "" {
		writeError(w, http.StatusConflict, noAgentBinMsg(ad))
		return none, false
	}
	c, err := s.st.GetCard(key)
	if err != nil {
		writeStoreError(w, err, msgCardNotFound)
		return none, false
	}
	p, err := s.projectByID(c.ProjectID)
	if err != nil {
		writeStoreError(w, err, "")
		return none, false
	}
	if p == nil || p.Path == "" {
		writeError(w, http.StatusConflict, "o card não tem um projeto com diretório definido")
		return none, false
	}
	if reason, err := s.checkProjectProvider(p, in.Agent); err != nil {
		writeStoreError(w, err, "")
		return none, false
	} else if reason != "" {
		writeError(w, http.StatusForbidden, reason)
		return none, false
	}
	if checkLive && !in.Force {
		live, err := s.st.HasLiveSession(c.ID)
		if err != nil {
			writeStoreError(w, err, "")
			return none, false
		}
		if live {
			writeJSON(w, http.StatusConflict, map[string]string{
				"error": c.Key + " está com uma sessão viva de " + s.liveAgent(c) + ". Encerre-a ou use forçar.",
				"code":  "live_session",
			})
			return none, false
		}
	}
	initial, usedSlug, ok := s.continuePrompt(w, c, in.PromptSlug)
	if !ok {
		return none, false
	}
	// Branch do card aberto num worktree ligado: o agente abre lá, sem
	// checkout no principal (o git recusaria o branch já aberto).
	// Grupo com pasta: o agente abre na pasta, sem branch, worktree nem checkout
	// (o git nunca roda na pasta de um grupo).
	dir, inWorktree, skipCheckout := p.Path, false, p.IsGroup()
	if !skipCheckout {
		dir, inWorktree = s.cardWorktreeDir(c, p.Path)
	}
	model, effort, err := validateModelEffort(in.Model, in.Effort)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return none, false
	}
	cmd := insertFlagsAfterBin(ad.LaunchCommand(bin, initial), modelEffortArgs(in.Agent, model, effort))
	argv := cmd
	if !background {
		resolve := s.deps.ResolveTerminal
		if resolve == nil {
			resolve = launch.ResolveBinary
		}
		env := map[string]string{"NOBRE_RESUME": c.Key}
		if v, ok := accounts.EnvMap(s.deps.AccountMap, dir, p.Path); ok && v != "" {
			env[accounts.EnvVar] = v
		} else if ok {
			cmd = append(accounts.UnsetPrefix(), cmd...) // conta padrão: o Terminal herda o ambiente
		}
		argv = launch.TerminalArgvWith(resolve, set.TerminalCmd, path, dir, env, cmd)
	}
	for _, a := range argv {
		if len(a) >= maxArgBytes {
			writeError(w, http.StatusUnprocessableEntity, msgPromptTooBig)
			return none, false
		}
	}
	// Árvore suja: a recusa do checkout vale já na validação.
	if g := s.deps.Git; !inWorktree && !skipCheckout && g != nil && c.Branch != "" &&
		g.Branch(p.Path) != c.Branch && !g.Clean(p.Path) {
		writeError(w, http.StatusConflict, msgDirtyTree)
		return none, false
	}
	// Gerenciador cheio: recusa já com o erro do Start, antes do checkout (e,
	// no recomeço, antes de desligar o card). Não fecha a corrida com outro
	// Start, mas tira o caso comum.
	if background && s.deps.Terminals.Full() {
		writeError(w, http.StatusConflict, pty.ErrTooMany.Error())
		return none, false
	}
	return continuePlan{in: in, c: c, p: p, background: background, argv: argv, dir: dir,
		inWorktree: inWorktree, skipCheckout: skipCheckout, path: path, usedSlug: usedSlug}, true
}

// runContinue abre o agente do plano (checkout do branch, terminal) e
// responde em w; erros levam o sufixo errSuffix.
func (s *server) runContinue(w http.ResponseWriter, pl continuePlan, errSuffix string) {
	c, p, in, argv, dir, path := pl.c, pl.p, pl.in, pl.argv, pl.dir, pl.path
	background, usedSlug := pl.background, pl.usedSlug
	fail := func(code int, msg string) { writeError(w, code, msg+errSuffix) }
	if !pl.inWorktree && !pl.skipCheckout {
		if err := s.checkoutCardBranch(c, p.Path); err != nil {
			fail(http.StatusConflict, err.Error())
			return
		}
	}
	terminalID := ""
	if background {
		env := accounts.Apply(setEnv(s.terminalEnv(path), "NOBRE_RESUME", c.Key), s.deps.AccountMap, dir, p.Path)
		if in.Agent == "claude" && in.Account != "" {
			env = s.applyAccountOverride(env, in.Account)
		}
		tm, err := s.startTerminal(pty.StartSpec{
			Argv: argv, Dir: dir, Env: env,
			CardKey: c.Key, Agent: in.Agent, Origin: termOriginPlatform, Title: in.Title,
		})
		switch {
		case errors.Is(err, pty.ErrTooMany):
			fail(http.StatusConflict, err.Error())
			return
		case err != nil:
			fail(http.StatusInternalServerError, "não consegui iniciar o terminal: "+err.Error())
			return
		}
		terminalID = tm.Info().ID
	} else if err := s.deps.Launcher.Start(argv); err != nil {
		fail(http.StatusInternalServerError, "não consegui abrir o terminal: "+err.Error())
		return
	}
	if usedSlug != "" {
		// O terminal já abriu: falha ao registrar o uso só é logada.
		if err := s.st.MarkPromptUsed(usedSlug, s.now()); err != nil {
			log.Printf("continue: registrar uso do prompt %s: %v", usedSlug, err)
		} else {
			s.publish("prompts")
		}
	}
	s.publish("cards")
	resp := map[string]any{"ok": true}
	if terminalID != "" {
		resp["terminal_id"] = terminalID
	}
	writeJSON(w, http.StatusOK, resp)
}

// sessionPATH é o PATH das sessões abertas pelo daemon (terminal ou PTY):
// o do shell de login do usuário (UserPATH, até maxAge), senão o fixo.
func (s *server) sessionPATH(maxAge time.Duration) string {
	if s.deps.UserPATH != nil {
		return s.deps.UserPATH.Get(maxAge)
	}
	if s.deps.SessionPATH != "" {
		return s.deps.SessionPATH
	}
	return os.Getenv("PATH")
}

// cardWorktreeDir devolve onde abrir o agente: o diretório do projeto dentro
// do worktree ligado que tem o branch do card aberto (true), ou projectDir
// (false) quando não há tal worktree ou o git não lê worktrees.
func (s *server) cardWorktreeDir(c domain.Card, projectDir string) (string, bool) {
	wr, ok := s.deps.Git.(gitinfo.WorktreeReader)
	if !ok || c.Branch == "" {
		return projectDir, false
	}
	list, err := wr.Worktrees(projectDir)
	if err != nil || len(list) == 0 {
		return projectDir, false
	}
	// O projeto pode ser um subdiretório do repositório.
	rel, err := filepath.Rel(list[0].Path, projectDir)
	if err != nil || strings.HasPrefix(rel, "..") {
		rel = "."
	}
	for _, wt := range list {
		if !wt.Main && !wt.Prunable && !wt.Bare && wt.Branch == c.Branch {
			return filepath.Join(wt.Path, rel), true
		}
	}
	return projectDir, false
}

// checkoutCardBranch troca o repositório para o branch do card, se for outro
// e a árvore estiver limpa.
func (s *server) checkoutCardBranch(c domain.Card, dir string) error {
	g := s.deps.Git
	if g == nil || c.Branch == "" || g.Branch(dir) == c.Branch {
		return nil
	}
	if !g.Clean(dir) {
		return errors.New(msgDirtyTree)
	}
	if err := g.Checkout(dir, c.Branch); err != nil {
		return errors.New("não consegui trocar para o branch " + c.Branch + ": " + err.Error())
	}
	return nil
}

// liveAgent é o agente da sessão viva dona do card.
func (s *server) liveAgent(c domain.Card) string {
	sessions, err := s.st.SessionsForCard(c.ID)
	if err == nil {
		for _, x := range sessions {
			if owns(x, c.ID) && x.Live() {
				return agentName(x.Agent)
			}
		}
	}
	return "outro agente"
}
