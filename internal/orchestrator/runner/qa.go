package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	o "github.com/nobretech/nobreai-cockpit/internal/orchestrator"
)

var ErrQA = errors.New("não foi possível comprovar a execução do teste isolado")

func ValidChecks(scope Scope, checks []o.Check) bool {
	if len(checks) > 12 {
		return false
	}
	seen := map[string]bool{}
	for _, c := range checks {
		if c.Seconds < 1 || c.Seconds > 120 || scope[c.File] != "read" || !slices.Contains([]string{"back", "front"}, c.Target) || seen[c.File] {
			return false
		}
		if !slices.Contains([]string{".py", ".js", ".mjs", ".cjs", "_test.go"}, suffix(c.File)) {
			return false
		}
		found := false
		for _, area := range scope {
			if area == c.Target {
				found = true
			}
		}
		if !found {
			return false
		}
		seen[c.File] = true
	}
	return true
}
func suffix(name string) string {
	if strings.HasSuffix(name, "_test.go") {
		return "_test.go"
	}
	return filepath.Ext(name)
}

// Não interpretar a saída livre do programa como instrução ou status.
// Em unittest, uma suíte vazia precisa ser distinguida de uma suíte verde.
const pySuite = `import runpy, sys, unittest
sys.path.insert(0, "/work")
mod = type("Suite", (), runpy.run_path(sys.argv[1]))
suite = unittest.defaultTestLoader.loadTestsFromModule(mod)
if not suite.countTestCases(): sys.exit(3)
result = unittest.TextTestRunner().run(suite)
sys.exit(0 if result.wasSuccessful() else 1)`

func checkCommand(c o.Check) []string {
	switch suffix(c.File) {
	case ".py":
		return []string{"/usr/bin/python3", "-I", "-B", "-S", "-c", pySuite, "./" + c.File}
	case ".js", ".mjs", ".cjs":
		return []string{"/runtime/node", "--test", "--test-reporter=tap", "./" + c.File}
	case "_test.go":
		return []string{"/runtime/go/bin/go", "test", "-json", "-count=1", "-vet=off", "./" + filepath.Dir(c.File)}
	}
	return nil
}
func RunCheck(parent context.Context, files map[string]string, c o.Check) (result o.Evidence, err error) {
	result = o.Evidence{Check: c, Exit: -1, Started: time.Now().UTC()}
	defer func() { result.Millis = time.Since(result.Started).Milliseconds() }()
	if parent.Err() != nil {
		return result, parent.Err()
	}
	if runtime.GOOS != "linux" || c.Seconds < 1 || c.Seconds > 120 || strings.TrimSpace(files[c.File]) == "" {
		return result, ErrQA
	}
	argv := checkCommand(c)
	if len(argv) == 0 {
		return result, ErrQA
	}
	var mounts []string
	switch suffix(c.File) {
	case ".py":
		if _, e := os.Stat(argv[0]); e != nil {
			return result, ErrQA
		}
	case "_test.go":
		root := runtime.GOROOT()
		if !filepath.IsAbs(root) || root == "/" {
			return result, ErrQA
		}
		mounts = []string{"--ro-bind", root, "/runtime/go", "--setenv", "GOROOT", "/runtime/go"}
	default:
		node, e := exec.LookPath("node")
		if e != nil || !filepath.IsAbs(node) {
			return result, ErrQA
		}
		node, e = filepath.EvalSymlinks(node)
		if e != nil {
			return result, ErrQA
		}
		mounts = []string{"--ro-bind", node, "/runtime/node"}
	}
	ctx, cancel := context.WithTimeout(parent, time.Duration(c.Seconds)*time.Second)
	defer cancel()
	dir, e := os.MkdirTemp("", "nobre-qa-")
	if e != nil {
		return result, ErrQA
	}
	defer os.RemoveAll(dir)
	for name, text := range files {
		if !filepath.IsLocal(name) {
			return result, ErrQA
		}
		path := filepath.Join(dir, name)
		if os.MkdirAll(filepath.Dir(path), 0700) != nil || os.WriteFile(path, []byte(text), 0400) != nil {
			return result, ErrQA
		}
	}
	// O fd de status pertence ao supervisor bwrap, fora do diretório dos testes.
	status, e := os.CreateTemp("", "nobre-qa-status-")
	if e != nil {
		return result, ErrQA
	}
	defer os.Remove(status.Name())
	defer status.Close()
	args := []string{"--as=4294967296", "--fsize=16777216", "--nofile=256", "--core=0", "--", "/usr/bin/bwrap",
		"--unshare-all", "--unshare-user", "--disable-userns", "--die-with-parent", "--new-session", "--cap-drop", "ALL", "--json-status-fd", "3",
		"--clearenv", "--setenv", "PATH", "/usr/bin", "--setenv", "HOME", "/tmp", "--setenv", "GOCACHE", "/tmp/go-cache",
		"--setenv", "GOPROXY", "off", "--setenv", "GOTOOLCHAIN", "local", "--setenv", "CGO_ENABLED", "0", "--setenv", "GOMAXPROCS", "2",
		"--ro-bind", "/usr/bin", "/usr/bin", "--ro-bind", "/usr/lib", "/usr/lib", "--symlink", "usr/bin", "/bin", "--symlink", "usr/lib", "/lib",
		"--ro-bind-try", "/lib64", "/lib64", "--proc", "/proc", "--dev", "/dev", "--size", "134217728", "--tmpfs", "/tmp",
		"--ro-bind", dir, "/work", "--chdir", "/work"}
	args = append(args, mounts...)
	args = append(args, "--", "/usr/bin/prlimit", "--nproc=128", "--")
	cmd := exec.CommandContext(ctx, "/usr/bin/prlimit", append(args, argv...)...)
	cmd.Env = []string{"PATH=/usr/bin"}
	cmd.ExtraFiles = []*os.File{status}
	var report checkReport
	cmd.Stdout = &report
	cmd.WaitDelay = time.Second
	runErr := cmd.Run()
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	if _, e = status.Seek(0, 0); e != nil {
		return result, ErrQA
	}
	decoder := json.NewDecoder(status)
	for decoder.More() {
		var event struct {
			Exit *int `json:"exit-code"`
		}
		if decoder.Decode(&event) != nil {
			return result, ErrQA
		}
		if event.Exit == nil {
			continue
		}
		n := *event.Exit
		if n != 0 && n != 1 || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != n || n == 0 && runErr != nil {
			return result, ErrQA
		}
		if n == 0 && suffix(c.File) != ".py" && !report.hasTest(suffix(c.File)) {
			return result, ErrQA
		}
		result.Exit = n
		return result, nil
	}
	return result, ErrQA
}

// A saída fica apenas em memória e nunca é anexada ao histórico ou ao prompt.
type checkReport struct{ buf bytes.Buffer }

func (r *checkReport) Write(data []byte) (int, error) {
	if r.buf.Len()+len(data) <= 256<<10 {
		return r.buf.Write(data)
	}
	return len(data), nil
}
func (r *checkReport) hasTest(kind string) bool {
	for _, line := range bytes.Split(r.buf.Bytes(), []byte("\n")) {
		if kind == "_test.go" {
			var item struct{ Action, Test string }
			if json.Unmarshal(line, &item) == nil && item.Action == "pass" && item.Test != "" {
				return true
			}
		} else if bytes.HasPrefix(line, []byte("ok ")) && !bytes.Contains(line, []byte("# SKIP")) {
			return true
		}
	}
	return false
}
