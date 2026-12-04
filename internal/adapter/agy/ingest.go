package agy

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"sync"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/agentcore"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/usage"
)

// Ingest lê o transcript_full.jsonl da sessão em segundo plano (agentcore.Ingester).
func (a *Adapter) Ingest(sess domain.Session, ev agentcore.Event) {
	path := ev.TranscriptPath
	if path == "" {
		path = sess.TranscriptPath
	}
	if path == "" {
		return
	}
	a.ingestAsync(sess, path, 0)
	if ev.Kind == agentcore.TurnEnd {
		for _, d := range a.retries {
			a.ingestAsync(sess, path, d)
		}
		a.TriggerQuotaRefresh()
	}
}

// Observe dispara a leitura incremental a cada Prompt (pega o turno anterior
// se o Stop não tiver gravado a última linha ainda) e grava o TranscriptPath na
// sessão se chegou só depois do início.
func (a *Adapter) Observe(sess domain.Session, ev agentcore.Event) {
	if a.st == nil {
		return
	}
	if ev.TranscriptPath != "" && ev.TranscriptPath != sess.TranscriptPath && ev.SubagentID == "" {
		if err := a.st.SetTranscriptPath(sess.ID, ev.TranscriptPath); err != nil {
			log.Printf("hook agy: guardar transcript da sessão %s: %v", sess.ID, err)
		}
		sess.TranscriptPath = ev.TranscriptPath
	}
	if (ev.Kind == agentcore.Prompt || ev.Kind == agentcore.ToolAfter) && sess.TranscriptPath != "" {
		a.ingestAsync(sess, sess.TranscriptPath, 0)
	}
}

// Wait cancela as releituras agendadas e espera as leituras em andamento.
func (a *Adapter) Wait() {
	a.quitOnce.Do(func() { close(a.quit) })
	a.wg.Wait()
}

func (a *Adapter) ingestAsync(sess domain.Session, path string, delay time.Duration) {
	if a.st == nil || path == "" {
		return
	}
	now := a.now()
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		if delay > 0 {
			t := time.NewTimer(delay)
			defer t.Stop()
			select {
			case <-t.C:
			case <-a.quit:
				return
			}
		}
		changed, err := a.readLocked(sess, path, now)
		if err != nil {
			log.Printf("hook agy: histórico da sessão %s: %v", sess.ID, err)
		}
		if changed && a.publish != nil {
			a.publish("usage")
		}
	}()
}

func (a *Adapter) readLocked(sess domain.Session, path string, now time.Time) (changed bool, err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("hook agy: pânico ao ler o histórico da sessão %s: %v\n%s", sess.ID, r, debug.Stack())
			changed, err = false, nil
		}
	}()
	mu, _ := a.ingest.LoadOrStore(sess.ID, &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	defer mu.(*sync.Mutex).Unlock()
	return a.readTranscript(sess, path, now)
}

func (a *Adapter) readTranscript(sess domain.Session, path string, now time.Time) (bool, error) {
	off, st, err := a.st.ContextCursor(sess.ID, path)
	if err != nil {
		return false, err
	}
	h, err := parseTranscript(path, off)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if h.reset {
		off, st = 0, usage.ContextState{LastTurn: -1}
	}
	var known []usage.ContextTurn
	if !h.reset && off > 0 {
		if known, err = a.st.ContextTurnsOf(sess.ID, path); err != nil {
			return false, err
		}
	}
	if h.next == off && !h.reset && len(h.steps) == 0 {
		return false, nil
	}

	turns, touched := mergeTurns(known, h.steps)
	if len(turns) > 0 {
		last := turns[len(turns)-1]
		st.Segment = last.Segment
		st.LastTurn = last.Turn
		st.LastMessageID = last.MessageID
	}
	rows, outs, model := buildRows(sess, h.steps, turns, now)
	var saved []usage.ContextTurn
	for _, t := range turns {
		if touched[t.MessageID] {
			saved = append(saved, t)
		}
	}

	// O uso vai antes do SaveContext (que avança o cursor).
	if err := a.st.UpsertUsage(rows); err != nil {
		return false, err
	}
	if err := a.st.SaveContext(sess.ID, path, h.reset, outs, saved, h.next, st); err != nil {
		return false, err
	}
	if err := a.st.SetFileOffset(sess.ID, path, h.next); err != nil {
		return false, err
	}
	if model != "" {
		if err := a.st.SetSessionModel(sess.ID, model); err != nil {
			return false, err
		}
	}
	return len(rows) > 0 || len(saved) > 0 || len(outs) > 0, nil
}

