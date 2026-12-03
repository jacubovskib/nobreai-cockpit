package knowledge

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

const (
	// maxAnswerRunes e maxCitations são os limites da resposta guardada.
	maxAnswerRunes = 4000
	maxCitations   = 8
)

// Situações da resposta do agente.
const (
	situacaoOK           = "ok"
	situacaoSemResultado = "sem_resultado"
)

// Answer é a resposta do agente no formato do AnswerSchema.
type Answer struct {
	Situacao string    `json:"situacao"`
	Resposta string    `json:"resposta"`
	Citacoes []Citacao `json:"citacoes"`
}

// Citacao liga o marcador [N] ao id local de um bloco mandado ("b12").
type Citacao struct {
	N     int    `json:"n"`
	Bloco string `json:"bloco"`
}

// claudeResult é o que interessa da saída do claude -p --output-format json.
type claudeResult struct {
	IsError    bool                       `json:"is_error"`
	Subtype    string                     `json:"subtype"`
	Errors     json.RawMessage            `json:"errors"`
	Result     string                     `json:"result"`
	Structured json.RawMessage            `json:"structured_output"`
	ModelUsage map[string]json.RawMessage `json:"modelUsage"`
}

// ParseClaude lê a saída do Claude Code. O custo (cost) sai também nos
// erros, quando a saída o traz. error_max_budget_usd dá ErrBudget; outro erro
// dá "<subtype>: <primeira linha de errors>"; saída que não é JSON, ou sem
// structured_output no formato, dá ErrFormat.
func ParseClaude(out []byte) (a Answer, cost string, err error) {
	var r claudeResult
	if err := json.Unmarshal(bytes.TrimSpace(out), &r); err != nil {
		return Answer{}, "", ErrFormat
	}
	cost = tokensCost(r.ModelUsage)
	if r.IsError || strings.HasPrefix(r.Subtype, "error") {
		if r.Subtype == "error_max_budget_usd" {
			return Answer{}, cost, ErrBudget
		}
		msg := errorsText(r.Errors)
		if msg == "" && r.IsError {
			msg = firstLine(r.Result)
		}
		if r.Subtype == "success" { // is_error com subtype success: só a mensagem
			r.Subtype = ""
		}
		switch {
		case r.Subtype == "":
			if msg == "" {
				msg = "o Claude Code deu erro sem dizer qual"
			}
			return Answer{}, cost, errors.New(msg)
		case msg == "":
			return Answer{}, cost, errors.New(r.Subtype)
		}
		return Answer{}, cost, errors.New(r.Subtype + ": " + msg)
	}
	a, err = decodeAnswer(r.Structured)
	return a, cost, err
}

// errorsText é a primeira linha do primeiro erro de errors, que pode vir como
// lista de textos, um texto, ou lista de objetos com message.
func errorsText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return firstLine(s)
	}
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) != nil {
		return ""
	}
	for _, item := range list {
		if json.Unmarshal(item, &s) == nil {
			if l := firstLine(s); l != "" {
				return l
			}
			continue
		}
		var obj struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(item, &obj) == nil {
			if l := firstLine(obj.Message); l != "" {
				return l
			}
		}
	}
	return ""
}

// firstLine é a primeira linha não vazia do texto, aparada.
func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
}

// tokensCost soma todo campo numérico de modelUsage cuja chave termina em
// Tokens, de todos os modelos ("12.340 tokens"). Os nomes internos não foram
// conferidos contra uma execução real, por isso a soma não depende deles.
// Sem modelUsage, "".
func tokensCost(usage map[string]json.RawMessage) string {
	var total int64
	found := false
	for _, raw := range usage {
		var fields map[string]any
		if json.Unmarshal(raw, &fields) != nil {
			continue
		}
		for k, v := range fields {
			if n, ok := v.(float64); ok && strings.HasSuffix(k, "Tokens") {
				total += int64(n)
				found = true
			}
		}
	}
	if !found {
		return ""
	}
	return thousands(total) + " tokens"
}

// thousands formata n com o separador de milhar ".".
func thousands(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// decodeAnswer lê o objeto da resposta; fora do formato (sem objeto, JSON
// inválido ou situação desconhecida), ErrFormat.
func decodeAnswer(raw []byte) (Answer, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return Answer{}, ErrFormat
	}
	var a Answer
	if err := json.Unmarshal(raw, &a); err != nil {
		return Answer{}, ErrFormat
	}
	if a.Situacao != situacaoOK && a.Situacao != situacaoSemResultado {
		return Answer{}, ErrFormat
	}
	return a, nil
}

var (
	// ansiEscape são as sequências de cor e cursor que o terminal mostraria.
	ansiEscape = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	// jsonFence é um bloco ```json … ``` completo.
	jsonFence = regexp.MustCompile("(?s)```json[ \t]*\r?\n(.*?)```")
)

// kiroEvent é uma linha do kiro-cli --output-format stream-json.
type kiroEvent struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

