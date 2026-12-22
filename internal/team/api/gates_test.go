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
