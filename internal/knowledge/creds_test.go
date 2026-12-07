package knowledge

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDefaultCredsPath(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/cfg")
	if got := DefaultCredsPath(); got != filepath.FromSlash("/cfg/nobreai-cockpit/confluence.json") {
		t.Fatalf("DefaultCredsPath = %q", got)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "/casa")
	t.Setenv("APPDATA", "/casa/.config") // no Windows a base vem daqui
	if got := DefaultCredsPath(); got != filepath.FromSlash("/casa/.config/nobreai-cockpit/confluence.json") {
		t.Fatalf("DefaultCredsPath sem XDG = %q", got)
	}
}

func TestCredsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nobreai-cockpit", "confluence.json")
	in := Creds{
		Site:        "https://exemplo.atlassian.net",
		Email:       "pessoa@exemplo.com",
		Token:       "tok-segredo",
		AccountID:   "000000:1",
		AccountName: "Pessoa Exemplo",
	}
	if err := SaveCreds(path, in); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("arquivo em %o, quer 600", fi.Mode().Perm())
	}
	di, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && di.Mode().Perm() != 0o700 {
		t.Errorf("pasta em %o, quer 700", di.Mode().Perm())
	}
	out, err := LoadCreds(path)
	if err != nil {
		t.Fatal(err)
	}
	if out != in {
		t.Fatalf("LoadCreds = %+v, quer %+v", out, in)
	}
	// Gravar de novo troca o conteúdo e não deixa temporário para trás.
	in.AccountName = "Outra Pessoa"
	if err := SaveCreds(path, in); err != nil {
		t.Fatal(err)
	}
	if out, _ := LoadCreds(path); out.AccountName != "Outra Pessoa" {
		t.Errorf("segunda gravação não valeu: %+v", out)
	}
	ents, _ := os.ReadDir(filepath.Dir(path))
	if len(ents) != 1 {
		t.Errorf("a pasta tem %d arquivos, quer só o confluence.json", len(ents))
	}

	if err := DeleteCreds(path); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCreds(path); !errors.Is(err, ErrNoCreds) {
		t.Errorf("depois do DeleteCreds: %v, quer ErrNoCreds", err)
	}
	if err := DeleteCreds(path); err != nil {
		t.Errorf("apagar de novo não é erro: %v", err)
	}
}

func TestCredsLoosePerms(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("o Windows não tem bits de permissão do Unix (a proteção é a ACL do perfil)")
	}
	path := filepath.Join(t.TempDir(), "confluence.json")
	if err := SaveCreds(path, Creds{Site: "https://exemplo.atlassian.net", Email: "pessoa@exemplo.com", Token: "tok-segredo"}); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadCreds(path)
	if !errors.Is(err, ErrLoosePerms) {
		t.Fatalf("LoadCreds com 0644: %v, quer ErrLoosePerms", err)
	}
	want := "confluence.json com permissão aberta; rode chmod 600 " + path
	if err.Error() != want {
		t.Errorf("mensagem = %q, quer %q", err.Error(), want)
	}
	if strings.Contains(err.Error(), "tok-segredo") {
		t.Error("a mensagem leva o token")
	}
	fi, _ := os.Stat(path)
	if fi.Mode().Perm() != 0o644 {
		t.Errorf("o arquivo foi mexido: %o, quer continuar 644", fi.Mode().Perm())
	}
}

func TestCredsMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nada", "confluence.json")
	if _, err := LoadCreds(path); !errors.Is(err, ErrNoCreds) {
		t.Fatalf("LoadCreds sem arquivo: %v, quer ErrNoCreds", err)
	}
}

func TestCredsInvalidNeverShowsContent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "confluence.json")
	if err := os.WriteFile(path, []byte(`{"token":"tok-segredo"`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := LoadCreds(path)
	if err == nil || errors.Is(err, ErrNoCreds) {
		t.Fatalf("LoadCreds com JSON quebrado: %v", err)
	}
	if strings.Contains(err.Error(), "tok-segredo") {
		t.Errorf("a mensagem leva o conteúdo do arquivo: %v", err)
	}
}

// Uma pasta que já existia mais aberta fica em 0700 depois do SaveCreds.
func TestCredsTightensExistingFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nobreai-cockpit")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil { // sem depender do umask
		t.Fatal(err)
	}
	if err := SaveCreds(filepath.Join(dir, "confluence.json"), Creds{Site: "https://exemplo.atlassian.net", Token: "tok"}); err != nil {
		t.Fatal(err)
	}
	di, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && di.Mode().Perm() != 0o700 {
		t.Errorf("pasta em %o, quer 700", di.Mode().Perm())
	}
}
