package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/agents"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

// TestCLIChild é executado em um processo descartável sem chamar o agente real.
func TestCLIChild(t *testing.T) {
	if os.Getenv("NAC158_FIXTURE") != "convites" {
		return
	}
	if os.Args[len(os.Args)-1] != "convites" {
		os.Exit(2)
	}
	events := fake{{Sequence: 1, Kind: "usage", Origin: "test", MicroUSD: 3}, {Sequence: 2, Kind: "artifact", Summary: "ok", Revision: "base"}, {Sequence: 3, Kind: "done"}}
	if err := json.NewEncoder(os.Stdout).Encode(events); err != nil {
		os.Exit(3)
	}
	os.Exit(0)
}

func TestProviders(t *testing.T) {
	reg := agents.New(agents.Compiled()...)
	verified := Capabilities{true, true, true}
	for _, agent := range agents.Known {
		t.Run(agent, func(t *testing.T) {
			cli := CLI{Agent: agent, Binary: "fixture", Registry: reg}
			if _, e := cli.Run(t.Context(), StepRequest{}); !errors.Is(e, ErrBlocked) {
				t.Fatal(e)
			}
			cli.Verified = verified
			cli.Start = func(ctx context.Context, args []string, q StepRequest) (<-chan ExecEvent, error) {
				if args[0] != "fixture" || args[len(args)-1] != "convites" {
					t.Fatal(args)
				}
				exe, err := os.Executable()
				if err != nil {
					return nil, err
				}
				cmd := exec.CommandContext(ctx, exe, append([]string{"-test.run=^TestCLIChild$", "--"}, args[1:]...)...)
				cmd.Env = append(os.Environ(), "NAC158_FIXTURE=convites")
				cmd.Dir = t.TempDir()
				out, err := cmd.Output()
				if err != nil {
					return nil, err
				}
				var events fake
				if err = json.Unmarshal(out, &events); err != nil {
					return nil, err
				}
				return events.Run(ctx, q)
			}
			checkProvider(t, cli)
			cli.Start = func(context.Context, []string, StepRequest) (<-chan ExecEvent, error) { return nil, os.ErrNotExist }
			if _, err := cli.Run(t.Context(), StepRequest{}); !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
		})
	}
	t.Run("litellm", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/error" {
				http.Error(w, "falhou", 503)
				return
			}
			fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"ok"}}]}`)
			fmt.Fprintln(w, `data: {"usage":{"prompt_tokens":1,"completion_tokens":2}}`)
			if r.URL.Path == "/ok" {
				fmt.Fprintln(w, "data: [DONE]")
			}
		}))
		defer srv.Close()
		api := LiteLLM{Client: srv.Client(), Endpoint: srv.URL + "/ok", Price: domain.Price{Model: "demo", InputPerM: 1, OutputPerM: 1}, Verified: verified}
		checkProvider(t, api)
		api.Endpoint = srv.URL + "/error"
		failed, err := api.Run(t.Context(), StepRequest{Model: "demo"})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := <-failed; ok {
			t.Fatal("erro HTTP aceito")
		}
		api.Endpoint = srv.URL
		ch, e := api.Run(t.Context(), StepRequest{Model: "demo"})
		if e != nil {
			t.Fatal(e)
		}
		if _, ok := <-ch; ok {
			t.Fatal("fluxo incompleto aceito")
		}
	})
}
func checkProvider(t *testing.T, p ExecutionProvider) {
	t.Helper()
	q := StepRequest{Revision: "base", Prompt: "convites", Model: "demo"}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e := p.Run(ctx, q); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	expired, stop := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer stop()
	if _, err := p.Run(expired, q); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	ch, e := p.Run(t.Context(), q)
	if e != nil {
		t.Fatal(e)
	}
	u, a, d := <-ch, <-ch, <-ch
	if u.MicroUSD != 3 || a.Summary != "ok" || a.Revision != "base" || d.Kind != "done" {
		t.Fatal(u, a, d)
	}
	if _, ok := <-ch; ok {
		t.Fatal("evento após encerramento")
	}
}
