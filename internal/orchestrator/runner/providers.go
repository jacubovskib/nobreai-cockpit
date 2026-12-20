package runner

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strings"

	"github.com/nobretech/nobreai-cockpit/internal/agents"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/usage"
)

// CLI delega isolamento e leitura ao transporte validado para a versão do CLI.
// O lançamento interativo por si só não garante essas capacidades.
type CLI struct {
	Registry      *agents.Registry
	Agent, Binary string
	Verified      Capabilities
	Start         func(context.Context, []string, StepRequest) (<-chan ExecEvent, error)
}

func (c CLI) Name() string               { return c.Agent }
func (c CLI) Kind() string               { return "cli" }
func (c CLI) Capabilities() Capabilities { return c.Verified }
func (c CLI) Run(ctx context.Context, q StepRequest) (<-chan ExecEvent, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	a, ok := c.Registry.Get(c.Agent)
	if !ok || c.Start == nil || c.Binary == "" || !c.Verified.Isolated || !c.Verified.Structured || !c.Verified.Bounded {
		return nil, ErrBlocked
	}
	return c.Start(ctx, a.LaunchCommand(c.Binary, q.Prompt), q)
}

type LiteLLM struct {
	MaxTokens int
	Client    *http.Client
	Endpoint  string
	Price     domain.Price
	Verified  Capabilities
}

func (l LiteLLM) Name() string               { return "litellm" }
func (l LiteLLM) Kind() string               { return "api" }
func (l LiteLLM) Capabilities() Capabilities { return l.Verified }
func (l LiteLLM) Run(ctx context.Context, q StepRequest) (<-chan ExecEvent, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	if l.Client == nil || l.Endpoint == "" || l.Price.Model == "" || l.Price.Model != q.Model || !l.Verified.Isolated || !l.Verified.Bounded || !l.Verified.Structured {
		return nil, ErrBlocked
	}
	limit := l.MaxTokens
	if limit <= 0 {
		limit = 2048
	}
	data, e := json.Marshal(map[string]any{"max_tokens": limit, "model": q.Model, "messages": []map[string]string{{"role": "user", "content": q.Prompt}}, "stream": true, "stream_options": map[string]bool{"include_usage": true}})
	if e != nil {
		return nil, e
	}
	req, e := http.NewRequestWithContext(ctx, "POST", l.Endpoint, bytes.NewReader(data))
	if e != nil {
		return nil, e
	}
	req.Header.Set("Content-Type", "application/json")
	ch := make(chan ExecEvent, 3)
	go func() {
		defer close(ch)
		client := *l.Client
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		res, e := client.Do(req)
		if e != nil {
			return
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			return
		}
		events, e := l.stream(res.Body, q)
		if e != nil {
			return
		}
		for _, ev := range events {
			ch <- ev
		}
	}()
	return ch, nil
}

func (l LiteLLM) stream(body io.Reader, q StepRequest) ([]ExecEvent, error) {
	scanner := bufio.NewScanner(io.LimitReader(body, 4<<20))
	var text strings.Builder
	var tokens *struct {
		Input  int64 `json:"prompt_tokens"`
		Output int64 `json:"completion_tokens"`
	}
	for scanner.Scan() {
		line, ok := strings.CutPrefix(scanner.Text(), "data:")
		if !ok {
			continue
		}
		line = strings.TrimSpace(line)
		if line == "[DONE]" {
			if tokens == nil || tokens.Input < 0 || tokens.Output < 0 || text.Len() == 0 {
				return nil, ErrUncertain
			}
			cost, known := usage.Cost(domain.UsageRow{Input: tokens.Input, Output: tokens.Output}, &l.Price)
			if !known || cost < 0 || cost >= float64(math.MaxInt64)/1e6 {
				return nil, ErrUncertain
			}
			return []ExecEvent{{Sequence: 1, Kind: "usage", Origin: "stream", MicroUSD: int64(math.Ceil(cost * 1e6))}, {Sequence: 2, Kind: "artifact", Revision: q.Revision, Summary: text.String()}, {Sequence: 3, Kind: "done"}}, nil
		}
		var part struct {
			Choices []struct{ Delta struct{ Content string } }
			Usage   json.RawMessage
			Error   json.RawMessage
		}
		if e := json.Unmarshal([]byte(line), &part); e != nil || len(part.Error) > 0 {
			return nil, ErrUncertain
		}
		if len(part.Choices) > 0 {
			text.WriteString(part.Choices[0].Delta.Content)
		}
		if len(part.Usage) > 0 && string(part.Usage) != "null" {
			if e := json.Unmarshal(part.Usage, &tokens); e != nil {
				return nil, e
			}
		}
	}
	return nil, errors.Join(scanner.Err(), ErrUncertain)
}
