package api

import (
	"strconv"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/team/store"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

func TestSyncCards_HTTP(t *testing.T) {
	e := novoEnv(t)
	tk := e.pareia("nb")

	// Sem bearer → 401.
	wantErr(t, e.bearer("GET", "/api/sync/v1/cards", "", nil), 401, "dispositivo revogado ou desconhecido")
	// projects inválido → 400.
	wantErr(t, e.bearer("GET", "/api/sync/v1/cards?projects=abc", tk.Token, nil), 400, "projects inválido")

	// Admin cria card atribuído ao membro do dispositivo.
	membro := e.membro.ID
	c, err := e.st.CreateCard(store.NewCard{
		ProjectID: &e.proj.ID, Title: "Card do PM", Goal: "Descer pro dev", AssigneeID: &membro,
	}, e.admin.ID, "web", time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}

	rr := e.bearer("GET", "/api/sync/v1/cards?projects="+strconv.FormatInt(e.proj.ID, 10), tk.Token, nil)
	if rr.Code != 200 {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	cards := jsonOf[[]syncproto.RemoteCard](t, rr)
	if len(cards) != 1 || cards[0].Key != c.Key || cards[0].Title.Value != "Card do PM" {
		t.Fatalf("cards=%+v", cards)
	}
}