// kiroFinished é o dado do evento runFinished.
type kiroFinished struct {
	Status             string `json:"status"`
	StopReason         string `json:"stopReason"`
	FinalText          string `json:"finalText"`
	FinalTextTruncated bool   `json:"finalTextTruncated"`
}

// kiroMetadata é o dado do evento metadata, com o consumo da execução.
type kiroMetadata struct {
	MeteringUsage []struct {
		Value float64 `json:"value"`
		Unit  string  `json:"unit"`
	} `json:"meteringUsage"`
}

// ParseKiro lê a saída do Kiro. No stream-json (JSON Lines, Tarefa 15):
//   - a resposta é o último bloco ```json do finalText da última runFinished;
//     status diferente de success é erro com o stopReason, e o texto cortado
//     (finalTextTruncated) ou sem bloco é ErrFormat;
//   - cost é a soma dos meteringUsage em credit de todos os metadata
//     ("0,04 crédito"); sem nenhum, "" (créditos não medidos). Sai também nos
//     erros.
//
// Sem nenhuma linha de evento (um objeto JSON com type), lê como o modo texto
// das gravações antigas: o último bloco ```json, sem as cores do terminal, e
// sem créditos.
func ParseKiro(out []byte) (a Answer, cost string, err error) {
	var fin *kiroFinished
	events, credits, metered := 0, 0.0, false
	for _, line := range bytes.Split(out, []byte("\n")) {
		var ev kiroEvent
		if json.Unmarshal(bytes.TrimSpace(line), &ev) != nil || ev.Type == "" {
			continue
		}
		events++
		switch ev.Type {
		case "runFinished":
			var f kiroFinished
			if json.Unmarshal(ev.Data, &f) == nil {
				fin = &f
			}
		case "metadata":
			var m kiroMetadata
			if json.Unmarshal(ev.Data, &m) != nil {
				continue
			}
			for _, u := range m.MeteringUsage {
				// Valor negativo ou que não é finito não conta, e a soma
				// nunca passa a infinito.
				if u.Unit != "credit" || u.Value < 0 || math.IsNaN(u.Value) || math.IsInf(u.Value, 0) ||
					math.IsInf(credits+u.Value, 0) {
					continue
				}
				credits += u.Value
				metered = true
			}
		}
	}
	if events == 0 {
		a, err = lastFence(ansiEscape.ReplaceAll(out, nil))
		return a, "", err
	}
	if metered {
		cost = creditsCost(credits)
	}
	switch {
	case fin == nil, fin.FinalTextTruncated && fin.Status == "success":
		return Answer{}, cost, ErrFormat
	case fin.Status != "success":
		why := fin.StopReason
		if why == "" {
			why = fin.Status
		}
		if why == "" {
			why = "sem motivo"
		}
		return Answer{}, cost, fmt.Errorf("o Kiro não terminou a resposta (%s)", why)
	}
	a, err = lastFence([]byte(fin.FinalText))
	return a, cost, err
}

// lastFence lê o último bloco ```json … ``` completo do texto; sem bloco, ou
// com ele fora do formato, ErrFormat.
func lastFence(text []byte) (Answer, error) {
	m := jsonFence.FindAllSubmatch(text, -1)
	if len(m) == 0 {
		return Answer{}, ErrFormat
	}
	return decodeAnswer(m[len(m)-1][1])
}

// creditsCost formata os créditos com duas casas e vírgula: "0,04 crédito",
// "2,50 créditos". O plural começa no 2, como em português (0,5 crédito,
// 1,5 crédito), igual ao "0,4 crédito" da spec.
func creditsCost(v float64) string {
	s := strconv.FormatFloat(v, 'f', 2, 64)
	unit := " crédito"
	if n, _ := strconv.ParseFloat(s, 64); n >= 2 {
		unit = " créditos"
	}
	return strings.Replace(s, ".", ",", 1) + unit
}

// Validate confere a resposta contra os blocos mandados (sent: id local →
// id do bloco). A resposta fica com até 4.000 runas e até 8 citações. Uma
// citação com n < 1, n repetido, bloco que não foi mandado, ou além da
// oitava, é descartada e contada em dropped. Resposta ok sem citação válida
// dá noCitation. cits nunca é nil.
func Validate(a Answer, sent map[string]int64) (resp string, cits []domain.AskCitation, dropped int, noCitation bool) {
	resp = cutRunes(strings.TrimSpace(a.Resposta), maxAnswerRunes)
	cits = []domain.AskCitation{}
	seen := map[int]bool{}
	for _, c := range a.Citacoes {
		id, ok := sent[strings.TrimSpace(c.Bloco)]
		if !ok || c.N < 1 || seen[c.N] || len(cits) >= maxCitations {
			dropped++
			continue
		}
		seen[c.N] = true
		cits = append(cits, domain.AskCitation{N: c.N, BlockID: id})
	}
	return resp, cits, dropped, a.Situacao == situacaoOK && len(cits) == 0
}

// cutRunes corta s em n runas.
func cutRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	i := 0
	for pos := range s {
		if i == n {
			return s[:pos]
		}
		i++
	}
	return s
}
