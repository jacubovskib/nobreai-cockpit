package runner

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/usage"
)

// Binding vem somente da configuração administrada do daemon. Nenhuma URL,
// chave, diretório ou linha de comando é aceita do editor de personas.
type Binding struct {
	Provider      string `json:"provider"`
	Model         string `json:"model"`
	AccountID     int64  `json:"account_id"`
	Endpoint      string `json:"endpoint,omitempty"`
	CredentialEnv string `json:"credential_env,omitempty"`
	Binary        string `json:"binary,omitempty"`
	Home          string `json:"account_home,omitempty"`
	Bridge        bool   `json:"bridge,omitempty"`
}

func (b Binding) Matches(r domain.PersonaRoute) bool {
	return r.Provider == b.Provider && r.AccountID == b.AccountID && r.Model == b.Model
}
func (b Binding) Key() string {
	return (domain.PersonaRoute{Provider: b.Provider, Model: b.Model, AccountID: b.AccountID}).Key()
}

var credentialName = regexp.MustCompile(`^NOBRE_ORCH_[A-Z0-9_]+$`)

func (b Binding) Valid() bool {
	if b.AccountID < 0 || b.Model == "" || strings.HasPrefix(b.Model, "-") || strings.ContainsAny(b.Model, "\r\n\x00") {
		return false
	}
	switch domain.RouteKind(b.Provider) {
	case "cli":
		return b.Endpoint == "" && b.CredentialEnv == "" && filepath.IsAbs(b.Binary) && (b.Home == "" || filepath.IsAbs(b.Home)) && (b.AccountID == 0 || b.Home != "") && (b.Bridge || b.Provider == "codex" || b.Provider == "claude")
	case "api":
		if b.Binary != "" || b.Home != "" || b.Bridge || b.CredentialEnv != "" && !credentialName.MatchString(b.CredentialEnv) {
			return false
		}
	default:
		return false
	}
	u, e := url.Parse(b.Endpoint)
	if e != nil || u.User != nil || u.Hostname() == "" || u.RawQuery != "" || u.Fragment != "" || u.RawPath != "" {
		return false
	}
	local := net.ParseIP(u.Hostname()).IsLoopback()
	if u.Scheme != "https" && !(local && u.Scheme == "http") {
		return false
	}
	if b.Provider == "anthropic" {
		return u.Host == "api.anthropic.com" && u.Path == "/v1/messages" && b.CredentialEnv != ""
	}
	if !strings.HasSuffix(u.Path, "/chat/completions") {
		return false
	}
	switch b.Provider {
	case "openai":
		return u.Host == "api.openai.com" && u.Path == "/v1/chat/completions" && b.CredentialEnv != ""
	case "gemini":
		return u.Host == "generativelanguage.googleapis.com" && u.Path == "/v1beta/openai/chat/completions" && b.CredentialEnv != ""
	case "azure":
		return strings.HasSuffix(u.Host, ".openai.azure.com") && u.Path == "/openai/v1/chat/completions" && b.CredentialEnv != ""
	case "ollama":
		return local && u.Path == "/v1/chat/completions"
	case "litellm", "compatible":
		return true
	}
	return false
}
func (b Binding) Available() bool {
	if !b.Valid() {
		return false
	}
	if b.Binary != "" {
		info, e := os.Stat(b.Binary)
		if e != nil || !info.Mode().IsRegular() {
			return false
		}
		if b.Home != "" {
			dir, e := os.Stat(b.Home)
			if e != nil || !dir.IsDir() {
				return false
			}
		}
	}
	return b.CredentialEnv == "" || os.Getenv(b.CredentialEnv) != ""
}

type RouteProvider struct {
	Binding
	Price  domain.Price
	Client *http.Client
}

func (p RouteProvider) Name() string { return p.Provider }
func (p RouteProvider) Kind() string { return domain.RouteKind(p.Provider) }
func (p RouteProvider) Capabilities() Capabilities {
	ok := p.Binding.Valid()
	return Capabilities{Isolated: ok, Bounded: ok, Structured: ok}
}

