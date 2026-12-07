package store

import (
	"strings"
	"testing"
)

func TestSQLiteDSN(t *testing.T) {
	cases := []struct {
		path string
		want string
	}{
		{"/home/u/.local/share/nobreai-cockpit/cockpit.db", "file:/home/u/.local/share/nobreai-cockpit/cockpit.db?"},
		{`C:\Users\Joao Silva\AppData\Local\nobreai-cockpit\cockpit.db`, "file:/C:/Users/Joao Silva/AppData/Local/nobreai-cockpit/cockpit.db?"},
		{`D:\dev\proj#1\a?b\cockpit.db`, "file:/D:/dev/proj%231/a%3Fb/cockpit.db?"},
		{":memory:", "file::memory:?"},
	}
	for _, tc := range cases {
		got := sqliteDSN(tc.path)
		if !strings.HasPrefix(got, tc.want) {
			t.Errorf("sqliteDSN(%q) = %q, esperava prefixo %q", tc.path, got, tc.want)
		}
	}
}
