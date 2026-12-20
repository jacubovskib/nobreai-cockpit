package api

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/coder/websocket"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/pty"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

const (
	msgNoTerminals     = "terminais indisponíveis"
	msgTerminalMissing = "terminal não encontrado"
	msgTitleInvalid    = "título inválido (até 80 caracteres, sem quebra de linha)"
	maxTitleRunes      = 80
	wsWriteTimeout     = 10 * time.Second
	wsReadLimit        = 1 << 20
	maxTermDim         = 1000
	maxEnvValue        = 32 << 10
	termOriginPlatform = "plataforma"
	termOriginRun      = "nobre run"
)

var resumeKeyRe = regexp.MustCompile(`^NAC-[0-9]+$`)

func (s *server) terminalRoutes(mux *http.ServeMux) {
	guard := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if s.deps.Terminals == nil {
				writeError(w, http.StatusServiceUnavailable, msgNoTerminals)
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("GET /api/terminals", guard(s.listTerminals))
	mux.HandleFunc("POST /api/terminals", guard(s.createTerminal))
	mux.HandleFunc("DELETE /api/terminals/{id}", guard(s.deleteTerminal))
	mux.HandleFunc("GET /api/terminals/{id}/ws", guard(s.terminalWS))
	mux.HandleFunc("POST /api/terminals/{id}/input", guard(s.terminalInput))
	mux.HandleFunc("GET /api/terminals/{id}/messages", guard(s.terminalMessages))
	mux.HandleFunc("GET /api/terminals/{id}/messages/stream", guard(s.terminalMessagesStream))
	mux.HandleFunc("POST /api/terminals/{id}/key", guard(s.terminalKey))
	mux.HandleFunc("POST /api/terminals/{id}/attachments", guard(s.terminalAttach))
	mux.HandleFunc("GET /api/terminals/{id}/files", guard(s.terminalFiles))
}

func (s *server) listTerminals(w http.ResponseWriter, r *http.Request) {
	list := s.deps.Terminals.List()
	var open map[string]bool
	if s.deps.Activity != nil {
		var err error
		if open, err = s.st.OpenQuestionCardKeys(); err != nil {
			log.Printf("terminais: perguntas abertas: %v", err)
		}
	}
	applyActivity(list, s.deps.Activity, open)
	writeJSON(w, http.StatusOK, nonNil(list))
}

// ActivityReader é o estado dos agentes que a API lê e esquece (o
// activity.Tracker).
type ActivityReader interface {
	Get(pid int) (state string, at time.Time, ok bool)
	Forget(pid int)
}

// applyActivity preenche Activity e ActivityAt dos terminais vivos de list.
// O estado do hook vale só quando o PID identifica um terminal vivo (PID 0 ou
// repetido é ambíguo: sem estado, nunca o do terminal errado). A pergunta
// aberta no card do terminal (open) vira aguardando, mas não esconde um
// agente implementando.
func applyActivity(list []pty.Info, rd ActivityReader, open map[string]bool) {
	pids := map[int]int{}
	for _, i := range list {
		if i.EndedAt == nil {
			pids[i.PID]++
		}
	}
	for n := range list {
		i := &list[n]
		if i.EndedAt != nil {
			continue
		}
		var hook string
		var at time.Time
		if rd != nil && i.PID > 0 && pids[i.PID] == 1 {
			hook, at, _ = rd.Get(i.PID)
		}
		switch {
		case hook == domain.ActivityWaiting, hook == domain.ActivityWorking:
			i.Activity = hook
		case i.CardKey != "" && open[i.CardKey]:
			i.Activity = domain.ActivityWaiting
		default:
			i.Activity = hook
		}
		if i.Activity != "" && hook != "" {
			a := at
			i.ActivityAt = &a
		}
	}
}

// createTerminal: POST /api/terminals inicia o agente num novo PTY.
func (s *server) createTerminal(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Agent   string   `json:"agent"`
		Dir     string   `json:"dir"`
		Args    []string `json:"args"`
		Cols    uint16   `json:"cols"`
		Rows    uint16   `json:"rows"`
		CardKey string   `json:"card_key"`
		Origin  string   `json:"origin"`
		// ResumeKey liga o agente ao card (vira NOBRE_RESUME); `nobre run` o repassa.
		ResumeKey string `json:"resume_key"`
		// ResumeSessionID retoma uma conversa existente do agente (ex.: após reinício do daemon).
		ResumeSessionID string `json:"resume_session_id"`
		// Title é o título dado pelo usuário; vazio mantém o automático.
		Title string `json:"title"`
		// Model e Effort são opcionais ("cheapest" escolhe o mais barato do agente).
		Model  string `json:"model"`
		Effort string `json:"effort"`
		// Env é a lista permitida de variáveis do CLI (pty.AllowedEnv).
		Env map[string]string `json:"env"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Agent == "" {
		if all := s.deps.Agents.All(); len(all) > 0 {
			in.Agent = all[0].Name()
		}
	}
	ad, ok := s.deps.Agents.Get(in.Agent)
	if !ok {
		writeError(w, http.StatusBadRequest, msgAgentUnavailable)
		return
	}
	switch in.Origin {
	case "":
		in.Origin = termOriginPlatform
	case termOriginPlatform, termOriginRun:
	default:
		writeError(w, http.StatusBadRequest, "origem inválida")
		return
	}
	if !filepath.IsAbs(in.Dir) {
		writeError(w, http.StatusBadRequest, "dir precisa ser um caminho absoluto")
		return
	}
	if fi, err := os.Stat(in.Dir); err != nil || !fi.IsDir() {
		writeError(w, http.StatusBadRequest, "dir não existe: "+in.Dir)
		return
	}
	if in.ResumeKey != "" && !resumeKeyRe.MatchString(in.ResumeKey) {
		writeError(w, http.StatusBadRequest, "resume_key inválida (use NAC-<número>)")
		return
	}
	if in.ResumeSessionID != "" && (len(in.ResumeSessionID) > 256 || strings.IndexFunc(in.ResumeSessionID, unicode.IsControl) >= 0) {
		writeError(w, http.StatusBadRequest, "resume_session_id inválido")
		return
	}
	title, ok := cleanTitle(in.Title)
	if !ok {
		writeError(w, http.StatusBadRequest, msgTitleInvalid)
		return
	}
	model, effort, err := validateModelEffort(in.Model, in.Effort)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	for k, v := range in.Env {
		if !pty.AllowedEnv(k) || strings.ContainsRune(v, 0) || len(v) > maxEnvValue {
			writeError(w, http.StatusBadRequest, "variável de ambiente não permitida: "+k)
			return
		}
	}
	if in.Cols > maxTermDim || in.Rows > maxTermDim {
		writeError(w, http.StatusBadRequest, "tamanho de terminal inválido")
		return
	}
	// Card arquivado não é retomado; chave que não existe segue sem card.
	if in.ResumeKey != "" {
		c, err := s.st.GetCard(in.ResumeKey)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			writeStoreError(w, err, "")
			return
		}
		if err == nil && c.ArchivedAt != nil {
			writeJSON(w, http.StatusConflict, map[string]string{"error": resumeArchivedMessage(c.Key), "code": domain.CodeCardArchived})
			return
		}
	}
	// Verifica se a empresa do projeto/card permite o provider pedido.
	var targetProj *domain.Project
	for _, k := range []string{in.CardKey, in.ResumeKey} {
		if k == "" {
			continue
		}
		if c, err := s.st.GetCard(k); err == nil {
			if p, err := s.projectByID(c.ProjectID); err == nil && p != nil {
				targetProj = p
				break
			}
		}
	}
	if targetProj == nil {
		if p, err := s.st.ProjectForPath(in.Dir); err == nil {
			targetProj = p
		}
	}
	if reason, err := s.checkProjectProvider(targetProj, in.Agent); err != nil {
		writeStoreError(w, err, "")
		return
	} else if reason != "" {
		writeError(w, http.StatusForbidden, reason)
		return
	}
	path := s.sessionPATH(0)
	bin := ad.Binary()
	if bin == "" {
		writeError(w, http.StatusConflict, noAgentBinMsg(ad))
		return
	}
	env := s.terminalEnv(path)
	for k, v := range in.Env {
		env = setEnv(env, k, v)
	}
	// A conta do projeto vence o CLAUDE_CONFIG_DIR repassado pelo `nobre run`.
	if s.deps.AccountMap != "" {
		env = accounts.Apply(env, s.deps.AccountMap, in.Dir, s.cardProjectPath(in.CardKey, in.ResumeKey))
	}
	if in.ResumeKey != "" {
		env = setEnv(env, "NOBRE_RESUME", in.ResumeKey)
		if in.CardKey == "" { // `nobre run` dentro de um card: o terminal aparece nele
			in.CardKey = in.ResumeKey
		}
	}
	argv := append([]string{bin}, modelEffortArgs(in.Agent, model, effort)...)
	argv = append(argv, in.Args...)
	if in.ResumeSessionID != "" {
		argv = adapter.ResumeCommand(ad, bin, in.ResumeSessionID)
	}
	tm, err := s.startTerminal(pty.StartSpec{
		Argv: argv, Dir: in.Dir, Env: env,
		Cols: in.Cols, Rows: in.Rows, CardKey: in.CardKey, Agent: in.Agent, Origin: in.Origin,
		Title: title,
	})
	switch {
	case errors.Is(err, pty.ErrTooMany):
		writeError(w, http.StatusConflict, err.Error())
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, "não consegui iniciar o terminal: "+err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, tm.Info())
}

// cardProjectPath é a pasta do projeto do card do terminal (card_key, senão
// resume_key), ou "" sem card ou em erro: um worktree fora da pasta do projeto
// segue a conta do projeto.
func (s *server) cardProjectPath(keys ...string) string {
	for _, k := range keys {
		if k == "" {
			continue
		}
		c, err := s.st.GetCard(k)
		if err != nil {
			return ""
		}
		p, err := s.projectByID(c.ProjectID)
		if err != nil || p == nil {
			return ""
		}
		return p.Path
	}
	return ""
}

// startTerminal inicia o terminal no Manager e publica "terminals" ao criar e
// ao encerrar. Quem inicia terminais (API, Continuar em segundo plano) usa-o.
// A conta do terminal sai do ambiente final (accountForEnv); o argv passa por
// ptyArgv (o Codex abre sem tela alternativa).
func (s *server) startTerminal(spec pty.StartSpec) (*pty.Terminal, error) {
	spec.Argv = ptyArgv(spec.Agent, spec.Argv)
	if spec.Account == "" {
		env := spec.Env
		if env == nil { // o Manager usa o ambiente do daemon
			env = os.Environ()
		}
		spec.Account = s.accountForEnv(spec.Agent, env)
	}
	tm, err := s.deps.Terminals.Start(spec)
	if err != nil {
		return nil, err
	}
	s.publish("terminals")
	pid := tm.Info().PID
	go func() {
		<-tm.Done()
		if s.deps.Activity != nil {
			s.deps.Activity.Forget(pid) // o número pode ser reaproveitado
		}
		s.publish("terminals")
	}()
	return tm, nil
}

// terminalEnv é o ambiente do daemon com o PATH de sessão, TERM do xterm e
// cor de 24 bits. NOBRE_RESUME/NOBRE_AGENT_PID herdados do daemon ligariam o
// agente ao card ou processo errado: só valem os da requisição.
func (s *server) terminalEnv(path string) []string {
	env := make([]string, 0, 64)
	for _, kv := range os.Environ() {
		if envIs(kv, "PATH", "TERM", "COLORTERM", "NOBRE_RESUME", "NOBRE_AGENT_PID") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "PATH="+path, "TERM=xterm-256color", "COLORTERM=truecolor")
}

// envIs diz se kv ("NOME=valor") é uma das variáveis names. No Windows o nome
// não diferencia maiúsculas (o PATH costuma vir como "Path").
func envIs(kv string, names ...string) bool {
	k, _, ok := strings.Cut(kv, "=")
	if !ok {
		return false
	}
	for _, n := range names {
		if k == n || (runtime.GOOS == "windows" && strings.EqualFold(k, n)) {
			return true
		}
	}
	return false
}

// setEnv define k=v substituindo ocorrências anteriores (o getenv da libc
// devolve a primeira).
func setEnv(env []string, k, v string) []string {
	out := env[:0]
	for _, kv := range env {
		if !envIs(kv, k) {
			out = append(out, kv)
		}
	}
	return append(out, k+"="+v)
}

// cleanTitle apara o título dado pelo usuário e recusa o que passa de 80
// caracteres ou tem caractere de controle. Vazio é válido (título automático).
func cleanTitle(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > maxTitleRunes || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return "", false
	}
	return s, true
}

// deleteTerminal: DELETE /api/terminals/{id} encerra o agente; com ?remove=1
// também tira o terminal da lista (encerra antes, se estiver vivo).
func (s *server) deleteTerminal(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if r.URL.Query().Get("remove") == "1" {
		if err := s.deps.Terminals.Remove(id); err != nil {
			writeError(w, http.StatusNotFound, msgTerminalMissing)
			return
		}
		s.publish("terminals")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err := s.deps.Terminals.Kill(id); err != nil {
		writeError(w, http.StatusNotFound, msgTerminalMissing)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// terminalInput: POST /api/terminals/{id}/input digita o texto no agente como
// colagem marcada e envia Enter (a entrada por HTTP, além do binário do
// WebSocket). Não usa r.Context(): a sequência não é interrompida no meio se o
// cliente desistir. Nunca redimensiona o PTY.
func (s *server) terminalInput(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text   string `json:"text"`
		Prompt string `json:"prompt"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	text := pty.CleanInput(in.Text)
	if text == "" {
		writeError(w, http.StatusBadRequest, "texto vazio")
		return
	}
	if len(text) > pty.MaxInput {
		writeError(w, http.StatusRequestEntityTooLarge, "texto grande demais")
		return
	}
	tm, ok := s.deps.Terminals.Get(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, msgTerminalMissing)
		return
	}
	switch err := tm.Submit(text); {
	case errors.Is(err, pty.ErrEnded):
		writeError(w, http.StatusConflict, "terminal encerrado")
		return
	case errors.Is(err, os.ErrDeadlineExceeded):
		writeError(w, http.StatusGatewayTimeout, "o agente não leu a entrada")
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, "não consegui enviar a entrada: "+err.Error())
		return
	}
	if in.Prompt != "" {
		if err := s.st.MarkPromptUsed(in.Prompt, s.now()); err == nil {
			s.publish("prompts")
		} else if !errors.Is(err, store.ErrNotFound) {
			log.Printf("terminal %s: contar uso do prompt %q: %v", tm.Info().ID, in.Prompt, err)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// wsOriginOK aceita Origin ausente (cliente CLI) ou http://<host>:<porta> com
// host loopback (localhost ou 127.0.0.0/8, a mesma regra do allowedHost) e a
// porta de escuta.
func wsOriginOK(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	port := ""
	if addr, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok {
		_, port, _ = net.SplitHostPort(addr.String())
	} else {
		_, port, _ = net.SplitHostPort(r.Host)
	}
	u, err := url.Parse(origin)
	if err != nil || port == "" || u.Scheme != "http" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	return loopbackHost(u.Hostname()) && u.Port() == port
}

type wsInfo struct {
	Type string `json:"type"`
	pty.Info
}

// wsExit: Reason é pty.EndAgent, EndKilled ou EndDaemon. Quando Reason é
// EndDaemon, CardKey e SessionID trazem o card e a conversa atuais para o
// `nobre run` reabrir no mesmo contexto assim que o daemon voltar.
type wsExit struct {
	Type      string `json:"type"`
	Code      int    `json:"code"`
	Reason    string `json:"reason"`
	CardKey   string `json:"card_key,omitempty"`
	SessionID string `json:"session_id,omitempty"`
}

// wsCloseSlow é o motivo de fechamento do cliente que não acompanhou a saída.
const wsCloseSlow = "lento"

// terminalWS: GET /api/terminals/{id}/ws. Servidor: binário = saída do
// terminal (primeiro o snapshot), texto JSON info/exit. Cliente: binário =
// entrada, texto JSON {"type":"resize","cols","rows"}. ?readonly=1 ignora
// entrada e resize. Só uma goroutine escreve no socket.
func (s *server) terminalWS(w http.ResponseWriter, r *http.Request) {
	if !wsOriginOK(r) {
		writeError(w, http.StatusForbidden, "origem não permitida")
		return
	}
	tm, ok := s.deps.Terminals.Get(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, msgTerminalMissing)
		return
	}
	readonly := r.URL.Query().Get("readonly") == "1"
	batch := r.URL.Query().Get("batch") == "1"
	isCLI := r.URL.Query().Get("cli") == "1"
	// A checagem de Origin acima é nossa (aceita a ausência, usada pelo CLI);
	// a da biblioteca rejeitaria esse caso.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(wsReadLimit)
	// No desligamento, Close espera este cliente entregar a mensagem de fim.
	release, _ := s.deps.Terminals.Hold()
	defer release()
	if isCLI {
		releaseCLI := tm.AttachCLI()
		defer releaseCLI()
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	snap, out, unsub := tm.Subscribe()
	defer unsub()
	if batch {
		// A grade pede a saída agrupada em janelas. O canal agrupado fecha
		// quando o do terminal fecha (depois de entregar o resto), então a
		// decisão exit/lento abaixo continua a mesma.
		out = batchChunks(ctx, out, wsBatchWindow)
	}

	go func() { // leitor: entrada e resize; só erro do socket derruba a conexão
		defer cancel()
		for {
			typ, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			if readonly {
				continue
			}
			if typ == websocket.MessageBinary {
				// Agente que não lê (prazo) ou PTY com erro: descarta esta
				// entrada e segue; a conexão continua mostrando a saída.
				if err := tm.Write(data); err != nil && !errors.Is(err, pty.ErrEnded) {
					log.Printf("terminal %s: entrada descartada: %v", tm.Info().ID, err)
				}
				continue
			}
			var m struct {
				Type       string `json:"type"`
				Cols, Rows uint16
			}
			if json.Unmarshal(data, &m) == nil && m.Type == "resize" &&
				m.Cols > 0 && m.Rows > 0 && m.Cols <= maxTermDim && m.Rows <= maxTermDim {
				if err := tm.Resize(m.Cols, m.Rows); err != nil && !errors.Is(err, pty.ErrEnded) {
					log.Printf("terminal %s: resize: %v", tm.Info().ID, err)
				}
			}
		}
	}()

	write := func(typ websocket.MessageType, b []byte) bool {
		wctx, wcancel := context.WithTimeout(ctx, wsWriteTimeout)
		defer wcancel()
		return conn.Write(wctx, typ, b) == nil
	}
	info, _ := json.Marshal(wsInfo{Type: "info", Info: tm.Info()})
	if !write(websocket.MessageText, info) {
		return
	}
	// O snapshot vai sempre, mesmo vazio: a interface só libera a entrada
	// depois de escrevê-lo (respostas a consultas do histórico não viram tecla).
	if !write(websocket.MessageBinary, snap) {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case b, open := <-out:
			if !open {
				if in := tm.Info(); in.ExitCode != nil {
					msg := wsExit{Type: "exit", Code: *in.ExitCode, Reason: in.EndReason}
					if in.EndReason == pty.EndDaemon {
						ck, sid := tm.ResumeHint()
						if ck == "" {
							ck = in.CardKey
						}
						msg.CardKey = ck
						msg.SessionID = sid
					}
					exit, _ := json.Marshal(msg)
					if write(websocket.MessageText, exit) {
						conn.Close(websocket.StatusNormalClosure, "")
					}
					return
				}
				conn.Close(websocket.StatusPolicyViolation, wsCloseSlow)
				return
			}
			if !write(websocket.MessageBinary, b) {
				return
			}
		}
	}
}
