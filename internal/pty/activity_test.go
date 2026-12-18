package pty

import "testing"

func TestLooksLikeWaitingPrompt(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want bool
	}{
		{
			name: "claude permission prompt com ANSI",
			raw:  "\x1b[1mDo you want to proceed?\x1b[0m\n  1. Yes\n  2. Yes, allow all edits during this session\n  Esc to cancel",
			want: true,
		},
		{
			name: "prompt y/n simples",
			raw:  "Aplicar migração? [Y/n] ",
			want: true,
		},
		{
			name: "seletor interativo com setas",
			raw:  "Choose option:\n❯ Option A\n  Option B\nUse ↑/↓ and Enter",
			want: true,
		},
		{
			name: "prompt ocioso comum de shell",
			raw:  "ok  github.com/nobretech/nobreai-cockpit/internal/pty\n$ ",
			want: false,
		},
		{
			name: "saida vazia",
			raw:  "",
			want: false,
		},
		{
			name: "prompt antigo fora das ultimas 12 linhas nao dispara",
			raw:  "Do you want to proceed?\n1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\n13\n",
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := LooksLikeWaitingPrompt([]byte(tc.raw)); got != tc.want {
				t.Fatalf("LooksLikeWaitingPrompt() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRingTail(t *testing.T) {
	r := NewRing(8)
	_, _ = r.Write([]byte("abcdef"))
	if got := string(r.Tail(4)); got != "cdef" {
		t.Fatalf("Tail(4) = %q, want cdef", got)
	}
	_, _ = r.Write([]byte("ghij")) // buffer gira: "cdefghij"
	if got := string(r.Tail(5)); got != "fghij" {
		t.Fatalf("Tail(5) apos giro = %q, want fghij", got)
	}
	if got := string(r.Tail(20)); got != "cdefghij" {
		t.Fatalf("Tail(20) = %q, want cdefghij", got)
	}
}
