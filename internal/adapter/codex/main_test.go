package codex

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// TestMain aponta HOME e CODEX_HOME para uma pasta temporária antes de
// qualquer teste: nem um SetPaths esquecido alcança o ~/.codex real.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "codex-teste-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for k, v := range map[string]string{
		"HOME":        dir,
		"USERPROFILE": dir,
		"CODEX_HOME":  filepath.Join(dir, ".codex"),
	} {
		if err := os.Setenv(k, v); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
