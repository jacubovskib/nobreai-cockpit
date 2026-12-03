package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

const cliToken = "tok-NUNCA-NA-TELA-7a3e"

func TestConhecimentoLoginFromStdin(t *testing.T) {
	var got map[string]string
	addr := fake(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method+" "+r.URL.Path != "POST /api/knowledge/login" {
			t.Errorf("rota inesperada %s %s", r.Method, r.URL.Path)
		}
		json.NewDecoder(r.Body).Decode(&got)
		w.Write([]byte(`{"site":"https://exemplo.atlassian.net","account":"Pessoa Exemplo"}`))
	})
	r := runCLI(t, addr, "exemplo.atlassian.net\npessoa@exemplo.com\n"+cliToken+"\n", nil, "conhecimento", "login")
	if r.code != 0 {
		t.Fatalf("%+v", r)
	}
	if got["site"] != "exemplo.atlassian.net" || got["email"] != "pessoa@exemplo.com" || got["token"] != cliToken {
		t.Fatalf("corpo = %v", got)
	}
	if r.stdout != "Conectado a https://exemplo.atlassian.net como Pessoa Exemplo.\n" {
		t.Fatalf("saída = %q", r.stdout)
	}
	if strings.Contains(r.stdout+r.err, cliToken) {
		t.Fatalf("o token apareceu na saída: %q %q", r.stdout, r.err)
	}
}

func TestConhecimentoLoginErrors(t *testing.T) {
	addr := fake(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error":"o Confluence recusou o e-mail ou o token"}`))
	})
	r := runCLI(t, addr, "exemplo.atlassian.net\npessoa@exemplo.com\n"+cliToken+"\n", nil, "conhecimento", "login")
	if r.code != 1 || r.err != "o Confluence recusou o e-mail ou o token\n" || strings.Contains(r.stdout, cliToken) {
		t.Fatalf("%+v", r)
	}
	// Sem as três linhas, nada vai ao daemon.
	called := false
	addr = fake(t, func(w http.ResponseWriter, r *http.Request) { called = true })
	r = runCLI(t, addr, "exemplo.atlassian.net\npessoa@exemplo.com\n", nil, "conhecimento", "login")
	if r.code != 2 || called || !strings.Contains(r.err, "token") {
		t.Fatalf("sem token: %+v called=%v", r, called)
	}
}

func TestConhecimentoStatus(t *testing.T) {
	at := time.Date(2026, 12, 3, 13, 42, 0, 0, time.UTC)
	body := `{"agent":"","agent_bin":"","installed":[],"kiro_asks":false,
		"connection":{"site":"https://exemplo.atlassian.net","account":"Pessoa Exemplo","state":"token_recusado","since":null},
		"last_sweep":{"id":3,"scope":"","status":"ok","started_at":"2026-12-03T13:40:00Z","finished_at":"` + at.Format(time.RFC3339) + `"},
		"pages":1234,"to_review":2}`
	addr := fake(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method+" "+r.URL.Path != "GET /api/knowledge/status" {
			t.Errorf("rota inesperada %s %s", r.Method, r.URL.Path)
		}
		w.Write([]byte(body))
	})
	r := runCLI(t, addr, "", nil, "conhecimento", "status")
	want := "Confluence · https://exemplo.atlassian.net · Pessoa Exemplo · token recusado · atualizado às " +
		at.Local().Format("15:04") + " · 1234 páginas\n"
	if r.code != 0 || r.stdout != want {
		t.Fatalf("%+v\nquer %q", r, want)
	}

	// Sem login nem atualização, e uma página só.
	body = `{"connection":{"site":"","account":"","state":"sem_credencial"},"last_sweep":null,"pages":1}`
	r = runCLI(t, addr, "", nil, "conhecimento", "status")
	if r.code != 0 || r.stdout != "Confluence · sem credencial · nunca atualizado · 1 página\n" {
		t.Fatalf("%+v", r)
	}
	// A última falhou: nada de "atualizado".
	body = `{"connection":{"site":"https://exemplo.atlassian.net","account":"P","state":"sem_conexao"},
		"last_sweep":{"status":"sem_conexao","finished_at":"` + at.Format(time.RFC3339) + `"},"pages":3}`
	r = runCLI(t, addr, "", nil, "conhecimento", "status")
	want = "Confluence · https://exemplo.atlassian.net · P · sem conexão · atualização das " + at.Local().Format("15:04") +
		": sem conexão · 3 páginas\n"
	if r.code != 0 || r.stdout != want {
		t.Fatalf("%+v\nquer %q", r, want)
	}
	body = `{"connection":{"site":"https://exemplo.atlassian.net","account":"P","state":"ok"},"last_sweep":{"status":"rodando"},"pages":0}`
	r = runCLI(t, addr, "", nil, "conhecimento", "status")
	if r.code != 0 || r.stdout != "Confluence · https://exemplo.atlassian.net · P · ok · atualizando agora · 0 páginas\n" {
		t.Fatalf("%+v", r)
	}
}

