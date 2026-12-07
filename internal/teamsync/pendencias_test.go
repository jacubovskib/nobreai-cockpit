package teamsync

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/store"
)

const rotaLogout = "POST /api/sync/v1/logout"

// revoked diz se o dispositivo do servidor do time foi revogado.
func (e *teamEnv) revoked(id int64) bool {
	e.t.Helper()
	ds, err := e.st.ListDevices()
	must(e.t, err)
	for _, d := range ds {
		if d.ID == id {
			return d.RevokedAt != nil
		}
	}
	e.t.Fatalf("dispositivo %d não existe", id)
	return false
}

// Logout sem rede: o team.json fica sem login e com o logout pendente; quando
// o servidor volta, o worker revoga o dispositivo e apaga o arquivo.
func TestSyncer_LogoutSemRedeFicaPendente(t *testing.T) {
	e := newSyncEnv(t)
	var logs []string
	e.sy.Logf = func(f string, a ...any) { m := fmt.Sprintf(f, a...); logs = append(logs, m); t.Log(m) }
	e.loginWeb()
	c := e.card("Login")
	e.tick()
	old, err := LoadConfig(e.cfgPath)
	must(t, err)

	e.down.Store(true)
	must(t, e.sy.Logout(context.Background()))
	got, err := LoadConfig(e.cfgPath)
	if err != nil || got == nil || got.URL != "" || got.Token != "" || got.DeviceID != 0 || got.Member != (Member{}) ||
		len(got.PendingLogouts) != 1 || got.PendingLogouts[0] != (PendingLogout{URL: old.URL, Token: old.Token}) {
		t.Fatalf("team.json = %+v %v", got, err)
	}
	if info, err := os.Stat(e.cfgPath); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatalf("permissão = %v %v", info.Mode().Perm(), err)
	}
	if s := e.sy.Status(); !s.PendingLogout || s.Connected || s.Revoked || s.URL != "" || s.Member != nil {
		t.Fatalf("status = %+v", s)
	}
	// sem login, a volta não mexe no estado local (nada de "outro servidor")
	e.tick()
	if l, _ := e.local.TeamLinkFor(e.proj.ID); l == nil {
		t.Fatal("ligação apagada")
	}
	if keys, _ := e.local.TeamKeys(); keys[c.ID] == "" {
		t.Fatal("chave apagada")
	}
	// servidor volta: antes da espera não reenvia
	e.down.Store(false)
	e.tick()
	if n := e.hit(rotaLogout); n != 0 {
		t.Fatalf("reenviou antes da espera: %d", n)
	}
	e.clock.Add(5 * time.Second)
	e.tick()
	if !e.revoked(old.DeviceID) {
		t.Fatal("o dispositivo não foi revogado no servidor")
	}
	if c, err := LoadConfig(e.cfgPath); c != nil || err != nil {
		t.Fatalf("team.json continua: %+v %v", c, err)
	}
	if s := e.sy.Status(); s.PendingLogout || s.Connected {
		t.Fatalf("status depois = %+v", s)
	}
	for _, l := range logs {
		if strings.Contains(l, old.Token) {
			t.Fatalf("token no log: %q", l)
		}
	}
}

// Logout pendente, novo login e o servidor volta: o dispositivo antigo é
// revogado, o novo segue ativo e assume os cards que tinha recusado.
func TestSyncer_LogoutPendenteSobreviveANovoLogin(t *testing.T) {
	e := newSyncEnv(t)
	e.loginWeb()
	c := e.card("Login")
	e.tick()
	k1, _ := e.local.TeamKeys()
	old, _ := LoadConfig(e.cfgPath)

	e.force(rotaLogout, 503)
	must(t, e.sy.Logout(context.Background()))
	e.loginWeb() // a volta do login também tenta o logout pendente (503) e o card
	cur, err := LoadConfig(e.cfgPath)
	if err != nil || cur == nil || cur.Token == "" || cur.Token == old.Token || len(cur.PendingLogouts) != 1 || cur.PendingLogouts[0].Token != old.Token {
		t.Fatalf("team.json depois do novo login = %+v %v", cur, err)
	}
	if !e.sy.Status().PendingLogout {
		t.Fatal("status sem o logout pendente")
	}
	// o antigo ainda está ativo: o card foi recusado como de outro dispositivo
	if tc, _ := e.local.TeamCard(c.ID); !strings.Contains(tc.Error, "outro dispositivo") {
		t.Fatalf("erro do card = %q", tc.Error)
	}

	e.force(rotaLogout, 0)
	e.clock.Add(10 * time.Second)
	e.tick()
	if !e.revoked(old.DeviceID) || e.revoked(cur.DeviceID) {
		t.Fatalf("revogados: antigo=%v novo=%v", e.revoked(old.DeviceID), e.revoked(cur.DeviceID))
	}
	after, _ := LoadConfig(e.cfgPath)
	if after == nil || after.Token != cur.Token || len(after.PendingLogouts) != 0 {
		t.Fatalf("team.json = %+v", after)
	}
	tc, _ := e.local.TeamCard(c.ID)
	k2, _ := e.local.TeamKeys()
	srv := e.serverCards()
	if tc.Error != "" || k2[c.ID] != k1[c.ID] || len(srv) != 1 {
		t.Fatalf("erro=%q chave %s -> %s servidor=%d", tc.Error, k1[c.ID], k2[c.ID], len(srv))
	}
	if s, _ := e.st.Card(k1[c.ID]); !s.Synced {
		t.Fatal("card não foi assumido pelo dispositivo novo")
	}
	if s := e.sy.Status(); s.PendingLogout || !s.Connected || s.Rejected != 0 {
		t.Fatalf("status = %+v", s)
	}
}

