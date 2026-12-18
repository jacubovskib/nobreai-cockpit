package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/agents"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge"
	"github.com/nobretech/nobreai-cockpit/internal/knowledge/blocks"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

// knowledgeTimeout limita cada rota que vai ao Confluence. O cliente é um só
// para o daemon (uma requisição por vez), então a rota pode esperar a vez
// atrás da varredura; o nobre espera 30 s (client.KnowledgeTimeout).
const knowledgeTimeout = 25 * time.Second

const (
	msgKnowledgeOff = "o Second Brain não está disponível neste daemon"
	msgNoLogin      = "sem login no Confluence; rode nobre conhecimento login"
	// knowledgeBlocksMax é quantos blocos a paleta e o editor recebem.
	knowledgeBlocksMax = 20
	// knowledgeSweepsMax é o registro das varreduras (o store guarda 50).
	knowledgeSweepsMax = 50
	// meBlocksMax é quantos blocos o nobre blocos <termos> lista.
	meBlocksMax = 8
	// packTag é a etiqueta do prompt que o "Salvar em Prompts" cria.
	packTag = "Conhecimento"
	// slugTries é quantos sufixos (-2, -3…) o "Salvar em Prompts" tenta.
	slugTries = 1000
	// asksMax é quantas perguntas a lista devolve no máximo (o store guarda 30).
	asksMax = 30
)

// As rotas do Second Brain. Só as que usam o Service (o Confluence, o login
// ou o agendador) respondem 503 sem ele, no modo demo; as que só leem ou
// mudam a curadoria guardada funcionam com o store.
func (s *server) knowledgeRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/knowledge/status", s.knowledgeOn(s.knowledgeStatus))
	mux.HandleFunc("POST /api/knowledge/login", s.knowledgeOn(s.knowledgeLogin))
	mux.HandleFunc("POST /api/knowledge/logout", s.knowledgeOn(s.knowledgeLogout))
	mux.HandleFunc("GET /api/knowledge/interests", s.knowledgeInterests)
	mux.HandleFunc("POST /api/knowledge/interests", s.knowledgeOn(s.knowledgeAddInterest))
	mux.HandleFunc("DELETE /api/knowledge/interests/{id}", s.knowledgeRemoveInterest)
	mux.HandleFunc("GET /api/knowledge/spaces", s.knowledgeOn(s.knowledgeSpaces))
	mux.HandleFunc("GET /api/knowledge/pages", s.knowledgeOn(s.knowledgePages))
	mux.HandleFunc("POST /api/knowledge/sweeps", s.knowledgeOn(s.knowledgeSweep))
	mux.HandleFunc("GET /api/knowledge/sweeps", s.knowledgeSweeps)
	mux.HandleFunc("GET /api/knowledge/documents", s.knowledgeDocuments)
	mux.HandleFunc("POST /api/knowledge/documents", s.knowledgeCreateDocument)
	mux.HandleFunc("GET /api/knowledge/documents/{id}", s.knowledgeDocument)
	mux.HandleFunc("PATCH /api/knowledge/documents/{id}", s.knowledgeUpdateDocument)
	mux.HandleFunc("DELETE /api/knowledge/documents/{id}", s.knowledgeDeleteDocument)
	mux.HandleFunc("POST /api/knowledge/documents/{id}/review", s.knowledgeReview)
	mux.HandleFunc("POST /api/knowledge/documents/{id}/approve", s.knowledgeApproveInbox)
	mux.HandleFunc("POST /api/knowledge/import", s.knowledgeImport)
	mux.HandleFunc("GET /api/knowledge/graph", s.knowledgeGraph)
	mux.HandleFunc("GET /api/knowledge/briefing", s.knowledgeBriefing)
	mux.HandleFunc("POST /api/knowledge/links", s.knowledgeAddLink)
	mux.HandleFunc("DELETE /api/knowledge/links/{id}", s.knowledgeDeleteLink)
	mux.HandleFunc("GET /api/knowledge/repo-folders", s.knowledgeListRepoFolders)
	mux.HandleFunc("POST /api/knowledge/repo-folders", s.knowledgeAddRepoFolder)
	mux.HandleFunc("DELETE /api/knowledge/repo-folders/{id}", s.knowledgeDeleteRepoFolder)
	mux.HandleFunc("POST /api/knowledge/repo-folders/{id}/sync", s.knowledgeSyncRepoFolder)
	mux.HandleFunc("GET /api/knowledge/blocks", s.knowledgeBlocks)
	mux.HandleFunc("PATCH /api/knowledge/blocks/{id}", s.knowledgeArchive)
	mux.HandleFunc("DELETE /api/knowledge", s.knowledgeWipe)
	mux.HandleFunc("POST /api/knowledge/render", s.knowledgeRender)
	mux.HandleFunc("POST /api/knowledge/prompts", s.knowledgeSavePrompt)
	mux.HandleFunc("POST /api/knowledge/asks", s.knowledgeOn(s.knowledgeAsk))
	mux.HandleFunc("GET /api/knowledge/asks", s.knowledgeAsks)
	mux.HandleFunc("GET /api/knowledge/asks/{id}", s.knowledgeGetAsk)
	mux.HandleFunc("DELETE /api/knowledge/asks/{id}", s.knowledgeDeleteAsk)
	mux.HandleFunc("GET /api/knowledge/threads", s.knowledgeListThreads)
	mux.HandleFunc("POST /api/knowledge/threads", s.knowledgeCreateThread)
	mux.HandleFunc("GET /api/knowledge/threads/{id}", s.knowledgeGetThread)
	mux.HandleFunc("PATCH /api/knowledge/threads/{id}", s.knowledgeUpdateThread)
	mux.HandleFunc("DELETE /api/knowledge/threads/{id}", s.knowledgeDeleteThread)
	mux.HandleFunc("POST /api/knowledge/threads/{id}/messages", s.knowledgeSendThreadMessage)
	mux.HandleFunc("POST /api/cards/{key}/promote-brain", s.knowledgePromoteCard)
	mux.HandleFunc("GET /api/me/blocks", s.withSession(s.meBlocks))
}

