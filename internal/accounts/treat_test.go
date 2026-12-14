package accounts

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func useLine(id, name string) string {
	return `{"type":"assistant","uuid":"a-` + id + `","message":{"content":[{"type":"thinking","thinking":"t","signature":"s"},{"type":"tool_use","id":"` + id + `","name":"` + name + `","input":{"command":"ls"}}]}}`
}

func resLine(id, content string) string {
	b, _ := json.Marshal(content)
	return `{"type":"user","uuid":"r-` + id + `","message":{"content":[{"type":"tool_result","tool_use_id":"` + id + `","content":` + string(b) + `,"is_error":false}]},"toolUseResult":{"stdout":` + string(b) + `,"interrupted":false}}`
}

func recentPairs() []string {
	out := make([]string, 0, 40)
	for i := 0; i < 20; i++ {
		id := fmt.Sprintf("n%d", i)
		out = append(out, useLine(id, "Bash"), resLine(id, "ok"))
	}
	return out
}

func runTreat(t *testing.T, lines ...string) ([]string, TreatStats) {
	t.Helper()
	input := strings.Join(lines, "\n")
	if len(lines) > 0 {
		input += "\n"
	}
	var buf bytes.Buffer
	st, err := TreatTranscript(&buf, strings.NewReader(input))
	if err != nil {
		t.Fatalf("TreatTranscript falhou: %v", err)
	}
	raw := buf.String()
	if raw == "" {
		return nil, st
	}
	raw = strings.TrimSuffix(raw, "\n")
	return strings.Split(raw, "\n"), st
}

func TestTreatOmiteResultadoGrandeAntigo(t *testing.T) {
	big := strings.Repeat("x", 2049)
	in := append([]string{useLine("t1", "Bash"), resLine("t1", big)}, recentPairs()...)
	out, st := runTreat(t, in...)

	if st.Omitted != 1 {
		t.Fatalf("Omitted = %d, quero 1", st.Omitted)
	}
	if st.Dropped != 0 {
		t.Fatalf("Dropped = %d, quero 0", st.Dropped)
	}
	if st.Lines != len(in) {
		t.Fatalf("Lines = %d, quero %d", st.Lines, len(in))
	}
	if out[0] != in[0] {
		t.Fatalf("linha do tool_use alterada:\ngot:  %s\nwant: %s", out[0], in[0])
	}

	var parsed struct {
		Message struct {
			Content []struct {
				Type      string `json:"type"`
				ToolUseID string `json:"tool_use_id"`
				Content   string `json:"content"`
				IsError   *bool  `json:"is_error"`
			} `json:"content"`
		} `json:"message"`
		ToolUseResult struct {
			Stdout      string `json:"stdout"`
			Interrupted *bool  `json:"interrupted"`
		} `json:"toolUseResult"`
	}
	if err := json.Unmarshal([]byte(out[1]), &parsed); err != nil {
		t.Fatalf("JSON inválido na saída: %v", err)
	}
	if len(parsed.Message.Content) != 1 || parsed.Message.Content[0].Content != OmittedMarker {
		t.Fatalf("content = %+v, quero %q", parsed.Message.Content, OmittedMarker)
	}
	if parsed.Message.Content[0].ToolUseID != "t1" {
		t.Fatalf("tool_use_id = %q, quero t1", parsed.Message.Content[0].ToolUseID)
	}
	if parsed.Message.Content[0].IsError == nil || *parsed.Message.Content[0].IsError {
		t.Fatalf("is_error não preservado: %+v", parsed.Message.Content[0].IsError)
	}
	if parsed.ToolUseResult.Stdout != OmittedMarker {
		t.Fatalf("toolUseResult.stdout = %q, quero %q", parsed.ToolUseResult.Stdout, OmittedMarker)
	}
	if parsed.ToolUseResult.Interrupted == nil || *parsed.ToolUseResult.Interrupted {
		t.Fatalf("toolUseResult.interrupted não preservado")
	}
}

func TestTreatMantem2048BytesEOsVinteRecentes(t *testing.T) {
	exact := strings.Repeat("a", 2048)
	big := strings.Repeat("b", 3000)

	// exact (2048 bytes) antigo fica intacto; big entre os 20 últimos fica intacto
	in := []string{useLine("old", "Bash"), resLine("old", exact)}
	in = append(in, useLine("recent-big", "Bash"), resLine("recent-big", big))
	for i := 0; i < 19; i++ {
		id := fmt.Sprintf("r%d", i)
		in = append(in, useLine(id, "Bash"), resLine(id, "ok"))
	}

	out, st := runTreat(t, in...)
	if st.Omitted != 0 {
		t.Fatalf("Omitted = %d, quero 0", st.Omitted)
	}
	if out[1] != in[1] {
		t.Fatalf("resultado de 2048 bytes foi alterado")
	}
	if out[3] != in[3] {
		t.Fatalf("resultado grande entre os 20 últimos foi alterado")
	}
}

func TestTreatMantemRelatorioDeSubagente(t *testing.T) {
	big := strings.Repeat("z", 4000)
	in := []string{
		useLine("t1", "Agent"), resLine("t1", big),
		useLine("t2", "Task"), resLine("t2", big),
	}
	in = append(in, recentPairs()...)

	out, st := runTreat(t, in...)
	if st.Omitted != 0 {
		t.Fatalf("Omitted = %d, quero 0", st.Omitted)
	}
	if out[1] != in[1] || out[3] != in[3] {
		t.Fatalf("relatório de subagente foi alterado")
	}
}

