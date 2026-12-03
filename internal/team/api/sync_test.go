package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/team/store"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

// bearer faz uma requisição de dispositivo (sem cookie).
func (e *env) bearer(method, path, token string, body any) *httptest.ResponseRecorder {
	var rd *strings.Reader
	switch b := body.(type) {
	case nil:
		rd = strings.NewReader("")
	case string:
		rd = strings.NewReader(b)
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			panic(err)
		}
		rd = strings.NewReader(string(raw))
	}
	r := httptest.NewRequest(method, path, rd)
	r.Header.Set("X-Nobre-Team", "1")
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	rr := httptest.NewRecorder()
	e.h.ServeHTTP(rr, r)
	return rr
}

func retrato(projID int64) syncproto.Snapshot {
	at := time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC)
	wsAt := at
	return syncproto.Snapshot{
		ProjectID: projID, LocalKey: "NAC-1", Column: domain.EmAndamento, Live: true,
		Title:    &syncproto.ProductField{Value: "Login", At: at},
		Goal:     &syncproto.ProductField{Value: "Entrar", At: at},
		DoneWhen: &syncproto.ProductField{Value: "Entra", At: at},
		Dev:      syncproto.Dev{WhereStopped: "no handler", WhereStoppedAt: &wsAt},
	}
}

func TestSync_BearerObrigatorio(t *testing.T) {
	e := novoEnv(t)
	tk := e.pareia("nb")
	const msg = "dispositivo revogado ou desconhecido"
	wantErr(t, e.bearer("GET", "/api/sync/v1/projects", "", nil), 401, msg)
	wantErr(t, e.bearer("GET", "/api/sync/v1/projects", "lixo", nil), 401, msg)
	// cookie de membro sem bearer não vale
	wantErr(t, e.do("GET", "/api/sync/v1/projects", nil, e.membroC, true), 401, msg)
	// o token do dispositivo não vale como sessão
	if rr := e.bearer("GET", "/api/me", tk.Token, nil); rr.Code != 401 {
		t.Fatalf("/api/me com bearer = %d", rr.Code)
	}
	rr := e.bearer("GET", "/api/sync/v1/projects", tk.Token, nil)
	ps := jsonOf[[]syncproto.TeamProject](t, rr)
	if rr.Code != 200 || len(ps) != 1 || ps[0].ID != e.proj.ID || ps[0].Name != "Loja" || ps[0].RepoURL != "github.com/org/loja" {
		t.Fatalf("projects: %d %s", rr.Code, rr.Body)
	}
	if rr := e.bearer("POST", "/api/sync/v1/heartbeat", tk.Token, nil); rr.Code != 204 {
		t.Fatalf("heartbeat = %d", rr.Code)
	}
	e.adm("POST", "/api/devices/"+itoa(tk.DeviceID)+"/revoke", nil)
	wantErr(t, e.bearer("GET", "/api/sync/v1/projects", tk.Token, nil), 401, msg)
}

