package api

import (
	"errors"
	"maps"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/memory"
	"github.com/nobretech/nobreai-cockpit/internal/prompts"
	"github.com/nobretech/nobreai-cockpit/internal/resume"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

const msgPromptNotFound = "prompt não encontrado"

var (
	validSlug = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	slugJunk  = regexp.MustCompile(`[^a-z0-9]+`)
)

// slugMax é o tamanho máximo do slug que slugify deriva do nome.
const slugMax = 40

// slugify é a regra do slug da web (slugify de web/src/pages/Prompts.tsx):
// sem acentos e em minúsculas, cada trecho fora de [a-z0-9] vira um hífen,
// sem hífen nas pontas, até 40 caracteres, e "prompt" quando nada sobra. Os
// acentos saem pela tabela do memory.Normalize (o Go não tem o NFD da web
// sem dependência nova): uma letra acentuada fora dela vira hífen, onde a
// web tiraria só o acento.
func slugify(name string) string {
	// As marcas de acento soltas (U+0300 a U+036F), que o NFD da web tira.
	name = strings.Map(func(r rune) rune {
		if r >= 0x300 && r <= 0x36f {
			return -1
		}
		return r
	}, name)
	slug := strings.Trim(slugJunk.ReplaceAllString(memory.Normalize(name), "-"), "-")
	if len(slug) > slugMax {
		slug = strings.TrimRight(slug[:slugMax], "-")
	}
	if slug == "" {
		return "prompt"
	}
	return slug
}

func (s *server) promptRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/prompts", s.listPrompts)
	mux.HandleFunc("GET /api/prompts/history", s.listPromptHistory)
	mux.HandleFunc("POST /api/prompts", s.createPrompt)
	mux.HandleFunc("PATCH /api/prompts/{slug}", s.patchPrompt)
	mux.HandleFunc("DELETE /api/prompts/{slug}", s.deletePrompt)
	mux.HandleFunc("POST /api/prompts/{slug}/render", s.renderPrompt)
	mux.HandleFunc("POST /api/prompts/render", s.renderDraft)
}

func (s *server) listPromptHistory(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 20
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			writeError(w, http.StatusBadRequest, "limit inválido")
			return
		}
		limit = min(n, 200)
	}
	offset := 0
	if v := q.Get("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "offset inválido")
			return
		}
		offset = n
	}
	items, total, err := s.st.PromptHistory(store.PromptHistoryFilter{
		Limit:  limit,
		Offset: offset,
		Query:  strings.TrimSpace(q.Get("q")),
		Agent:  strings.TrimSpace(q.Get("agent")),
	})
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":  nonNil(items),
		"total":  total,
		"limit":  limit,
		"offset": offset,
	})
}

func (s *server) listPrompts(w http.ResponseWriter, r *http.Request) {
	ps, err := s.st.ListPrompts()
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, nonNil(ps))
}

func validatePrompt(p domain.Prompt) string {
	switch {
	case strings.TrimSpace(p.Name) == "":
		return "nome obrigatório"
	case p.Slug == slugNone:
		return `o slug "nenhum" é reservado`
	case !validSlug.MatchString(p.Slug):
		return "slug inválido (use letras minúsculas, números e hífen)"
	}
	return ""
}

func (s *server) createPrompt(w http.ResponseWriter, r *http.Request) {
	var p domain.Prompt
	if !readJSON(w, r, &p) {
		return
	}
	if msg := validatePrompt(p); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	_, err := s.st.CreatePrompt(p)
	if isConstraint(err, "UNIQUE") {
		writeError(w, http.StatusConflict, "já existe um prompt com esse slug")
		return
	}
	if err != nil {
		writeStoreError(w, err, "")
		return
	}
	s.publish("prompts")
	s.writePrompt(w, http.StatusCreated, p.Slug)
}

func (s *server) writePrompt(w http.ResponseWriter, code int, slug string) {
	p, err := s.st.GetPrompt(slug)
	if err != nil {
		writeStoreError(w, err, msgPromptNotFound)
		return
	}
	writeJSON(w, code, p)
}

// patchPrompt aplica o corpo sobre o prompt atual; o slug não muda.
func (s *server) patchPrompt(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	p, err := s.st.GetPrompt(slug)
	if err != nil {
		writeStoreError(w, err, msgPromptNotFound)
		return
	}
	if !readJSON(w, r, &p) {
		return
	}
	p.Slug = slug
	if msg := validatePrompt(p); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if err := s.st.UpdatePrompt(p); err != nil {
		writeStoreError(w, err, msgPromptNotFound)
		return
	}
	s.publish("prompts")
	s.writePrompt(w, http.StatusOK, slug)
}

