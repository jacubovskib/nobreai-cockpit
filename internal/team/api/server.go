// Package api é a API HTTP (JSON) do servidor do time.
package api

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"net/netip"
	"path"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/team/auth"
	"github.com/nobretech/nobreai-cockpit/internal/team/store"
)

// Deps são as dependências opcionais do handler.
type Deps struct {
	Now       func() time.Time
	PublicURL string // base dos links de convite, sem barra final
	Static    fs.FS  // raiz da web compilada; pode ser nil
	// TrustedProxies: proxies reversos cujo X-Forwarded-For vale para achar o
	// IP do cliente (--trusted-proxy). Vazio: só o RemoteAddr.
	TrustedProxies []netip.Prefix
}

const (
	maxBody = 1 << 20
	origem  = "web" // origem gravada em tudo que esta API escreve
)

type server struct {
	st   *store.Store
	auth *auth.Auth
	deps Deps
}

type ctxHandler func(w http.ResponseWriter, r *http.Request, me store.Member)

// New monta o handler da API e da SPA.
func New(st *store.Store, a *auth.Auth, deps Deps) http.Handler {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	deps.PublicURL = strings.TrimRight(deps.PublicURL, "/")
	s := &server{st: st, auth: a, deps: deps}
	mux := http.NewServeMux()

	// Públicas.
	mux.HandleFunc("POST /api/login", s.login)
	mux.HandleFunc("POST /api/logout", s.logout)
	mux.HandleFunc("GET /api/invites/{token}", s.inviteInfo)
	mux.HandleFunc("POST /api/invites/{token}/accept", s.inviteAccept)
	mux.HandleFunc("GET /api/resets/{token}", s.resetInfo)
	mux.HandleFunc("POST /api/resets/{token}", s.resetPassword)

	// Membro.
	mux.HandleFunc("GET /api/me", s.member(s.me))
	mux.HandleFunc("GET /api/members", s.member(s.members))
	mux.HandleFunc("GET /api/projects", s.member(s.projects))
	mux.HandleFunc("GET /api/settings", s.member(s.settings))
	mux.HandleFunc("GET /api/cards", s.member(s.listCards))
	mux.HandleFunc("POST /api/cards", s.member(s.createCard))
	mux.HandleFunc("GET /api/cards/{key}", s.member(s.getCard))
	mux.HandleFunc("PATCH /api/cards/{key}", s.member(s.patchCard))
	mux.HandleFunc("POST /api/cards/{key}/approve", s.member(s.approve))
	mux.HandleFunc("POST /api/cards/{key}/return", s.member(s.returnCard))
	mux.HandleFunc("POST /api/cards/{key}/cancel", s.member(s.cancel))
	mux.HandleFunc("POST /api/cards/{key}/questions", s.member(s.ask))
	mux.HandleFunc("POST /api/questions/{id}/answer", s.member(s.answer))
	mux.HandleFunc("GET /api/cards/{key}/markdown", s.member(s.markdown))
	mux.HandleFunc("POST /api/markdown/parse", s.member(s.parseMarkdown))

	// Admin.
	mux.HandleFunc("POST /api/invites", s.admin(s.invite))
	mux.HandleFunc("DELETE /api/members/{id}", s.admin(s.removeMember))
	mux.HandleFunc("POST /api/projects", s.admin(s.createProject))
	mux.HandleFunc("PATCH /api/projects/{id}", s.admin(s.patchProject))
	mux.HandleFunc("PUT /api/settings", s.admin(s.putSettings))

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "rota não encontrada")
	})
	mux.HandleFunc("/api", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "rota não encontrada")
	})
	mux.Handle("/", spa(deps.Static))
	return s.csrf(mux)
}

// csrf exige o cabeçalho X-Nobre-Team em toda requisição /api/ que muda estado.
func (s *server) csrf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "frame-ancestors 'none'")
		// /convite/<token> e /redefinir/<token> não podem vazar no Referer
		// (a página carrega fontes de outro domínio).
		h.Set("Referrer-Policy", "no-referrer")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
			switch r.Method {
			case http.MethodPost, http.MethodPatch, http.MethodPut, http.MethodDelete:
				if r.Header.Get("X-Nobre-Team") != "1" {
					writeError(w, http.StatusForbidden, "cabeçalho X-Nobre-Team ausente")
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// member exige sessão válida.
func (s *server) member(h ctxHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		me, ok := s.auth.Member(r)
		if !ok {
			writeError(w, http.StatusUnauthorized, "faça login para continuar")
			return
		}
		h(w, r, me)
	}
}

// admin exige sessão de administrador.
func (s *server) admin(h ctxHandler) http.HandlerFunc {
	return s.member(func(w http.ResponseWriter, r *http.Request, me store.Member) {
		if me.Role != "admin" {
			writeError(w, http.StatusForbidden, "só administradores podem fazer isso")
			return
		}
		h(w, r, me)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("api: escrever resposta: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// fail traduz erros do store/auth em status HTTP. conflito é a mensagem do 409
// específica do chamador; erros inesperados viram 500 sem vazar a causa.
func fail(w http.ResponseWriter, err error, conflito string) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "não encontrado")
	case errors.Is(err, store.ErrConflict):
		if conflito == "" {
			conflito = "conflito com o estado atual"
		}
		writeError(w, http.StatusConflict, conflito)
	case errors.Is(err, store.ErrInvalid):
		msg := strings.TrimPrefix(err.Error(), store.ErrInvalid.Error()+": ")
		writeError(w, http.StatusBadRequest, msg)
	default:
		log.Printf("api: erro interno: %v", err)
		writeError(w, http.StatusInternalServerError, "erro interno")
	}
}

// decode lê o corpo JSON: exige application/json, limita a 1 MiB e recusa
// campos desconhecidos. Responde o erro e devolve false se algo falhar.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "o corpo deve ser application/json")
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "corpo grande demais")
		} else {
			writeError(w, http.StatusBadRequest, "JSON inválido")
		}
		return false
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		writeError(w, http.StatusBadRequest, "JSON inválido")
		return false
	}
	return true
}

const semBuild = `<!doctype html>
<html lang="pt-BR"><head><meta charset="utf-8"><title>NobreAI Cockpit - time</title>
<meta name="viewport" content="width=device-width, initial-scale=1"></head>
<body style="font-family:system-ui,sans-serif;max-width:520px;margin:15vh auto;padding:24px">
<h1>Interface web do time não compilada</h1>
<p>Este binário foi gerado sem a interface. Compile a web e gere o binário de novo para embuti-la.</p>
<p>A API continua disponível em <code>/api</code>.</p></body></html>`

// spa serve os arquivos estáticos; caminhos que não são arquivo caem em
// team.html. Sem team.html mostra a página de aviso.
func spa(fsys fs.FS) http.Handler {
	var files http.Handler
	if fsys != nil {
		files = http.FileServerFS(fsys)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
			return
		}
		if fsys == nil {
			avisoSemBuild(w)
			return
		}
		if _, err := fs.Stat(fsys, "team.html"); err != nil {
			avisoSemBuild(w)
			return
		}
		p := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if p != "" && p != "team.html" {
			if st, err := fs.Stat(fsys, p); err == nil && !st.IsDir() {
				files.ServeHTTP(w, r)
				return
			}
		}
		// FileServer redireciona /index.html e similares; serve team.html direto.
		data, err := fs.ReadFile(fsys, "team.html")
		if err != nil {
			avisoSemBuild(w)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(data)
	})
}

func avisoSemBuild(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write([]byte(semBuild))
}
