package blocks

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// SplitMarkdown divide um documento Markdown por títulos (#, ##, ###…) em
// seções e blocos prontos para o FTS5, preservando blocos de código cercados.
func SplitMarkdown(md string) (bs []Block, truncated bool) {
	s := &splitter{}
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	var buf []string
	inCode := false
	flush := func() {
		if len(buf) == 0 {
			return
		}
		text := clean(strings.Join(buf, "\n"))
		buf = nil
		if text != "" {
			s.emit(text)
		}
	}
	for _, raw := range lines {
		if s.truncated {
			break
		}
		trimmed := strings.TrimSpace(raw)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inCode = !inCode
			buf = append(buf, raw)
			continue
		}
		if !inCode {
			if lvl, title, ok := parseHeading(trimmed); ok {
				flush()
				s.pushHeading(lvl, title)
				continue
			}
			if trimmed == "" {
				flush()
				continue
			}
		}
		buf = append(buf, raw)
	}
	if !s.truncated {
		flush()
	}
	return s.out, s.truncated
}

func (s *splitter) pushHeading(level int, title string) {
	title = clean(title)
	if title == "" {
		return
	}
	for len(s.stack) > 0 && s.stack[len(s.stack)-1].level >= level {
		s.stack = s.stack[:len(s.stack)-1]
	}
	s.stack = append(s.stack, heading{level: level, title: title})
	s.sectionN++
	s.ordinal = 0
}

func parseHeading(line string) (int, string, bool) {
	if !strings.HasPrefix(line, "#") {
		return 0, "", false
	}
	n := 0
	for n < len(line) && n < 6 && line[n] == '#' {
		n++
	}
	if n == 0 || n >= len(line) || line[n] != ' ' {
		return 0, "", false
	}
	title := strings.TrimSpace(strings.TrimRight(line[n+1:], "#"))
	return n, title, title != ""
}

// SplitPlainText divide texto simples por parágrafos (linhas em branco).
func SplitPlainText(txt string) (bs []Block, truncated bool) {
	s := &splitter{}
	paras := strings.Split(strings.ReplaceAll(txt, "\r\n", "\n"), "\n\n")
	for _, p := range paras {
		if s.truncated {
			break
		}
		t := clean(p)
		if t != "" {
			s.emit(t)
		}
	}
	return s.out, s.truncated
}

var (
	reTimeArrow = regexp.MustCompile(`^(\d{1,2}:)?\d{2}:\d{2}[.,]\d{3}\s*-->\s*(\d{1,2}:)?\d{2}:\d{2}[.,]\d{3}`)
	reVTTVoice  = regexp.MustCompile(`^<v\s+([^>]+)>(.*)$`)
	reHTMLTags  = regexp.MustCompile(`<[^>]+>`)
	reSpeaker   = regexp.MustCompile(`^([A-ZÀ-Ý][A-Za-zÀ-ÿ0-9 ._-]{1,34}):\s+(.+)$`)
)

// TranscriptCue é uma fala extraída de um arquivo .vtt ou .srt.
type TranscriptCue struct {
	Timestamp string
	Speaker   string
	Text      string
}

// ParseTranscript lê legendas/transcrições WebVTT (.vtt) e SubRip (.srt).
func ParseTranscript(raw string) []TranscriptCue {
	lines := strings.Split(strings.ReplaceAll(strings.TrimPrefix(raw, "\ufeff"), "\r\n", "\n"), "\n")
	var cues []TranscriptCue
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if !reTimeArrow.MatchString(line) {
			continue
		}
		ts := strings.Fields(line)[0]
		ts = strings.Split(strings.ReplaceAll(ts, ",", "."), ".")[0]
		var body []string
		for i+1 < len(lines) {
			next := strings.TrimSpace(lines[i+1])
			if next == "" {
				break
			}
			i++
			body = append(body, next)
		}
		joined := strings.TrimSpace(strings.Join(body, " "))
		if joined == "" {
			continue
		}
		speaker := ""
		if m := reVTTVoice.FindStringSubmatch(joined); m != nil {
			speaker = strings.TrimSpace(m[1])
			joined = strings.TrimSpace(m[2])
		}
		joined = strings.TrimSpace(reHTMLTags.ReplaceAllString(joined, ""))
		if speaker == "" {
			if m := reSpeaker.FindStringSubmatch(joined); m != nil {
				speaker = strings.TrimSpace(m[1])
				joined = strings.TrimSpace(m[2])
			}
		}
		if joined == "" {
			continue
		}
		cues = append(cues, TranscriptCue{Timestamp: ts, Speaker: speaker, Text: joined})
	}
	return cues
}