// knowledgeOn devolve 503 sem o Service (modo demo).
func (s *server) knowledgeOn(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.deps.Knowledge == nil {
			writeError(w, http.StatusServiceUnavailable, msgKnowledgeOff)
			return
		}
		h(w, r)
	}
}

// writeKnowledgeError traduz os erros do Service e do store. As mensagens do
// Confluence nunca levam o token (o cliente não o põe, e o Service limpa).
func writeKnowledgeError(w http.ResponseWriter, err error) {
	var rq knowledge.RequestError
	var rl knowledge.RateLimitError
	var gone knowledge.GoneError
	switch {
	case errors.Is(err, knowledge.ErrInput):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, knowledge.ErrLoginRejected), errors.Is(err, knowledge.ErrAuth):
		writeError(w, http.StatusUnauthorized, knowledge.ErrAuth.Error())
	case err == knowledge.ErrNoCreds:
		writeError(w, http.StatusPreconditionFailed, msgNoLogin)
	case errors.Is(err, knowledge.ErrNoCreds):
		writeError(w, http.StatusPreconditionFailed, err.Error()) // arquivo aberto ou ilegível: o motivo
	case errors.Is(err, knowledge.ErrAskClosed):
		writeError(w, http.StatusServiceUnavailable, err.Error())
	case errors.Is(err, knowledge.ErrNoAgent):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, store.ErrInterestExists), errors.Is(err, store.ErrDocChanged), errors.Is(err, knowledge.ErrAskRunning):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, store.ErrKnowledge):
		writeError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), store.ErrKnowledge.Error()+": "))
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "não encontrado")
	case errors.Is(err, context.DeadlineExceeded):
		writeError(w, http.StatusGatewayTimeout, "o Confluence demorou demais para responder")
	case errors.Is(err, knowledge.ErrTransient), errors.As(err, &rq), errors.As(err, &rl), errors.As(err, &gone):
		writeError(w, http.StatusBadGateway, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "erro interno: "+err.Error())
	}
}