func TestSync_PushCriaEAtualiza(t *testing.T) {
	e := novoEnv(t)
	tk := e.pareia("nb")
	rr := e.bearer("PUT", "/api/sync/v1/cards/7", tk.Token, retrato(e.proj.ID))
	if rr.Code != 200 || jsonOf[syncproto.PushResult](t, rr).Key != "PRD-1" {
		t.Fatalf("push: %d %s", rr.Code, rr.Body)
	}
	rr = e.mem("GET", "/api/cards/PRD-1", nil)
	if rr.Code != 200 {
		t.Fatalf("get: %d %s", rr.Code, rr.Body)
	}
	got := jsonOf[struct{ Card store.Card }](t, rr).Card
	if got.Dev.WhereStopped != "no handler" || !got.Synced || !got.Live || got.Dev.LastSeen == nil || got.Title.Value != "Login" {
		t.Fatalf("card = %+v", got)
	}
	// atualiza o mesmo card
	s := retrato(e.proj.ID)
	s.Title, s.Goal, s.DoneWhen = nil, nil, nil
	s.Dev.WhereStopped = "no teste"
	s.Live = false
	rr = e.bearer("PUT", "/api/sync/v1/cards/7", tk.Token, s)
	if rr.Code != 200 || jsonOf[syncproto.PushResult](t, rr).Key != "PRD-1" {
		t.Fatalf("push 2: %d %s", rr.Code, rr.Body)
	}
	got = jsonOf[struct{ Card store.Card }](t, e.mem("GET", "/api/cards/PRD-1", nil)).Card
	if got.Dev.WhereStopped != "no teste" || got.Live {
		t.Fatalf("card = %+v", got)
	}
	// erros
	s = retrato(999)
	wantErr(t, e.bearer("PUT", "/api/sync/v1/cards/8", tk.Token, s), 404, "")
	s = retrato(e.proj.ID)
	s.Column = "xxx"
	wantErr(t, e.bearer("PUT", "/api/sync/v1/cards/7", tk.Token, s), 400, "")
	wantErr(t, e.bearer("PUT", "/api/sync/v1/cards/abc", tk.Token, retrato(e.proj.ID)), 400, "")
}

func TestSync_IgnoraCampoDesconhecido(t *testing.T) {
	e := novoEnv(t)
	tk := e.pareia("nb")
	body := `{"project_id":` + itoa(e.proj.ID) + `,"local_key":"NAC-1","column":"em_andamento","futuro":1,` +
		`"title":{"value":"T","at":"2026-11-19T09:00:00Z","novo":true},"dev":{"x":1},"questions":[]}`
	rr := e.bearer("PUT", "/api/sync/v1/cards/1", tk.Token, body)
	if rr.Code != 200 {
		t.Fatalf("push: %d %s", rr.Code, rr.Body)
	}
	// as outras rotas continuam estritas
	wantErr(t, e.mem("POST", "/api/device/approve", `{"user_code":"BBBB-BBBB","extra":1}`), 400, "JSON inválido")
	wantErr(t, e.bearer("POST", "/api/sync/v1/unlink", tk.Token, `{"project_id":1,"extra":1}`), 204, "")
}

func TestSync_Unlink(t *testing.T) {
	e := novoEnv(t)
	tk := e.pareia("nb")
	e.bearer("PUT", "/api/sync/v1/cards/7", tk.Token, retrato(e.proj.ID))
	if rr := e.bearer("POST", "/api/sync/v1/unlink", tk.Token, map[string]int64{"project_id": e.proj.ID}); rr.Code != 204 {
		t.Fatalf("unlink = %d %s", rr.Code, rr.Body)
	}
	got := jsonOf[struct{ Card store.Card }](t, e.mem("GET", "/api/cards/PRD-1", nil)).Card
	if got.Synced || got.SyncStoppedAt == nil {
		t.Fatalf("card = %+v", got)
	}
}

func TestSync_Logout(t *testing.T) {
	e := novoEnv(t)
	tk := e.pareia("nb")
	if rr := e.bearer("POST", "/api/sync/v1/logout", tk.Token, nil); rr.Code != 204 {
		t.Fatalf("logout = %d %s", rr.Code, rr.Body)
	}
	wantErr(t, e.bearer("POST", "/api/sync/v1/heartbeat", tk.Token, nil), 401, "dispositivo revogado ou desconhecido")
	ds := jsonOf[[]store.Device](t, e.adm("GET", "/api/devices", nil))
	if len(ds) != 1 || ds[0].RevokedAt == nil {
		t.Fatalf("devices = %+v", ds)
	}
}