// SplitTranscript divide transcrições .vtt/.srt agrupando falas consecutivas
// da mesma pessoa em blocos legíveis com horário e falante na seção.
func SplitTranscript(raw string) (bs []Block, participants []string, truncated bool) {
	cues := ParseTranscript(raw)
	if len(cues) == 0 {
		b, tr := SplitPlainText(raw)
		return b, nil, tr
	}
	s := &splitter{}
	var curSpeaker, curTS string
	var buf []string
	flush := func() {
		if len(buf) == 0 {
			return
		}
		sec := curTS
		if curSpeaker != "" {
			sec = curTS + " · " + curSpeaker
		}
		if sec == "" {
			sec = StartSection
		}
		s.stack = []heading{{level: 1, title: sec}}
		s.sectionN++
		s.ordinal = 0
		s.emit(clean(strings.Join(buf, " ")))
		buf = nil
	}
	for _, c := range cues {
		if s.truncated {
			break
		}
		if c.Speaker != "" && !slices.Contains(participants, c.Speaker) {
			participants = append(participants, c.Speaker)
		}
		joinedLen := 0
		for _, x := range buf {
			joinedLen += len(x) + 1
		}
		if len(buf) > 0 && (c.Speaker != curSpeaker || joinedLen+len(c.Text) > 700) {
			flush()
		}
		if len(buf) == 0 {
			curSpeaker = c.Speaker
			curTS = c.Timestamp
		}
		buf = append(buf, c.Text)
	}
	if !s.truncated {
		flush()
	}
	return s.out, participants, s.truncated
}

// SplitDocx lê um arquivo .docx (ZIP com word/document.xml) sem dependências
// externas e divide títulos e parágrafos em blocos.
func SplitDocx(data []byte) (bs []Block, truncated bool, err error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, false, fmt.Errorf("docx inválido: %w", err)
	}
	var docXML io.ReadCloser
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			docXML, err = f.Open()
			if err != nil {
				return nil, false, err
			}
			break
		}
	}
	if docXML == nil {
		return nil, false, fmt.Errorf("docx sem word/document.xml")
	}
	defer docXML.Close()

	dec := xml.NewDecoder(docXML)
	s := &splitter{}
	var inPara, inText bool
	var style string
	var buf strings.Builder
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, false, fmt.Errorf("ler docx: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "p":
				inPara = true
				style = ""
				buf.Reset()
			case "pStyle":
				if inPara {
					for _, a := range t.Attr {
						if a.Name.Local == "val" {
							style = a.Value
						}
					}
				}
			case "t":
				if inPara {
					inText = true
				}
			case "br", "tab":
				if inPara {
					buf.WriteByte(' ')
				}
			}
		case xml.CharData:
			if inText {
				buf.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inText = false
			case "p":
				inPara = false
				txt := clean(buf.String())
				if txt == "" || s.truncated {
					continue
				}
				if lvl := docxHeadingLevel(style); lvl > 0 {
					s.pushHeading(lvl, txt)
				} else {
					s.emit(txt)
				}
			}
		}
	}
	return s.out, s.truncated, nil
}

func docxHeadingLevel(style string) int {
	low := strings.ToLower(style)
	for i := 1; i <= 6; i++ {
		n := string(rune('0' + i))
		if low == "heading"+n || low == "titulo"+n || low == "ttulo"+n || strings.HasSuffix(low, "heading"+n) {
			return i
		}
	}
	return 0
}

// FileAnalysis resume o resultado de leitura e pré-classificação de um arquivo
// importado (.md, .txt, .vtt, .srt, .docx) ou texto colado.
type FileAnalysis struct {
	Title        string
	DocKind      string
	Summary      string
	Participants []string
	Decisions    []string
	Tags         []string
	Blocks       []Block
	Truncated    bool
}

