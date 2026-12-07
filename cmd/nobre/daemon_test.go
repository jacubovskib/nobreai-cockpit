package main

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestDaemonCommandsWindows(t *testing.T) {
	var ran [][]string
	up := true
	signaled := false
	ops := &daemonOps{
		goos: "windows",
		run: func(name string, args ...string) (string, error) {
			ran = append(ran, append([]string{name}, args...))
			if len(args) > 0 && args[0] == "/Run" {
				up = true
			}
			if len(args) > 0 && args[0] == "/Query" {
				return "Status: Running", nil
			}
			return "", nil
		},
		signalStop: func(addr string) bool {
			signaled = true
			up = false
			return true
		},
		health: func(addr string) (string, bool) {
			if up {
				return "v1.0.0", true
			}
			return "", false
		},
		sleep:       func(time.Duration) {},
		stopTimeout: time.Second,
		waitTimeout: time.Second,
	}

	var out, errb bytes.Buffer
	c := &cli{
		in: strings.NewReader(""), out: &out, err: &errb,
		getenv: func(string) string { return "" },
		cwd:    func() (string, error) { return ".", nil },
		dm:     ops,
	}

	if code := c.run([]string{"daemon", "status"}); code != 0 || !strings.Contains(out.String(), "active") || !strings.Contains(out.String(), "v1.0.0") {
		t.Fatalf("status: code=%d out=%q err=%q", code, out.String(), errb.String())
	}

	out.Reset()
	ran = nil
	if code := c.run([]string{"daemon", "restart"}); code != 0 || !signaled || !up {
		t.Fatalf("restart: code=%d signaled=%v up=%v out=%q err=%q", code, signaled, up, out.String(), errb.String())
	}
	if len(ran) != 1 || strings.Join(ran[0], " ") != `schtasks /Run /TN \NobreAICockpit\nobred` {
		t.Fatalf("esperava só schtasks /Run após parada graciosa, veio %v", ran)
	}
}
