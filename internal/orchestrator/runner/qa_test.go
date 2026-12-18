package runner

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	o "github.com/nobretech/nobreai-cockpit/internal/orchestrator"
)

func TestQAConfig(t *testing.T) {
	scope := Scope{"test.py": "read", "code.py": "back"}
	check := o.Check{File: "test.py", Target: "back", Seconds: 10}
	if !ValidChecks(scope, []o.Check{check}) {
		t.Fatal("plano válido recusado")
	}
	for _, bad := range []o.Check{{File: "../test.py", Target: "back", Seconds: 10}, {File: "code.py", Target: "back", Seconds: 10}, {File: "test.py", Target: "front", Seconds: 10}, {File: "test.py", Target: "back", Seconds: 500}} {
		if ValidChecks(scope, []o.Check{bad}) {
			t.Fatal(bad)
		}
	}
}
func TestQAIsolated(t *testing.T) {
	if os.Getenv("NOBRE_TEST_BWRAP") != "1" {
		t.Skip("integração Linux com namespaces habilitados")
	}
	t.Setenv("NOBRE_TEST_SECRET", "fixture")
	check := o.Check{File: "test.py", Target: "back", Seconds: 5}
	files := map[string]string{"test.py": `import unittest,os,socket
import code_app
class TestApp(unittest.TestCase):
 def test_app(self):
  self.assertNotIn("NOBRE_TEST_SECRET", os.environ)
  self.assertFalse(os.path.exists("/etc/passwd"))
  self.assertFalse(os.path.exists(".git"))
  with self.assertRaises(OSError): open("code_app.py","w")
  with self.assertRaises(OSError): socket.create_connection(("192.0.2.1",80),timeout=.2)
  self.assertTrue(code_app.ok)
`, "code_app.py": "ok=False"}
	result, e := RunCheck(t.Context(), files, check)
	if e != nil || result.Exit != 1 {
		t.Fatal(result, e)
	}
	files["code_app.py"] = "ok=True"
	result, e = RunCheck(t.Context(), files, check)
	if e != nil || result.Exit != 0 {
		t.Fatal(result, e)
	}
	files["test.py"] = "pass"
	if _, e = RunCheck(t.Context(), files, check); !errors.Is(e, ErrQA) {
		t.Fatal("sem testes", e)
	}
	files["test.py"] = "import time; time.sleep(20)"
	check.Seconds = 1
	start := time.Now()
	if _, e = RunCheck(t.Context(), files, check); !errors.Is(e, context.DeadlineExceeded) || time.Since(start) > 4*time.Second {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e = RunCheck(ctx, files, check); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}

func TestQAToolchains(t *testing.T) {
	if os.Getenv("NOBRE_TEST_BWRAP") != "1" {
		t.Skip("integração com Go e Node")
	}
	for _, file := range []string{"app_test.go", "app.test.js"} {
		t.Run(file, func(t *testing.T) {
			files := map[string]string{"go.mod": "module demo\ngo 1.23\n", "app_test.go": "package demo\nimport \"testing\"\nfunc TestInvite(t *testing.T){}\n", "app.test.js": "require('node:test')('convite', () => {})"}
			r, e := RunCheck(t.Context(), files, o.Check{File: file, Seconds: 40, Target: "back"})
			if e != nil || r.Exit != 0 {
				t.Fatal(r, e)
			}
		})
	}
}
