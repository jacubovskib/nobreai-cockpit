package accounts

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProjectSlug(t *testing.T) {
	cases := map[string]string{
		"/w/app":              "-w-app",
		"/w/app/.worktrees/x": "-w-app--worktrees-x",
		"/w/meu_app v2":       "-w-meu-app-v2",
		`C:\w\app`:            "C--w-app",
	}
	for dir, want := range cases {
		got, ok := ProjectSlug(dir)
		if !ok || got != want {
			t.Errorf("ProjectSlug(%q) = (%q, %v), quero (%q, true)", dir, got, ok, want)
		}
	}
	if _, ok := ProjectSlug(""); ok {
		t.Errorf("ProjectSlug vazio deveria devolver false")
	}
	if _, ok := ProjectSlug("/" + strings.Repeat("a", 201)); ok {
		t.Errorf("ProjectSlug > 200 chars deveria devolver false")
	}
}

func TestCarryCopiaTrataENaoAlteraAOrigem(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()
	slug := "-w-app"
	sessID := "sess-1"

	big := strings.Repeat("x", 2500)
	lines := append([]string{useLine("t1", "Bash"), resLine("t1", big)}, recentPairs()...)
	origContent := []byte(strings.Join(lines, "\n") + "\n")

	srcProj := filepath.Join(src, "projects", slug)
	if err := os.MkdirAll(filepath.Join(srcProj, sessID, "subagents"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(srcProj, sessID, "tool-results"), 0o700); err != nil {
		t.Fatal(err)
	}
	srcFile := filepath.Join(srcProj, sessID+".jsonl")
	if err := os.WriteFile(srcFile, origContent, 0o600); err != nil {
		t.Fatal(err)
	}
	subContent := []byte(`{"type":"assistant","message":{"content":[{"type":"text","text":"sub"}]}}` + "\n")
	srcSub := filepath.Join(srcProj, sessID, "subagents", "agent-a1.jsonl")
	if err := os.WriteFile(srcSub, subContent, 0o600); err != nil {
		t.Fatal(err)
	}
	trContent := []byte("resultado bruto")
	if err := os.WriteFile(filepath.Join(srcProj, sessID, "tool-results", "tr1.txt"), trContent, 0o600); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 11, 12, 30, 45, 0, time.UTC)
	c, err := PrepareCarry(src, dst, sessID, now)
	if err != nil {
		t.Fatalf("PrepareCarry: %v", err)
	}
	if err := c.Commit(); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	// Origem idêntica byte a byte
	gotSrc, err := os.ReadFile(srcFile)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotSrc, origContent) {
		t.Fatalf("origem foi alterada")
	}

	// Destino tratado
	dstFile := filepath.Join(dst, "projects", slug, sessID+".jsonl")
	gotDst, err := os.ReadFile(dstFile)
	if err != nil {
		t.Fatalf("lendo destino: %v", err)
	}
	if !strings.Contains(string(gotDst), OmittedMarker) {
		t.Fatalf("destino não foi tratado")
	}
	if strings.Contains(string(gotDst), big) {
		t.Fatalf("resultado grande ainda está no destino")
	}

	// subagents/ e tool-results/ copiados sem alterar
	dstSub := filepath.Join(dst, "projects", slug, sessID, "subagents", "agent-a1.jsonl")
	gotSub, err := os.ReadFile(dstSub)
	if err != nil || !bytes.Equal(gotSub, subContent) {
		t.Fatalf("subagent não copiado corretamente: err=%v", err)
	}
	gotTR, err := os.ReadFile(filepath.Join(dst, "projects", slug, sessID, "tool-results", "tr1.txt"))
	if err != nil || !bytes.Equal(gotTR, trContent) {
		t.Fatalf("tool-results não copiado corretamente: err=%v", err)
	}

	// Files preenchido com principal e subagente
	if len(c.Files) != 2 {
		t.Fatalf("len(Files) = %d, quero 2: %+v", len(c.Files), c.Files)
	}
	if c.Files[0].From != srcFile || c.Files[0].To != dstFile {
		t.Fatalf("Files[0] = %+v", c.Files[0])
	}
	if c.Files[0].FromSize != int64(len(origContent)) || c.Files[0].ToSize != int64(len(gotDst)) {
		t.Fatalf("tamanhos Files[0] = %+v, quero from=%d to=%d", c.Files[0], len(origContent), len(gotDst))
	}
	if c.Files[1].From != srcSub || c.Files[1].To != dstSub {
		t.Fatalf("Files[1] = %+v", c.Files[1])
	}
}