func TestCardSincronizado_CancelarETrocarResponsavel409(t *testing.T) {
	e := novoEnv(t)
	tk := e.pareia("nb")
	e.bearer("PUT", "/api/sync/v1/cards/7", tk.Token, retrato(e.proj.ID))
	const msg = "disponível quando a descida chegar (plano 2b)"
	wantErr(t, e.mem("POST", "/api/cards/PRD-1/cancel", nil), 409, msg)
	wantErr(t, e.mem("PATCH", "/api/cards/PRD-1", map[string]any{"assignee_id": e.admin.ID}), 409, msg)
	wantErr(t, e.mem("PATCH", "/api/cards/PRD-1", map[string]any{"assignee_id": nil}), 409, msg)
	// campos de produto continuam editáveis
	if rr := e.mem("PATCH", "/api/cards/PRD-1", map[string]any{"goal": "novo"}); rr.Code != 200 {
		t.Fatalf("patch goal = %d %s", rr.Code, rr.Body)
	}
	// depois do unlink volta ao normal
	e.bearer("POST", "/api/sync/v1/unlink", tk.Token, map[string]int64{"project_id": e.proj.ID})
	if rr := e.mem("POST", "/api/cards/PRD-1/cancel", nil); rr.Code != 200 {
		t.Fatalf("cancel = %d %s", rr.Code, rr.Body)
	}
}

func TestRespostaEmPerguntaDoDispositivo409(t *testing.T) {
	e := novoEnv(t)
	tk := e.pareia("nb")
	s := retrato(e.proj.ID)
	s.Questions = []syncproto.Question{
		{LocalID: 3, Text: "posso?"},
		{LocalID: 4, Text: "inclui cancelados?", AddressedTo: "product"},
	}
	if rr := e.bearer("PUT", "/api/sync/v1/cards/7", tk.Token, s); rr.Code != 200 {
		t.Fatalf("push: %d %s", rr.Code, rr.Body)
	}
	c, _ := e.st.Card("PRD-1")
	qs, _ := e.st.Questions(c.ID)
	if len(qs) != 2 || !qs[0].FromDevice || qs[0].AddressedTo != "dev" || qs[1].AddressedTo != "product" {
		t.Fatalf("qs = %+v", qs)
	}
	// Pergunta do dispositivo ao dev: a resposta só com a descida.
	wantErr(t, e.mem("POST", "/api/questions/"+itoa(qs[0].ID)+"/answer", map[string]string{"answer": "sim"}), 409,
		"disponível quando a descida chegar (plano 2b)")
	// Pergunta do dispositivo a produto: produto responde na web (P6); a resposta fica guardada.
	if rr := e.mem("POST", "/api/questions/"+itoa(qs[1].ID)+"/answer", map[string]string{"answer": "não"}); rr.Code != 200 {
		t.Fatalf("answer produto = %d %s", rr.Code, rr.Body)
	}
	// O próximo retrato, com a pergunta ainda sem resposta no dispositivo, não apaga a da web.
	if rr := e.bearer("PUT", "/api/sync/v1/cards/7", tk.Token, s); rr.Code != 200 {
		t.Fatalf("push 2: %d %s", rr.Code, rr.Body)
	}
	qs, _ = e.st.Questions(c.ID)
	if qs[1].Answer != "não" || qs[1].AnswerOrigin != "web" || qs[1].AnsweredAt == nil {
		t.Fatalf("resposta da web perdida: %+v", qs[1])
	}
	// pergunta comum continua respondível
	q, _ := e.st.AddQuestion(c.ID, e.membro.ID, "e agora?", "web", "product", "dev", time.Now())
	if rr := e.mem("POST", "/api/questions/"+itoa(q.ID)+"/answer", map[string]string{"answer": "ok"}); rr.Code != 200 {
		t.Fatalf("answer = %d %s", rr.Code, rr.Body)
	}
}

func TestSettings_StaleAfterMin(t *testing.T) {
	e := novoEnv(t)
	rr := e.mem("GET", "/api/settings", nil)
	m := jsonOf[map[string]any](t, rr)
	if m["stale_after_min"] != float64(10) {
		t.Fatalf("settings = %v", m)
	}
}