// knowledgeSite é o site da curadoria para o histórico e a confirmação de
// apagar: o da conexão, ou o da fonte guardada quando a conexão não tem (a
// varredura sem login grava a conexão sem site).
func (s *server) knowledgeSite() (string, error) {
	c, err := s.st.GetKnowledgeConnection()
	if err != nil {
		return "", err
	}
	if c.Site != "" {
		return c.Site, nil
	}
	_, site, _, err := s.st.KnowledgeSource()
	return site, err
}

// knowledgeScope lê ?project=: sem ele, a web vê tudo (AllScopes); com ele,
// o projeto e a raiz da família (KnowledgeScope).
func (s *server) knowledgeScope(w http.ResponseWriter, r *http.Request) (all bool, ids []int64, ok bool) {
	raw := r.URL.Query().Get("project")
	if raw == "" {
		return true, nil, true
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "project inválido")
		return false, nil, false
	}
	ids, err = s.st.KnowledgeScope(&id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "projeto não encontrado")
		return false, nil, false
	}
	if err != nil {
		writeStoreError(w, err, "")
		return false, nil, false
	}
	return false, ids, true
}

func (s *server) knowledgeStatus(w http.ResponseWriter, r *http.Request) {
	st, err := s.deps.Knowledge.Status()
	if err != nil {
		writeKnowledgeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// knowledgeLogin recebe o token no corpo e nunca o devolve nem o registra: o
// erro de JSON tem texto fixo (o do decodificador poderia citar o corpo).
func (s *server) knowledgeLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Site  string `json:"site"`
		Email string `json:"email"`
		Token string `json:"token"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&in); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), knowledgeTimeout)
	defer cancel()
	c, err := s.deps.Knowledge.Login(ctx, in.Site, in.Email, in.Token)
	if err != nil {
		writeKnowledgeError(w, err)
		return
	}
	s.publish("knowledge")
	s.logConfig(domain.LogKnowledgeLogin, map[string]string{"site": c.Site, "account": c.Account})
	writeJSON(w, http.StatusOK, map[string]string{"site": c.Site, "account": c.Account})
}

func (s *server) knowledgeLogout(w http.ResponseWriter, r *http.Request) {
	before, err := s.st.GetKnowledgeConnection()
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	if err := s.deps.Knowledge.Logout(); err != nil {
		writeKnowledgeError(w, err)
		return
	}
	s.publish("knowledge")
	s.logConfig(domain.LogKnowledgeLogout, map[string]string{"site": before.Site, "account": before.Account})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *server) knowledgeInterests(w http.ResponseWriter, r *http.Request) {
	l, err := s.st.ListInterests()
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, nonNil(l))
}

// interestLog são os dados do item no histórico de configuração.
func interestLog(site string, in domain.KnowledgeInterest) map[string]any {
	return map[string]any{"site": site, "id": in.ID, "kind": in.Kind, "value": in.Value, "space_key": in.SpaceKey,
		"origin": in.Origin, "project_id": in.ProjectID}
}

func (s *server) knowledgeAddInterest(w http.ResponseWriter, r *http.Request) {
	var in knowledge.AddInput
	if !readJSON(w, r, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), knowledgeTimeout)
	defer cancel()
	it, err := s.deps.Knowledge.AddInterest(ctx, in)
	if err != nil {
		writeKnowledgeError(w, err)
		return
	}
	s.publish("knowledge")
	site, _ := s.knowledgeSite()
	s.logConfig(domain.LogKnowledgeInterestAdd, interestLog(site, it))
	writeJSON(w, http.StatusCreated, it)
}

func (s *server) knowledgeRemoveInterest(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	it, err := s.st.GetInterest(id)
	if err != nil {
		writeStoreError(w, err, "item não encontrado")
		return
	}
	dry := r.URL.Query().Get("dry_run") == "1"
	remove := s.st.RemoveInterest // modo demo: só o store
	if s.deps.Knowledge != nil {
		remove = s.deps.Knowledge.RemoveInterest
	}
	n, err := remove(id, dry)
	if err != nil {
		writeKnowledgeError(w, err)
		return
	}
	if !dry {
		s.publish("knowledge")
		site, _ := s.knowledgeSite()
		data := interestLog(site, it)
		data["pages"] = n
		s.logConfig(domain.LogKnowledgeInterestRemove, data)
	}
	writeJSON(w, http.StatusOK, map[string]int{"pages": n})
}

func (s *server) knowledgeSpaces(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), knowledgeTimeout)
	defer cancel()
	l, err := s.deps.Knowledge.Spaces(ctx)
	if err != nil {
		writeKnowledgeError(w, err)
		return
	}
	type space struct {
		Key  string `json:"key"`
		Name string `json:"name"`
	}
	out := make([]space, len(l))
	for i, sp := range l {
		out[i] = space{sp.Key, sp.Name}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) knowledgePages(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), knowledgeTimeout)
	defer cancel()
	l, err := s.deps.Knowledge.FindPages(ctx, r.URL.Query().Get("title"))
	if err != nil {
		writeKnowledgeError(w, err)
		return
	}
	type page struct {
		ID       string `json:"id"`
		Title    string `json:"title"`
		SpaceKey string `json:"space_key"`
	}
	out := make([]page, len(l))
	for i, p := range l {
		out[i] = page{p.ID, p.Title, p.SpaceKey}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) knowledgeSweep(w http.ResponseWriter, r *http.Request) {
	sw, err := s.deps.Knowledge.Sweep()
	if err != nil {
		writeKnowledgeError(w, err)
		return
	}
	s.publish("knowledge")
	writeJSON(w, http.StatusOK, sw)
}

func (s *server) knowledgeSweeps(w http.ResponseWriter, r *http.Request) {
	l, err := s.st.ListSweeps(knowledgeSweepsMax)
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, nonNil(l))
}

func (s *server) knowledgeDocuments(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	status := q.Get("status")
	switch status {
	case "", domain.DocVerificado, domain.DocParaRevisar, domain.DocSumiu, domain.DocRecusado:
	default:
		writeError(w, http.StatusBadRequest, "status inválido; use verificado, para_revisar, sumiu ou recusado")
		return
	}
	all, ids, ok := s.knowledgeScope(w, r)
	if !ok {
		return
	}
	l, err := s.st.ListDocuments(store.DocFilter{Status: status, Term: q.Get("q"), AllScopes: all, ProjectIDs: ids})
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, l)
}

func (s *server) knowledgeDocument(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	doc, cur, pending, err := s.st.GetDocument(id)
	if err != nil {
		writeStoreError(w, err, "página não encontrada")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"document": doc, "blocks": cur, "pending": pending})
}

// knowledgeReview aplica a ação da Curadoria. expect_version, quando vem, é
// a versão que a tela mostrou: se a página já mudou, 409 e nada muda.
func (s *server) knowledgeReview(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Action        string `json:"action"`
		ExpectVersion *int   `json:"expect_version"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if err := s.st.ReviewDocument(id, in.Action, in.ExpectVersion, s.now()); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "página não encontrada")
			return
		}
		writeKnowledgeError(w, err)
		return
	}
	s.publish("knowledge")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// knowledgeBlocks é a busca da paleta e do editor de Prompts: só blocos
