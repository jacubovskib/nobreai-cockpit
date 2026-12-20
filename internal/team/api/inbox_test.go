package api

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/team/store"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

type inboxResp struct {
	Items  []store.InboxItem `json:"items"`
	Unread int               `json:"unread"`
}

// avisosParaMembro: o admin cria um card atribuído ao membro e faz duas perguntas
// ao dev; o membro recebe dois avisos e o admin, nenhum.
func avisosParaMembro(e *env) store.Card {
	e.t.Helper()
	now := time.Now()
	c, err := e.st.CreateCard(store.NewCard{ProjectID: &e.proj.ID, Title: "Exportar", AssigneeID: &e.membro.ID}, e.admin.ID, "web", now)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, txt := range []string{"Qual formato?", "Qual limite?"} {
		if _, err := e.st.AddQuestion(c.ID, e.admin.ID, txt, "web", "product", "dev", now); err != nil {
			e.t.Fatal(err)
		}
	}
	return c
}

func TestInboxWeb_ListaSoDoMembroELeConta(t *testing.T) {
	e := novoEnv(t)
	avisosParaMembro(e)
	got := jsonOf[inboxResp](t, e.mem("GET", "/api/inbox", nil))
	if len(got.Items) != 3 || got.Unread != 3 {
		t.Fatalf("membro: %+v", got)
	}
	if got.Items[0].Kind != "question_to_dev" || got.Items[0].CardKey == "" {
		t.Fatalf("item = %+v", got.Items[0])
	}
	adm := jsonOf[inboxResp](t, e.adm("GET", "/api/inbox", nil))
	if len(adm.Items) != 0 || adm.Unread != 0 {
		t.Fatalf("admin: %+v", adm)
	}
	// ler um reduz a contagem; ler tudo zera
	if rr := e.mem("POST", fmt.Sprintf("/api/inbox/%d/read", got.Items[0].ID), nil); rr.Code != http.StatusNoContent {
		t.Fatalf("read: %d %s", rr.Code, rr.Body)
	}
	if got = jsonOf[inboxResp](t, e.mem("GET", "/api/inbox", nil)); got.Unread != 2 || len(got.Items) != 3 {
		t.Fatalf("depois de ler um: %+v", got)
	}
	if rr := e.mem("POST", "/api/inbox/read-all", nil); rr.Code != http.StatusNoContent {
		t.Fatalf("read-all: %d %s", rr.Code, rr.Body)
	}
	if got = jsonOf[inboxResp](t, e.mem("GET", "/api/inbox", nil)); got.Unread != 0 {
		t.Fatalf("depois de ler tudo: %+v", got)
	}
}

func TestInboxWeb_MarcarLidaDeOutroMembro404(t *testing.T) {
	e := novoEnv(t)
	avisosParaMembro(e)
	got := jsonOf[inboxResp](t, e.mem("GET", "/api/inbox", nil))
	wantErr(t, e.adm("POST", fmt.Sprintf("/api/inbox/%d/read", got.Items[0].ID), nil), 404, "")
	wantErr(t, e.mem("POST", "/api/inbox/abc/read", nil), 400, "")
	if again := jsonOf[inboxResp](t, e.mem("GET", "/api/inbox", nil)); again.Unread != 3 {
		t.Fatalf("o aviso de outro membro não pode ser lido: %+v", again)
	}
}

func TestInboxWeb_SemSessaoRecusa(t *testing.T) {
	e := novoEnv(t)
	wantErr(t, e.do("GET", "/api/inbox", nil, nil, true), 401, "")
}

func TestInboxSync_AfterTrazMudancaEExcluiTriagem(t *testing.T) {
	e := novoEnv(t)
	c := avisosParaMembro(e)
	tok := e.pareia("laptop").Token
	// triagem concluída vai ao produto (admin), nunca ao dispositivo do eng
	tr, err := e.st.CreateTriage(c.ID, e.membro.ID, e.admin.ID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.UpdateTriageStatus(tr.ID, e.membro.ID, "done", "ok", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	rr := e.bearer("GET", "/api/sync/v1/inbox", tok, nil)
	if rr.Code != 200 {
		t.Fatalf("GET inbox: %d %s", rr.Code, rr.Body)
	}
	items := jsonOf[[]syncproto.InboxItem](t, rr)
	if len(items) != 3 || items[0].Seq >= items[1].Seq {
		t.Fatalf("items = %+v", items)
	}
	last := items[2].Seq
	if got := jsonOf[[]syncproto.InboxItem](t, e.bearer("GET", fmt.Sprintf("/api/sync/v1/inbox?after=%d", last), tok, nil)); len(got) != 0 {
		t.Fatalf("depois do último seq: %+v", got)
	}
	// a leitura na web volta pela busca seguinte
	web := jsonOf[inboxResp](t, e.mem("GET", "/api/inbox", nil))
	e.mem("POST", fmt.Sprintf("/api/inbox/%d/read", web.Items[0].ID), nil)
	got := jsonOf[[]syncproto.InboxItem](t, e.bearer("GET", fmt.Sprintf("/api/sync/v1/inbox?after=%d", last), tok, nil))
	if len(got) != 1 || got[0].ReadAt == nil || got[0].ID != web.Items[0].ID {
		t.Fatalf("mudança de lida = %+v", got)
	}
	// after inválido vale 0
	if all := jsonOf[[]syncproto.InboxItem](t, e.bearer("GET", "/api/sync/v1/inbox?after=xx", tok, nil)); len(all) != 3 {
		t.Fatalf("after inválido: %+v", all)
	}
}

func TestInboxSync_LerPeloDispositivoAparecePraWeb(t *testing.T) {
	e := novoEnv(t)
	avisosParaMembro(e)
	tok := e.pareia("laptop").Token
	items := jsonOf[[]syncproto.InboxItem](t, e.bearer("GET", "/api/sync/v1/inbox", tok, nil))
	if rr := e.bearer("POST", fmt.Sprintf("/api/sync/v1/inbox/%d/read", items[0].ID), tok, nil); rr.Code != http.StatusNoContent {
		t.Fatalf("read: %d %s", rr.Code, rr.Body)
	}
	if web := jsonOf[inboxResp](t, e.mem("GET", "/api/inbox", nil)); web.Unread != 2 {
		t.Fatalf("web: %+v", web)
	}
	// ler de novo não é erro; id de outro membro é 404
	if rr := e.bearer("POST", fmt.Sprintf("/api/sync/v1/inbox/%d/read", items[0].ID), tok, nil); rr.Code != http.StatusNoContent {
		t.Fatalf("reler: %d", rr.Code)
	}
	wantErr(t, e.bearer("POST", "/api/sync/v1/inbox/99999/read", tok, nil), 404, "")
}

func TestInboxSync_SemTokenRecusa(t *testing.T) {
	e := novoEnv(t)
	wantErr(t, e.bearer("GET", "/api/sync/v1/inbox", "", nil), 401, "")
	wantErr(t, e.bearer("GET", "/api/sync/v1/inbox", "token-invalido", nil), 401, "")
	wantErr(t, e.bearer("POST", "/api/sync/v1/inbox/1/read", "", nil), 401, "")
	// cookie de sessão não vale na rota do dispositivo
	wantErr(t, e.mem("GET", "/api/sync/v1/inbox", nil), 401, "")
}
