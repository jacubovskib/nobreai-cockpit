package blocks

import (
	"bytes"
	"compress/zlib"
	"context"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// SplitPDF extrai texto de um arquivo .pdf. Se `pdftotext` (poppler) estiver
// instalado, tenta usá-lo primeiro por fidelidade; senão (ou em caso de falha),
// usa extrator puro em Go que lê streams FlateDecode e operadores Tj/TJ.
func SplitPDF(data []byte) (bs []Block, truncated bool, err error) {
	if !bytes.HasPrefix(bytes.TrimSpace(data), []byte("%PDF")) {
		return nil, false, fmt.Errorf("arquivo não é um PDF válido")
	}
	txt := extractPDFWithTool(data)
	if strings.TrimSpace(txt) == "" {
		txt = extractPDFPureGo(data)
	}
	if strings.TrimSpace(txt) == "" {
		return nil, false, fmt.Errorf("não foi possível extrair texto deste PDF (pode ser imagem escaneada)")
	}
	bs, truncated = SplitPlainText(txt)
	return bs, truncated, nil
}

func extractPDFWithTool(data []byte) string {
	bin, err := exec.LookPath("pdftotext")
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-", "-")
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return string(out)
}

var (
	rePDFStream = regexp.MustCompile(`(?s)stream\r?\n(.*?)\r?\nendstream`)
	rePDFTj     = regexp.MustCompile(`\(((?:\\.|[^\\()])*)\)\s*Tj`)
	rePDFTJ     = regexp.MustCompile(`\[((?:[^\[\]]|\([^)]*\))*)\]\s*TJ`)
	rePDFStr    = regexp.MustCompile(`\(((?:\\.|[^\\()])*)\)`)
)

// extractPDFPureGo percorre os streams do PDF (descompactando zlib quando
// aplicável) e coleta literais de texto dos operadores Tj e TJ.
func extractPDFPureGo(data []byte) string {
	var parts []string
	// Primeiro tenta streams; se não achar, varre o corpo bruto.
	matches := rePDFStream.FindAllSubmatch(data, -1)
	chunks := make([][]byte, 0, len(matches)+1)
	for _, m := range matches {
		raw := m[1]
		if zr, err := zlib.NewReader(bytes.NewReader(raw)); err == nil {
			if dec, err := io.ReadAll(io.LimitReader(zr, 4<<20)); err == nil && len(dec) > 0 {
				chunks = append(chunks, dec)
			}
			_ = zr.Close()
		} else {
			chunks = append(chunks, raw)
		}
	}
	if len(chunks) == 0 {
		chunks = append(chunks, data)
	}

	for _, ch := range chunks {
		var lineBuf strings.Builder
		for _, m := range rePDFTj.FindAllSubmatch(ch, -1) {
			t := unescapePDFString(string(m[1]))
			if t != "" {
				lineBuf.WriteString(t)
				lineBuf.WriteByte(' ')
			}
		}
		for _, m := range rePDFTJ.FindAllSubmatch(ch, -1) {
			for _, sm := range rePDFStr.FindAllSubmatch(m[1], -1) {
				t := unescapePDFString(string(sm[1]))
				if t != "" {
					lineBuf.WriteString(t)
				}
			}
			lineBuf.WriteByte(' ')
		}
		if s := strings.TrimSpace(lineBuf.String()); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, "\n\n")
}

func unescapePDFString(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			switch s[i] {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte(' ')
			case '(', ')', '\\':
				b.WriteByte(s[i])
			default:
				b.WriteByte(s[i])
			}
			continue
		}
		if s[i] >= 32 || s[i] == '\n' || s[i] == '\t' {
			b.WriteByte(s[i])
		}
	}
	return strings.TrimSpace(b.String())
}
