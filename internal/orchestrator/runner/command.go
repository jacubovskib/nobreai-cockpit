package runner

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

// Não herdar tokens de API do daemon nem iniciar o CLI no worktree.
// A sessão de assinatura fica no diretório de autenticação do próprio CLI.
func (p RouteProvider) command(ctx context.Context, q StepRequest) (*exec.Cmd, error) {
	args := []string{}
	input := q.Prompt
	switch {
	case p.Bridge:
		raw, e := json.Marshal(map[string]any{"model": q.Model, "prompt": q.Prompt, "maximum_micro_usd": q.Maximum})
		if e != nil {
			return nil, e
		}
		input = string(raw)
	case p.Provider == "codex":
		args = []string{"exec", "--json", "--ephemeral", "--ignore-user-config", "--skip-git-repo-check", "--sandbox", "read-only", "--disable", "shell_tool", "--disable", "unified_exec", "--disable", "shell_snapshot", "--disable", "multi_agent", "--model", q.Model, "-"}
	case p.Provider == "claude":
		args = []string{"--print", "--output-format", "json", "--model", q.Model, "--no-session-persistence", "--disable-slash-commands", "--strict-mcp-config", "--tools", "", "--setting-sources", "", "--max-budget-usd", fmt.Sprintf("%.6f", float64(q.Maximum)/1e6)}
	default:
		return nil, ErrBlocked
	}
	cmd := exec.CommandContext(ctx, p.Binary, args...)
	cmd.Stdin = strings.NewReader(input + "\n")
	cmd.WaitDelay = 2 * time.Second
	for _, key := range []string{"HOME", "PATH", "USER", "USERPROFILE", "SystemRoot", "APPDATA", "LOCALAPPDATA", "LANG", "TMPDIR", "TEMP", "TMP", "XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS"} {
		if value := os.Getenv(key); value != "" {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	if p.Home != "" {
		key := "NOBRE_ORCH_ACCOUNT_HOME"
		if !p.Bridge {
			if p.Provider == "codex" {
				key = "CODEX_HOME"
			} else {
				key = "CLAUDE_CONFIG_DIR"
			}
		}
		cmd.Env = append(cmd.Env, key+"="+p.Home)
	}
	return cmd, nil
}

func (p RouteProvider) runCLI(ctx context.Context, q StepRequest) (<-chan ExecEvent, error) {
	cmd, e := p.command(ctx, q)
	if e != nil {
		return nil, e
	}
	dir, e := os.MkdirTemp("", "nobre-step-*")
	if e != nil {
		return nil, e
	}
	cmd.Dir = dir
	out, e := cmd.StdoutPipe()
	if e != nil {
		os.RemoveAll(dir)
		return nil, e
	}
	if e = cmd.Start(); e != nil {
		os.RemoveAll(dir)
		return nil, e
	}
	ch := make(chan ExecEvent, 3)
	go func() {
		defer close(ch)
		defer os.RemoveAll(dir)
		raw, e := io.ReadAll(io.LimitReader(out, (4<<20)+1))
		if e != nil || len(raw) > 4<<20 {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return
		}
		if cmd.Wait() != nil {
			return
		}
		text, tokens, ok := p.decodeCommand(raw)
		if ok {
			p.report(ch, q, text, tokens)
		}
	}()
	return ch, nil
}

type cliUsage struct {
	Input  *int64 `json:"input_tokens"`
	Output *int64 `json:"output_tokens"`
	Read   int64  `json:"cache_read_input_tokens"`
	Write  int64  `json:"cache_creation_input_tokens"`
	// O Codex informa o cache dentro de input_tokens, com outro nome.
	Cached int64 `json:"cached_input_tokens"`
}

func (p RouteProvider) decodeCommand(raw []byte) (string, domain.UsageRow, bool) {
	var tokens domain.UsageRow
	var result string
	var u cliUsage
	if p.Bridge || p.Provider == "claude" {
		var v struct {
			Result string   `json:"result"`
			Failed bool     `json:"is_error"`
			Usage  cliUsage `json:"usage"`
		}
		if json.Unmarshal(raw, &v) != nil || v.Failed {
			return "", tokens, false
		}
		result = v.Result
		u = v.Usage
	} else {
		sc := bufio.NewScanner(bytes.NewReader(raw))
		sc.Buffer(nil, 4<<20)
		done := false
		for sc.Scan() {
			var event struct {
				Type  string
				Item  struct{ Type, Text string }
				Usage cliUsage
			}
			if json.Unmarshal(sc.Bytes(), &event) != nil || done {
				return "", tokens, false
			}
			switch event.Type {
			case "turn.failed", "error":
				return "", tokens, false
			case "item.completed":
				if event.Item.Type == "agent_message" {
					result = event.Item.Text
				}
			case "turn.completed":
				u = event.Usage
				done = true
			}
		}
		if !done || sc.Err() != nil {
			return "", tokens, false
		}
	}
	if result == "" || u.Input == nil || u.Output == nil {
		return "", tokens, false
	}
	tokens.Input = *u.Input
	tokens.Output = *u.Output
	tokens.CacheRead = u.Read
	if u.Cached > 0 {
		if u.Cached > tokens.Input {
			return "", tokens, false
		}
		tokens.Input -= u.Cached
		tokens.CacheRead = u.Cached
	}
	tokens.CacheWrite = u.Write
	return result, tokens, true
}
