package api

import (
	"errors"
	"net/http"

	"github.com/nobretech/nobreai-cockpit/internal/team/auth"
)

const msgSetupFechado = "setup já concluído"

// setupAberto responde 404 e devolve false quando o servidor já tem admin.
func (s *server) setupAberto(w http.ResponseWriter) bool {
	aberto, err := s.auth.SetupOpen()
	if err != nil {
		fail(w, err, "")
		return false
	}
	if !aberto {
		writeError(w, http.StatusNotFound, msgSetupFechado)
		return false
	}
	return true
}

func (s *server) setupStatus(w http.ResponseWriter, r *http.Request) {
	if !s.setupAberto(w) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"open": true})
}

// setupPost cria o primeiro admin com o token de boot (impresso no log do
// serve) e abre a sessão dele.
func (s *server) setupPost(w http.ResponseWriter, r *http.Request) {
	if !s.setupAberto(w) {
		return
	}
	var in struct{ Token, Name, Email, Password string }
	if !decode(w, r, &in) {
		return
	}
	m, err := s.auth.CompleteSetup(in.Token, in.Name, in.Email, in.Password, ClientIP(r, s.deps.TrustedProxies))
	switch {
	case errors.Is(err, auth.ErrInvalid):
		writeError(w, http.StatusBadRequest, "token inválido ou dados incorretos")
		return
	case errors.Is(err, auth.ErrExpired):
		writeError(w, http.StatusGone, "token de boot expirado; reinicie o serviço para gerar outro")
		return
	case errors.Is(err, auth.ErrTooMany):
		writeError(w, http.StatusTooManyRequests, "muitas tentativas; tente de novo em alguns minutos")
		return
	case errors.Is(err, auth.ErrWeakPassword):
		writeError(w, http.StatusBadRequest, err.Error())
		return
	case err != nil:
		fail(w, err, "")
		return
	}
	sess, err := s.auth.OpenSession(m)
	if err != nil {
		fail(w, err, "")
		return
	}
	s.auth.SetCookie(w, sess)
	writeJSON(w, http.StatusOK, m)
}