type transcriptToolCall struct {
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

type transcriptStep struct {
	StepIndex       int                  `json:"step_index"`
	Type            string               `json:"type"`
	Status          string               `json:"status"`
	Error           string               `json:"error"`
	CreatedAt       string               `json:"created_at"`
	Model           string               `json:"model"`
	InputTokens     int64                `json:"input_tokens"`
	CacheReadTokens int64                `json:"cache_read_tokens"`
	OutputTokens    int64                `json:"output_tokens"`
	Content         string               `json:"content"`
	ToolCalls       []transcriptToolCall `json:"tool_calls"`
}

type parsedStep struct {
	index      int
	typ        string
	at         time.Time
	model      string
	input      int64
	cacheRead  int64
	output     int64
	contentLen int64
	isError    bool
	toolCalls  []transcriptToolCall
}

type parsedTranscript struct {
	steps []parsedStep
	next  int64
	reset bool
}

func parseTranscript(path string, off int64) (parsedTranscript, error) {
	f, err := os.Open(path)
	if err != nil {
		return parsedTranscript{next: off}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return parsedTranscript{next: off}, err
	}
	out := parsedTranscript{}
	if off > info.Size() {
		off, out.reset = 0, true
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return parsedTranscript{next: off}, err
	}
	out.next = off
	r := bufio.NewReaderSize(f, 1<<20)
	for {
		line, rerr := r.ReadBytes('\n')
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				break
			}
			return parsedTranscript{next: off}, rerr
		}
		out.next += int64(len(line))
		var raw transcriptStep
		if json.Unmarshal(line, &raw) != nil {
			continue
		}
		if raw.Type != "PLANNER_RESPONSE" && raw.Type != "GENERIC" {
			continue
		}
		at, err := time.Parse(time.RFC3339Nano, raw.CreatedAt)
		if err != nil {
			at = info.ModTime()
		}
		out.steps = append(out.steps, parsedStep{
			index:      raw.StepIndex,
			typ:        raw.Type,
			at:         at,
			model:      raw.Model,
			input:      raw.InputTokens,
			cacheRead:  raw.CacheReadTokens,
			output:     raw.OutputTokens,
			contentLen: int64(len(raw.Content)),
			isError:    raw.Status == "ERROR" || raw.Error != "",
			toolCalls:  raw.ToolCalls,
		})
	}
	return out, nil
}

func stepID(idx int) string { return fmt.Sprintf("step-%d", idx) }

func mergeTurns(known []usage.ContextTurn, steps []parsedStep) ([]usage.ContextTurn, map[string]bool) {
	turns := append([]usage.ContextTurn(nil), known...)
	idx := map[string]int{}
	for i, t := range turns {
		idx[t.MessageID] = i
	}
	touched := map[string]bool{}
	changed := map[int]bool{}
	for _, s := range steps {
		if s.typ != "PLANNER_RESPONSE" {
			continue
		}
		ctxTokens := s.input + s.cacheRead
		if ctxTokens+s.output == 0 {
			continue
		}
		id := stepID(s.index)
		i, ok := idx[id]
		if !ok {
			i = len(turns)
			idx[id] = i
			turns = append(turns, usage.ContextTurn{Turn: i, MessageID: id})
		}
		turns[i].At = s.at
		turns[i].Tokens = ctxTokens
		turns[i].Input = s.input
		turns[i].CacheRead = s.cacheRead
		changed[i] = true
		touched[id] = true
	}
	for i := range turns {
		if !changed[i] {
			continue
		}
		turns[i].Segment = 0
		if i > 0 {
			turns[i].Segment = turns[i-1].Segment
			if turns[i-1].Tokens > 0 && turns[i].Tokens > 0 && turns[i].Tokens < turns[i-1].Tokens/2 {
				turns[i].Segment++
			}
		}
	}
	return turns, touched
}

