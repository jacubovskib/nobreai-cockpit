package paths

import "testing"

func TestDataAndConfigDirs(t *testing.T) {
	env := func(m map[string]string) func(string) string {
		return func(k string) string { return m[k] }
	}
	home := func(h string) func() (string, error) {
		return func() (string, error) { return h, nil }
	}

	// Unix padrão
	if got := dataDirOn("linux", env(nil), home("/home/u"), "cockpit.db"); got != "/home/u/.local/share/nobreai-cockpit/cockpit.db" {
		t.Errorf("linux data = %q", got)
	}
	if got := configDirOn("linux", env(nil), home("/home/u"), "team.json"); got != "/home/u/.config/nobreai-cockpit/team.json" {
		t.Errorf("linux config = %q", got)
	}
	// XDG sempre tem precedência (inclusive para testes)
	if got := dataDirOn("windows", env(map[string]string{"XDG_DATA_HOME": `C:\tmp\xdg`}), home(`C:\Users\u`), "cockpit.db"); got != `C:\tmp\xdg\nobreai-cockpit\cockpit.db` {
		t.Errorf("windows XDG data = %q", got)
	}
	// Windows padrão
	winEnv := env(map[string]string{
		"LOCALAPPDATA": `C:\Users\u\AppData\Local`,
		"APPDATA":      `C:\Users\u\AppData\Roaming`,
	})
	if got := dataDirOn("windows", winEnv, home(`C:\Users\u`), "cockpit.db"); got != `C:\Users\u\AppData\Local\nobreai-cockpit\cockpit.db` {
		t.Errorf("windows data = %q", got)
	}
	if got := configDirOn("windows", winEnv, home(`C:\Users\u`), "team.json"); got != `C:\Users\u\AppData\Roaming\nobreai-cockpit\team.json` {
		t.Errorf("windows config = %q", got)
	}
	if got := logDirOn("windows", winEnv, home(`C:\Users\u`)); got != `C:\Users\u\AppData\Local\nobreai-cockpit\logs` {
		t.Errorf("windows logs = %q", got)
	}
	if got := logDirOn("darwin", env(nil), home("/Users/u")); got != "/Users/u/Library/Logs" {
		t.Errorf("darwin logs = %q", got)
	}
}
