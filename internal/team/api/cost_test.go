package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/team/auth"
	"github.com/nobretech/nobreai-cockpit/internal/team/scrum"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

// cardComCusto pareia um dispositivo do Beto e sobe um retrato com a coluna col,
// Dev.CostUSD = custo e uma sessão com tokens e o mesmo custo. Devolve a chave e o token.
func (e *env) cardComCusto(col domain.Column, custo *float64) (string, tokenResp) {
	e.t.Helper()
	tk := e.pareia("nb")
	s := retrato(e.proj.ID)
	s.Column = col
	s.Dev.CostUSD = custo
	n := func(v int64) *int64 { return &v }
	s.Dev.Sessions = []syncproto.Session{{
		Agent: "claude", Model: "opus", StartedAt: time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC), DurationS: 60,
		Input: n(10), Output: n(20), CacheRead: n(5), CacheWrite: n(1), CostUSD: custo,
	}}
	rr := e.bearer("PUT", "/api/sync/v1/cards/1", tk.Token, s)
	if rr.Code != 200 {
		e.t.Fatalf("push: %d %s", rr.Code, rr.Body)
	}
	return jsonOf[syncproto.PushResult](e.t, rr).Key, tk
}

// terceiro cria o membro Caio e devolve o cookie dele.
func (e *env) terceiro() *http.Cookie {
	e.t.Helper()
	hash, err := auth.HashPassword("senha-segura-1")
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.st.CreateMember("c@x.com", "Caio", "membro", hash, time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)); err != nil {
		e.t.Fatal(err)
	}
	return e.login("c@x.com")
}

func f64(v float64) *float64 { return &v }

type cardJSON struct {
	Key string `json:"key"`
	Dev struct {
		CostUSD        *float64 `json:"cost_usd"`
		CostRestricted bool     `json:"cost_restricted"`
		Sessions       []struct {
			Agent          string   `json:"agent"`
			DurationS      int64    `json:"duration_s"`
			Input          *int64   `json:"input"`
			Output         *int64   `json:"output"`
			CacheRead      *int64   `json:"cache_read"`
			CacheWrite     *int64   `json:"cache_write"`
			CostUSD        *float64 `json:"cost_usd"`
			CostRestricted *bool    `json:"cost_restricted"` // ponteiro: a chave tem de existir
		} `json:"sessions"`
	} `json:"dev"`
}

// cardsDe lê o card pelo GET de detalhe e pela lista, com o cookie c.
func (e *env) cardsDe(c *http.Cookie, key string) []cardJSON {
	e.t.Helper()
	rr := e.do("GET", "/api/cards/"+key, nil, c, true)
	if rr.Code != 200 {
		e.t.Fatalf("detalhe: %d %s", rr.Code, rr.Body)
	}
	out := []cardJSON{jsonOf[struct{ Card cardJSON }](e.t, rr).Card}
	rr = e.do("GET", "/api/cards", nil, c, true)
	if rr.Code != 200 {
		e.t.Fatalf("lista: %d %s", rr.Code, rr.Body)
	}
	for _, x := range jsonOf[[]cardJSON](e.t, rr) {
		if x.Key == key {
			out = append(out, x)
		}
	}
	if len(out) != 2 {
		e.t.Fatalf("card %s não veio na lista", key)
	}
	return out
}

func (cj cardJSON) vazou(t *testing.T, onde string) {
	t.Helper()
	if cj.Dev.CostUSD != nil || !cj.Dev.CostRestricted || len(cj.Dev.Sessions) != 1 {
		t.Fatalf("%s: dev = %+v", onde, cj.Dev)
	}
	x := cj.Dev.Sessions[0]
	if x.Input != nil || x.Output != nil || x.CacheRead != nil || x.CacheWrite != nil || x.CostUSD != nil || x.CostRestricted == nil || !*x.CostRestricted {
		t.Fatalf("%s: sessão = %+v", onde, x)
	}
}

func TestCusto_DonoEAdminVeem(t *testing.T) {
	e := novoEnv(t)
	key, _ := e.cardComCusto(domain.EmAndamento, f64(1.5))
	for nome, c := range map[string]*http.Cookie{"Beto": e.membroC, "Ana": e.adminC} {
		for _, cj := range e.cardsDe(c, key) {
			s := cj.Dev.Sessions
			if cj.Dev.CostUSD == nil || *cj.Dev.CostUSD != 1.5 || cj.Dev.CostRestricted ||
				len(s) != 1 || s[0].Input == nil || *s[0].Input != 10 || s[0].CostRestricted == nil || *s[0].CostRestricted {
				t.Fatalf("%s: dev = %+v", nome, cj.Dev)
			}
		}
	}
}

func TestCusto_OutroMembroRecebeRestrito(t *testing.T) {
	e := novoEnv(t)
	key, _ := e.cardComCusto(domain.EmAndamento, f64(1.5))
	for _, cj := range e.cardsDe(e.terceiro(), key) {
		cj.vazou(t, "Caio")
		if s := cj.Dev.Sessions[0]; s.Agent != "claude" || s.DurationS != 60 {
			t.Fatalf("perdeu o resto da sessão: %+v", s)
		}
	}
}