func (p RouteProvider) Run(ctx context.Context, q StepRequest) (<-chan ExecEvent, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	if !p.Available() || q.Model != p.Model || q.Maximum <= 0 || p.Price.Model != p.Model {
		return nil, ErrBlocked
	}
	if p.Kind() == "cli" {
		return p.runCLI(ctx, q)
	}
	if p.Client == nil {
		return nil, ErrBlocked
	}
	if p.Provider == "litellm" {
		client := *p.Client
		if p.CredentialEnv != "" {
			client.Transport = authTransport{base: client.Transport, key: os.Getenv(p.CredentialEnv)}
		}
		return (LiteLLM{Client: &client, Endpoint: p.Endpoint, Price: p.Price, MaxTokens: 4096, Verified: p.Capabilities()}).Run(ctx, q)
	}
	req, e := p.request(ctx, q.Prompt)
	if e != nil {
		return nil, e
	}
	ch := make(chan ExecEvent, 3)
	go func() {
		defer close(ch)
		client := *p.Client
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		res, e := client.Do(req)
		if e != nil {
			return
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			return
		}
		raw, e := io.ReadAll(io.LimitReader(res.Body, 4<<20))
		if e != nil {
			return
		}
		text, tokens, ok := p.decode(raw)
		if !ok {
			return
		}
		p.report(ch, q, text, tokens)
	}()
	return ch, nil
}

type authTransport struct {
	base http.RoundTripper
	key  string
}

func (t authTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	r.Header.Set("Authorization", "Bearer "+t.key)
	if t.base == nil {
		t.base = http.DefaultTransport
	}
	return t.base.RoundTrip(r)
}

func (p RouteProvider) request(ctx context.Context, prompt string) (*http.Request, error) {
	body := map[string]any{"model": p.Model, "messages": []map[string]string{{"role": "user", "content": prompt}}}
	if p.Provider == "openai" || p.Provider == "azure" {
		body["max_completion_tokens"] = 4096
	} else {
		body["max_tokens"] = 4096
	}
	raw, e := json.Marshal(body)
	if e != nil {
		return nil, e
	}
	req, e := http.NewRequestWithContext(ctx, "POST", p.Endpoint, strings.NewReader(string(raw)))
	if e != nil {
		return nil, e
	}
	req.Header.Set("Content-Type", "application/json")
	key := os.Getenv(p.CredentialEnv)
	switch p.Provider {
	case "anthropic":
		req.Header.Set("x-api-key", key)
		req.Header.Set("anthropic-version", "2023-06-01")
	case "azure":
		req.Header.Set("api-key", key)
	default:
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
	}
	return req, nil
}
func (p RouteProvider) decode(raw []byte) (string, domain.UsageRow, bool) {
	var out struct {
		Choices []struct {
			Message struct{ Content string }
			Finish  string `json:"finish_reason"`
		}
		Content []struct{ Type, Text string }
		Stop    string `json:"stop_reason"`
		Usage   struct {
			Prompt     *int64 `json:"prompt_tokens"`
			Completion *int64 `json:"completion_tokens"`
			In         *int64 `json:"input_tokens"`
			Out        *int64 `json:"output_tokens"`
			Read       int64  `json:"cache_read_input_tokens"`
			Write      int64  `json:"cache_creation_input_tokens"`
		}
	}
	var tokens domain.UsageRow
	if json.Unmarshal(raw, &out) != nil {
		return "", tokens, false
	}
	u := out.Usage
	if p.Provider == "anthropic" {
		if u.In == nil || u.Out == nil || out.Stop != "end_turn" {
			return "", tokens, false
		}
		tokens.Input = *u.In
		tokens.Output = *u.Out
		tokens.CacheRead = u.Read
		tokens.CacheWrite = u.Write
		var text strings.Builder
		for _, c := range out.Content {
			if c.Type == "text" {
				text.WriteString(c.Text)
			}
		}
		return text.String(), tokens, true
	}
	if len(out.Choices) != 1 || u.Prompt == nil || u.Completion == nil || out.Choices[0].Finish != "stop" {
		return "", tokens, false
	}
	tokens.Input = *u.Prompt
	tokens.Output = *u.Completion
	return out.Choices[0].Message.Content, tokens, true
}

func (p RouteProvider) report(ch chan ExecEvent, q StepRequest, text string, tokens domain.UsageRow) {
	if tokens.Input < 0 || tokens.Output < 0 || tokens.CacheRead < 0 || tokens.CacheWrite < 0 || text == "" {
		return
	}
	cost, known := usage.Cost(tokens, &p.Price)
	if !known || cost < 0 || cost >= float64(math.MaxInt64)/1e6 {
		return
	}
	ch <- ExecEvent{Sequence: 1, Kind: "usage", Origin: "response", MicroUSD: int64(math.Ceil(cost * 1e6))}
	ch <- ExecEvent{Sequence: 2, Kind: "artifact", Revision: q.Revision, Summary: text}
	ch <- ExecEvent{Sequence: 3, Kind: "done"}
}
