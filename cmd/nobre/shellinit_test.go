package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestShellInitZsh(t *testing.T) {
	var out, errb bytes.Buffer
	c := &cli{out: &out, err: &errb, getenv: func(string) string { return "" }}
	if code := c.run([]string{"shell-init", "zsh"}); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, errb.String())
	}
	if !strings.Contains(out.String(), "add-zsh-hook chpwd _nobre_conta") || !strings.Contains(out.String(), "contas.map") {
		t.Fatalf("saída = %q", out.String())
	}
}

func TestShellInitOutroShell(t *testing.T) {
	var out, errb bytes.Buffer
	c := &cli{out: &out, err: &errb, getenv: func(string) string { return "" }}
	if code := c.run([]string{"shell-init", "bash"}); code == 0 {
		t.Fatal("bash deveria falhar")
	}
}
