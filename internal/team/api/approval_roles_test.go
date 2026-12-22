package api

import (
	"fmt"
	"testing"
)

func TestPapeisDeAprovacao(t *testing.T) {
	e := novoEnv(t)
	ids := map[string]int64{}
	for _, m := range jsonOf[[]map[string]any](t, e.adm("GET", "/api/members", nil)) {
		if got, _ := m["approval_roles"].([]any); got == nil || len(got) != 0 {
			t.Fatalf("membro novo deve vir com lista vazia: %v", m)
		}
		ids[m["role"].(string)] = int64(m["id"].(float64))
	}
	url := fmt.Sprintf("/api/members/%d/approval-roles", ids["membro"])
	set := func(roles ...string) map[string]any { return map[string]any{"roles": roles} }

	wantErr(t, e.mem("PUT", url, set("produto")), 403, "")
	wantErr(t, e.do("PUT", url, set("produto"), nil, true), 401, "")
	wantErr(t, e.adm("PUT", url, set("financeiro")), 400, "papel de aprovação desconhecido: financeiro")
	wantErr(t, e.adm("PUT", "/api/members/999/approval-roles", set("produto")), 404, "")

	// A resposta vem em ordem fixa e sem repetição, qualquer que seja a entrada.
	got := jsonOf[map[string]any](t, e.adm("PUT", url, set("tecnologia", "produto", "produto")))
	if fmt.Sprint(got["approval_roles"]) != "[produto tecnologia]" {
		t.Fatalf("atribuição = %v", got)
	}
	if me := jsonOf[map[string]any](t, e.mem("GET", "/api/me", nil)); fmt.Sprint(me["approval_roles"]) != "[produto tecnologia]" {
		t.Fatalf("/api/me = %v", me)
	}
	// Substitui o conjunto inteiro; lista vazia remove todos.
	if got = jsonOf[map[string]any](t, e.adm("PUT", url, set("negocio"))); fmt.Sprint(got["approval_roles"]) != "[negocio]" {
		t.Fatalf("substituição = %v", got)
	}
	if got = jsonOf[map[string]any](t, e.adm("PUT", url, set())); fmt.Sprint(got["approval_roles"]) != "[]" {
		t.Fatalf("limpeza = %v", got)
	}
	// O admin pode atribuir a si mesmo; papel de aprovação não depende de admin/membro.
	self := fmt.Sprintf("/api/members/%d/approval-roles", ids["admin"])
	if got = jsonOf[map[string]any](t, e.adm("PUT", self, set("tecnologia"))); fmt.Sprint(got["approval_roles"]) != "[tecnologia]" {
		t.Fatalf("admin = %v", got)
	}

	// Membro removido perde os papéis e não pode receber outros.
	e.adm("PUT", url, set("produto"))
	if rr := e.adm("DELETE", fmt.Sprintf("/api/members/%d", ids["membro"]), nil); rr.Code != 204 {
		t.Fatalf("remover: %d %s", rr.Code, rr.Body)
	}
	wantErr(t, e.adm("PUT", url, set("produto")), 404, "")
	var n int
	if err := e.st.DB.QueryRow(`SELECT COUNT(*) FROM member_approval_roles WHERE member_id = ?`, ids["membro"]).Scan(&n); err != nil || n != 0 {
		t.Fatalf("papéis do removido: %d %v", n, err)
	}
}
