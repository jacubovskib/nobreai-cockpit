package knowledge

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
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
	a, cost, err := ParseKiro([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	if cost != "" {
		t.Fatalf("modo texto não tem créditos: %q", cost)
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
		if _, _, err := ParseKiro([]byte(out)); !errors.Is(err, ErrFormat) {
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

// As saídas reais do kiro-cli 3.6.2 com --output-format stream-json
// (Tarefa 15, anonimizadas): resposta ok, citações válidas e créditos.
func TestParseKiroRecorded(t *testing.T) {
	files, err := filepath.Glob("testdata/kiro_stream_*.jsonl")
	if err != nil || len(files) != 3 {
		t.Fatalf("gravações = %v, %v", files, err)
	}
	sent := map[string]int64{"b1": 11, "b2": 12}
	for _, f := range files {
		out, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		a, cost, err := ParseKiro(out)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if a.Situacao != "ok" || a.Resposta == "" {
			t.Fatalf("%s: resposta = %+v", f, a)
		}
		_, cits, dropped, noCitation := Validate(a, sent)
		if dropped != 0 || noCitation || len(cits) == 0 {
			t.Fatalf("%s: citações %+v, descartadas %d", f, a.Citacoes, dropped)
		}
		credits, ok := strings.CutSuffix(cost, " crédito")
		if !ok || !regexp.MustCompile(`^\d+,\d\d$`).MatchString(credits) || credits == "0,00" {
			t.Fatalf("%s: custo = %q", f, cost)
		}
	}
}

// kiroLine monta uma linha do stream-json.
func kiroLine(typ string, data any) string {
	b, _ := json.Marshal(map[string]any{"type": typ, "data": data})
	return string(b) + "\n"
}

func kiroDone(status, stop, text string, truncated bool) string {
	return kiroLine("runFinished", map[string]any{"status": status, "stopReason": stop, "finalText": text, "finalTextTruncated": truncated})
}

const kiroOKText = "Texto.\n```json\n{\"situacao\":\"ok\",\"resposta\":\"Sexta [1].\",\"citacoes\":[{\"n\":1,\"bloco\":\"b1\"}]}\n```"

func TestParseKiroStream(t *testing.T) {
	meter := func(v float64, unit string) string {
		return kiroLine("metadata", map[string]any{"meteringUsage": []any{map[string]any{"value": v, "unit": unit}}})
	}
	// Créditos: soma de todos os metadata em credit; a última runFinished vale.
	out := kiroLine("runStarted", map[string]any{}) + "lixo que não é JSON\n" + meter(0.02, "credit") + meter(9, "token") +
		kiroDone("success", "end_turn", "```json\n{\"situacao\":\"sem_resultado\",\"resposta\":\"x\",\"citacoes\":[]}\n```", false) +
		meter(0.031, "credit") + kiroDone("success", "end_turn", kiroOKText, false)
	a, cost, err := ParseKiro([]byte(out))
	if err != nil || a.Situacao != "ok" || a.Resposta != "Sexta [1]." || cost != "0,05 crédito" {
		t.Fatalf("stream = %+v, %q, %v", a, cost, err)
	}
	// Sem metadata: custo vazio ("créditos não medidos").
	if _, cost, err := ParseKiro([]byte(kiroDone("success", "end_turn", kiroOKText, false))); err != nil || cost != "" {
		t.Fatalf("sem metadata: %q, %v", cost, err)
	}
	// Sem sucesso: erro com o motivo, e o custo continua.
	_, cost, err = ParseKiro([]byte(meter(0.01, "credit") + kiroDone("error", "max_tokens", "", false)))
	if err == nil || errors.Is(err, ErrFormat) || !strings.Contains(err.Error(), "max_tokens") || cost != "0,01 crédito" {
		t.Fatalf("sem sucesso: %q, %v", cost, err)
	}
	for name, out := range map[string]string{
		"texto cortado":         kiroDone("success", "end_turn", kiroOKText, true),
		"sem runFinished":       meter(0.01, "credit"),
		"sem bloco":             kiroDone("success", "end_turn", "Só texto.", false),
		"data que não é objeto": `{"type":"runFinished","data":"oops"}` + "\n",
		"data com tipo errado":  `{"type":"runFinished","data":{"status":5,"finalText":[]}}` + "\n",
	} {
		if _, _, err := ParseKiro([]byte(out)); !errors.Is(err, ErrFormat) {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
}

func TestCreditsCost(t *testing.T) {
	for v, want := range map[float64]string{
		0.0358: "0,04 crédito", 0.05: "0,05 crédito", 1: "1,00 crédito", 1.994: "1,99 crédito",
		1.996: "2,00 créditos", 2.5: "2,50 créditos", 12.346: "12,35 créditos",
	} {
		if got := creditsCost(v); got != want {
			t.Errorf("creditsCost(%v) = %q, quero %q", v, got, want)
		}
	}
}

// Créditos negativos ou que não cabem num float64 não contam, e a soma fica
// finita.
func TestParseKiroCreditsSane(t *testing.T) {
	meter := func(v any) string {
		return kiroLine("metadata", map[string]any{"meteringUsage": []any{map[string]any{"value": v, "unit": "credit"}}})
	}
	fin := kiroDone("success", "end_turn", kiroOKText, false)
	if _, cost, err := ParseKiro([]byte(meter(-5) + meter(0.03) + fin)); err != nil || cost != "0,03 crédito" {
		t.Fatalf("negativo: %q, %v", cost, err)
	}
	if _, cost, err := ParseKiro([]byte(meter(-5) + fin)); err != nil || cost != "" {
		t.Fatalf("só negativo: %q, %v", cost, err)
	}
	// 1e400 não cabe: o metadata inteiro é ignorado.
	huge := `{"type":"metadata","data":{"meteringUsage":[{"value":1e400,"unit":"credit"}]}}` + "\n"
	if _, cost, err := ParseKiro([]byte(huge + meter(0.02) + fin)); err != nil || cost != "0,02 crédito" {
		t.Fatalf("infinito: %q, %v", cost, err)
	}
	// Dois valores no limite: a soma passaria a infinito, e o segundo fica fora.
	_, cost, err := ParseKiro([]byte(meter(math.MaxFloat64) + meter(math.MaxFloat64) + fin))
	if err != nil || cost == "" || strings.Contains(cost, "Inf") || strings.Contains(cost, "NaN") {
		t.Fatalf("soma no limite: %q, %v", cost, err)
	}
}
