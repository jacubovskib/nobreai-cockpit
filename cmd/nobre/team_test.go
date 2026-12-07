package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/testpath"
)

// runTeam roda o CLI com stdin, opener e cwd injetados e a espera do login curta.
func runTeam(t *testing.T, addr, stdin string, opened *[]string, args ...string) result {
	t.Helper()
	oldE, oldM := teamPollEvery, teamPollMax
	teamPollEvery, teamPollMax = time.Millisecond, 2*time.Second
	t.Cleanup(func() { teamPollEvery, teamPollMax = oldE, oldM })
	var out, errb bytes.Buffer
	c := &cli{in: strings.NewReader(stdin), out: &out, err: &errb,
		getenv: func(k string) string {
			if k == "NOBRE_ADDR" {
				return addr
			}
			return ""
		},
		cwd: func() (string, error) { return testpath.Abs("/w/api"), nil },
		opener: func(u string) error {
			if opened != nil {
				*opened = append(*opened, u)
			}
			return nil
		}}
	t.Setenv("NOBRE_AGENT_PID", "77")
	code := c.run(args)
	return result{code, out.String(), errb.String(), 0}
}

const teamLoginJSON = `{"user_code":"ABCD-EFGH","verify_url":"https://time.example/v","state":"pendente"}`

func TestTeamLogin_AbreNavegadorEEspera(t *testing.T) {
	var polls atomic.Int32
	addr := fake(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /api/team/login":
			var in map[string]string
			json.NewDecoder(r.Body).Decode(&in)
			if in["url"] != "https://time.example" {
				t.Errorf("url = %v", in)
			}
			w.Write([]byte(teamLoginJSON))
		case "GET /api/team":
			if polls.Add(1) < 3 {
				w.Write([]byte(`{"status":{"login":{"state":"pendente"}},"links":[]}`))
				return
			}
			w.Write([]byte(`{"status":{"connected":true,"url":"https://time.example","member":{"name":"Ana"},"login":{"state":"ok"}},"links":[]}`))
		default:
			t.Errorf("rota inesperada %s %s", r.Method, r.URL.Path)
		}
	})
	var opened []string
	r := runTeam(t, addr, "", &opened, "team", "login", "https://time.example")
	if r.code != 0 || polls.Load() != 3 {
		t.Fatalf("%+v polls=%d", r, polls.Load())
	}
	if !strings.Contains(r.stdout, "Abra https://time.example/v e confirme o código ABCD-EFGH.") ||
		!strings.Contains(r.stdout, "Conectado como Ana em https://time.example.") {
		t.Fatalf("saída: %q", r.stdout)
	}
	if len(opened) != 1 || opened[0] != "https://time.example/v" {
		t.Fatalf("opened = %v", opened)
	}
}

func TestTeamLogin_Vencido(t *testing.T) {
	addr := fake(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			w.Write([]byte(teamLoginJSON))
			return
		}
		w.Write([]byte(`{"status":{"login":{"state":"vencido"}},"links":[]}`))
	})
	r := runTeam(t, addr, "", nil, "team", "login", "https://time.example")
	if r.code != 1 || !strings.Contains(r.err, "o código venceu; rode de novo") {
		t.Fatalf("%+v", r)
	}
}

// linkServer simula a prévia e a confirmação do /api/team/link.
func linkServer(t *testing.T, open int, confirmed *map[string]any) string {
	return fake(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/team/link" {
			t.Errorf("rota inesperada %s", r.URL.Path)
		}
		var in map[string]any
		json.NewDecoder(r.Body).Decode(&in)
		if in["path"] != testpath.Abs("/w/api") {
			t.Errorf("path = %v", in["path"])
		}
		if in["confirm"] != true {
			w.Write([]byte(`{"project_name":"api","team_project":{"id":4,"name":"Produto API"},"open_cards":` +
				map[bool]string{true: "3", false: "0"}[open == 3] + `}`))
			return
		}
		if confirmed != nil {
			*confirmed = in
		}
		w.Write([]byte(`{"queued":3}`))
	})
}