func (s *server) deletePrompt(w http.ResponseWriter, r *http.Request) {
	if err := s.st.DeletePrompt(r.PathValue("slug")); err != nil {
		writeStoreError(w, err, msgPromptNotFound)
		return
	}
	s.publish("prompts")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// renderPrompt preenche o prompt com as variáveis do card (opcional).
// Body, se enviado, substitui o texto salvo (prévia do editor); use=true
// registra o uso. Variável desconhecida → 422 com "unknown".
func (s *server) renderPrompt(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Card string `json:"card"`
		Body string `json:"body"`
		Use  bool   `json:"use"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	slug := r.PathValue("slug")
	p, err := s.st.GetPrompt(slug)
	if err != nil {
		writeStoreError(w, err, msgPromptNotFound)
		return
	}
	body := p.Body
	if in.Body != "" {
		body = in.Body
	}
	text, ok := s.renderBody(w, r, body, in.Card)
	if !ok {
		return
	}
	if in.Use {
		if err := s.st.MarkPromptUsed(slug, s.now()); err != nil {
			writeStoreError(w, err, msgPromptNotFound)
			return
		}
		s.publish("prompts")
	}
	writeJSON(w, http.StatusOK, map[string]string{"text": text})
}

// renderDraft: POST /api/prompts/render {card, body} renderiza um texto
// qualquer (prompt ainda não salvo) com as variáveis do card.
func (s *server) renderDraft(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Card string `json:"card"`
		Body string `json:"body"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	text, ok := s.renderBody(w, r, in.Body, in.Card)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"text": text})
}

// renderBody renderiza body com as variáveis do card (vazio = sem variáveis).
// Em caso de erro já respondeu e devolve false.
func (s *server) renderBody(w http.ResponseWriter, r *http.Request, body, cardKey string) (string, bool) {
	return s.renderCardBody(w, r, body, cardKey, true)
}

// renderCardBody é renderBody com a escolha de montar o pacote de retomada;
// sem ele, {{card.pacote}} vira vazio. Os {{bloco.N}} vêm do store
// (BlockVars): com card, no escopo do projeto do card; sem card e pedido de
// uma sessão de agente (nobre prompt use), no escopo do projeto efetivo dela,
// ou só os globais se ela não tem projeto; sem sessão (a web), sem escopo.
// r só é lido sem card (pode ser nil com card).
func (s *server) renderCardBody(w http.ResponseWriter, r *http.Request, body, cardKey string, withPackage bool) (string, bool) {
	vars := prompts.Vars{}
	// Sem card, é a prévia do usuário: os blocos sem escopo. Com card, o texto
	// vai ao agente do card (Continuar): só o escopo do projeto dele. Sem card
	// numa sessão de agente, o texto vai ao agente da sessão: o escopo do
	// projeto dela, ou só os globais sem projeto.
	rule := store.BlockRule{AllScopes: true}
	if cardKey == "" {
		sess, err := s.requestSession(r)
		if err != nil {
			writeStoreError(w, err, "")
			return "", false
		}
		if sess != nil {
			p, err := s.st.EffectiveProject(*sess)
			if err != nil {
				writeStoreError(w, err, "")
				return "", false
			}
			var pid int64 // sessão sem projeto: só os globais (CardBlockRule(0))
			if p != nil {
				pid = p.ID
			}
			if rule, err = s.st.CardBlockRule(pid); err != nil {
				writeStoreError(w, err, "")
				return "", false
			}
		}
	}
	if cardKey != "" {
		c, err := s.st.GetCard(cardKey)
		if err != nil {
			writeStoreError(w, err, msgCardNotFound)
			return "", false
		}
		d, err := s.cardDetail(c)
		if err != nil {
			writeStoreError(w, err, "")
			return "", false
		}
		pkg := ""
		if withPackage {
			if pkg, err = resume.ForCard(s.st, s.deps.Git, c, ""); err != nil {
				writeStoreError(w, err, "")
				return "", false
			}
		}
		vars = resume.Vars(d.Card, d.Content, pkg, d.Readiness)
		if rule, err = s.st.CardBlockRule(c.ProjectID); err != nil {
			writeStoreError(w, err, "")
			return "", false
		}
	}
	bv, err := s.st.BlockVars(body, rule)
	if err != nil {
		writeStoreError(w, err, "")
		return "", false
	}
	maps.Copy(vars, bv)
	text, err := prompts.Render(body, vars)
	var unknown *prompts.UnknownVarsError
	if errors.As(err, &unknown) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": unknown.Error(), "unknown": unknown.Names})
		return "", false
	}
	if err != nil {
		writeStoreError(w, err, "")
		return "", false
	}
	return text, true
}
