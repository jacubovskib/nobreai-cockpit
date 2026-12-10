package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

const trelloProjects = `[{"id":7,"name":"api","path":"/w/api"}]`

const trelloEstado = `{"connected":true,
 "board":{"project_id":7,"account_id":3,"board_id":"b1","board_name":"Roadmap","send_enabled":false,"dry_run":true,
  "conflict":"trello","conflict_column":"","conflict_text":"","conflict_people":""},
 "lists":[
  {"project_id":7,"list_id":"l1","name":"A fazer","column":"backlog","primary":true,"closed":false},
  {"project_id":7,"list_id":"l2","name":"Em andamento ✨","column":"em_andamento","primary":false,"closed":false},
  {"project_id":7,"list_id":"l3","name":"Ideias","column":null,"primary":false,"closed":false},
  {"project_id":7,"list_id":"l4","name":"Velha","column":null,"primary":false,"closed":true}],
 "members":[{"project_id":7,"member_id":"m1","username":"ana","full_name":"Ana Souza","assignee":"Ana"},
  {"project_id":7,"member_id":"m2","username":"beto","full_name":"Beto","assignee":""}],
 "linked":12}`

// trelloFake atende o daemon: projetos, estado e, se put != nil, o PUT .../map.
func trelloFake(t *testing.T, estado string, put func(r *http.Request) (int, string)) string {
	return fake(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/projects":
			w.Write([]byte(trelloProjects))
		case "GET /api/projects/7/trello":
			w.Write([]byte(estado))
		case "PUT /api/projects/7/trello/map":
			if put == nil {
				t.Errorf("PUT inesperado")
				return
			}
			code, body := put(r)
			w.WriteHeader(code)
			w.Write([]byte(body))
		default:
			t.Errorf("rota inesperada %s %s", r.Method, r.URL.Path)
		}
	})
}

func TestTrelloStatusSemVinculo(t *testing.T) {
	addr := trelloFake(t, `{"connected":false,"board":null,"lists":[],"members":[],"linked":0}`, nil)
	r := runCLI(t, addr, "", nil, "trello", "status", "--projeto", "7")
	want := "Este projeto ainda não está ligado a um quadro do Trello. Ligue pela tela, em Configuração.\n"
	if r.code != 0 || r.stdout != want {
		t.Fatalf("%+v", r)
	}
}

func TestTrelloStatusMostraContagens(t *testing.T) {
	addr := trelloFake(t, trelloEstado, nil)
	r := runCLI(t, addr, "", nil, "trello", "status", "--projeto", "api")
	if r.code != 0 {
		t.Fatalf("%+v", r)
	}
	for _, want := range []string{"Roadmap", "conta 3", "2 mapeadas", "1 pendente", "12 cards ligados",
		"Envio: desligado", "Ensaio: ligado"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("falta %q em %q", want, r.stdout)
		}
	}
}

