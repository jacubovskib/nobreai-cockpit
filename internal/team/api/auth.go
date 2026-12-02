package api

import (
	"errors"
	"log"
	"net/http"

	"github.com/nobretech/nobreai-cockpit/internal/team/auth"
	"github.com/nobretech/nobreai-cockpit/internal/team/scrum"
	"github.com/nobretech/nobreai-cockpit/internal/team/store"
)

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email, Password string }
	if !decode(w, r, &in) {
		return
	}
	tok, m, err := s.auth.Login(in.Email, in.Password, ClientIP(r, s.deps.TrustedProxies))
	switch {
	case errors.Is(err, auth.ErrInvalid):
		writeError(w, http.StatusUnauthorized, "e-mail ou senha incorretos")
	case errors.Is(err, auth.ErrTooMany):
		writeError(w, http.StatusTooManyRequests, "muitas tentativas; tente de novo em alguns minutos")
	case errors.Is(err, auth.ErrBusy):
		writeError(w, http.StatusServiceUnavailable, "servidor ocupado, tente de novo")
	case err != nil:
		fail(w, err, "")
	default:
		s.auth.SetCookie(w, tok)
		writeJSON(w, http.StatusOK, m)
	}
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(auth.CookieName); err == nil && c.Value != "" {
		if err := s.auth.Logout(c.Value); err != nil {
			log.Printf("api: encerrar sessão: %v", err) // o cookie sai mesmo assim
		}
	}
	s.auth.ClearCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) inviteInfo(w http.ResponseWriter, r *http.Request) {
	email, role, err := s.auth.InviteInfo(r.PathValue("token"))
	switch {
	case errors.Is(err, auth.ErrInvalid):
		writeError(w, http.StatusNotFound, "convite inválido ou já usado")
	case errors.Is(err, auth.ErrExpired):
		writeError(w, http.StatusGone, "convite expirado")
	case err != nil:
		fail(w, err, "")
	default:
		writeJSON(w, http.StatusOK, map[string]string{"email": email, "role": role})
	}
}

func (s *server) inviteAccept(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name, Password string }
	if !decode(w, r, &in) {
		return
	}
	token := r.PathValue("token")
	m, err := s.auth.AcceptInvite(token, in.Name, in.Password, ClientIP(r, s.deps.TrustedProxies))
	switch {
	case errors.Is(err, auth.ErrInvalid):
		writeError(w, http.StatusBadRequest, "convite inválido ou dados incorretos")
		return
	case errors.Is(err, auth.ErrExpired):
		writeError(w, http.StatusGone, "convite expirado")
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

const (
	msgResetInvalido = "link inválido ou já usado"
	msgResetVencido  = "link expirado"
)

func (s *server) resetInfo(w http.ResponseWriter, r *http.Request) {
	m, err := s.auth.ResetInfo(r.PathValue("token"))
	switch {
	case errors.Is(err, auth.ErrInvalid):
		writeError(w, http.StatusNotFound, msgResetInvalido)
	case errors.Is(err, auth.ErrExpired):
		writeError(w, http.StatusGone, msgResetVencido)
	case err != nil:
		fail(w, err, "")
	default:
		writeJSON(w, http.StatusOK, map[string]string{"email": m.Email, "name": m.Name})
	}
}

// resetPassword troca a senha pelo link, derruba as outras sessões e loga.
func (s *server) resetPassword(w http.ResponseWriter, r *http.Request) {
	var in struct{ Password string }
	if !decode(w, r, &in) {
		return
	}
	sess, m, err := s.auth.ResetPassword(r.PathValue("token"), in.Password, ClientIP(r, s.deps.TrustedProxies))
	switch {
	case errors.Is(err, auth.ErrInvalid):
		writeError(w, http.StatusNotFound, msgResetInvalido)
	case errors.Is(err, auth.ErrExpired):
		writeError(w, http.StatusGone, msgResetVencido)
	case errors.Is(err, auth.ErrWeakPassword):
		writeError(w, http.StatusBadRequest, err.Error())
	case err != nil:
		fail(w, err, "")
	default:
		s.auth.SetCookie(w, sess)
		writeJSON(w, http.StatusOK, m)
	}
}

func (s *server) me(w http.ResponseWriter, r *http.Request, me store.Member) {
	writeJSON(w, http.StatusOK, struct {
		store.Member
		Can []scrum.Action `json:"can"`
	}{me, scrum.Allowed(s.can, scrumMember(me))})
}
