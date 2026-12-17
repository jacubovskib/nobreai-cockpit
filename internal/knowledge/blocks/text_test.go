package blocks

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func TestSplitMarkdown(t *testing.T) {
	md := "# ADR-012 Autonomia\n\n## Contexto\nPrecisamos coordenar agentes.\n\n## Decisão\n- N1 manual\n- N2 semi-autônomo\n\n```go\n# não é heading\nfunc main() {}\n```\n"
	bs, trunc := SplitMarkdown(md)
	if trunc {
		t.Fatal("não deveria truncar")
	}
	if len(bs) != 3 {
		t.Fatalf("esperava 3 blocos, veio %d: %+v", len(bs), bs)
	}
	if bs[0].SectionPath != "ADR-012 Autonomia › Contexto" {
		t.Fatalf("seção 0 inesperada: %q", bs[0].SectionPath)
	}
	if bs[1].SectionPath != "ADR-012 Autonomia › Decisão" {
		t.Fatalf("seção 1 inesperada: %q", bs[1].SectionPath)
	}
	if !strings.Contains(bs[2].Text, "# não é heading") {
		t.Fatalf("bloco de código deveria ficar intacto: %q", bs[2].Text)
	}
}

func TestSplitTranscriptVTT(t *testing.T) {
	vtt := `WEBVTT

00:08:15.000 --> 00:08:22.000
<v Bruno>Definido iniciar o login com Google OIDC na fatia 1.</v>

00:08:23.000 --> 00:08:30.000
<v Bruno>Aproveitando user_identities da migração 006.</v>

00:14:40.000 --> 00:14:50.000
Carla: Obrigatório validar email_verified = true antes de ligar o membro.
`
	res, err := SplitFile("alinhamento-oidc.vtt", []byte(vtt))
	if err != nil {
		t.Fatalf("SplitFile vtt: %v", err)
	}
	if res.DocKind != "reuniao" {
		t.Fatalf("esperava reuniao, veio %q", res.DocKind)
	}
	if len(res.Participants) != 2 || res.Participants[0] != "Bruno" || res.Participants[1] != "Carla" {
		t.Fatalf("participantes inesperados: %+v", res.Participants)
	}
	if len(res.Blocks) != 2 {
		t.Fatalf("esperava 2 blocos agrupados por falante, veio %d: %+v", len(res.Blocks), res.Blocks)
	}
	if res.Blocks[0].SectionPath != "00:08:15 · Bruno" {
		t.Fatalf("seção 0 inesperada: %q", res.Blocks[0].SectionPath)
	}
	if len(res.Decisions) == 0 {
		t.Fatalf("esperava decisão inferida")
	}
}

func TestSplitDocx(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:body>
    <w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>Política de SLA</w:t></w:r></w:p>
    <w:p><w:r><w:t>Deploy freeze às sextas após 15h.</w:t></w:r></w:p>
  </w:body>
</w:document>`))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	res, err := SplitFile("sla-2027.docx", buf.Bytes())
	if err != nil {
		t.Fatalf("SplitFile docx: %v", err)
	}
	if len(res.Blocks) != 1 || res.Blocks[0].SectionPath != "Política de SLA" {
		t.Fatalf("blocos docx inesperados: %+v", res.Blocks)
	}
	if !strings.Contains(res.Blocks[0].Text, "Deploy freeze") {
		t.Fatalf("texto docx inesperado: %q", res.Blocks[0].Text)
	}
}

func TestSplitPDFPureGo(t *testing.T) {
	// PDF mínimo com operador Tj para exercitar o extrator puro em Go.
	pdf := "%PDF-1.4\n1 0 obj\n<< /Length 58 >>\nstream\nBT /F1 12 Tf (Decidido adotar mTLS na integracao ERP.) Tj ET\nendstream\nendobj\n%%EOF"
	res, err := SplitFile("especificacao-erp.pdf", []byte(pdf))
	if err != nil {
		t.Fatalf("SplitFile pdf: %v", err)
	}
	if len(res.Blocks) == 0 || !strings.Contains(res.Blocks[0].Text, "mTLS") {
		t.Fatalf("blocos pdf inesperados: %+v", res.Blocks)
	}
}
