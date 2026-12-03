// Package blocks divide uma página do Confluence (ADF) em seções e blocos de
// texto para a busca. É um pacote puro: só depende de internal/memory.
package blocks

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/memory"
)

const (
	// MaxBlockChars é o tamanho máximo de um bloco, em caracteres.
	MaxBlockChars = 1200
	// MaxPageText é o máximo de texto extraído de uma página, em bytes.
	MaxPageText = 300 * 1024
	// StartSection é a seção do que vem antes do primeiro título.
	StartSection = "Início"
)

// Block é um trecho de texto de uma seção da página.
type Block struct {
	SectionN                   int // índice da seção; 0 é o início da página
	SectionPath, SectionAnchor string
	Ordinal                    int // posição do bloco dentro da seção
	Text, Hash                 string
}

type node struct {
	Type  string `json:"type"`
	Text  string `json:"text"`
	Attrs struct {
		Level     int             `json:"level"`
		Text      string          `json:"text"`      // mention, status, emoji
		ShortName string          `json:"shortName"` // emoji sem text
		Timestamp json.RawMessage `json:"timestamp"` // date: texto (ou número) com o tempo Unix
		URL       string          `json:"url"`       // inlineCard
	} `json:"attrs"`
	Content []node `json:"content"`
}

type heading struct {
	level int
	title string
}

type splitter struct {
	out       []Block
	stack     []heading
	sectionN  int
	ordinal   int
	size      int
	truncated bool
}

// Split lê o ADF (o JSON do nó doc) e devolve os blocos na ordem da página.
// truncated é true quando o texto passou de MaxPageText e o resto foi largado.
func Split(adf []byte) (bs []Block, truncated bool, err error) {
	var doc node
	if err := json.Unmarshal(adf, &doc); err != nil {
		return nil, false, fmt.Errorf("ADF inválido: %w", err)
	}
	s := &splitter{}
	s.walk(doc.Content)
	return s.out, s.truncated, nil
}

func (s *splitter) walk(nodes []node) {
	for _, n := range nodes {
		if s.truncated {
			return
		}
		switch n.Type {
		case "heading":
			s.startSection(n)
		case "paragraph", "codeBlock":
			s.emit(clean(inline(n)))
		case "bulletList", "orderedList", "taskList", "decisionList":
			s.emit(strings.Join(listLines(n, 0), "\n"))
		case "table":
			s.emit(tableText(n))
		case "extension", "inlineExtension", "mediaSingle", "mediaGroup", "media",
			"inlineCard", "blockCard", "embedCard":
			// macros e mídia não têm texto para a busca
		default: // blockquote, panel, expand, layout, bodiedExtension…
			s.walk(n.Content)
		}
	}
}

func (s *splitter) startSection(n node) {
	title := clean(inline(n))
	if title == "" {
		return
	}
	for len(s.stack) > 0 && s.stack[len(s.stack)-1].level >= n.Attrs.Level {
		s.stack = s.stack[:len(s.stack)-1]
	}
	s.stack = append(s.stack, heading{n.Attrs.Level, title})
	s.sectionN++
	s.ordinal = 0
}

func (s *splitter) emit(text string) {
	if text == "" {
		return
	}
	path, anchor := StartSection, ""
	if len(s.stack) > 0 {
		titles := make([]string, len(s.stack))
		for i, h := range s.stack {
			titles[i] = h.title
		}
		path = strings.Join(titles, " › ")
		anchor = Anchor(s.stack[len(s.stack)-1].title)
	}
	for _, piece := range cut(text, MaxBlockChars) {
		if s.size+len(piece) > MaxPageText {
			s.truncated = true
			return
		}
		s.size += len(piece)
		s.out = append(s.out, Block{SectionN: s.sectionN, SectionPath: path,
			SectionAnchor: anchor, Ordinal: s.ordinal, Text: piece, Hash: Hash(piece)})
		s.ordinal++
	}
}

func clean(s string) string {
	out, _ := memory.CleanText(s, 0)
	return out
}

