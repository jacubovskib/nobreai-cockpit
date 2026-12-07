package teamsync

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

func TestConfig_SalvaCom0600ELeDeVolta(t *testing.T) {
	p := filepath.Join(t.TempDir(), "nobreai-cockpit", "team.json")
	if c, err := LoadConfig(p); c != nil || err != nil {
		t.Fatalf("sem arquivo: %v %v", c, err)
	}
	want := Config{URL: "https://t.x", Token: "tk", DeviceID: 3, Member: Member{ID: 2, Name: "Beto", Email: "b@x"},
		PendingLogouts: []PendingLogout{{URL: "https://antigo.x", Token: "velho"}}}
	if err := SaveConfig(p, want); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(p)
	di, _ := os.Stat(filepath.Dir(p))
	if runtime.GOOS != "windows" && (fi.Mode().Perm() != 0o600 || di.Mode().Perm() != 0o700) {
		t.Fatalf("modos = %v %v", fi.Mode().Perm(), di.Mode().Perm())
	}
	got, err := LoadConfig(p)
	if err != nil || got == nil || !reflect.DeepEqual(*got, want) {
		t.Fatalf("lido = %+v %v", got, err)
	}
	if ents, _ := os.ReadDir(filepath.Dir(p)); len(ents) != 1 {
		t.Fatalf("sobrou temporário: %v", ents)
	}
	if err := RemoveConfig(p); err != nil {
		t.Fatal(err)
	}
	if err := RemoveConfig(p); err != nil {
		t.Fatalf("remover de novo: %v", err)
	}
	if c, _ := LoadConfig(p); c != nil {
		t.Fatal("ainda existe")
	}
}

func TestConfig_ApertaPermissaoAberta(t *testing.T) {
	p := filepath.Join(t.TempDir(), "team.json")
	if err := os.WriteFile(p, []byte(`{"url":"https://t.x","token":"tk"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(p)
	if err != nil || c == nil || c.Token != "tk" {
		t.Fatalf("lido = %+v %v", c, err)
	}
	if fi, _ := os.Stat(p); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("modo = %v", fi.Mode().Perm())
	}
}

func TestDefaultConfigPath(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/x/cfg")
	if got := DefaultConfigPath(); got != filepath.FromSlash("/x/cfg/nobreai-cockpit/team.json") {
		t.Fatalf("path = %s", got)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "/h")
	t.Setenv("APPDATA", "/h/.config") // no Windows a base vem daqui
	if got := DefaultConfigPath(); got != filepath.FromSlash("/h/.config/nobreai-cockpit/team.json") {
		t.Fatalf("path = %s", got)
	}
}
