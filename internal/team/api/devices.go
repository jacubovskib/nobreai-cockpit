package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/team/store"
)

const (
	msgDispositivo   = "dispositivo revogado ou desconhecido"
	msgCodigoInvalid = "código vencido ou inválido"
	msgTokenGone     = "código vencido ou já usado"
	msgMuitosPedidos = "muitos pedidos; tente de novo em alguns minutos"
	msgCodigosCheios = "muitos códigos pendentes; tente de novo em alguns minutos"

	codeTTL      = 10 * time.Minute
	pollInterval = 3 // segundos entre consultas do /api/device/token

	userCodeAlphabet = "BCDFGHJKLMNPQRSTVWXZ"
)

// hashToken é o que o banco guarda: o valor sorteado nunca é gravado.
func hashToken(v string) string {
	sum := sha256.Sum256([]byte(v))
	return hex.EncodeToString(sum[:])
}

// randomToken sorteia 32 bytes em base64url.
func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// newUserCode sorteia XXXX-XXXX com as 20 letras do alfabeto, sem viés de módulo.
func newUserCode() (string, error) {
	var out [9]byte
	for i := 0; i < 9; {
		if i == 4 {
			out[i] = '-'
			i++
			continue
		}
		var b [1]byte
		if _, err := rand.Read(b[:]); err != nil {
			return "", err
		}
		if b[0] >= 240 { // 240 = 12 * 20: descarta o resto para não pesar o sorteio
			continue
		}
		out[i] = userCodeAlphabet[int(b[0])%len(userCodeAlphabet)]
		i++
	}
	return string(out[:]), nil
}

// deviceStart abre um pedido de login de dispositivo (sem autenticação).
func (s *server) deviceStart(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !s.auth.PermiteInicioDispositivo(ClientIP(r, s.deps.TrustedProxies)) {
		writeError(w, http.StatusTooManyRequests, msgMuitosPedidos)
		return
	}
	deviceCode, err := randomToken()
	if err != nil {
		fail(w, err, "")
		return
	}
	now := s.deps.Now()
	// user_code repetido também volta como conflito: sorteia outro algumas vezes.
	for range 5 {
		uc, err := newUserCode()
		if err != nil {
			fail(w, err, "")
			return
		}
		err = s.st.StartDeviceCode(hashToken(deviceCode), uc, in.Name, now, now.Add(codeTTL))
		switch {
		case err == nil:
			writeJSON(w, http.StatusOK, map[string]any{
				"device_code": deviceCode,
				"user_code":   uc,
				"verify_url":  s.deps.PublicURL + "/dispositivo?codigo=" + uc,
				"interval":    pollInterval,
				"expires_in":  int(codeTTL / time.Second),
			})
			return
		case errors.Is(err, store.ErrConflict):
			continue
		default:
			fail(w, err, "")
			return
		}
	}
	writeError(w, http.StatusTooManyRequests, msgCodigosCheios)
}

func (s *server) deviceCodeInfo(w http.ResponseWriter, r *http.Request, me store.Member) {
	name, err := s.st.DeviceCodeInfo(r.PathValue("user_code"), s.deps.Now())
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, msgCodigoInvalid)
		return
	}
	if err != nil {
		fail(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"name": name})
}

func (s *server) deviceApprove(w http.ResponseWriter, r *http.Request, me store.Member) {
	var in struct {
		UserCode string `json:"user_code"`
	}
	if !decode(w, r, &in) {
		return
	}
	err := s.st.ApproveDeviceCode(in.UserCode, me.ID, s.deps.Now())
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, msgCodigoInvalid)
		return
	}
	if err != nil {
		fail(w, err, "")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// deviceToken troca o device_code aprovado pelo token do dispositivo (sem
// autenticação: o device_code é o segredo).
func (s *server) deviceToken(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DeviceCode string `json:"device_code"`
	}
	if !decode(w, r, &in) {
		return
	}
	token, err := randomToken()
	if err != nil {
		fail(w, err, "")
		return
	}
	dev, me, err := s.st.ExchangeDeviceCode(hashToken(in.DeviceCode), hashToken(token), s.deps.Now())
	switch {
	case errors.Is(err, store.ErrPending):
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "pendente"})
	case errors.Is(err, store.ErrGone), errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusGone, msgTokenGone)
	case err != nil:
		fail(w, err, "")
	default:
		writeJSON(w, http.StatusOK, map[string]any{
			"token": token, "device_id": dev.ID,
			"member": map[string]any{"id": me.ID, "name": me.Name, "email": me.Email},
		})
	}
}

func (s *server) listDevices(w http.ResponseWriter, r *http.Request, me store.Member) {
	ds, err := s.st.ListDevices()
	if err != nil {
		fail(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, ds)
}

func (s *server) revokeDevice(w http.ResponseWriter, r *http.Request, me store.Member) {
	id, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("id")), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "não encontrado")
		return
	}
	if err := s.st.RevokeDevice(id, s.deps.Now()); err != nil {
		fail(w, err, "")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
