package runner

import (
	"context"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel/trace/noop"
)

func TestScopedTools(t *testing.T) {
	ctx := t.Context()
	q := StepRequest{Attempt: 1, Card: "A", Revision: "v", Deadline: time.Now().Add(time.Minute)}
	s := ToolServer(q, Tools{Active: func() bool { return true },
		Search: func(ctx context.Context, question string) (string, error) { return "bloco local", nil },
		Ask: func(ctx context.Context, role string, blocking bool, question string) (string, error) {
			return "pergunta local", nil
		}}, noop.NewTracerProvider().Tracer("test"))
	a, b := mcp.NewInMemoryTransports()
	ss, e := s.Connect(ctx, a, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer ss.Close()
	cs, e := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, b, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer cs.Close()
	check := func(card, text string, deny bool) {
		t.Helper()
		r, e := cs.CallTool(ctx, &mcp.CallToolParams{Name: "submit_handoff", Arguments: ToolInput{Card: card, Attempt: 1, Revision: "v", Text: text}})
		if e != nil || r.IsError != deny {
			t.Fatal(r, e)
		}
	}
	for _, name := range []string{"second_brain", "ask_human"} {
		r, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: ToolInput{Card: "A", Attempt: 1, Text: "escopo?", Audience: "product", Blocking: true}})
		if err != nil || r.IsError {
			t.Fatal(r, err)
		}
	}
	check("B", "ok", true)
	check("A", "ok", false)
	check("A", "ok", false)
	check("A", "novo", true)
}
