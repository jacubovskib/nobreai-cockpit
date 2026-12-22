package api

import (
	"strings"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/team/store"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

func TestGatePendenteSobeNoRetrato(t *testing.T) {
	e := novoEnv(t)
	tk := e.pareia("nb")
	gate := func(digest string, version int64, pending ...string) *syncproto.Orchestration {
		return &syncproto.Orchestration{Gate: &syncproto.Gate{RunID: 3, Step: "arch", Title: "Arquitetura", Version: version,
			Digest: strings.Repeat(digest, 64), Roles: []string{"produto", "tecnologia"}, Pending: pending, Summary: "Contrato da API de convites."}}
	}
	push := func(o *syncproto.Orchestration) int {
		s := retrato(e.proj.ID)
		s.Orchestration = o
		return e.bearer("PUT", "/api/sync/v1/cards/7", tk.Token, s).Code
	}
	list := func() []store.Gate { return jsonOf[[]store.Gate](t, e.mem("GET", "/api/gates", nil)) }

	wantErr(t, e.do("GET", "/api/gates", nil, nil, true), 401, "")
	if push(nil) != 200 || len(list()) != 0 {
		t.Fatal("retrato sem orquestração não cria decisão")
	}
	if push(gate("a", 4, "produto", "tecnologia")) != 200 {
		t.Fatal("envio do gate")
	}
	got := list()
	if len(got) != 1 || got[0].CardKey != "PRD-1" || got[0].CardTitle != "Login" || got[0].RunID != 3 || got[0].Step != "arch" ||
		got[0].Version != 4 || strings.Join(got[0].Pending, ",") != "produto,tecnologia" || got[0].Summary == "" {
		t.Fatalf("lista = %+v", got)
	}
	id, updated := got[0].ID, got[0].UpdatedAt

	// Reenvio idêntico não cria linha nem mexe na existente.
	push(gate("a", 4, "produto", "tecnologia"))
	if got = list(); len(got) != 1 || got[0].ID != id || !got[0].UpdatedAt.Equal(updated) {
		t.Fatalf("reenvio = %+v", got)
	}
	// Aprovação parcial: mesma entrega, versão nova e um papel a menos.
	push(gate("a", 5, "tecnologia"))
	if got = list(); len(got) != 1 || got[0].ID != id || got[0].Version != 5 || strings.Join(got[0].Pending, ",") != "tecnologia" {
		t.Fatalf("parcial = %+v", got)
	}
	// Retrato atrasado, de versão anterior, não desfaz a parcial.
	push(gate("a", 4, "produto", "tecnologia"))
	if got = list(); got[0].Version != 5 {
		t.Fatalf("versão antiga venceu: %+v", got)
	}
	// Retrato de nobred antigo, sem o campo, não encerra nada.
	if push(nil); len(list()) != 1 {
		t.Fatal("retrato sem o campo encerrou a decisão")
	}
	// Entrega nova encerra a anterior.
	push(gate("b", 7, "produto", "tecnologia"))
	if got = list(); len(got) != 1 || got[0].ID == id || got[0].Digest != strings.Repeat("b", 64) {
		t.Fatalf("entrega nova = %+v", got)
	}
	// Sem decisão pendente no local, a do servidor é encerrada.
	push(&syncproto.Orchestration{})
	if len(list()) != 0 {
		t.Fatal("decisão continuou pendente")
	}
	// A mesma decisão reenviada volta a ficar pendente (execução retomada).
	push(gate("b", 7, "produto", "tecnologia"))
	if len(list()) != 1 {
		t.Fatal("decisão retomada não voltou")
	}

	// Gate malformado recusa o envio inteiro e não toca no card.
	for nome, o := range map[string]*syncproto.Orchestration{
		"hash":     {Gate: &syncproto.Gate{RunID: 3, Step: "arch", Version: 8, Digest: "abc", Roles: []string{"produto"}, Pending: []string{"produto"}}},
		"papel":    {Gate: &syncproto.Gate{RunID: 3, Step: "arch", Version: 8, Digest: strings.Repeat("c", 64), Roles: []string{"financeiro"}, Pending: []string{"financeiro"}}},
		"pendente": {Gate: &syncproto.Gate{RunID: 3, Step: "arch", Version: 8, Digest: strings.Repeat("c", 64), Roles: []string{"produto"}, Pending: []string{"tecnologia"}}},
	} {
		s := retrato(e.proj.ID)
		s.Dev.WhereStopped = "não pode gravar"
		s.Orchestration = o
		if rr := e.bearer("PUT", "/api/sync/v1/cards/7", tk.Token, s); rr.Code != 400 {
			t.Fatalf("%s: %d %s", nome, rr.Code, rr.Body)
		}
	}
	if c := jsonOf[struct{ Card store.Card }](t, e.mem("GET", "/api/cards/PRD-1", nil)).Card; c.Dev.WhereStopped != "no handler" {
		t.Fatalf("card gravado com gate inválido: %q", c.Dev.WhereStopped)
	}
}

func TestDecidirGateEDescerAoDispositivo(t *testing.T) {
	e := novoEnv(t)
	tk := e.pareia("nb")
	digest := strings.Repeat("a", 64)
	push := func(version int64, pending ...string) {
		t.Helper()
		s := retrato(e.proj.ID)
		s.Orchestration = &syncproto.Orchestration{Gate: &syncproto.Gate{RunID: 3, Step: "arch", Title: "Arquitetura", Version: version,
			Digest: digest, Roles: []string{"produto", "tecnologia"}, Pending: pending, Summary: "Contrato."}}
		if rr := e.bearer("PUT", "/api/sync/v1/cards/7", tk.Token, s); rr.Code != 200 {
			t.Fatalf("push: %d %s", rr.Code, rr.Body)
		}
	}
	roles := func(id int64, rs ...string) {
		t.Helper()
		if rr := e.adm("PUT", "/api/members/"+itoa(id)+"/approval-roles", map[string]any{"roles": rs}); rr.Code != 200 {
			t.Fatalf("papéis: %d %s", rr.Code, rr.Body)
		}
	}
	gates := func() []store.Gate { return jsonOf[[]store.Gate](t, e.mem("GET", "/api/gates", nil)) }
	down := func() []syncproto.GateDecision {
		return jsonOf[[]syncproto.GateDecision](t, e.bearer("GET", "/api/sync/v1/decisions", tk.Token, nil))
	}
	push(4, "produto", "tecnologia")
	url := "/api/gates/" + itoa(gates()[0].ID) + "/decisions"
	body := func(role, action, comment string) map[string]any {
		return map[string]any{"role": role, "action": action, "digest": digest, "comment": comment}
	}

	// Sem o papel, ninguém decide: nem membro comum, nem admin.
	wantErr(t, e.mem("POST", url, body("produto", "approve", "")), 403, "você não tem o papel exigido para esta ação")
	wantErr(t, e.adm("POST", url, body("tecnologia", "approve", "")), 403, "você não tem o papel exigido para esta ação")
	roles(e.membro.ID, "produto")
	roles(e.admin.ID, "tecnologia")
	// Ter um papel não autoriza decidir por outro.
	wantErr(t, e.mem("POST", url, body("tecnologia", "approve", "")), 403, "")
	wantErr(t, e.mem("POST", url, body("negocio", "approve", "")), 409, "este papel não está pendente")
	wantErr(t, e.mem("POST", url, map[string]any{"role": "produto", "action": "approve", "digest": strings.Repeat("b", 64)}), 409, "a entrega mudou; recarregue antes de decidir")
	wantErr(t, e.mem("POST", url, body("produto", "adjust", " ")), 400, "pedir ajuste exige justificativa")
	wantErr(t, e.mem("POST", url, body("produto", "recusar", "")), 400, "ação desconhecida")
	wantErr(t, e.mem("POST", "/api/gates/999/decisions", body("produto", "approve", "")), 404, "")
	if len(down()) != 0 {
		t.Fatal("recusa não pode gerar decisão")
	}

	got := jsonOf[[]store.Gate](t, e.mem("POST", url, body("produto", "approve", "")))
	if len(got) != 1 || len(got[0].Decisions) != 1 || got[0].Decisions[0].MemberName != e.membro.Name || strings.Join(got[0].Missing, ",") != "tecnologia" {
		t.Fatalf("depois de Produto = %+v", got)
	}
	wantErr(t, e.mem("POST", url, body("produto", "approve", "")), 409, "este papel já decidiu")

	// O reenvio do retrato pelo nobred não desfaz a decisão ainda não entregue.
	push(4, "produto", "tecnologia")
	if got = gates(); len(got[0].Decisions) != 1 || strings.Join(got[0].Missing, ",") != "tecnologia" {
		t.Fatalf("reenvio desfez a decisão: %+v", got)
	}
	ds := down()
	if len(ds) != 1 || ds[0].LocalID != 7 || ds[0].RunID != 3 || ds[0].Step != "arch" || ds[0].Digest != digest ||
		ds[0].Role != "produto" || ds[0].Action != "approve" || ds[0].MemberID != e.membro.ID {
		t.Fatalf("descida = %+v", ds)
	}

	// Papel revogado entre a decisão e a descida: a decisão some e o papel volta a ficar em aberto.
	roles(e.membro.ID)
	if len(down()) != 0 {
		t.Fatal("decisão de papel revogado desceu")
	}
	if got = gates(); len(got[0].Decisions) != 0 || strings.Join(got[0].Missing, ",") != "produto,tecnologia" {
		t.Fatalf("papel não voltou: %+v", got)
	}
	roles(e.membro.ID, "produto")
	e.mem("POST", url, body("produto", "adjust", "Falta o caso de convite repetido."))
	ds = down()
	if len(ds) != 1 || ds[0].Action != "adjust" || ds[0].Comment != "Falta o caso de convite repetido." {
		t.Fatalf("ajuste = %+v", ds)
	}

	// Confirmação: só o dispositivo dono, e uma vez confirmada a decisão para de descer.
	outro := e.pareia("outro")
	ack := "/api/sync/v1/decisions/" + itoa(ds[0].ID)
	wantErr(t, e.bearer("POST", ack, outro.Token, syncproto.GateDecisionAck{Outcome: "applied"}), 404, "")
	wantErr(t, e.bearer("POST", ack, tk.Token, syncproto.GateDecisionAck{Outcome: "talvez"}), 400, "resultado desconhecido")
	if len(jsonOf[[]syncproto.GateDecision](t, e.bearer("GET", "/api/sync/v1/decisions", outro.Token, nil))) != 0 {
		t.Fatal("outro dispositivo recebeu a decisão")
	}
	for range 2 {
		if rr := e.bearer("POST", ack, tk.Token, syncproto.GateDecisionAck{Outcome: "applied"}); rr.Code != 204 {
			t.Fatalf("ack: %d %s", rr.Code, rr.Body)
		}
	}
	if len(down()) != 0 {
		t.Fatal("decisão confirmada continuou descendo")
	}
	// Decisão já entregue fica no histórico mesmo se o papel for revogado depois.
	roles(e.membro.ID)
	if got = gates(); len(got[0].Decisions) != 1 || !got[0].Decisions[0].Delivered || got[0].Decisions[0].Outcome != "applied" {
		t.Fatalf("histórico = %+v", got)
	}

	// Decisão que chegou tarde não prende o papel: o gate segue em espera e outra pode ser tomada.
	roles(e.admin.ID, "tecnologia")
	if rr := e.adm("POST", url, body("tecnologia", "approve", "")); rr.Code != 200 {
		t.Fatalf("Tecnologia: %d %s", rr.Code, rr.Body)
	}
	primeira := down()
	if len(primeira) != 1 {
		t.Fatalf("descida = %+v", primeira)
	}
	if rr := e.bearer("POST", "/api/sync/v1/decisions/"+itoa(primeira[0].ID), tk.Token, syncproto.GateDecisionAck{Outcome: "stale"}); rr.Code != 204 {
		t.Fatalf("ack vencido: %d", rr.Code)
	}
	if got = gates(); !strings.Contains(strings.Join(got[0].Missing, ","), "tecnologia") {
		t.Fatalf("decisão vencida prendeu o papel: %+v", got[0])
	}
	if rr := e.adm("POST", url, body("tecnologia", "approve", "")); rr.Code != 200 {
		t.Fatalf("nova decisão depois da vencida: %d %s", rr.Code, rr.Body)
	}
	if segunda := down(); len(segunda) != 1 || segunda[0].ID == primeira[0].ID {
		t.Fatalf("a nova decisão precisa de outro id: %+v", segunda)
	}
	// A justificativa tem o mesmo teto em bytes que o nobred aplica: acentos contam mais.
	wantErr(t, e.adm("POST", url, body("tecnologia", "adjust", strings.Repeat("ç", 2001))), 400, "justificativa longa demais")

	// Gate órfão: dispositivo revogado some da lista e não aceita decisão.
	if rr := e.adm("POST", "/api/devices/"+itoa(tk.DeviceID)+"/revoke", nil); rr.Code >= 300 {
		t.Fatalf("revogar: %d %s", rr.Code, rr.Body)
	}
	if len(gates()) != 0 {
		t.Fatal("gate de dispositivo revogado continua listado")
	}
	wantErr(t, e.adm("POST", url, body("tecnologia", "approve", "")), 404, "")
}