// Sem dispositivo dono ativo (revogado, membro removido, logout), o card deixa
// de travar: o PM troca o responsável e cancela.
func TestCardSemDispositivoAtivo_DestravaResponsavelECancelar(t *testing.T) {
	for _, caso := range []string{"revogar", "remover membro", "logout"} {
		t.Run(caso, func(t *testing.T) {
			e := novoEnv(t)
			tk := e.pareia("nb")
			if rr := e.bearer("PUT", "/api/sync/v1/cards/7", tk.Token, retrato(e.proj.ID)); rr.Code != 200 {
				t.Fatalf("push: %d %s", rr.Code, rr.Body)
			}
			var rr *httptest.ResponseRecorder
			switch caso {
			case "revogar":
				rr = e.adm("POST", "/api/devices/"+itoa(tk.DeviceID)+"/revoke", nil)
			case "remover membro":
				rr = e.adm("DELETE", "/api/members/"+itoa(e.membro.ID), nil)
			default:
				rr = e.bearer("POST", "/api/sync/v1/logout", tk.Token, nil)
			}
			if rr.Code/100 != 2 {
				t.Fatalf("%s: %d %s", caso, rr.Code, rr.Body)
			}
			got := jsonOf[struct{ Card store.Card }](t, e.adm("GET", "/api/cards/PRD-1", nil)).Card
			if got.Synced || got.Live {
				t.Fatalf("card synced=%v live=%v", got.Synced, got.Live)
			}
			if rr := e.adm("PATCH", "/api/cards/PRD-1", map[string]any{"assignee_id": e.admin.ID}); rr.Code != 200 {
				t.Fatalf("trocar responsável = %d %s", rr.Code, rr.Body)
			}
			if rr := e.adm("POST", "/api/cards/PRD-1/cancel", nil); rr.Code != 200 {
				t.Fatalf("cancelar = %d %s", rr.Code, rr.Body)
			}
		})
	}
}

// Chave conhecida de um card de outro dispositivo ativo: 409 com o motivo, sem duplicar.
func TestSync_ChaveDeOutroDispositivo409(t *testing.T) {
	e := novoEnv(t)
	tk1 := e.pareia("nb1")
	if rr := e.bearer("PUT", "/api/sync/v1/cards/7", tk1.Token, retrato(e.proj.ID)); rr.Code != 200 {
		t.Fatalf("push: %d %s", rr.Code, rr.Body)
	}
	tk2 := e.pareia("nb2")
	s := retrato(e.proj.ID)
	s.TeamKey = "PRD-1"
	wantErr(t, e.bearer("PUT", "/api/sync/v1/cards/7", tk2.Token, s), 409, "o card PRD-1 pertence a outro dispositivo")
}

// Um retrato grande (mas dentro dos limites) passa do 1 MiB das outras rotas.
func TestSync_RetratoGrandeCabe(t *testing.T) {
	e := novoEnv(t)
	tk := e.pareia("nb")
	s := retrato(e.proj.ID)
	at := time.Date(2026, 11, 19, 9, 0, 0, 0, time.UTC)
	for range syncproto.MaxListItems {
		s.Dev.Decisions = append(s.Dev.Decisions, syncproto.Decision{
			What: strings.Repeat("<", syncproto.MaxText), Why: strings.Repeat("x", syncproto.MaxText), At: at})
	}
	if rr := e.bearer("PUT", "/api/sync/v1/cards/7", tk.Token, s); rr.Code != 200 {
		t.Fatalf("push grande: %d %.200s", rr.Code, rr.Body)
	}
	// as outras rotas continuam com 1 MiB
	big := `{"user_code":"` + strings.Repeat("B", 2<<20) + `"}`
	wantErr(t, e.mem("POST", "/api/device/approve", big), 413, "corpo grande demais")
}