func TestCarryIdaEVoltaGuardaOAnterior(t *testing.T) {
	a := t.TempDir()
	b := t.TempDir()
	slug := "-w-app"
	sessID := "sess-rt"

	origA := `{"type":"user","uuid":"u1","message":{"content":"oi"}}` + "\n"
	aFile := filepath.Join(a, "projects", slug, sessID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(aFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(aFile, []byte(origA), 0o600); err != nil {
		t.Fatal(err)
	}

	t1 := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	c1, err := PrepareCarry(a, b, sessID, t1)
	if err != nil {
		t.Fatalf("A->B PrepareCarry: %v", err)
	}
	if err := c1.Commit(); err != nil {
		t.Fatalf("A->B Commit: %v", err)
	}

	// Acrescenta linha em B
	bFile := filepath.Join(b, "projects", slug, sessID+".jsonl")
	extra := `{"type":"assistant","uuid":"a1","message":{"content":[{"type":"text","text":"resposta em B"}]}}` + "\n"
	f, err := os.OpenFile(bFile, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(extra); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()

	// Volta B->A
	t2 := time.Date(2026, 12, 11, 11, 15, 20, 0, time.UTC)
	c2, err := PrepareCarry(b, a, sessID, t2)
	if err != nil {
		t.Fatalf("B->A PrepareCarry: %v", err)
	}
	if err := c2.Commit(); err != nil {
		t.Fatalf("B->A Commit: %v", err)
	}

	gotA, err := os.ReadFile(aFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(gotA), "resposta em B") {
		t.Fatalf("A não recebeu a linha nova: %s", string(gotA))
	}

	matches, err := filepath.Glob(filepath.Join(a, "projects", slug, sessID+".jsonl.antes-da-troca-*"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("esperava 1 backup em A, achei %v (err=%v)", matches, err)
	}
	if strings.HasSuffix(matches[0], ".jsonl") {
		t.Fatalf("backup não pode terminar em .jsonl: %s", matches[0])
	}
	gotBackup, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	if string(gotBackup) != origA {
		t.Fatalf("backup = %q, quero %q", string(gotBackup), origA)
	}
}

func TestCarryCommitPegaLinhaEscritaDepoisDoPreparo(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()
	slug := "-w-app"
	sessID := "sess-late"

	srcFile := filepath.Join(src, "projects", slug, sessID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(srcFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(srcFile, []byte(`{"type":"user","uuid":"u1","message":{"content":"antes"}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	c, err := PrepareCarry(src, dst, sessID, time.Now())
	if err != nil {
		t.Fatal(err)
	}

	// Linha escrita depois do preparo (ex: último turno encerrando)
	late := `{"type":"assistant","uuid":"a2","message":{"content":[{"type":"text","text":"depois do preparo"}]}}` + "\n"
	f, err := os.OpenFile(srcFile, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(late); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()

	if err := c.Commit(); err != nil {
		t.Fatal(err)
	}

	dstFile := filepath.Join(dst, "projects", slug, sessID+".jsonl")
	got, err := os.ReadFile(dstFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "depois do preparo") {
		t.Fatalf("Commit não pegou a linha nova: %s", string(got))
	}
}

func TestCarryUndoDevolveODestino(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()
	slug := "-w-app"
	sessID := "sess-undo"

	srcFile := filepath.Join(src, "projects", slug, sessID+".jsonl")
	dstFile := filepath.Join(dst, "projects", slug, sessID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(srcFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dstFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(srcFile, []byte(`{"type":"user","message":{"content":"novo"}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	prevDst := `{"type":"user","message":{"content":"antigo"}}` + "\n"
	if err := os.WriteFile(dstFile, []byte(prevDst), 0o600); err != nil {
		t.Fatal(err)
	}

	c, err := PrepareCarry(src, dst, sessID, time.Date(2026, 12, 11, 14, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := c.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	}

	got, err := os.ReadFile(dstFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != prevDst {
		t.Fatalf("destino após Undo = %q, quero %q", string(got), prevDst)
	}
	matches, _ := filepath.Glob(filepath.Join(dst, "projects", slug, sessID+".jsonl.antes-da-troca-*"))
	if len(matches) != 0 {
		t.Fatalf("backup ainda existe após Undo: %v", matches)
	}
}

func TestCarrySemConversa(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()
	_, err := PrepareCarry(src, dst, "nao-existe", time.Now())
	if !errors.Is(err, ErrNoConversation) {
		t.Fatalf("err = %v, quero ErrNoConversation", err)
	}
	if _, err := PrepareCarry(src, src, "id", time.Now()); err == nil {
		t.Fatalf("mesma pasta deveria dar erro")
	}
}

func TestFindConversationEscolheAMaisNova(t *testing.T) {
	cfg := t.TempDir()
	sessID := "sess-multi"
	p1 := filepath.Join(cfg, "projects", "-w-a", sessID+".jsonl")
	p2 := filepath.Join(cfg, "projects", "-w-b", sessID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(p1), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(p2), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p1, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p2, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	newer := time.Now()
	_ = os.Chtimes(p1, old, old)
	_ = os.Chtimes(p2, newer, newer)

	got, ok, err := FindConversation(cfg, sessID)
	if err != nil || !ok || got != p2 {
		t.Fatalf("FindConversation = (%q, %v, %v), quero (%q, true, nil)", got, ok, err, p2)
	}
	if _, _, err := FindConversation(cfg, "../escape"); err == nil {
		t.Fatalf("id com .. deveria dar erro")
	}
	if _, _, err := FindConversation(cfg, ""); err == nil {
		t.Fatalf("id vazio deveria dar erro")
	}
	if _, _, err := FindConversation("", sessID); err == nil {
		t.Fatalf("configDir vazio deveria dar erro")
	}
}

func TestConversationDir(t *testing.T) {
	base := t.TempDir()
	dirA := filepath.Join(base, "proj-a")
	dirB := filepath.Join(base, "proj-b")
	if err := os.MkdirAll(dirA, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dirB, 0o700); err != nil {
		t.Fatal(err)
	}
	slugA, ok := ProjectSlug(dirA)
	if !ok {
		t.Fatal("slugA falhou")
	}

	jsonlPath := filepath.Join(base, "projects", slugA, "s1.jsonl")
	if err := os.MkdirAll(filepath.Dir(jsonlPath), 0o700); err != nil {
		t.Fatal(err)
	}
	content := `{"type":"user","cwd":"` + filepath.ToSlash(dirB) + `"}` + "\n" +
		`{"type":"user","cwd":"` + filepath.ToSlash(dirA) + `"}` + "\n"
	if err := os.WriteFile(jsonlPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	// Candidato certo vence
	if got, ok := ConversationDir(jsonlPath, dirB, dirA); !ok || got != dirA {
		t.Fatalf("candidato certo: got (%q, %v), quero (%q, true)", got, ok, dirA)
	}
	// Nenhum candidato bate -> usa cwd da linha (do fim para o começo)
	if got, ok := ConversationDir(jsonlPath, dirB); !ok || got != filepath.ToSlash(dirA) {
		t.Fatalf("fallback cwd: got (%q, %v), quero (%q, true)", got, ok, filepath.ToSlash(dirA))
	}
	// Nada bate -> false
	otherPath := filepath.Join(base, "projects", "-nao-existe-em-lugar-nenhum", "s1.jsonl")
	if err := os.MkdirAll(filepath.Dir(otherPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(otherPath, []byte(`{"type":"user","cwd":"/caminho/inexistente"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, ok := ConversationDir(otherPath, dirB); ok {
		t.Fatalf("esperava false, veio (%q, true)", got)
	}
}
