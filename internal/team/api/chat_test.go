package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/team/store"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

type stubChatRunner struct {
	out   string
	agent string
	err   error
}

func (s stubChatRunner) Ask(_ context.Context, _ string) (string, string, error) {
	return s.out, s.agent, s.err
}

func TestProductChatAndTriageSyncFlow(t *testing.T) {
	stub := stubChatRunner{
		agent: "agy",
		out:   `{"reply":"Montei o rascunho da história.","draft":{"title":"Exportar pedidos CSV","goal":"Permitir exportar pedidos do mês","done_when":"CSV baixa com filtros","type":"historia","criteria":["Botão visível no topo","Respeita filtro de data"]}}`,
	}
	e := novoEnvDeps(t, func(d *Deps) { d.ChatRunner = stub })

	// 1. Produto conversa no chat e recebe rascunho estruturado.
	rec := e.adm(http.MethodPost, "/api/chat", map[string]any{
		"messages": []ChatMessage{{Role: "user", Content: "Quero exportar pedidos em CSV"}},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/chat: %d %s", rec.Code, rec.Body.String())
	}
	var chatOut ChatResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &chatOut); err != nil {
		t.Fatal(err)
	}
	if chatOut.Draft == nil || chatOut.Draft.Title != "Exportar pedidos CSV" || len(chatOut.Draft.Criteria) != 2 {
		t.Fatalf("rascunho inesperado: %+v", chatOut)
	}

	// 2. Produto dispara o card para o engenheiro Beto (membro).
	rec = e.adm(http.MethodPost, "/api/chat/dispatch", map[string]any{
		"project_id":  e.proj.ID,
		"assignee_id": e.membro.ID,
		"title":       chatOut.Draft.Title,
		"goal":        chatOut.Draft.Goal,
		"done_when":   chatOut.Draft.DoneWhen,
		"type":        chatOut.Draft.Type,
		"criteria":    chatOut.Draft.Criteria,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/chat/dispatch: %d %s", rec.Code, rec.Body.String())
	}
	var disp struct {
		Card   store.Card       `json:"card"`
		Triage store.CardTriage `json:"triage"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &disp); err != nil {
		t.Fatal(err)
	}
	if disp.Card.Key == "" || disp.Triage.Status != "pending" || disp.Triage.AssigneeID != e.membro.ID {
		t.Fatalf("dispatch inesperado: %+v", disp)
	}

	// 3. Dispositivo do Beto busca triagens pendentes.
	betoTok := e.pareia("laptop-beto").Token

	rec = e.bearer(http.MethodGet, "/api/sync/v1/triages", betoTok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET triages Beto: %d %s", rec.Code, rec.Body.String())
	}
	var betoTasks []syncproto.TriageTask
	if err := json.Unmarshal(rec.Body.Bytes(), &betoTasks); err != nil {
		t.Fatal(err)
	}
	if len(betoTasks) != 1 || betoTasks[0].CardKey != disp.Card.Key || len(betoTasks[0].Criteria) != 2 {
		t.Fatalf("triages Beto inesperadas: %+v", betoTasks)
	}

	// 4. Dispositivo do Beto reporta summarizing e depois done com resumo.
	triagePath := "/api/sync/v1/triages/" + strconv.FormatInt(disp.Triage.ID, 10)
	rec = e.bearer(http.MethodPost, triagePath, betoTok, syncproto.TriageUpdate{Status: "summarizing"})
	if rec.Code != http.StatusOK {
		t.Fatalf("POST triage summarizing: %d %s", rec.Code, rec.Body.String())
	}
	rec = e.bearer(http.MethodPost, triagePath, betoTok, syncproto.TriageUpdate{
		Status:  "done",
		Summary: "Arquivos prováveis: internal/orders/export.go. Risco baixo.",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("POST triage done: %d %s", rec.Code, rec.Body.String())
	}

	// 5. Produto consulta GET /api/triages e vê o resumo não lido, depois marca como visto.
	rec = e.adm(http.MethodGet, "/api/triages", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/triages: %d", rec.Code)
	}
	var list []store.CardTriage
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Status != "done" || list[0].SeenByProductAt != nil || list[0].Summary == "" {
		t.Fatalf("lista de triagens inesperada: %+v", list)
	}

	rec = e.adm(http.MethodPost, "/api/triages/"+strconv.FormatInt(disp.Triage.ID, 10)+"/seen", nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("POST /api/triages/seen: %d %s", rec.Code, rec.Body.String())
	}
}