func TestCusto_TokensSemCustoNaoVazam(t *testing.T) {
	e := novoEnv(t)
	key, _ := e.cardComCusto(domain.EmAndamento, nil)
	for _, cj := range e.cardsDe(e.terceiro(), key) {
		cj.vazou(t, "Caio")
	}
}

func TestCusto_NaoCompartilhadoSemMarca(t *testing.T) {
	e := novoEnv(t)
	key, tk := e.cardComCusto(domain.EmAndamento, nil)
	// o dev não compartilha nem os tokens
	s := retrato(e.proj.ID)
	s.Dev.Sessions = []syncproto.Session{{Agent: "claude", Model: "opus", StartedAt: time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC), DurationS: 60}}
	if rr := e.bearer("PUT", "/api/sync/v1/cards/1", tk.Token, s); rr.Code != 200 {
		t.Fatalf("push: %d %s", rr.Code, rr.Body)
	}
	for _, cj := range e.cardsDe(e.membroC, key) {
		if cj.Dev.CostUSD != nil || cj.Dev.CostRestricted || cj.Dev.Sessions[0].CostRestricted == nil || *cj.Dev.Sessions[0].CostRestricted || cj.Dev.Sessions[0].Input != nil {
			t.Fatalf("dev = %+v", cj.Dev)
		}
	}
}

func TestCusto_RespostasDeMutacaoFiltradas(t *testing.T) {
	e := novoEnv(t)
	caio := e.terceiro()
	do := func(method, path string, body any) cardJSON {
		t.Helper()
		rr := e.do(method, path, body, caio, true)
		if rr.Code != 200 {
			t.Fatalf("%s %s: %d %s", method, path, rr.Code, rr.Body)
		}
		var env struct {
			Card *cardJSON `json:"card"`
			cardJSON
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
			t.Fatal(err)
		}
		if env.Card != nil {
			return *env.Card
		}
		return env.cardJSON
	}

	k1, _ := e.cardComCusto(domain.EmAndamento, f64(1.5))
	do("PATCH", "/api/cards/"+k1, map[string]string{"title": "X"}).vazou(t, "patch")

	k2, _ := e.cardComCusto(domain.Revisao, f64(1.5))
	do("POST", "/api/cards/"+k2+"/approve", nil).vazou(t, "approve")

	k3, _ := e.cardComCusto(domain.Revisao, f64(1.5))
	do("POST", "/api/cards/"+k3+"/return", map[string]string{"question": "por quê?"}).vazou(t, "return")

	k4, tk := e.cardComCusto(domain.EmAndamento, f64(1.5))
	if rr := e.bearer("POST", "/api/sync/v1/unlink", tk.Token, map[string]int64{"project_id": e.proj.ID}); rr.Code != 204 {
		t.Fatalf("unlink: %d %s", rr.Code, rr.Body)
	}
	do("POST", "/api/cards/"+k4+"/cancel", nil).vazou(t, "cancel")
}

func TestCusto_DonoContinuaVendoDepoisDeRevogar(t *testing.T) {
	e := novoEnv(t)
	key, tk := e.cardComCusto(domain.EmAndamento, f64(1.5))
	if rr := e.adm("POST", "/api/devices/"+itoa(tk.DeviceID)+"/revoke", nil); rr.Code != 204 {
		t.Fatalf("revoke: %d %s", rr.Code, rr.Body)
	}
	for _, cj := range e.cardsDe(e.membroC, key) {
		if cj.Dev.CostUSD == nil || *cj.Dev.CostUSD != 1.5 || cj.Dev.CostRestricted {
			t.Fatalf("Beto perdeu o custo: %+v", cj.Dev)
		}
	}
	for _, cj := range e.cardsDe(e.terceiro(), key) {
		cj.vazou(t, "Caio")
	}
}

func TestCusto_CardDaWebSemMarca(t *testing.T) {
	e := novoEnv(t)
	key := e.novoCard("da web").Key
	for _, cj := range e.cardsDe(e.terceiro(), key) {
		if cj.Dev.CostRestricted || cj.Dev.CostUSD != nil {
			t.Fatalf("dev = %+v", cj.Dev)
		}
	}
}

func TestCusto_FiltroUsaAPoliticaInjetada(t *testing.T) {
	e := novoEnvDeps(t, func(d *Deps) {
		d.Can = func(me scrum.Member, a scrum.Action, alvo scrum.Alvo) error {
			if a == scrum.VerCusto {
				return errNegado
			}
			return nil
		}
	})
	key, _ := e.cardComCusto(domain.EmAndamento, f64(1.5))
	for _, cj := range e.cardsDe(e.adminC, key) {
		cj.vazou(t, "Ana")
	}
}

var errNegado = errors.New("negado")