// SplitFile lê um arquivo pelo nome/extensão e devolve os blocos + heurística
// inicial de classificação (título, tipo, resumo, participantes e decisões).
func SplitFile(filename string, data []byte) (FileAnalysis, error) {
	ext := strings.ToLower(filepath.Ext(filename))
	var res FileAnalysis
	var err error
	rawText := string(data)

	switch ext {
	case ".vtt", ".srt":
		res.Blocks, res.Participants, res.Truncated = SplitTranscript(rawText)
		res.DocKind = "reuniao"
	case ".docx":
		res.Blocks, res.Truncated, err = SplitDocx(data)
		if err != nil {
			return res, err
		}
		res.DocKind = "externo"
	case ".pdf":
		res.Blocks, res.Truncated, err = SplitPDF(data)
		if err != nil {
			return res, err
		}
		res.DocKind = "externo"
	case ".md", ".markdown":
		res.Blocks, res.Truncated = SplitMarkdown(rawText)
		res.DocKind = inferKindFromPath(filename, rawText)
	default: // .txt ou texto colado
		res.Blocks, res.Truncated = SplitPlainText(rawText)
		res.DocKind = inferKindFromPath(filename, rawText)
	}

	res.Title = inferTitle(filename, rawText, res.Blocks)
	res.Summary = inferSummary(res.Blocks)
	res.Decisions = inferDecisions(res.Blocks)
	res.Tags = inferTags(filename, res.DocKind)
	return res, nil
}

func inferKindFromPath(name, text string) string {
	low := strings.ToLower(strings.ReplaceAll(name, `\`, "/"))
	switch {
	case strings.Contains(low, "adr") || strings.Contains(low, "decis"):
		return "adr"
	case strings.Contains(low, "reuniao") || strings.Contains(low, "meeting") || strings.Contains(low, "call") || strings.Contains(low, "ata"):
		return "reuniao"
	case strings.Contains(low, "spec") || strings.Contains(low, "plan") || strings.Contains(low, "design") || strings.Contains(low, "rfc"):
		return "spec"
	case strings.Contains(low, "regra") || strings.Contains(low, "rule"):
		return "regra"
	}
	head := strings.ToLower(text)
	if len(head) > 600 {
		head = head[:600]
	}
	if strings.Contains(head, "## decisão") || strings.Contains(head, "### decisão") || strings.Contains(head, "## contexto") {
		return "adr"
	}
	return "nota"
}

func inferTitle(filename, raw string, bs []Block) string {
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(line)
		if lvl, title, ok := parseHeading(t); ok && lvl == 1 {
			return title
		}
	}
	base := strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))
	base = strings.NewReplacer("-", " ", "_", " ").Replace(strings.TrimSpace(base))
	if base != "" && base != "." {
		return strings.ToUpper(base[:1]) + base[1:]
	}
	if len(bs) > 0 {
		first := strings.TrimSpace(bs[0].Text)
		if len(first) > 72 {
			first = first[:72] + "…"
		}
		return first
	}
	return "Documento importado"
}

func inferSummary(bs []Block) string {
	if len(bs) == 0 {
		return ""
	}
	var parts []string
	total := 0
	for _, b := range bs {
		t := strings.TrimSpace(b.Text)
		if t == "" {
			continue
		}
		parts = append(parts, t)
		total += len(t)
		if total >= 280 || len(parts) >= 2 {
			break
		}
	}
	out := strings.Join(parts, " ")
	if len(out) > 360 {
		out = strings.TrimSpace(out[:357]) + "…"
	}
	return out
}

func inferDecisions(bs []Block) []string {
	var out []string
	for _, b := range bs {
		for _, line := range strings.Split(b.Text, "\n") {
			t := strings.TrimSpace(strings.TrimLeft(line, "-*• "))
			low := strings.ToLower(t)
			if len(t) < 16 || len(t) > 220 {
				continue
			}
			if strings.Contains(low, "decidido") || strings.Contains(low, "definido") ||
				strings.Contains(low, "combinado") || strings.Contains(low, "decisão:") ||
				strings.Contains(low, "vamos usar") || strings.Contains(low, "obrigat") {
				if !slices.Contains(out, t) {
					out = append(out, t)
					if len(out) >= 4 {
						return out
					}
				}
			}
		}
	}
	return out
}

func inferTags(filename, kind string) []string {
	tags := []string{}
	if kind != "" {
		tags = append(tags, kind)
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(filename)), ".")
	if ext != "" && !slices.Contains(tags, ext) {
		tags = append(tags, ext)
	}
	return tags
}
