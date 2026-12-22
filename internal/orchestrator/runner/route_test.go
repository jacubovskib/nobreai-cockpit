package runner

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDirectProviders(t *testing.T) {
	const name = "NOBRE_ORCH_FIXTURE"
	t.Setenv(name, "fixture-only")
	for provider, endpoint := range map[string]string{
		"openai":     "https://api.openai.com/v1/chat/completions",
		"gemini":     "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions",
		"azure":      "https://demo.openai.azure.com/openai/v1/chat/completions",
		"anthropic":  "https://api.anthropic.com/v1/messages",
		"ollama":     "http://127.0.0.1:11434/v1/chat/completions",
		"compatible": "https://example.invalid/v1/chat/completions",
	} {
		t.Run(provider, func(t *testing.T) {
			b := Binding{Provider: provider, Endpoint: endpoint, Model: "demo", CredentialEnv: name}
			client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.String() != endpoint || r.Method != "POST" {
					t.Error("destino incorreto")
				}
				header, want := "Authorization", "Bearer fixture-only"
				if provider == "anthropic" {
					header, want = "x-api-key", "fixture-only"
				}
				if provider == "azure" {
					header, want = "api-key", "fixture-only"
				}
				if r.Header.Get(header) != want {
					t.Error("autenticação ausente")
				}
				raw, _ := io.ReadAll(r.Body)
				if strings.Contains(string(raw), want) {
					t.Error("chave no corpo")
				}
				body := `{"choices":[{"finish_reason":"stop","message":{"content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":2}}`
				if provider == "anthropic" {
					body = `{"stop_reason":"end_turn","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":1,"output_tokens":2}}`
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			p := RouteProvider{Binding: b, Client: client, Price: domain.Price{Model: "demo", InputPerM: 1, OutputPerM: 1}}
			ch, e := p.Run(t.Context(), StepRequest{Model: "demo", Prompt: "convites", Maximum: 20})
			if e != nil {
				t.Fatal(e)
			}
			if u, a, d := <-ch, <-ch, <-ch; u.MicroUSD != 3 || a.Summary != "ok" || d.Kind != "done" {
				t.Fatal(u, a, d)
			}
		})
	}
}
func TestDirectPolicy(t *testing.T) {
	b := Binding{Provider: "openai", Model: "m", CredentialEnv: "NOBRE_ORCH_TEST", Endpoint: "https://example.invalid/v1/chat/completions"}
	if b.Valid() {
		t.Fatal("destino indevido")
	}
	b.Provider = "compatible"
	b.CredentialEnv = "PATH"
	if b.Valid() {
		t.Fatal("referência de ambiente indevida")
	}
	b.CredentialEnv = ""
	b.Endpoint = "http://example.invalid/v1/chat/completions"
	if b.Valid() {
		t.Fatal("HTTP remoto")
	}
}
func TestSubscriptionCommands(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "fixture-only")
	for _, name := range []string{"claude", "codex"} {
		p := RouteProvider{Binding: Binding{Provider: name, Binary: "/fixture"}}
		cmd, e := p.command(context.Background(), StepRequest{Model: "demo", Prompt: "conteúdo privado", Maximum: 100})
		if e != nil {
			t.Fatal(e)
		}
		if strings.Contains(strings.Join(cmd.Args, " "), "privado") || strings.Contains(strings.Join(cmd.Env, " "), "fixture-only") {
			t.Fatal("argumentos ou ambiente inadequados")
		}
		raw := `{"type":"item.completed","item":{"type":"agent_message","text":"ok"}}
{"type":"turn.completed","usage":{"input_tokens":1,"output_tokens":2}}`
		if name == "claude" {
			raw = `{"result":"ok","usage":{"input_tokens":1,"output_tokens":2}}`
		}
		got, tokens, ok := p.decodeCommand([]byte(raw))
		if !ok || got != "ok" || tokens.Output != 2 {
			t.Fatal(got, tokens)
		}
		if name == "codex" {
			// Linha real do codex-cli 0.178: o cache vem incluído na entrada.
			raw = `{"type":"item.completed","item":{"id":"item_0","type":"agent_message","text":"ok","phase":"final_answer"}}
{"type":"turn.completed","usage":{"input_tokens":16220,"cached_input_tokens":8832,"cache_write_input_tokens":0,"output_tokens":14,"reasoning_output_tokens":0}}`
			if _, tokens, ok = p.decodeCommand([]byte(raw)); !ok || tokens.Input != 7388 || tokens.CacheRead != 8832 || tokens.Output != 14 {
				t.Fatal(tokens)
			}
		}
		if _, _, ok = p.decodeCommand([]byte("{}")); ok {
			t.Fatal("aceitou medição ausente")
		}
		if _, e = p.Run(t.Context(), StepRequest{}); !errors.Is(e, ErrBlocked) {
			t.Fatal(e)
		}
	}
}
