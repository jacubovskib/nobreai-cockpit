package teamsync

import (
	"context"
	"fmt"
	"os"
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
	if info, err := os.Stat(e.cfgPath); err != nil || info.Mode().Perm() != 0o600 {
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