func buildRows(sess domain.Session, steps []parsedStep, turns []usage.ContextTurn, now time.Time) ([]domain.UsageRow, []usage.ToolOutput, string) {
	byID := map[string]usage.ContextTurn{}
	for _, t := range turns {
		byID[t.MessageID] = t
	}
	type pendingCall struct {
		tool, key string
		turn      int
		segment   int
	}
	pending := map[int]pendingCall{}
	var rows []domain.UsageRow
	var outs []usage.ToolOutput
	var lastModel string
	lastTurn, lastSeg := -1, 0
	if len(turns) > 0 {
		lastTurn = turns[len(turns)-1].Turn
		lastSeg = turns[len(turns)-1].Segment
	}

	for _, s := range steps {
		at := s.at
		if at.IsZero() {
			at = now
		}
		switch s.typ {
		case "PLANNER_RESPONSE":
			if s.model != "" {
				lastModel = s.model
			}
			id := stepID(s.index)
			if s.input+s.cacheRead+s.output > 0 {
				rows = append(rows, domain.UsageRow{
					SessionID: sess.ID,
					MessageID: id,
					Model:     s.model,
					Input:     s.input,
					CacheRead: s.cacheRead,
					Output:    s.output,
					At:        at,
				})
			}
			turnNum, segNum := lastTurn, lastSeg
			if t, ok := byID[id]; ok {
				turnNum, segNum = t.Turn, t.Segment
				lastTurn, lastSeg = turnNum, segNum
			}
			for i, tc := range s.toolCalls {
				targetIdx := s.index + 1 + i
				name, key := toolSummaryKey(tc.Name, tc.Args)
				pending[targetIdx] = pendingCall{tool: name, key: key, turn: turnNum, segment: segNum}
				outs = append(outs, usage.ToolOutput{
					ItemID:   stepID(targetIdx),
					Tool:     name,
					Key:      key,
					InTokens: usage.EstimateTokens(int64(len(tc.Args)), 0),
					Turn:     turnNum,
					Segment:  segNum,
					At:       at,
				})
			}
		case "GENERIC":
			o := usage.ToolOutput{
				ItemID:  stepID(s.index),
				Bytes:   s.contentLen,
				Tokens:  usage.EstimateTokens(s.contentLen, 0),
				Turn:    lastTurn,
				Segment: lastSeg,
				At:      at,
				IsError: s.isError,
				Result:  true,
			}
			if c, ok := pending[s.index]; ok {
				o.Tool, o.Key, o.Turn, o.Segment = c.tool, c.key, c.turn, c.segment
			}
			outs = append(outs, o)
		}
	}
	return rows, outs, lastModel
}

var reExt = regexp.MustCompile(`^\.[A-Za-z0-9]{1,10}$`)

func toolSummaryKey(name string, args json.RawMessage) (string, string) {
	var in struct {
		CommandLine string `json:"CommandLine"`
		Command     string `json:"command"`
		Path        string `json:"Path"`
		TargetFile  string `json:"TargetFile"`
	}
	_ = json.Unmarshal(args, &in)
	switch name {
	case "run_command":
		return name, usage.BashKey(firstNonEmpty(in.CommandLine, in.Command))
	case "read_file", "view_file":
		p := firstNonEmpty(in.Path, in.TargetFile)
		if ext := filepath.Ext(p); reExt.MatchString(ext) {
			return name, name + " " + ext
		}
		return name, name
	}
	return name, name
}