// Verificados, até 20, cada um com a linha pronta (a web não monta o texto).
// Sem termo, lista vazia.
func (s *server) knowledgeBlocks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if st := q.Get("status"); st != "" && st != domain.DocVerificado {
		writeError(w, http.StatusBadRequest, "só status=verificado")
		return
	}
	all, ids, ok := s.knowledgeScope(w, r)
	if !ok {
		return
	}
	bs, err := s.st.SearchKnowledge(store.KnowledgeQuery{FTS: blocks.FTSQuery(q.Get("q")), AllScopes: all, ProjectIDs: ids,
		Limit: knowledgeBlocksMax})
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, withLines(bs))
}

// lineBlock é um bloco com a linha pronta (blocks.Line), para a web não
// montar o texto.
type lineBlock struct {
	domain.KnowledgeBlock
	Line string `json:"line"`
}

func withLine(b domain.KnowledgeBlock) lineBlock { return lineBlock{b, blocks.Line(store.CiteOf(b))} }

// withLines põe a linha em cada bloco; nunca nil.
func withLines(bs []domain.KnowledgeBlock) []lineBlock {
	out := make([]lineBlock, len(bs))
	for i, b := range bs {
		out[i] = withLine(b)
	}
	return out
}

func (s *server) knowledgeArchive(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Archived *bool `json:"archived"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Archived == nil {
		writeError(w, http.StatusBadRequest, "informe archived")
		return
	}
	if err := s.st.ArchiveBlock(id, *in.Archived); err != nil {
		writeStoreError(w, err, "bloco não encontrado")
		return
	}
	s.publish("knowledge")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// siteHost tira o esquema e a barra final, para comparar sites.
func siteHost(site string) string {
	h := strings.ToLower(strings.TrimSpace(site))
	h = strings.TrimPrefix(strings.TrimPrefix(h, "https://"), "http://")
	return strings.TrimRight(h, "/")
}

// knowledgeWipe é o "Apagar a curadoria": ?confirm= precisa ser o site, com
// ou sem https://. O login (confluence.json) fica.
func (s *server) knowledgeWipe(w http.ResponseWriter, r *http.Request) {
	site, err := s.knowledgeSite()
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	confirm := siteHost(r.URL.Query().Get("confirm"))
	if site == "" || confirm == "" || confirm != siteHost(site) {
		msg := "para apagar a curadoria, confirme com o site do Confluence"
		if site != "" {
			msg += " (" + siteHost(site) + ")"
		}
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	// Com o Service, a varredura rodando para antes e não grava por cima;
	// no modo demo não há varredura.
	wipe := s.st.WipeKnowledge
	if s.deps.Knowledge != nil {
		wipe = s.deps.Knowledge.Wipe
	}
	if err := wipe(); err != nil {
		writeStoreError(w, err, "")
		return
	}
	s.publish("knowledge")
	s.logConfig(domain.LogKnowledgeWipe, map[string]string{"site": site})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// meBlock é um bloco como o nobre blocos o recebe: a linha que o agente lê e
// a linha curta da lista.
type meBlock struct {
	ID       int64  `json:"id"`
	Line     string `json:"line"`
	ListLine string `json:"list_line"`
}

// listLine é a linha do bloco no nobre blocos <termos>:
// "#<id> <Página> › <Seção>: <Snippet> (<link>)". O "…" só vem do Snippet,
// quando ele corta.
func listLine(b domain.KnowledgeBlock) string {
	link := b.URL
	if b.SectionAnchor != "" {
		link += "#" + b.SectionAnchor
	}
	return "#" + strconv.FormatInt(b.ID, 10) + " " + b.DocTitle + " › " + b.SectionPath + ": " +
		blocks.Snippet(b.Text) + " (" + link + ")"
}

// meBlockID lê ?id= ou ?page= (0 quando não vem; 400 quando inválido).
func meBlockID(w http.ResponseWriter, raw string) (int64, bool) {
	if raw == "" {
		return 0, true
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "id de bloco inválido")
		return 0, false
	}
	return id, true
}

// meBlocks é o nobre blocos da sessão de agente: ?q= busca até 8 blocos
// Verificados, ?id= lê um bloco e ?page= a página Verificada do bloco. Tudo
// no escopo da sessão (os globais mais o projeto efetivo e a raiz dele): quem
// escolhe o id é o agente, e um bloco fora da regra ou do escopo dá 404. Para
// id e page, text é o pacote pronto (blocks.Pack), que o nobre só imprime.
// Só lê o store: funciona no modo demo.
func (s *server) meBlocks(w http.ResponseWriter, r *http.Request, sess domain.Session) {
	q := r.URL.Query()
	id, ok := meBlockID(w, q.Get("id"))
	if !ok {
		return
	}
	page, ok := meBlockID(w, q.Get("page"))
	if !ok {
		return
	}
	term := q.Get("q")
	if (id > 0 && page > 0) || (term != "" && id+page > 0) {
		writeError(w, http.StatusBadRequest, "use só um de q, id ou page")
		return
	}
	p, err := s.st.EffectiveProject(sess)
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	var pid *int64
	if p != nil {
		pid = &p.ID
	}
	scope, err := s.st.KnowledgeScope(pid)
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	var bs []domain.KnowledgeBlock
	name := ""
	switch {
	case id > 0 || page > 0:
		n := max(id, page)
		found, err := s.st.VerifiedBlocksInScope([]int64{n}, scope)
		if err != nil {
			writeStoreError(w, err, "")
			return
		}
		b, ok := found[n]
		if !ok {
			writeError(w, http.StatusNotFound, "bloco "+strconv.FormatInt(n, 10)+" não está disponível")
			return
		}
		bs, name = []domain.KnowledgeBlock{b}, "bloco "+strconv.FormatInt(n, 10)
		if page > 0 {
			if bs, err = s.st.DocumentVerifiedBlocks(n, scope); err != nil {
				writeStoreError(w, err, "")
				return
			}
			name = "página do bloco " + strconv.FormatInt(n, 10)
		}
	default:
		var docKinds []string
		if rawKind := strings.TrimSpace(q.Get("kind")); rawKind != "" {
			for _, k := range strings.Split(rawKind, ",") {
				if k = strings.TrimSpace(k); k != "" {
					docKinds = append(docKinds, k)
				}
			}
		}
		if bs, err = s.st.SearchKnowledge(store.KnowledgeQuery{FTS: blocks.FTSQuery(term), ProjectIDs: scope,
			DocKinds: docKinds, Limit: meBlocksMax}); err != nil {
			writeStoreError(w, err, "")
			return
		}
	}
	out := struct {
		Blocks []meBlock `json:"blocks"`
		Text   string    `json:"text,omitempty"`
	}{Blocks: make([]meBlock, len(bs))}
	cites := make([]blocks.Cite, len(bs))
	usedIDs := make([]int64, 0, len(bs))
	for i, b := range bs {
		cites[i] = store.CiteOf(b)
		out.Blocks[i] = meBlock{ID: b.ID, Line: blocks.Line(cites[i]), ListLine: listLine(b)}
		usedIDs = append(usedIDs, b.ID)
	}
	if len(usedIDs) > 0 {
		_ = s.st.RecordBlockUsage(usedIDs, "session")
	}
	if name != "" {
		out.Text = blocks.Pack(name, cites)
	}
	writeJSON(w, http.StatusOK, out)
}

// noBraces tira as chaves do nome do pacote antes de ele entrar no corpo de
// um prompt salvo.
var noBraces = strings.NewReplacer("{", "", "}", "")

// packInput é o pacote da página do Second Brain: o nome e os blocos, na
// ordem do pacote.
type packInput struct {
	Name      string  `json:"name"`
	BlockIDs  []int64 `json:"block_ids"`
	ProjectID *int64  `json:"project_id"`
}

// read lê o pacote, com o nome numa linha só (os espaços e quebras de linha
// viram um espaço): ele vai ao cabeçalho "Contexto:". Em caso de erro já
// respondeu.
func (in *packInput) read(w http.ResponseWriter, r *http.Request) bool {
	if !readJSON(w, r, in) {
		return false
	}
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	return true
}

// verified separa os blocos do pacote, na ordem pedida e sem repetir: os
// Verificados (o que vai ao agente) e os ids que ficam de fora (Para revisar,
// arquivado, de página sumida ou recusada, ou inexistente). Sem o escopo: o
// usuário escolheu os ids. excluded nunca é nil.
func (s *server) verified(ids []int64) (in []domain.KnowledgeBlock, excluded []int64, err error) {
	found, err := s.st.VerifiedBlocks(ids)
	if err != nil {
		return nil, nil, err
	}
	excluded = []int64{}
	seen := map[int64]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		if b, ok := found[id]; ok {
			in = append(in, b)
		} else {
			excluded = append(excluded, id)
		}
	}
	return in, excluded, nil
}

// knowledgeRender é o "Ver o que o agente lê" e o tamanho do pacote: o texto
// montado (blocks.Pack) só com os Verificados, os tokens estimados e os ids
// que ficaram de fora. O nome pode vir vazio (a tela o edita e pede o
// tamanho a cada mudança). Só lê o store: funciona no modo demo.
func (s *server) knowledgeRender(w http.ResponseWriter, r *http.Request) {
	var in packInput
	if !in.read(w, r) {
		return
	}
	bs, excluded, err := s.verified(in.BlockIDs)
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	cites := make([]blocks.Cite, len(bs))
	for i, b := range bs {
		cites[i] = store.CiteOf(b)
	}
	text := blocks.Pack(in.Name, cites)
	writeJSON(w, http.StatusOK, map[string]any{"text": text, "tokens": blocks.Tokens(text), "excluded": excluded})
}

// knowledgeSavePrompt é o "Salvar em Prompts": cria um prompt com o cabeçalho
// do pacote e uma linha {{bloco.N}} por bloco Verificado (o texto não é
// guardado; o render lê o atual). Etiqueta Conhecimento, para todos os
// agentes; o slug vem do nome (slugify), com -2, -3… se já existir. Sem
// nenhum bloco Verificado, 400 e nada é criado.
func (s *server) knowledgeSavePrompt(w http.ResponseWriter, r *http.Request) {
	var in packInput
	if !in.read(w, r) {
		return
	}
	if in.Name == "" {
		writeError(w, http.StatusBadRequest, "nome obrigatório")
		return
	}
	bs, _, err := s.verified(in.BlockIDs)
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	if len(bs) == 0 {
		writeError(w, http.StatusBadRequest, "o pacote não tem bloco Verificado")
		return
	}
	var body strings.Builder
	// Só o cabeçalho, o mesmo do render. O nome vai sem chaves: no corpo
	// salvo, um {{…}} do nome viraria variável do prompt.
	body.WriteString(blocks.Pack(noBraces.Replace(in.Name), nil))
	usedIDs := make([]int64, 0, len(bs))
	for _, b := range bs {
		body.WriteString("{{bloco." + strconv.FormatInt(b.ID, 10) + "}}\n")
		usedIDs = append(usedIDs, b.ID)
	}
	p := domain.Prompt{Name: in.Name, Tag: packTag, Body: body.String(), Agents: agents.Known, ProjectID: in.ProjectID}
	base := slugify(in.Name)
	for n := 1; n <= slugTries; n++ {
		p.Slug = base
		if n > 1 {
			p.Slug += "-" + strconv.Itoa(n)
		}
		if p.Slug == slugNone {
			continue // reservado ao Continuar sem prompt
		}
		_, err = s.st.CreatePrompt(p)
		if !isConstraint(err, "UNIQUE") {
			break
		}
	}
	switch {
	case isConstraint(err, "FOREIGN KEY"):
		writeError(w, http.StatusNotFound, "projeto não encontrado")
		return
	case isConstraint(err, "UNIQUE"):
		writeError(w, http.StatusConflict, "já existem prompts demais com esse nome")
		return
	case err != nil:
		writeStoreError(w, err, "")
		return
	}
	if len(usedIDs) > 0 {
		_ = s.st.RecordBlockUsage(usedIDs, "card")
	}
	s.publish("prompts")
	s.writePrompt(w, http.StatusCreated, p.Slug)
}

// knowledgeAsk é o "Perguntar": 202 com o id e os blocos que a busca achou
// (cada um com a linha, o estado e o motivo); o agente responde depois, e o
// fim chega pelo SSE (knowledge). Sem project_id, a web vê tudo (AllScopes);
// com ele, o escopo do projeto. 409 com outra em andamento, 400 fora de 3 a
// 500 caracteres, 422 sem agente, 503 sem o Asker (modo demo).
func (s *server) knowledgeAsk(w http.ResponseWriter, r *http.Request) {
	asker := s.deps.Knowledge.Asker
	if asker == nil {
		writeError(w, http.StatusServiceUnavailable, msgKnowledgeOff)
		return
	}
	var in struct {
		Question     string `json:"question"`
		ProjectID    *int64 `json:"project_id"`
		OnlyVerified bool   `json:"only_verified"`
		Source       bool   `json:"source"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.ProjectID != nil {
		p, err := s.projectByID(*in.ProjectID)
		if err != nil {
			writeStoreError(w, err, "")
			return
		}
		if p != nil {
			if agentName, _, _ := asker.Agents(); agentName != "" {
				if reason, err := s.checkProjectProvider(p, agentName); err != nil {
					writeStoreError(w, err, "")
					return
				} else if reason != "" {
					writeError(w, http.StatusForbidden, reason)
					return
				}
			}
		}
	}
	req := knowledge.AskRequest{Question: in.Question, ProjectID: in.ProjectID, AllScopes: in.ProjectID == nil,
		OnlyVerified: in.OnlyVerified, ForceSource: in.Source}
	ask, hits, err := asker.Start(r.Context(), req)
	if err != nil {
		if in.ProjectID != nil && errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "projeto não encontrado")
			return
		}
		writeKnowledgeError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"id": ask.ID, "blocks": withLines(hits)})
}