func TestTeamLink_PerguntaEConfirma(t *testing.T) {
	var got map[string]any
	r := runTeam(t, linkServer(t, 3, &got), "s\nn\n", nil, "team", "link")
	if r.code != 0 || got["upload_open"] != false || got["confirm"] != true {
		t.Fatalf("%+v got=%v", r, got)
	}
	for _, want := range []string{"Ligar api ao projeto do time Produto API? [s/N]", "Subir os 3 cards abertos? [S/n]", "Ligado. 3 cards na fila."} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("falta %q em %q", want, r.stdout)
		}
	}
	got = nil
	r = runTeam(t, linkServer(t, 3, &got), "sim\n\n", nil, "team", "link")
	if r.code != 0 || got["upload_open"] != true {
		t.Fatalf("padrão da segunda deve ser sim: %+v got=%v", r, got)
	}
}

func TestTeamLink_RecusaSemConfirmar(t *testing.T) {
	var got map[string]any
	r := runTeam(t, linkServer(t, 3, &got), "\n", nil, "team", "link")
	if r.code != 0 || got != nil || strings.Contains(r.stdout, "Ligado.") {
		t.Fatalf("%+v got=%v", r, got)
	}
}

func TestTeamLink_Sim(t *testing.T) {
	var got map[string]any
	r := runTeam(t, linkServer(t, 3, &got), "", nil, "team", "link", "--sim")
	if r.code != 0 || got["upload_open"] != true || strings.Contains(r.stdout, "[s/N]") {
		t.Fatalf("%+v got=%v", r, got)
	}
}

func TestTeamLink_SemCardsAbertosNaoPergunta(t *testing.T) {
	var got map[string]any
	r := runTeam(t, linkServer(t, 0, &got), "s\n", nil, "team", "link", testpath.Abs("/w/api"))
	if r.code != 0 || strings.Contains(r.stdout, "Subir os") || got["upload_open"] != false {
		t.Fatalf("%+v got=%v", r, got)
	}
}

