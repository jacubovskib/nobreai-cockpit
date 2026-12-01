package api

import (
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/team/auth"
	"github.com/nobretech/nobreai-cockpit/internal/team/store"
)

type tokenResp struct {
	Token    string `json:"token"`
	DeviceID int64  `json:"device_id"`
	Member   struct {
		ID    int64  `json:"id"`
		Name  string `json:"name"`
		Email string `json:"email"`
	} `json:"member"`
}

// pareia faz o fluxo inteiro e devolve o token do dispositivo do membro.
func (e *env) pareia(nome string) tokenResp {
	e.t.Helper()
	rr := e.do("POST", "/api/device/start", map[string]string{"name": nome}, nil, true)
	if rr.Code != 200 {
		e.t.Fatalf("start: %d %s", rr.Code, rr.Body)
	}
	st := jsonOf[map[string]any](e.t, rr)
	uc := st["user_code"].(string)
	dc := st["device_code"].(string)
	if rr := e.mem("POST", "/api/device/approve", map[string]string{"user_code": uc}); rr.Code != 204 {
		e.t.Fatalf("approve: %d %s", rr.Code, rr.Body)
	}
	rr = e.do("POST", "/api/device/token", map[string]string{"device_code": dc}, nil, true)
	if rr.Code != 200 {
		e.t.Fatalf("token: %d %s", rr.Code, rr.Body)
	}
	return jsonOf[tokenResp](e.t, rr)
}

func TestDeviceFlow_HTTP(t *testing.T) {
	e := novoEnv(t)
	rr := e.do("POST", "/api/device/start", map[string]string{"name": "notebook"}, nil, true)
	if rr.Code != 200 {
		t.Fatalf("start: %d %s", rr.Code, rr.Body)
	}
	st := jsonOf[map[string]any](t, rr)
	uc, dc := st["user_code"].(string), st["device_code"].(string)
	if len(uc) != 9 || uc[4] != '-' || len(dc) != 43 {
		t.Fatalf("códigos = %q %q", uc, dc)
	}
	if st["verify_url"] != "https://time.example.com/dispositivo?codigo="+uc || st["interval"] != float64(3) || st["expires_in"] != float64(600) {
		t.Fatalf("start = %v", st)
	}
	// pendente
	rr = e.do("POST", "/api/device/token", map[string]string{"device_code": dc}, nil, true)
	if rr.Code != 202 || jsonOf[map[string]string](t, rr)["status"] != "pendente" {
		t.Fatalf("token pendente: %d %s", rr.Code, rr.Body)
	}
	// info exige membro
	if rr := e.do("GET", "/api/device/code/"+uc, nil, nil, false); rr.Code != 401 {
		t.Fatalf("info sem sessão = %d", rr.Code)
	}
	rr = e.mem("GET", "/api/device/code/"+strings.ToLower(uc), nil)
	if rr.Code != 200 || jsonOf[map[string]string](t, rr)["name"] != "notebook" {
		t.Fatalf("info: %d %s", rr.Code, rr.Body)
	}
	wantErr(t, e.mem("GET", "/api/device/code/BBBB-BBBB", nil), 404, "código vencido ou inválido")
	if rr := e.do("POST", "/api/device/approve", map[string]string{"user_code": uc}, nil, true); rr.Code != 401 {
		t.Fatalf("approve sem sessão = %d", rr.Code)
	}
	wantErr(t, e.mem("POST", "/api/device/approve", map[string]string{"user_code": "BBBB-BBBB"}), 404, "código vencido ou inválido")
	if rr := e.mem("POST", "/api/device/approve", map[string]string{"user_code": uc}); rr.Code != 204 {
		t.Fatalf("approve: %d %s", rr.Code, rr.Body)
	}
	rr = e.do("POST", "/api/device/token", map[string]string{"device_code": dc}, nil, true)
	if rr.Code != 200 {
		t.Fatalf("token: %d %s", rr.Code, rr.Body)
	}
	tk := jsonOf[tokenResp](t, rr)
	if len(tk.Token) != 43 || tk.DeviceID == 0 || tk.Member.ID != e.membro.ID || tk.Member.Email != "m@x.com" || tk.Member.Name != "Beto" {
		t.Fatalf("token = %+v", tk)
	}
	if strings.Contains(rr.Body.String(), "password") {
		t.Fatal("vazou campo do membro")
	}
	wantErr(t, e.do("POST", "/api/device/token", map[string]string{"device_code": dc}, nil, true), 410, "código vencido ou já usado")
	wantErr(t, e.do("POST", "/api/device/token", map[string]string{"device_code": "desconhecido"}, nil, true), 410, "código vencido ou já usado")
}

func TestDeviceStart_SemCSRFOuCookieFunciona(t *testing.T) {
	e := novoEnv(t)
	wantErr(t, e.do("POST", "/api/device/start", map[string]string{"name": "x"}, nil, false), 403, "")
	wantErr(t, e.do("POST", "/api/device/token", map[string]string{"device_code": "x"}, nil, false), 403, "")
	if rr := e.do("POST", "/api/device/start", map[string]string{"name": "x"}, nil, true); rr.Code != 200 {
		t.Fatalf("start = %d", rr.Code)
	}
	wantErr(t, e.do("POST", "/api/device/start", map[string]string{"name": "  "}, nil, true), 400, "")
}