// Desligamento pendente com o servidor respondendo 500: espera crescente e a
// fila de cards continua subindo.
func TestSyncer_UnlinkPendenteComEsperaNaoTravaFila(t *testing.T) {
	e := newSyncEnv(t)
	e.login()
	outro, err := e.st.CreateProject("Outro", "github.com/org/outro", time.Now())
	must(t, err)
	const rota = "POST /api/sync/v1/unlink"
	e.force(rota, 500)
	if err := e.sy.Unlink(context.Background(), outro.ID); err == nil {
		t.Fatal("500 deveria falhar")
	}
	c := e.card("Login")
	e.tick()
	want := store.PendingUnlink{TeamProjectID: outro.ID, Attempts: 1, NextTryMs: e.clock.Now().Add(5 * time.Second).UnixMilli()}
	if ps, _ := e.local.PendingUnlinks(); len(ps) != 1 || ps[0] != want {
		t.Fatalf("pendentes = %+v, quer %+v", ps, want)
	}
	if keys, _ := e.local.TeamKeys(); keys[c.ID] == "" {
		t.Fatal("o card não subiu na mesma volta")
	}
	if n := e.hit(rota); n != 2 {
		t.Fatalf("avisos = %d", n)
	}
	e.tick() // antes da espera: pula
	if n := e.hit(rota); n != 2 {
		t.Fatalf("reenviou antes da espera: %d", n)
	}
	e.clock.Add(5 * time.Second)
	e.tick()
	want = store.PendingUnlink{TeamProjectID: outro.ID, Attempts: 2, NextTryMs: e.clock.Now().Add(10 * time.Second).UnixMilli()}
	if ps, _ := e.local.PendingUnlinks(); e.hit(rota) != 3 || len(ps) != 1 || ps[0] != want {
		t.Fatalf("segunda falha: avisos=%d pendentes=%+v", e.hit(rota), ps)
	}
	e.force(rota, 0)
	e.clock.Add(10 * time.Second)
	e.tick()
	if ps, _ := e.local.PendingUnlinks(); len(ps) != 0 {
		t.Fatalf("pendentes depois da volta = %+v", ps)
	}
}

// O login grava a URL normalizada (localhost vira 127.0.0.1, sem barra final).
func TestLogin_GravaURLNormalizada(t *testing.T) {
	e := newSyncEnv(t)
	raw := strings.Replace(e.srv.URL, "127.0.0.1", "LOCALHOST", 1) + "/"
	ls, err := e.sy.StartLogin(context.Background(), raw)
	must(t, err)
	must(t, e.st.ApproveDeviceCode(ls.UserCode, e.member.ID, time.Now()))
	e.clock.Add(5 * time.Second)
	e.tick()
	cfg, err := LoadConfig(e.cfgPath)
	if err != nil || cfg == nil || cfg.URL != e.srv.URL {
		t.Fatalf("config = %+v %v, quer %s", cfg, err, e.srv.URL)
	}
}

// Queda longa: a espera do logout pendente chega ao teto de 10 min. O login
// novo prova que o servidor voltou: o logout sai na mesma volta e o card é
// assumido pelo dispositivo novo, sem esperar a espera acabar.
func TestSyncer_LogoutPendenteDepoisDeQuedaLongaSaiNoLogin(t *testing.T) {
	e := newSyncEnv(t)
	e.loginWeb()
	c := e.card("Login")
	e.tick()
	k1, _ := e.local.TeamKeys()
	old, _ := LoadConfig(e.cfgPath)
	e.force(rotaLogout, 503)
	must(t, e.sy.Logout(context.Background()))
	for range 12 {
		e.clock.Add(5 * time.Minute)
		e.tick()
	}
	e.force(rotaLogout, 0)
	e.loginWeb()
	if !e.revoked(old.DeviceID) {
		t.Fatal("o dispositivo antigo não foi revogado na volta do login")
	}
	tc, _ := e.local.TeamCard(c.ID)
	if s, _ := e.st.Card(k1[c.ID]); tc.Error != "" || !s.Synced {
		t.Fatalf("card não assumido na volta do login: erro=%q synced=%v", tc.Error, s.Synced)
	}
	if s := e.sy.Status(); s.PendingLogout || s.Rejected != 0 {
		t.Fatalf("status = %+v", s)
	}
}

