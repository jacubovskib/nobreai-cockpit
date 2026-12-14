package accounts

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
)

// OmittedMarker substitui resultados grandes de ferramenta e imagens na cópia da conversa.
const OmittedMarker = "saída omitida na troca de conta; leia de novo se precisar"

const (
	treatMaxResultBytes = 2048
	treatKeepRecent     = 20
)

// TreatStats resume o tratamento aplicado a um arquivo .jsonl da conversa.
type TreatStats struct {
	Lines   int
	Dropped int
	Omitted int
}

type preservedMsgs struct {
	UUIDs    []string `json:"uuids"`
	AllUUIDs []string `json:"allUuids"`
}

type compactMeta struct {
	PreservedSegment *struct {
		HeadUUID string `json:"headUuid"`
	} `json:"preservedSegment"`
	PreservedMessages *preservedMsgs `json:"preservedMessages"`
}

type treatLineMeta struct {
	Type              string          `json:"type"`
	Subtype           string          `json:"subtype"`
	UUID              string          `json:"uuid"`
	CompactMetadata   *compactMeta    `json:"compactMetadata"`
	PreservedMessages *preservedMsgs  `json:"preservedMessages"`
	Message           json.RawMessage `json:"message"`
}

type treatMsgContent struct {
	Content json.RawMessage `json:"content"`
}

type treatContentBlock struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
}

type treatToolResultRef struct {
	lineIdx   int
	blockIdx  int
	toolUseID string
	candidate bool
}

// TreatTranscript lê uma conversa .jsonl em r e escreve em w a versão tratada
// para levar a outra conta. Linhas não alteradas saem byte a byte.
func TreatTranscript(w io.Writer, r io.Reader) (TreatStats, error) {
	var stats TreatStats
	br := bufio.NewReader(r)

	var rawLines [][]byte
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			rawLines = append(rawLines, line)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return stats, err
		}
	}
	stats.Lines = len(rawLines)
	if len(rawLines) == 0 {
		return stats, nil
	}

	metas := make([]treatLineMeta, len(rawLines))
	valid := make([]bool, len(rawLines))
	toolNames := make(map[string]string)
	lastBoundary := -1

	for i, raw := range rawLines {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 || trimmed[0] != '{' {
			continue
		}
		var m treatLineMeta
		if err := json.Unmarshal(trimmed, &m); err != nil {
			continue
		}
		metas[i] = m
		valid[i] = true

		if m.Type == "system" && m.Subtype == "compact_boundary" {
			lastBoundary = i
		}
		if m.Type == "assistant" && len(m.Message) > 0 {
			collectToolNames(m.Message, toolNames)
		}
	}

	dropped := make([]bool, len(rawLines))
	if lastBoundary >= 0 {
		cutIdx := lastBoundary
		preserved := preservedUUIDs(metas[lastBoundary])
		if len(preserved) > 0 {
			for i := 0; i < lastBoundary; i++ {
				if valid[i] && metas[i].UUID != "" && preserved[metas[i].UUID] {
					cutIdx = i
					break
				}
			}
		}
		for i := 0; i < cutIdx; i++ {
			if valid[i] && droppableBeforeCompaction(metas[i].Type) {
				dropped[i] = true
				stats.Dropped++
			}
		}
	}

	var toolResults []treatToolResultRef
	for i := range rawLines {
		if dropped[i] || !valid[i] || metas[i].Type != "user" || len(metas[i].Message) == 0 {
			continue
		}
		blocks, ok := parseContentBlocks(metas[i].Message)
		if !ok {
			continue
		}
		for bi, blk := range blocks {
			if blk.Type != "tool_result" {
				continue
			}
			toolResults = append(toolResults, treatToolResultRef{
				lineIdx:   i,
				blockIdx:  bi,
				toolUseID: blk.ToolUseID,
				candidate: isOmissionCandidate(blk.Content),
			})
		}
	}

	omitByLine := make(map[int]map[int]bool)
	recentStart := len(toolResults) - treatKeepRecent
	if recentStart < 0 {
		recentStart = 0
	}
	for idx, ref := range toolResults {
		if idx >= recentStart || !ref.candidate {
			continue
		}
		if name := toolNames[ref.toolUseID]; name == "Agent" || name == "Task" {
			continue
		}
		if omitByLine[ref.lineIdx] == nil {
			omitByLine[ref.lineIdx] = make(map[int]bool)
		}
		omitByLine[ref.lineIdx][ref.blockIdx] = true
	}

	markerJSON, err := encodeNoEscapeHTML(OmittedMarker)
	if err != nil {
		return stats, err
	}

	for i, raw := range rawLines {
		if dropped[i] {
			continue
		}
		blocksToOmit := omitByLine[i]
		if len(blocksToOmit) == 0 {
			if _, err := w.Write(raw); err != nil {
				return stats, err
			}
			continue
		}
		rewritten, count, err := rewriteOmittedLine(raw, blocksToOmit, markerJSON)
		if err != nil {
			// Linha inesperada: preserva original sem falhar a troca.
			if _, werr := w.Write(raw); werr != nil {
				return stats, werr
			}
			continue
		}
		stats.Omitted += count
		if _, err := w.Write(rewritten); err != nil {
			return stats, err
		}
	}

	return stats, nil
}

