package knowledge

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// As saídas do Claude em testdata/claude_*.json foram escritas à mão a partir
// da spec (--output-format json), não gravadas de uma execução real.
func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseClaudeOK(t *testing.T) {
	a, cost, err := ParseClaude(readFixture(t, "claude_ok.json"))
	if err != nil {
		t.Fatal(err)
	}
	if a.Situacao != "ok" || !strings.HasPrefix(a.Resposta, "O deploy do ENG") || len(a.Citacoes) != 2 ||
		a.Citacoes[1] != (Citacao{N: 2, Bloco: "b40"}) {
		t.Fatalf("resposta = %+v", a)
	}
	if cost != "12.340 tokens" {
		t.Fatalf("custo = %q", cost)
	}
}

func TestParseClaudeBudget(t *testing.T) {
	_, cost, err := ParseClaude(readFixture(t, "claude_budget.json"))
	if !errors.Is(err, ErrBudget) || err.Error() != "a pergunta passou do limite de custo (Configuração)" {
		t.Fatalf("err = %v", err)
	}
	if cost != "123.000 tokens" {
		t.Fatalf("o custo também sai no erro: %q", cost)
	}
}

func TestParseClaudeOtherError(t *testing.T) {
	_, _, err := ParseClaude(readFixture(t, "claude_error.json"))
	if err == nil || err.Error() != "error_during_execution: API Error: 529 overloaded" {
		t.Fatalf("err = %v", err)
	}
	// errors como texto, ou sem errors: só o subtype.
	_, _, err = ParseClaude([]byte(`{"is_error":true,"subtype":"error_max_turns","errors":"limite de turnos"}`))
	if err == nil || err.Error() != "error_max_turns: limite de turnos" {
		t.Fatalf("errors texto: %v", err)
	}
	// subtype success com is_error: só a mensagem.
	_, _, err = ParseClaude([]byte(`{"is_error":true,"subtype":"success","result":"API Error: 401 sem login"}`))
	if err == nil || err.Error() != "API Error: 401 sem login" {
		t.Fatalf("success com is_error: %v", err)
	}
	_, _, err = ParseClaude([]byte(`{"is_error":true,"subtype":"error_max_turns"}`))
	if err == nil || err.Error() != "error_max_turns" {
		t.Fatalf("sem errors: %v", err)
	}
}

func TestParseClaudeNoStructured(t *testing.T) {
	for name, out := range map[string][]byte{
		"sem structured_output": readFixture(t, "claude_no_structured.json"),
		"structured null":       []byte(`{"is_error":false,"subtype":"success","structured_output":null}`),
		"situacao estranha":     []byte(`{"is_error":false,"structured_output":{"situacao":"talvez","resposta":"x","citacoes":[]}}`),
		"não é JSON":            []byte("Erro: sem conexão"),
		"vazio":                 nil,
		"cortado":               []byte(`{"is_error":false,"structured_output":{"situacao":"ok","respo`),
	} {
		if _, _, err := ParseClaude(out); !errors.Is(err, ErrFormat) || err.Error() != "resposta fora do formato" {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
}

// O custo soma todo número de modelUsage cuja chave termina em Tokens, de
// todos os modelos, com o separador de milhar ".".
func TestParseClaudeCost(t *testing.T) {
	out := `{"is_error":false,"structured_output":{"situacao":"sem_resultado","resposta":"","citacoes":[]},
		"modelUsage":{"a":{"inputTokens":1000000,"outputTokens":234,"contextWindow":200000,"costUSD":1.5},
		"b":{"cacheReadInputTokens":66,"novoCampoTokens":100,"nome":"x"}}}`
	_, cost, err := ParseClaude([]byte(out))
	if err != nil || cost != "1.000.400 tokens" {
		t.Fatalf("custo = %q (%v)", cost, err)
	}
	if _, cost, _ := ParseClaude([]byte(`{"structured_output":{"situacao":"ok","resposta":"","citacoes":[]}}`)); cost != "" {
		t.Fatalf("sem modelUsage = %q", cost)
	}
}

func TestParseKiroLastBlock(t *testing.T) {
	out := "Vou responder.\n```json\n{\"situacao\":\"sem_resultado\",\"resposta\":\"primeiro\",\"citacoes\":[]}\n```\n" +
		"Corrigindo:\n\x1b[32m```json\n{\"situacao\":\"ok\",\"resposta\":\"O deploy é às sextas [1].\",\"citacoes\":[{\"n\":1,\"bloco\":\"b12\"}]}\n```\x1b[0m\n"
	a, err := ParseKiro([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	if a.Situacao != "ok" || a.Resposta != "O deploy é às sextas [1]." || len(a.Citacoes) != 1 || a.Citacoes[0].Bloco != "b12" {
		t.Fatalf("resposta = %+v", a)
	}
}

func TestParseKiroNoBlock(t *testing.T) {
	for name, out := range map[string]string{
		"sem bloco":       "O deploy é às sextas.",
		"bloco sem fim":   "```json\n{\"situacao\":\"ok\",\"resposta\":\"x\",\"citacoes\":[]}",
		"json inválido":   "```json\n{situacao: ok}\n```",
		"situacao errada": "```json\n{\"situacao\":\"sim\",\"resposta\":\"x\",\"citacoes\":[]}\n```",
	} {
		if _, err := ParseKiro([]byte(out)); !errors.Is(err, ErrFormat) {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
}

func TestValidateDropsInvalid(t *testing.T) {
	sent := map[string]int64{}
	a := Answer{Situacao: "ok", Resposta: strings.Repeat("é", 4100)}
	for i := 1; i <= 9; i++ {
		id := fmt.Sprintf("b%d", i)
		sent[id] = int64(i)
		a.Citacoes = append(a.Citacoes, Citacao{N: i, Bloco: id})
	}
	a.Citacoes = append(a.Citacoes[:2], append([]Citacao{{N: 10, Bloco: "b999"}, {N: 1, Bloco: "b3"}}, a.Citacoes[2:]...)...)
	resp, cits, dropped, noCit := Validate(a, sent)
	if dropped != 3 || len(cits) != 8 || noCit {
		t.Fatalf("dropped=%d, %d citações, noCit=%v", dropped, len(cits), noCit)
	}
	for i, c := range cits {
		if c.N != i+1 || c.BlockID != int64(i+1) {
			t.Fatalf("citação %d = %+v", i, c)
		}
	}
	if utf8.RuneCountInString(resp) != 4000 {
		t.Fatalf("resposta com %d runas", utf8.RuneCountInString(resp))
	}
}

func TestValidateNoCitation(t *testing.T) {
	sent := map[string]int64{"b1": 1}
	_, cits, dropped, noCit := Validate(Answer{Situacao: "ok", Resposta: "x [1]", Citacoes: []Citacao{{N: 1, Bloco: "b2"}}}, sent)
	if !noCit || len(cits) != 0 || dropped != 1 || cits == nil {
		t.Fatalf("ok sem citação válida: noCit=%v cits=%v dropped=%d", noCit, cits, dropped)
	}
	if _, _, _, noCit := Validate(Answer{Situacao: "sem_resultado", Resposta: "não há base"}, sent); noCit {
		t.Fatal("sem_resultado sem citação não é resposta sem citação")
	}
	if _, _, dropped, _ := Validate(Answer{Situacao: "ok", Citacoes: []Citacao{{N: 0, Bloco: "b1"}}}, sent); dropped != 1 {
		t.Fatal("n < 1 é descartado")
	}
}