// knowledgeAsks são as perguntas recentes, a mais nova primeiro (?limit=,
// de 1 a 30; sem ele, 30). Só lê o store: funciona no modo demo.
func (s *server) knowledgeAsks(w http.ResponseWriter, r *http.Request) {
	limit := asksMax
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "limit inválido")
			return
		}
		limit = min(n, asksMax)
	}
	l, err := s.st.ListAsks(limit)
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, nonNil(l))
}

// knowledgeGetAsk é uma pergunta com as citações resolvidas no bloco e os
// blocos mandados ao agente (ou, enquanto ela busca, os achados), com a linha
// e o estado de cada um. Os endereços vêm das tabelas na hora; o bloco que
// não existe mais vem null na citação e fica fora de blocks. É a única
// leitura sem a regra Verificado (BlocksByID): a página mostra o bloco Para
// revisar com o motivo, e nada daqui vai a agente.
func (s *server) knowledgeGetAsk(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	ask, err := s.st.GetAsk(id)
	if err != nil {
		writeStoreError(w, err, "pergunta não encontrada")
		return
	}
	ids := append([]int64{}, ask.BlockIDs...)
	for _, c := range ask.Citations {
		ids = append(ids, c.BlockID)
	}
	found, err := s.st.BlocksByID(ids)
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	byID := make(map[int64]domain.KnowledgeBlock, len(found))
	for _, b := range found {
		byID[b.ID] = b
	}
	type citation struct {
		N     int        `json:"n"`
		Block *lineBlock `json:"block"`
	}
	cits := make([]citation, len(ask.Citations))
	for i, c := range ask.Citations {
		cits[i].N = c.N
		if b, ok := byID[c.BlockID]; ok {
			lb := withLine(b)
			cits[i].Block = &lb
		}
	}
	sent := []lineBlock{}
	for _, bid := range ask.BlockIDs {
		if b, ok := byID[bid]; ok {
			sent = append(sent, withLine(b))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ask": ask, "citations": cits, "blocks": sent})
}

// knowledgeDeleteAsk cancela a pergunta em andamento (status cancelada) ou,
// se ela não está rodando, a apaga do histórico (status apagada). Um
// cancelamento que chega depois do fim apaga a pergunta: quem cancela não
// quer a resposta. Sem o Asker (modo demo), só apaga.
//
// Com ?cancel=1 (o Cancelar da página), só cancela: a pergunta que já
// terminou dá 409 e fica, para a resposta que chegou junto do clique não se
// perder.
func (s *server) knowledgeDeleteAsk(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if k := s.deps.Knowledge; k != nil && k.Asker != nil && k.Asker.Cancel(id) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "cancelada"})
		return
	}
	if r.URL.Query().Get("cancel") == "1" {
		if _, err := s.st.GetAsk(id); err != nil {
			writeStoreError(w, err, "pergunta não encontrada")
			return
		}
		writeError(w, http.StatusConflict, "a pergunta já terminou")
		return
	}
	if err := s.st.DeleteAsk(id); err != nil {
		writeStoreError(w, err, "pergunta não encontrada")
		return
	}
	s.publish("knowledge")
	writeJSON(w, http.StatusOK, map[string]string{"status": "apagada"})
}
