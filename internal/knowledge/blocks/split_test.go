package blocks

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"unicode/utf8"
)

func load(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// paraDoc monta um ADF com um parágrafo por texto.
func paraDoc(t *testing.T, texts ...string) []byte {
	t.Helper()
	var content []map[string]any
	for _, s := range texts {
		content = append(content, map[string]any{"type": "paragraph",
			"content": []map[string]any{{"type": "text", "text": s}}})
	}
	b, err := json.Marshal(map[string]any{"version": 1, "type": "doc", "content": content})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func split(t *testing.T, adf []byte) ([]Block, bool) {
	t.Helper()
	bs, tr, err := Split(adf)
	if err != nil {
		t.Fatal(err)
	}
	return bs, tr
}

func TestSplitSections(t *testing.T) {
	bs, _ := split(t, load(t, "sections"))
	paths := []string{StartSection, "Arquitetura", "Arquitetura › Limites", "Operação"}
	if len(bs) != 4 {
		t.Fatalf("blocos = %d: %+v", len(bs), bs)
	}
	for i, b := range bs {
		if b.SectionPath != paths[i] || b.SectionN != i || b.Ordinal != 0 {
			t.Errorf("bloco %d = %+v", i, b)
		}
	}
	if bs[0].SectionAnchor != "" || bs[2].SectionAnchor != Anchor("Limites") {
		t.Errorf("âncoras: %q %q", bs[0].SectionAnchor, bs[2].SectionAnchor)
	}
	if bs[1].Text != "a" || bs[1].Hash != Hash("a") {
		t.Errorf("bloco 1 = %+v", bs[1])
	}
}

func TestSplitListAndTableOneBlock(t *testing.T) {
	bs, _ := split(t, load(t, "list_table"))
	if len(bs) != 2 {
		t.Fatalf("blocos = %d: %+v", len(bs), bs)
	}
	if bs[0].Text != "- x\n- y\n- z" {
		t.Errorf("lista = %q", bs[0].Text)
	}
	if bs[1].Text != "a | b\nc | d" {
		t.Errorf("tabela = %q", bs[1].Text)
	}
}

func TestSplitLongParagraph(t *testing.T) {
	var sb strings.Builder
	for sb.Len() < 3000 {
		sb.WriteString("Esta é uma frase de exemplo do guia. ")
	}
	bs, _ := split(t, paraDoc(t, sb.String()))
	if len(bs) < 3 {
		t.Fatalf("blocos = %d", len(bs))
	}
	for i, b := range bs {
		if n := utf8.RuneCountInString(b.Text); n > MaxBlockChars {
			t.Errorf("bloco %d tem %d caracteres", i, n)
		}
		if !strings.HasSuffix(b.Text, ".") {
			t.Errorf("bloco %d não termina em frase: %q", i, b.Text[len(b.Text)-10:])
		}
		if b.Ordinal != i {
			t.Errorf("ordinal %d = %d", i, b.Ordinal)
		}
	}
}

func TestSplitLongNoSentenceEnd(t *testing.T) {
	text := strings.Repeat("palavra ", 375) // 3000 caracteres sem ponto
	bs, _ := split(t, paraDoc(t, text))
	for i, b := range bs {
		if n := utf8.RuneCountInString(b.Text); n > MaxBlockChars {
			t.Errorf("bloco %d tem %d caracteres", i, n)
		}
		if !strings.HasSuffix(b.Text, "palavra") {
			t.Errorf("bloco %d cortado no meio da palavra", i)
		}
	}
	if len(bs) != 3 {
		t.Errorf("blocos = %d", len(bs))
	}
	bs, _ = split(t, paraDoc(t, strings.Repeat("ç", 3000)))
	if len(bs) != 3 || utf8.RuneCountInString(bs[0].Text) != MaxBlockChars {
		t.Errorf("sem espaço: %d blocos, primeiro com %d", len(bs), utf8.RuneCountInString(bs[0].Text))
	}
}

// O cartão de link entra pelo endereço; macros e mídia ficam de fora.
func TestSplitIgnoresMacrosAndMedia(t *testing.T) {
	bs, _ := split(t, load(t, "macros_media"))
	if len(bs) != 2 || bs[0].Text != "antes https://exemplo.atlassian.net/x depois" || bs[1].Text != "fim" {
		t.Errorf("blocos = %+v", bs)
	}
}

func TestSplitEmptyAndNoHeadings(t *testing.T) {
	bs, tr := split(t, load(t, "empty"))
	if len(bs) != 0 || tr {
		t.Errorf("vazio: %+v", bs)
	}
	bs, _ = split(t, load(t, "no_headings"))
	if len(bs) != 2 {
		t.Fatalf("blocos = %+v", bs)
	}
	for i, b := range bs {
		if b.SectionPath != StartSection || b.SectionN != 0 || b.Ordinal != i {
			t.Errorf("bloco %d = %+v", i, b)
		}
	}
}

func TestSplitTruncates(t *testing.T) {
	var texts []string
	for i := 0; i < 400; i++ {
		texts = append(texts, strings.Repeat("a", 1000))
	}
	bs, tr := split(t, paraDoc(t, texts...))
	if !tr {
		t.Error("truncated deveria ser true")
	}
	sum := 0
	for _, b := range bs {
		sum += len(b.Text)
	}
	if sum > MaxPageText || sum == 0 {
		t.Errorf("soma = %d", sum)
	}
}

func TestSplitParagraphNotJoined(t *testing.T) {
	bs, _ := split(t, load(t, "two_paragraphs"))
	if len(bs) != 2 || bs[0].Ordinal != 0 || bs[1].Ordinal != 1 {
		t.Errorf("blocos = %+v", bs)
	}
}

func TestHashIgnoresCaseAndAccent(t *testing.T) {
	if Hash("Ação  X") != Hash("acao x") {
		t.Error("hashes diferentes")
	}
	if Hash("a") == Hash("b") {
		t.Error("hashes iguais")
	}
}

func TestSplitInvalidJSON(t *testing.T) {
	if _, _, err := Split([]byte("{não é json")); err == nil {
		t.Error("esperava erro")
	}
}

// Os nós inline do ADF entram com o texto que a página mostra: a menção, o
// estado, o emoji (ou o shortName), a data em AAAA-MM-DD (UTC; o timestamp
// vem em milissegundos, ou em segundos no exemplo da documentação) e o
// endereço do cartão de link.
func TestSplitInlineNodes(t *testing.T) {
	bs, _ := split(t, load(t, "inline_nodes"))
	want := []string{
		"Fale com @Maria sobre o deploy",
		"Estado: Em andamento",
		"Feito 😀 e :awthanks:",
		"Prazo 2025-12-01, revisão 2020-02-19",
		"Ver https://exemplo.atlassian.net/wiki/x para detalhes",
	}
	if len(bs) != len(want) {
		t.Fatalf("blocos = %d: %+v", len(bs), bs)
	}
	for i, w := range want {
		if bs[i].Text != w {
			t.Errorf("bloco %d = %q, quero %q", i, bs[i].Text, w)
		}
	}
}

// Dois parágrafos numa célula não grudam: entre eles vai um espaço. Os itens
// de uma lista na célula também não.
func TestSplitTableCellParagraphs(t *testing.T) {
	bs, _ := split(t, load(t, "cell_paragraphs"))
	if len(bs) != 1 || bs[0].Text != "Limite | Nota\n10 req/s por cliente | fixo\n- leitura - escrita | ambos" {
		t.Errorf("blocos = %+v", bs)
	}
}
