package runner

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel/trace"
)

// Tools recebe consultas e perguntas já limitadas ao projeto da tentativa.
// O servidor é privado a um único transporte local e não abre uma porta.
type Tools struct {
	Search func(context.Context, string) (string, error)
	Ask    func(context.Context, string, bool, string) (string, error)
	Active func() bool
}
type ToolInput struct {
	Card     string `json:"card"`
	Attempt  int64  `json:"attempt"`
	Text     string `json:"text"`
	Audience string `json:"audience,omitempty"`
	Blocking bool   `json:"blocking,omitempty"`
	Revision string `json:"revision,omitempty"`
}
type reply struct {
	Text string `json:"text"`
}

func ToolServer(q StepRequest, t Tools, tracer trace.Tracer) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "cockpit", Version: "1"}, nil)
	var mu sync.Mutex
	var submitted string
	for _, name := range []string{"second_brain", "ask_human", "submit_handoff"} {
		mcp.AddTool(server, &mcp.Tool{Name: name}, func(ctx context.Context, _ *mcp.CallToolRequest, in ToolInput) (*mcp.CallToolResult, reply, error) {
			ctx, span := tracer.Start(ctx, "orch.tool."+name)
			defer span.End()
			if t.Active == nil || !t.Active() || q.Attempt <= 0 || in.Attempt != q.Attempt || in.Card != q.Card || !time.Now().Before(q.Deadline) || strings.TrimSpace(in.Text) == "" {
				return nil, reply{}, ErrBlocked
			}
			var text string
			var err error
			switch name {
			case "second_brain":
				if t.Search == nil {
					return nil, reply{}, ErrBlocked
				}
				text, err = t.Search(ctx, in.Text)
			case "ask_human":
				if t.Ask == nil || in.Audience != "business" && in.Audience != "product" && in.Audience != "tech" {
					return nil, reply{}, ErrBlocked
				}
				text, err = t.Ask(ctx, in.Audience, in.Blocking, in.Text)
			case "submit_handoff":
				mu.Lock()
				defer mu.Unlock()
				if in.Revision == "" || in.Revision != q.Revision || submitted != "" && submitted != in.Text {
					return nil, reply{}, ErrBlocked
				}
				submitted = in.Text
				text = "recebido"
			}
			return nil, reply{Text: text}, err
		})
	}
	return server
}