// inline junta o texto dos filhos. Menção, estado, emoji, data e cartão de
// link entram com o texto que a página mostra; macros e mídia ficam de fora.
func inline(n node) string {
	switch n.Type {
	case "text":
		return n.Text
	case "hardBreak":
		return " "
	case "mention", "status":
		return n.Attrs.Text
	case "emoji":
		if n.Attrs.Text != "" {
			return n.Attrs.Text
		}
		return n.Attrs.ShortName
	case "date":
		return dateText(n.Attrs.Timestamp)
	case "inlineCard":
		if n.Attrs.URL == "" {
			return ""
		}
		return " " + n.Attrs.URL + " " // o endereço não gruda no texto vizinho
	case "extension", "inlineExtension", "mediaSingle", "mediaGroup", "media",
		"blockCard", "embedCard":
		return ""
	}
	var b strings.Builder
	for _, c := range n.Content {
		b.WriteString(inline(c))
	}
	return b.String()
}

// dateText mostra o timestamp do nó date como AAAA-MM-DD, em UTC. O ADF guarda
// um texto com o tempo Unix: em milissegundos no Confluence, e em segundos no
// exemplo da documentação; valores abaixo de 10^11 contam como segundos.
func dateText(raw json.RawMessage) string {
	v := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return ""
	}
	t := time.UnixMilli(n)
	if n < 1e11 && n > -1e11 {
		t = time.Unix(n, 0)
	}
	return t.UTC().Format("2006-01-02")
}

// listLines devolve uma linha por item, com a lista aninhada recuada.
func listLines(list node, depth int) []string {
	var lines []string
	for i, item := range list.Content {
		prefix := strings.Repeat("  ", depth) + "- "
		if list.Type == "orderedList" {
			prefix = fmt.Sprintf("%s%d. ", strings.Repeat("  ", depth), i+1)
		}
		var own []string
		var nested [][]string
		for _, c := range item.Content {
			switch c.Type {
			case "bulletList", "orderedList", "taskList", "decisionList":
				nested = append(nested, listLines(c, depth+1))
			default:
				own = append(own, inline(c))
			}
		}
		if len(item.Content) > 0 && item.Content[0].Type == "text" { // taskItem: texto direto
			own = []string{inline(item)}
			nested = nil
		}
		if text := clean(strings.Join(own, " ")); text != "" {
			lines = append(lines, prefix+text)
		}
		for _, n := range nested {
			lines = append(lines, n...)
		}
	}
	return lines
}

// tableText devolve uma linha por linha da tabela, com as células separadas por " | ".
func tableText(t node) string {
	var rows []string
	for _, r := range t.Content {
		var cells []string
		any := false
		for _, c := range r.Content {
			text := cellText(c)
			any = any || text != ""
			cells = append(cells, text)
		}
		if any {
			rows = append(rows, strings.Join(cells, " | "))
		}
	}
	return strings.Join(rows, "\n")
}

// cellText junta os blocos da célula com um espaço entre eles, para dois
// parágrafos (ou dois itens de lista) não grudarem.
func cellText(cell node) string {
	parts := make([]string, 0, len(cell.Content))
	for _, c := range cell.Content {
		switch c.Type {
		case "bulletList", "orderedList", "taskList", "decisionList":
			parts = append(parts, listLines(c, 0)...)
		default:
			parts = append(parts, inline(c))
		}
	}
	return clean(strings.Join(parts, " "))
}

// cut parte o texto em pedaços de até max caracteres, de preferência no fim de
// uma frase ou de uma linha, senão no último espaço, senão no limite.
func cut(text string, max int) []string {
	r := []rune(text)
	var out []string
	for len(r) > max {
		n := breakAt(r, max)
		if piece := strings.TrimSpace(string(r[:n])); piece != "" {
			out = append(out, piece)
		}
		r = []rune(strings.TrimLeft(string(r[n:]), " \n"))
	}
	if piece := strings.TrimSpace(string(r)); piece != "" {
		out = append(out, piece)
	}
	return out
}

func breakAt(r []rune, max int) int {
	for i := max - 1; i > 0; i-- {
		if r[i] == '\n' || (strings.ContainsRune(".!?", r[i]) && i+1 < len(r) && r[i+1] == ' ') {
			return i + 1
		}
	}
	for i := max; i > 0; i-- {
		if r[i] == ' ' {
			return i
		}
	}
	return max
}
