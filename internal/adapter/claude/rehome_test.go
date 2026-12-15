package claude

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

func TestRehomeNaoSomaDeNovo(t *testing.T) {
	e := newEnv(t)
	srcCfg := t.TempDir()
	dstCfg := t.TempDir()
	slug := "-w-rehome"
	convID := "conv-rehome-1"
	sessID := "claude:" + convID

	srcPath := filepath.Join(srcCfg, "projects", slug, convID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(srcPath), 0o700); err != nil {
		t.Fatal(err)
	}

	// 2 mensagens assistant com usage e 1 tool_use/tool_result de 3000 bytes
	// seguido de 20 resultados pequenos para que o grande seja substituído pelo marcador.
	var sb strings.Builder
	sb.WriteString(`{"type":"assistant","uuid":"a-m1","timestamp":"2026-12-11T10:00:00Z","message":{"id":"m1","model":"claude-sonnet-4-6","usage":{"input_tokens":100,"cache_read_input_tokens":500,"output_tokens":20},"content":[{"type":"tool_use","id":"tbig","name":"Bash","input":{"command":"cat big"}}]}}` + "\n")
	sb.WriteString(`{"type":"user","uuid":"u-tbig","timestamp":"2026-12-11T10:00:01Z","message":{"content":[{"type":"tool_result","tool_use_id":"tbig","content":"` + strings.Repeat("x", 3000) + `"}]}}` + "\n")

	var recentBlocks []string
	for i := 0; i < 20; i++ {
		recentBlocks = append(recentBlocks, fmt.Sprintf(`{"type":"tool_result","tool_use_id":"tr%d","content":"ok"}`, i))
	}
	sb.WriteString(`{"type":"assistant","uuid":"a-m2","timestamp":"2026-12-11T10:00:02Z","message":{"id":"m2","model":"claude-sonnet-4-6","usage":{"input_tokens":120,"cache_read_input_tokens":600,"output_tokens":30},"content":[{"type":"text","text":"pronto"}]}}` + "\n")
	sb.WriteString(`{"type":"user","uuid":"u-recent","timestamp":"2026-12-11T10:00:03Z","message":{"content":[` + strings.Join(recentBlocks, ",") + `]}}` + "\n")

	if err := os.WriteFile(srcPath, []byte(sb.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := e.st.StartSession(domain.Session{
		ID:                sessID,
		Agent:             "claude",
		ProviderSessionID: convID,
		TranscriptPath:    srcPath,
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := e.a.readLocked(sessID, srcPath, e.now); err != nil {
		t.Fatalf("readLocked origem: %v", err)
	}

	type totals struct {
		usageIn     int64
		usageOut    int64
		turnsCount  int
		turnsTokens int64
		turnsMax    int
		outBytes    int64
	}
	readTotals := func() totals {
		var tot totals
		if err := e.st.DB.QueryRow(`SELECT COALESCE(SUM(input),0), COALESCE(SUM(output),0) FROM usage WHERE session_id=?`, sessID).Scan(&tot.usageIn, &tot.usageOut); err != nil {
			t.Fatal(err)
		}
		if err := e.st.DB.QueryRow(`SELECT COUNT(*), COALESCE(SUM(tokens),0), COALESCE(MAX(turn),-1) FROM context_turns WHERE session_id=?`, sessID).Scan(&tot.turnsCount, &tot.turnsTokens, &tot.turnsMax); err != nil {
			t.Fatal(err)
		}
		if err := e.st.DB.QueryRow(`SELECT COALESCE(SUM(bytes),0) FROM tool_outputs WHERE session_id=?`, sessID).Scan(&tot.outBytes); err != nil {
			t.Fatal(err)
		}
		return tot
	}

	before := readTotals()
	if before.usageIn != 220 || before.turnsCount != 2 || before.outBytes < 3000 {
		t.Fatalf("totais iniciais inesperados: %+v", before)
	}

	// Copia e trata (resultado grande vira marcador -> destino menor que a origem)
	carry, err := accounts.PrepareCarry(srcCfg, dstCfg, convID, time.Date(2026, 12, 11, 10, 5, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("PrepareCarry: %v", err)
	}
	if err := carry.Commit(); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if carry.Files[0].ToSize >= carry.Files[0].FromSize {
		t.Fatalf("esperava arquivo tratado menor que a origem: from=%d to=%d", carry.Files[0].FromSize, carry.Files[0].ToSize)
	}

	files := make([]store.TranscriptFile, len(carry.Files))
	for i, f := range carry.Files {
		files[i] = store.TranscriptFile{From: f.From, To: f.To, FromSize: f.FromSize, ToSize: f.ToSize}
	}

	if err := e.a.RehomeTranscript(sessID, files); err != nil {
		t.Fatalf("RehomeTranscript: %v", err)
	}

	// Ler o arquivo novo -> somas idênticas; sessions.transcript_path == files[0].To
	if _, err := e.a.readLocked(sessID, files[0].To, e.now); err != nil {
		t.Fatalf("readLocked destino: %v", err)
	}
	afterCopy := readTotals()
	if afterCopy != before {
		t.Fatalf("somas mudaram após RehomeTranscript:\nbefore: %+v\nafter:  %+v", before, afterCopy)
	}
	sess, err := e.st.GetSession(sessID)
	if err != nil || sess.TranscriptPath != files[0].To {
		t.Fatalf("transcript_path = %q (err=%v), quero %q", sess.TranscriptPath, err, files[0].To)
	}

	// Acrescentar uma mensagem no destino e ler -> usage e context_turns crescem exatamente 1, turn continua
	extra := `{"type":"assistant","uuid":"a-m3","timestamp":"2026-12-11T10:10:00Z","message":{"id":"m3","model":"claude-sonnet-4-6","usage":{"input_tokens":50,"cache_read_input_tokens":700,"output_tokens":15},"content":[{"type":"text","text":"na conta nova"}]}}` + "\n"
	appendFile(t, files[0].To, extra)

	if _, err := e.a.readLocked(sessID, files[0].To, e.now); err != nil {
		t.Fatalf("readLocked após nova mensagem: %v", err)
	}
	afterExtra := readTotals()
	if afterExtra.usageIn != before.usageIn+50 || afterExtra.usageOut != before.usageOut+15 {
		t.Fatalf("usage não cresceu exatamente 1 mensagem: %+v vs %+v", afterExtra, before)
	}
	if afterExtra.turnsCount != before.turnsCount+1 || afterExtra.turnsMax != before.turnsMax+1 {
		t.Fatalf("context_turns não continuou a numeração: %+v vs %+v", afterExtra, before)
	}

	// Hook atrasado lendo o arquivo antigo de novo -> nada muda
	if _, err := e.a.readLocked(sessID, files[0].From, e.now); err != nil {
		t.Fatalf("readLocked atrasado: %v", err)
	}
	afterLate := readTotals()
	if afterLate != afterExtra {
		t.Fatalf("hook atrasado alterou as somas: %+v vs %+v", afterLate, afterExtra)
	}

	// RehomeTranscript invertido -> transcript_path e linhas voltam, mesmas somas
	dstStat, err := os.Stat(files[0].To)
	if err != nil {
		t.Fatal(err)
	}
	inv := []store.TranscriptFile{{
		From:     files[0].To,
		To:       files[0].From,
		FromSize: dstStat.Size(),
		ToSize:   files[0].FromSize,
	}}
	if err := e.a.RehomeTranscript(sessID, inv); err != nil {
		t.Fatalf("RehomeTranscript invertido: %v", err)
	}
	sess, err = e.st.GetSession(sessID)
	if err != nil || sess.TranscriptPath != files[0].From {
		t.Fatalf("transcript_path após invertido = %q (err=%v), quero %q", sess.TranscriptPath, err, files[0].From)
	}
	afterInv := readTotals()
	if afterInv != afterExtra {
		t.Fatalf("somas mudaram no RehomeTranscript invertido: %+v vs %+v", afterInv, afterExtra)
	}
	var turnsAtOrig int
	if err := e.st.DB.QueryRow(`SELECT COUNT(*) FROM context_turns WHERE session_id=? AND path=?`, sessID, files[0].From).Scan(&turnsAtOrig); err != nil {
		t.Fatal(err)
	}
	if turnsAtOrig != afterExtra.turnsCount {
		t.Fatalf("turnos na origem após invertido = %d, quero %d", turnsAtOrig, afterExtra.turnsCount)
	}
}