func TestTrelloStatusUsaProjetoDoCardDaSessao(t *testing.T) {
	addr := fake(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/me/status":
			w.Write([]byte(`{"session":{},"card":{"key":"NAC-1","project_id":7}}`))
		case "/api/projects/7/trello":
			w.Write([]byte(trelloEstado))
		default:
			t.Errorf("rota inesperada %s", r.URL.Path)
		}
	})
	r := runCLI(t, addr, "", nil, "trello", "status")
	if r.code != 0 || !strings.Contains(r.stdout, "Roadmap") {
		t.Fatalf("%+v", r)
	}
	// Sem card na sessão e sem --projeto: pede o projeto.
	addr = fake(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"session":{},"card":null}`)) })
	r = runCLI(t, addr, "", nil, "trello", "status")
	if r.code != 2 || !strings.Contains(r.err, "--projeto") {
		t.Fatalf("%+v", r)
	}
}

func TestTrelloMapMostraTabelas(t *testing.T) {
	addr := trelloFake(t, trelloEstado, nil)
	r := runCLI(t, addr, "", nil, "trello", "map", "--projeto", "7")
	if r.code != 0 {
		t.Fatalf("%+v", r)
	}
	for _, want := range []string{"A fazer", "backlog", "sim", "Em andamento ✨", "Ideias", "pendente", "ana", "Ana Souza", "beto"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("falta %q em %q", want, r.stdout)
		}
	}
	if strings.Contains(r.stdout, "Velha") {
		t.Errorf("lista fechada não deveria aparecer: %q", r.stdout)
	}
}

func TestTrelloMapAjustaLista(t *testing.T) {
	var got client_mapBody
	addr := trelloFake(t, trelloEstado, func(r *http.Request) (int, string) {
		json.NewDecoder(r.Body).Decode(&got)
		return 200, strings.Replace(trelloEstado, `"column":null,"primary":false,"closed":false`, `"column":"pausado","primary":true,"closed":false`, 1)
	})
	r := runCLI(t, addr, "", nil, "trello", "map", "--projeto", "7", "--lista", "ideias", "--coluna", "pausado", "--principal")
	if r.code != 0 {
		t.Fatalf("%+v", r)
	}
	var l3 *struct {
		ListID  string  `json:"list_id"`
		Column  *string `json:"column"`
		Primary bool    `json:"primary"`
	}
	for i := range got.Lists {
		if got.Lists[i].ListID == "l3" {
			l3 = &got.Lists[i]
		}
	}
	if l3 == nil || l3.Column == nil || *l3.Column != "pausado" || !l3.Primary || len(got.Lists) != 4 || len(got.Members) != 2 {
		t.Fatalf("corpo = %+v", got)
	}
	if string(got.Conflict["default"]) != `"trello"` {
		t.Errorf("conflito não preservado: %v", got.Conflict)
	}
	if !strings.Contains(r.stdout, "pausado") {
		t.Errorf("deveria mostrar a tabela: %q", r.stdout)
	}

	// Membro e "-" tirando a coluna.
	got = client_mapBody{}
	r = runCLI(t, addr, "", nil, "trello", "map", "--projeto", "7", "--membro", "@Beto", "--responsavel", "Beto Lima")
	if r.code != 0 || got.Members[1].MemberID != "m2" || got.Members[1].Assignee != "Beto Lima" {
		t.Fatalf("%+v corpo=%+v", r, got)
	}
	got = client_mapBody{}
	r = runCLI(t, addr, "", nil, "trello", "map", "--projeto", "7", "--lista", "A fazer", "--coluna", "-")
	if r.code != 0 || got.Lists[0].Column != nil {
		t.Fatalf("%+v corpo=%+v", r, got)
	}
	// Lista inexistente: nada vai ao servidor.
	r = runCLI(t, addr, "", nil, "trello", "map", "--projeto", "7", "--lista", "Nada", "--coluna", "backlog")
	if r.code != 1 || !strings.Contains(r.err, "Nada") {
		t.Fatalf("%+v", r)
	}
}

type client_mapBody struct {
	Lists []struct {
		ListID  string  `json:"list_id"`
		Column  *string `json:"column"`
		Primary bool    `json:"primary"`
	} `json:"lists"`
	Members []struct {
		MemberID string `json:"member_id"`
		Assignee string `json:"assignee"`
	} `json:"members"`
	Conflict map[string]json.RawMessage `json:"conflict"`
}

func TestTrelloMapColunaInvalidaMostraErroDoServidor(t *testing.T) {
	addr := trelloFake(t, trelloEstado, func(r *http.Request) (int, string) {
		return 400, `{"error":"coluna inválida: xyz"}`
	})
	r := runCLI(t, addr, "", nil, "trello", "map", "--projeto", "7", "--lista", "Ideias", "--coluna", "xyz")
	if r.code != 1 || r.err != "coluna inválida: xyz\n" {
		t.Fatalf("%+v", r)
	}
}

func TestTrelloSemSubcomandoMostraUso(t *testing.T) {
	r := runCLI(t, "127.0.0.1:1", "", nil, "trello")
	if r.code != 2 || !strings.Contains(r.err, "uso: nobre trello") {
		t.Fatalf("%+v", r)
	}
	r = runCLI(t, "127.0.0.1:1", "", nil, "trello", "xis")
	if r.code != 2 {
		t.Fatalf("%+v", r)
	}
}

func TestTrelloMapPrincipalSoComPedido(t *testing.T) {
	var got client_mapBody
	addr := trelloFake(t, trelloEstado, func(r *http.Request) (int, string) {
		json.NewDecoder(r.Body).Decode(&got)
		return 200, trelloEstado
	})
	primary := func(id string) bool {
		for _, l := range got.Lists {
			if l.ListID == id {
				return l.Primary
			}
		}
		t.Fatalf("lista %s ausente", id)
		return false
	}
	// A fazer (l1) é principal de backlog; remapear sem --principal não a leva principal para a coluna nova.
	if r := runCLI(t, addr, "", nil, "trello", "map", "--projeto", "7", "--lista", "A fazer", "--coluna", "pausado"); r.code != 0 || primary("l1") {
		t.Fatalf("%+v corpo=%+v", r, got)
	}
	// Com --principal, passa a ser.
	if r := runCLI(t, addr, "", nil, "trello", "map", "--projeto", "7", "--lista", "A fazer", "--coluna", "pausado", "--principal"); r.code != 0 || !primary("l1") {
		t.Fatalf("%+v corpo=%+v", r, got)
	}
	// Mantendo a coluna e sem --principal, tira o principal.
	if r := runCLI(t, addr, "", nil, "trello", "map", "--projeto", "7", "--lista", "A fazer", "--coluna", "backlog"); r.code != 0 || primary("l1") {
		t.Fatalf("%+v corpo=%+v", r, got)
	}
}

func TestTrelloMapAjusteSemVinculoSaiComErro(t *testing.T) {
	addr := trelloFake(t, `{"connected":false,"board":null,"lists":[],"members":[],"linked":0}`, nil)
	for _, a := range [][]string{{"--lista", "x", "--coluna", "backlog"}, {"--membro", "ana", "--responsavel", "Ana"}} {
		r := runCLI(t, addr, "", nil, append([]string{"trello", "map", "--projeto", "7"}, a...)...)
		if r.code != 1 || !strings.Contains(r.err, "ainda não está ligado") {
			t.Fatalf("%+v", r)
		}
	}
}
