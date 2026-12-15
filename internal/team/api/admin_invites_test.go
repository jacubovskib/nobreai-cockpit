package api

import (
	"strconv"
	"strings"
	"testing"
)

func TestInvitesListaSoAdmin(t *testing.T) {
	e := novoEnv(t)
	wantErr(t, e.mem("GET", "/api/invites", nil), 403, "")
	wantErr(t, e.do("GET", "/api/invites", nil, nil, false), 401, "")
	if rr := e.adm("GET", "/api/invites", nil); rr.Code != 200 || strings.TrimSpace(rr.Body.String()) != "[]" {
		t.Fatalf("vazia: %d %s", rr.Code, rr.Body)
	}
	e.adm("POST", "/api/invites", map[string]string{"email": "novo@x.com", "role": "membro"})
	lista := jsonOf[[]map[string]any](t, e.adm("GET", "/api/invites", nil))
	if len(lista) != 1 || lista[0]["email"] != "novo@x.com" || lista[0]["role"] != "membro" ||
		lista[0]["id"] == nil || lista[0]["created_at"] == nil || lista[0]["expires_at"] == nil {
		t.Fatalf("lista = %v", lista)
	}
	if _, tem := lista[0]["link"]; tem {
		t.Fatal("a listagem não pode devolver link")
	}
	wantErr(t, e.mem("DELETE", "/api/invites/1", nil), 403, "")
}

func TestRevogaConviteImpedeAceite(t *testing.T) {
	e := novoEnv(t)
	link := jsonOf[map[string]string](t, e.adm("POST", "/api/invites", map[string]string{"email": "novo@x.com", "role": "membro"}))["link"]
	tok := strings.TrimPrefix(link, "https://time.example.com/convite/")
	lista := jsonOf[[]map[string]any](t, e.adm("GET", "/api/invites", nil))
	id := strconv.FormatInt(int64(lista[0]["id"].(float64)), 10)
	if rr := e.adm("DELETE", "/api/invites/"+id, nil); rr.Code != 204 {
		t.Fatalf("revogar: %d %s", rr.Code, rr.Body)
	}
	wantErr(t, e.do("GET", "/api/invites/"+tok, nil, nil, false), 404, "")
	wantErr(t, e.do("POST", "/api/invites/"+tok+"/accept", map[string]string{"name": "Nova", "password": "outra-senha-9"}, nil, true),
		400, "convite inválido ou dados incorretos")
	if l := jsonOf[[]map[string]any](t, e.adm("GET", "/api/invites", nil)); len(l) != 0 {
		t.Fatalf("lista após revogar = %v", l)
	}
}

func TestRevogaConviteInexistente404(t *testing.T) {
	e := novoEnv(t)
	wantErr(t, e.adm("DELETE", "/api/invites/999", nil), 404, "")
	wantErr(t, e.adm("DELETE", "/api/invites/abc", nil), 400, "")
}