func TestConhecimentoLogoutAndUpdate(t *testing.T) {
	var calls []string
	addr := fake(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		if r.URL.Path == "/api/knowledge/sweeps" {
			w.Write([]byte(`{"id":9,"scope":"","status":"rodando"}`))
			return
		}
		w.Write([]byte(`{"ok":true}`))
	})
	if r := runCLI(t, addr, "", nil, "conhecimento", "logout"); r.code != 0 || !strings.Contains(r.stdout, "a curadoria fica") {
		t.Fatalf("logout: %+v", r)
	}
	if r := runCLI(t, addr, "", nil, "conhecimento", "atualizar"); r.code != 0 || !strings.Contains(r.stdout, "Atualizando a curadoria") ||
		strings.Contains(r.stdout, "varredura") {
		t.Fatalf("atualizar: %+v", r)
	}
	if strings.Join(calls, ",") != "POST /api/knowledge/logout,POST /api/knowledge/sweeps" {
		t.Fatalf("chamadas = %v", calls)
	}
	if r := runCLI(t, addr, "", nil, "conhecimento", "outro"); r.code != 2 {
		t.Fatalf("subcomando desconhecido: %+v", r)
	}
}

func TestConhecimentoHelp(t *testing.T) {
	r := runCLI(t, "127.0.0.1:1", "", nil, "conhecimento", "--help")
	want := []string{
		"nobre conhecimento login                                entra no Confluence (site, e-mail e API token; o token fica em confluence.json 0600)",
		"nobre conhecimento logout                               apaga a credencial do Confluence (a curadoria fica)",
		"nobre conhecimento status                               mostra site, conta, estado, última atualização e páginas",
		"nobre conhecimento atualizar                            atualiza a curadoria agora",
	}
	if r.code != 0 || !strings.HasPrefix(r.stdout, "Uso:\n") {
		t.Fatalf("%+v", r)
	}
	for _, w := range want {
		if !strings.Contains(r.stdout, w) {
			t.Errorf("ajuda sem %q:\n%s", w, r.stdout)
		}
	}
	if r := runCLI(t, "127.0.0.1:1", "", nil, "help"); !strings.Contains(r.stdout, want[0]) {
		t.Error("usage geral sem nobre conhecimento login")
	}
}

func TestConhecimentoStatusLoosePerms(t *testing.T) {
	addr := fake(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPreconditionFailed)
		w.Write([]byte(`{"error":"confluence.json com permissão aberta; rode chmod 600 /x/confluence.json"}`))
	})
	r := runCLI(t, addr, "", nil, "conhecimento", "status")
	if r.code != 1 || r.err != "confluence.json com permissão aberta; rode chmod 600 /x/confluence.json\n" {
		t.Fatalf("%+v", r)
	}
}