// Login de novo sem logout: o token antigo vira logout pendente, o dispositivo
// antigo é revogado e o novo assume os cards, sem recusa.
func TestSyncer_LoginDeNovoSemLogoutRevogaOAntigo(t *testing.T) {
	e := newSyncEnv(t)
	e.loginWeb()
	c := e.card("Login")
	e.tick()
	k1, _ := e.local.TeamKeys()
	old, _ := LoadConfig(e.cfgPath)
	e.loginWeb()
	cur, _ := LoadConfig(e.cfgPath)
	if cur == nil || cur.Token == old.Token || len(cur.PendingLogouts) != 0 {
		t.Fatalf("team.json = %+v", cur)
	}
	if !e.revoked(old.DeviceID) || e.revoked(cur.DeviceID) {
		t.Fatalf("revogados: antigo=%v novo=%v", e.revoked(old.DeviceID), e.revoked(cur.DeviceID))
	}
	tc, _ := e.local.TeamCard(c.ID)
	if s, _ := e.st.Card(k1[c.ID]); tc.Error != "" || !s.Synced || len(e.serverCards()) != 1 {
		t.Fatalf("erro=%q synced=%v servidor=%d", tc.Error, s.Synced, len(e.serverCards()))
	}
	if s := e.sy.Status(); s.Rejected != 0 || s.PendingLogout {
		t.Fatalf("status = %+v", s)
	}
}

// Logout sem login ativo descarta os logouts pendentes (saída quando o
// servidor antigo sumiu de vez) e apaga o team.json.
func TestSyncer_LogoutSemLoginDescartaPendentes(t *testing.T) {
	e := newSyncEnv(t)
	e.loginWeb()
	e.down.Store(true)
	must(t, e.sy.Logout(context.Background()))
	if !e.sy.Status().PendingLogout {
		t.Fatal("logout não ficou pendente")
	}
	must(t, e.sy.Logout(context.Background()))
	if c, err := LoadConfig(e.cfgPath); c != nil || err != nil {
		t.Fatalf("team.json continua: %+v %v", c, err)
	}
	if s := e.sy.Status(); s.PendingLogout {
		t.Fatalf("status = %+v", s)
	}
}

// pendingWithRejected deixa um logout pendente (503) e um card recusado.
func (e *syncEnv) pendingWithRejected() int64 {
	e.t.Helper()
	e.loginWeb()
	c := e.card("Login")
	e.tick()
	must(e.t, e.local.DropFromOutbox(c.ID, "o card PRD-1 pertence a outro dispositivo"))
	e.force(rotaLogout, 503)
	must(e.t, e.sy.Logout(context.Background()))
	return c.ID
}

// 401 no logout pendente: o dispositivo já está revogado. Confirma, tira a
// entrada e devolve os recusados à fila.
func TestSyncer_LogoutPendente401Confirma(t *testing.T) {
	e := newSyncEnv(t)
	id := e.pendingWithRejected()
	e.force(rotaLogout, 401)
	e.clock.Add(5 * time.Second)
	e.tick()
	if c, _ := LoadConfig(e.cfgPath); c != nil {
		t.Fatalf("team.json continua: %+v", c)
	}
	tc, _ := e.local.TeamCard(id)
	if _, _, _, ok := e.outbox(id); tc.Error != "" || !ok {
		t.Fatalf("recusado não voltou à fila: erro=%q na fila=%v", tc.Error, ok)
	}
}

// Outro 4xx final: a entrada sai, mas os recusados ficam como estão.
func TestSyncer_LogoutPendente4xxFinalSaiSemDevolver(t *testing.T) {
	e := newSyncEnv(t)
	id := e.pendingWithRejected()
	e.force(rotaLogout, 403)
	e.clock.Add(5 * time.Second)
	e.tick()
	if c, _ := LoadConfig(e.cfgPath); c != nil {
		t.Fatalf("team.json continua: %+v", c)
	}
	tc, _ := e.local.TeamCard(id)
	if _, _, _, ok := e.outbox(id); tc.Error == "" || ok {
		t.Fatalf("recusado voltou: erro=%q na fila=%v", tc.Error, ok)
	}
}