func droppableBeforeCompaction(typ string) bool {
	switch typ {
	case "user", "assistant", "attachment", "system":
		return true
	default:
		return false
	}
}

func preservedUUIDs(m treatLineMeta) map[string]bool {
	out := make(map[string]bool)
	add := func(id string) {
		if id != "" {
			out[id] = true
		}
	}
	addMsgs := func(pm *preservedMsgs) {
		if pm == nil {
			return
		}
		for _, id := range pm.UUIDs {
			add(id)
		}
		for _, id := range pm.AllUUIDs {
			add(id)
		}
	}
	if m.CompactMetadata != nil {
		if m.CompactMetadata.PreservedSegment != nil {
			add(m.CompactMetadata.PreservedSegment.HeadUUID)
		}
		addMsgs(m.CompactMetadata.PreservedMessages)
	}
	addMsgs(m.PreservedMessages)
	return out
}

func collectToolNames(msgRaw json.RawMessage, names map[string]string) {
	blocks, ok := parseContentBlocks(msgRaw)
	if !ok {
		return
	}
	for _, blk := range blocks {
		if blk.Type == "tool_use" && blk.ID != "" && blk.Name != "" {
			names[blk.ID] = blk.Name
		}
	}
}

func parseContentBlocks(msgRaw json.RawMessage) ([]treatContentBlock, bool) {
	var msg treatMsgContent
	if err := json.Unmarshal(msgRaw, &msg); err != nil {
		return nil, false
	}
	trimmed := bytes.TrimSpace(msg.Content)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, false
	}
	var blocks []treatContentBlock
	if err := json.Unmarshal(trimmed, &blocks); err != nil {
		return nil, false
	}
	return blocks, true
}

func isOmissionCandidate(content json.RawMessage) bool {
	trimmed := bytes.TrimSpace(content)
	if len(trimmed) == 0 {
		return false
	}
	switch trimmed[0] {
	case '"':
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return false
		}
		return len(s) > treatMaxResultBytes
	case '[':
		var items []json.RawMessage
		if err := json.Unmarshal(trimmed, &items); err != nil || len(items) == 0 {
			return false
		}
		hasImage := false
		textBytes := 0
		for _, item := range items {
			var part struct {
				Type string `json:"type"`
				Text string `json:"text"`
			}
			if err := json.Unmarshal(item, &part); err != nil {
				return false
			}
			switch part.Type {
			case "text":
				textBytes += len(part.Text)
			case "image":
				hasImage = true
			default:
				return false
			}
		}
		return hasImage || textBytes > treatMaxResultBytes
	default:
		return false
	}
}