func TestTreatImagem(t *testing.T) {
	imgResult := `{"type":"user","uuid":"r-img","message":{"content":[{"type":"tool_result","tool_use_id":"t-img","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"abc"}}]}]}}`
	userImg := `{"type":"user","uuid":"u-img","message":{"content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"xyz"}},{"type":"text","text":"veja isso"}]}}`
	textListBig := `{"type":"user","uuid":"r-txt","message":{"content":[{"type":"tool_result","tool_use_id":"t-txt","content":[{"type":"text","text":"` + strings.Repeat("a", 1500) + `"},{"type":"text","text":"` + strings.Repeat("b", 600) + `"}]}]}}`

	in := []string{
		useLine("t-img", "Read"), imgResult,
		userImg,
		useLine("t-txt", "Read"), textListBig,
	}
	in = append(in, recentPairs()...)

	out, st := runTreat(t, in...)
	if st.Omitted != 2 {
		t.Fatalf("Omitted = %d, quero 2", st.Omitted)
	}
	if !strings.Contains(out[1], OmittedMarker) {
		t.Fatalf("imagem em tool_result não foi omitida: %s", out[1])
	}
	if out[2] != userImg {
		t.Fatalf("imagem em mensagem do usuário foi alterada")
	}
	if !strings.Contains(out[4], OmittedMarker) {
		t.Fatalf("lista de textos > 2048 bytes não foi omitida: %s", out[4])
	}
}

func TestTreatNaoTocaToolReference(t *testing.T) {
	refResult := `{"type":"user","uuid":"r-ref","message":{"content":[{"type":"tool_result","tool_use_id":"t-ref","content":[{"type":"tool_reference","tool_name":"Read"},{"type":"text","text":"` + strings.Repeat("q", 3000) + `"}]}]}}`
	in := append([]string{useLine("t-ref", "ToolSearch"), refResult}, recentPairs()...)

	out, st := runTreat(t, in...)
	if st.Omitted != 0 {
		t.Fatalf("Omitted = %d, quero 0", st.Omitted)
	}
	if out[1] != refResult {
		t.Fatalf("tool_reference foi alterado")
	}
}

func TestTreatCorteNaCompactacao(t *testing.T) {
	u1 := `{"type":"user","uuid":"u1","message":{"content":"oi"}}`
	u2 := `{"type":"assistant","uuid":"u2","message":{"content":[{"type":"text","text":"olá"}]}}`
	h := `{"type":"user","uuid":"h","message":{"content":"preservada 1"}}`
	p := `{"type":"assistant","uuid":"p","message":{"content":[{"type":"text","text":"preservada 2"}]}}`
	title := `{"type":"ai-title","title":"minha conversa"}`
	boundary := `{"type":"system","subtype":"compact_boundary","uuid":"cb1","compactMetadata":{"preservedSegment":{"headUuid":"h"}},"preservedMessages":{"uuids":["h","p"]}}`
	resumo := `{"type":"user","uuid":"sum1","isCompactSummary":true,"message":{"content":"resumo"}}`
	u3 := `{"type":"user","uuid":"u3","message":{"content":"continua"}}`

	// ai-title antes do corte fica; u1 e u2 saem; h e p ficam por estarem preservados
	out, st := runTreat(t, u1, title, u2, h, p, boundary, resumo, u3)
	if st.Dropped != 2 {
		t.Fatalf("Dropped = %d, quero 2", st.Dropped)
	}
	want := []string{title, h, p, boundary, resumo, u3}
	if len(out) != len(want) {
		t.Fatalf("len(out) = %d, quero %d: %v", len(out), len(want), out)
	}
	for i := range want {
		if out[i] != want[i] {
			t.Fatalf("out[%d] = %s, quero %s", i, out[i], want[i])
		}
	}
}

func TestTreatCompactacaoSemSegmentoPreservado(t *testing.T) {
	u1 := `{"type":"user","uuid":"u1","message":{"content":"antiga 1"}}`
	cb1 := `{"type":"system","subtype":"compact_boundary","uuid":"cb1"}`
	u2 := `{"type":"user","uuid":"u2","message":{"content":"antiga 2"}}`
	att := `{"type":"attachment","uuid":"att1"}`
	cb2 := `{"type":"system","subtype":"compact_boundary","uuid":"cb2"}`
	u3 := `{"type":"user","uuid":"u3","message":{"content":"atual"}}`

	out, st := runTreat(t, u1, cb1, u2, att, cb2, u3)
	if st.Dropped != 4 {
		t.Fatalf("Dropped = %d, quero 4", st.Dropped)
	}
	want := []string{cb2, u3}
	if len(out) != len(want) || out[0] != want[0] || out[1] != want[1] {
		t.Fatalf("out = %v, quero %v", out, want)
	}
}

func TestTreatLinhaDesconhecidaEIncompleta(t *testing.T) {
	raw := "não é json\n{\"type\":\"novidade\",\"x\":1,\"html\":\"<a>\"}\n{\"type\":\"user\",\"message\":"
	var buf bytes.Buffer
	st, err := TreatTranscript(&buf, strings.NewReader(raw))
	if err != nil {
		t.Fatalf("TreatTranscript falhou: %v", err)
	}
	if buf.String() != raw {
		t.Fatalf("saída diferente da entrada:\ngot:  %q\nwant: %q", buf.String(), raw)
	}
	if st.Lines != 3 || st.Dropped != 0 || st.Omitted != 0 {
		t.Fatalf("stats = %+v", st)
	}
}
