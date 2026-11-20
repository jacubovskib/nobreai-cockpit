package repourl

import "testing"

func TestNormalize(t *testing.T) {
	casos := []struct {
		in, want string
		erro     bool
	}{
		{in: "git@github.com:Org/X.git", want: "github.com/org/x"},
		{in: "https://github.com/org/x", want: "github.com/org/x"},
		{in: "https://github.com/org/x/", want: "github.com/org/x"},
		{in: "https://github.com/Org/X.git", want: "github.com/org/x"},
		{in: "ssh://git@gitlab.com:22/a/b.git", want: "gitlab.com/a/b"},
		{in: "ssh://git@host/org/x", want: "host/org/x"},
		{in: "  https://GitHub.com/org/x  ", want: "github.com/org/x"},
		{in: "", erro: true},
		{in: "   ", erro: true},
		{in: "nada", erro: true},
		{in: "https://github.com", erro: true},
		{in: "https://github.com/org", erro: true},
	}
	for _, c := range casos {
		got, err := Normalize(c.in)
		if c.erro {
			if err == nil {
				t.Errorf("Normalize(%q) = %q, queria erro", c.in, got)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("Normalize(%q) = %q, %v; queria %q", c.in, got, err, c.want)
		}
	}
}