func TestDeviceStart_TetoDePendentes(t *testing.T) {
	e := novoEnv(t)
	// IPs diferentes: o limite por IP não entra na conta do teto.
	start := func(i int) *httptest.ResponseRecorder {
		return postDe(e.h, "198.51.100."+strconv.Itoa(i+1)+":1", "", "/api/device/start", map[string]string{"name": "x"})
	}
	for i := 0; i < store.MaxPendingCodes; i++ {
		if rr := start(i); rr.Code != 200 {
			t.Fatalf("start %d = %d %s", i, rr.Code, rr.Body)
		}
	}
	wantErr(t, start(store.MaxPendingCodes), 429,
		"muitos códigos pendentes; tente de novo em alguns minutos")
}

func TestDevices_AdminOnly(t *testing.T) {
	e := novoEnv(t)
	tk := e.pareia("notebook")
	wantErr(t, e.mem("GET", "/api/devices", nil), 403, "")
	wantErr(t, e.mem("POST", "/api/devices/1/revoke", nil), 403, "")
	rr := e.adm("GET", "/api/devices", nil)
	ds := jsonOf[[]store.Device](t, rr)
	if rr.Code != 200 || len(ds) != 1 || ds[0].ID != tk.DeviceID || ds[0].MemberName != "Beto" {
		t.Fatalf("lista: %d %s", rr.Code, rr.Body)
	}
	if rr := e.adm("POST", "/api/devices/999/revoke", nil); rr.Code != 404 {
		t.Fatalf("revoke inexistente = %d", rr.Code)
	}
	if rr := e.adm("POST", "/api/devices/1/revoke", nil); rr.Code != 204 {
		t.Fatalf("revoke = %d %s", rr.Code, rr.Body)
	}
	// o token revogado deixa de valer
	if rr := e.bearer("POST", "/api/sync/v1/heartbeat", tk.Token, nil); rr.Code != 401 {
		t.Fatalf("heartbeat revogado = %d", rr.Code)
	}
}

func TestDeviceStart_LimitePorIP(t *testing.T) {
	e := novoEnv(t)
	agora := time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)
	a := auth.NewAuth(e.st, func() time.Time { return agora }, false)
	h := New(e.st, a, Deps{Now: func() time.Time { return agora }, PublicURL: "https://time.example.com"})
	start := func(ip string) *httptest.ResponseRecorder {
		return postDe(h, ip+":1", "", "/api/device/start", map[string]string{"name": "x"})
	}
	for i := 0; i < 10; i++ {
		if rr := start("203.0.113.5"); rr.Code != 200 {
			t.Fatalf("pedido %d = %d %s", i, rr.Code, rr.Body)
		}
	}
	wantErr(t, start("203.0.113.5"), 429, "muitos pedidos; tente de novo em alguns minutos")
	if rr := start("203.0.113.6"); rr.Code != 200 {
		t.Fatalf("outro IP = %d", rr.Code)
	}
	agora = agora.Add(10 * time.Minute)
	if rr := start("203.0.113.5"); rr.Code != 200 {
		t.Fatalf("depois de 10 min = %d", rr.Code)
	}
}

// No IPv6 o limite do início do login de dispositivo agrupa como o do login:
// 10 por /64 e 40 por /48.
func TestDeviceStart_LimitePorIPv6(t *testing.T) {
	e := novoEnv(t)
	agora := time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)
	a := auth.NewAuth(e.st, func() time.Time { return agora }, false)
	h := New(e.st, a, Deps{Now: func() time.Time { return agora }, PublicURL: "https://time.example.com"})
	start := func(ip string) *httptest.ResponseRecorder {
		return postDe(h, "["+ip+"]:1", "", "/api/device/start", map[string]string{"name": "x"})
	}
	for i := 0; i < 10; i++ {
		if rr := start("2001:db8:1:0::" + strconv.Itoa(i+1)); rr.Code != 200 {
			t.Fatalf("pedido %d do /64 = %d %s", i, rr.Code, rr.Body)
		}
	}
	wantErr(t, start("2001:db8:1:0:ffff::1"), 429, "muitos pedidos; tente de novo em alguns minutos")
	// mais 30 /64 do mesmo /48 completam os 40 do bloco
	for i := 1; i <= 30; i++ {
		if rr := start("2001:db8:1:" + strconv.FormatInt(int64(i), 16) + "::1"); rr.Code != 200 {
			t.Fatalf("/64 %d = %d %s", i, rr.Code, rr.Body)
		}
	}
	wantErr(t, start("2001:db8:1:ffff::1"), 429, "muitos pedidos; tente de novo em alguns minutos")
	if rr := start("2001:db8:2::1"); rr.Code != 200 {
		t.Fatalf("outro /48 = %d", rr.Code)
	}
}