func rewriteOmittedLine(raw []byte, blocksToOmit map[int]bool, markerJSON []byte) ([]byte, int, error) {
	body, ending := splitLineEnding(raw)

	var top map[string]json.RawMessage
	if err := json.Unmarshal(body, &top); err != nil {
		return nil, 0, err
	}

	var msg map[string]json.RawMessage
	if err := json.Unmarshal(top["message"], &msg); err != nil {
		return nil, 0, err
	}

	var content []json.RawMessage
	if err := json.Unmarshal(msg["content"], &content); err != nil {
		return nil, 0, err
	}

	omitted := 0
	for bi := range blocksToOmit {
		if bi < 0 || bi >= len(content) {
			continue
		}
		var blk map[string]json.RawMessage
		if err := json.Unmarshal(content[bi], &blk); err != nil {
			return nil, 0, err
		}
		blk["content"] = json.RawMessage(markerJSON)
		encBlk, err := encodeNoEscapeHTML(blk)
		if err != nil {
			return nil, 0, err
		}
		content[bi] = encBlk
		omitted++
	}
	if omitted == 0 {
		return raw, 0, nil
	}

	encContent, err := encodeNoEscapeHTML(content)
	if err != nil {
		return nil, 0, err
	}
	msg["content"] = encContent

	encMsg, err := encodeNoEscapeHTML(msg)
	if err != nil {
		return nil, 0, err
	}
	top["message"] = encMsg

	if tur, ok := top["toolUseResult"]; ok && len(bytes.TrimSpace(tur)) > 0 {
		if updated, changed, err := omitLargeStrings(tur, markerJSON); err == nil && changed {
			top["toolUseResult"] = updated
		}
	}

	out, err := encodeNoEscapeHTML(top)
	if err != nil {
		return nil, 0, err
	}
	if len(ending) > 0 {
		out = append(out, ending...)
	}
	return out, omitted, nil
}

func omitLargeStrings(raw json.RawMessage, markerJSON []byte) (json.RawMessage, bool, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return raw, false, nil
	}
	switch trimmed[0] {
	case '"':
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return raw, false, err
		}
		if len(s) > treatMaxResultBytes {
			return json.RawMessage(markerJSON), true, nil
		}
		return raw, false, nil
	case '{':
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &obj); err != nil {
			return raw, false, err
		}
		changed := false
		for k, v := range obj {
			nv, ch, err := omitLargeStrings(v, markerJSON)
			if err != nil {
				return raw, false, err
			}
			if ch {
				obj[k] = nv
				changed = true
			}
		}
		if !changed {
			return raw, false, nil
		}
		enc, err := encodeNoEscapeHTML(obj)
		return enc, true, err
	case '[':
		var arr []json.RawMessage
		if err := json.Unmarshal(trimmed, &arr); err != nil {
			return raw, false, err
		}
		changed := false
		for i, v := range arr {
			nv, ch, err := omitLargeStrings(v, markerJSON)
			if err != nil {
				return raw, false, err
			}
			if ch {
				arr[i] = nv
				changed = true
			}
		}
		if !changed {
			return raw, false, nil
		}
		enc, err := encodeNoEscapeHTML(arr)
		return enc, true, err
	default:
		return raw, false, nil
	}
}

func splitLineEnding(raw []byte) (body, ending []byte) {
	if bytes.HasSuffix(raw, []byte("\r\n")) {
		return raw[:len(raw)-2], raw[len(raw)-2:]
	}
	if bytes.HasSuffix(raw, []byte("\n")) {
		return raw[:len(raw)-1], raw[len(raw)-1:]
	}
	return raw, nil
}

func encodeNoEscapeHTML(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	b := buf.Bytes()
	return bytes.TrimSuffix(b, []byte("\n")), nil
}