func TestTeamStatus_Formata(t *testing.T) {
	addr := fake(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status":{"connected":true,"url":"https://time.example","member":{"name":"Ana","email":"ana@x.com"},
			"last_contact":"2026-12-01T10:30:00Z","pending":2,"failing":1},
			"links":[{"team_project_name":"Produto API"},{"team_project_name":"Web"}],"share_cost":true}`))
	})
	r := runTeam(t, addr, "", nil, "team", "status")
	if r.code != 0 {
		t.Fatalf("%+v", r)
	}
	for _, want := range []string{"Servidor: https://time.example", "Ana", "ana@x.com", "conectado", "Último contato:",
		"2 pendentes, 1 com erro", "\n  Produto API\n", "\n  Web\n"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("falta %q em %q", want, r.stdout)
		}
	}
}

func TestTeamUnlink(t *testing.T) {
	addr := fake(t, func(w http.ResponseWriter, r *http.Request) {
		var in map[string]string
		json.NewDecoder(r.Body).Decode(&in)
		if r.URL.Path != "/api/team/unlink" || in["path"] != testpath.Abs("/w/api") {
			t.Errorf("%s %v", r.URL.Path, in)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	r := runTeam(t, addr, "", nil, "team", "unlink")
	if r.code != 0 || r.stdout != "Desligado.\n" {
		t.Fatalf("%+v", r)
	}
}

func TestTeamLogout(t *testing.T) {
	addr := fake(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	r := runTeam(t, addr, "", nil, "team", "logout")
	if r.code != 0 || r.stdout != "Desconectado.\n" {
		t.Fatalf("%+v", r)
	}
}

func TestTeam_ErroDaAPIVemComoEstá(t *testing.T) {
	addr := fake(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		w.Write([]byte(`{"error":"rode nobre team login <url> primeiro"}`))
	})
	r := runTeam(t, addr, "", nil, "team", "link", "--sim")
	if r.code != 1 || !strings.Contains(r.err, "rode nobre team login <url> primeiro") {
		t.Fatalf("%+v", r)
	}
}

func TestHelp_TemTeam(t *testing.T) {
	r := runCLI(t, "127.0.0.1:1", "", nil, "help")
	for _, s := range []string{"nobre team login", "nobre team logout", "nobre team link", "nobre team unlink", "nobre team status"} {
		if !strings.Contains(r.stdout, s) {
			t.Errorf("usage sem %q", s)
		}
	}
}

func TestTeamPath_RelativoViraAbsoluto(t *testing.T) {
	var paths []string
	addr := fake(t, func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		json.NewDecoder(r.Body).Decode(&in)
		paths = append(paths, in["path"].(string))
		if r.URL.Path == "/api/team/unlink" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Write([]byte(`{"project_name":"api","team_project":{"id":4,"name":"P"},"open_cards":0}`))
	})
	if r := runTeam(t, addr, "n\n", nil, "team", "link", "."); r.code != 0 {
		t.Fatalf("%+v", r)
	}
	if r := runTeam(t, addr, "", nil, "team", "unlink", "sub"); r.code != 0 {
		t.Fatalf("%+v", r)
	}
	if len(paths) != 2 || paths[0] != testpath.Abs("/w/api") || paths[1] != testpath.Abs("/w/api/sub") {
		t.Fatalf("paths = %v", paths)
	}
}

func TestTeamLogin_ToleraErroPassageiro(t *testing.T) {
	var polls atomic.Int32
	addr := fake(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			w.Write([]byte(teamLoginJSON))
			return
		}
		if polls.Add(1) < 3 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Write([]byte(`{"status":{"connected":true,"url":"https://t","member":{"name":"Ana"},"login":{"state":"ok"}},"links":[]}`))
	})
	r := runTeam(t, addr, "", nil, "team", "login", "https://t")
	if r.code != 0 || !strings.Contains(r.stdout, "Conectado como Ana") {
		t.Fatalf("%+v", r)
	}
}

func TestTeamStatus_MostraRecusados(t *testing.T) {
	addr := fake(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status":{"connected":true,"url":"https://time.example","pending":0,"failing":0,
			"rejected":2,"rejected_reason":"o card PRD-3 pertence a outro dispositivo"},"links":[],"share_cost":true}`))
	})
	r := runTeam(t, addr, "", nil, "team", "status")
	if want := "2 cards recusados pelo servidor do time: o card PRD-3 pertence a outro dispositivo"; r.code != 0 || !strings.Contains(r.stdout, want) {
		t.Fatalf("falta %q em %+v", want, r)
	}
	addr = fake(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status":{"connected":true,"url":"https://time.example"},"links":[],"share_cost":true}`))
	})
	if r := runTeam(t, addr, "", nil, "team", "status"); strings.Contains(r.stdout, "recusad") {
		t.Fatalf("sem recusa mostrou: %q", r.stdout)
	}
}

func TestTeamStatus_MostraLogoutPendente(t *testing.T) {
	const aviso = "logout ainda não chegou ao servidor do time; tentando de novo"
	addr := fake(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status":{"connected":false,"url":"","pending_logout":true},"links":[],"share_cost":true}`))
	})
	if r := runTeam(t, addr, "", nil, "team", "status"); r.code != 0 || !strings.Contains(r.stdout, aviso) {
		t.Fatalf("falta o aviso em %+v", r)
	}
	addr = fake(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status":{"connected":true,"url":"https://time.example","pending_logout":true},"links":[],"share_cost":true}`))
	})
	if r := runTeam(t, addr, "", nil, "team", "status"); !strings.Contains(r.stdout, aviso) || !strings.Contains(r.stdout, "conectado") {
		t.Fatalf("falta o aviso com login em %+v", r)
	}
	addr = fake(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status":{"connected":true,"url":"https://time.example"},"links":[],"share_cost":true}`))
	})
	if r := runTeam(t, addr, "", nil, "team", "status"); strings.Contains(r.stdout, "logout") {
		t.Fatalf("sem pendência mostrou: %q", r.stdout)
	}
}

func TestTeamLogout_Pendente(t *testing.T) {
	addr := fake(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/team" {
			w.Write([]byte(`{"status":{"connected":false,"url":"","pending_logout":true},"links":[],"share_cost":true}`))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	r := runTeam(t, addr, "", nil, "team", "logout")
	want := "Desconectado.\no servidor do time ainda não confirmou; o Cockpit tenta de novo sozinho.\n"
	if r.code != 0 || r.stdout != want {
		t.Fatalf("%+v", r)
	}
}
