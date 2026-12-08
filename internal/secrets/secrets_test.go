package secrets

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/godbus/dbus/v5"
	"github.com/zalando/go-keyring"
)

func semChaveiro() error {
	return dbus.Error{Name: "org.freedesktop.DBus.Error.ServiceUnknown"}
}

func TestPutUsaChaveiro(t *testing.T) {
	keyring.MockInit()
	dir := filepath.Join(t.TempDir(), "secrets")
	s := New(dir)
	kind, err := s.Put("platform:1", "v")
	if err != nil || kind != KindKeychain {
		t.Fatalf("Put = %q, %v; quero keychain", kind, err)
	}
	got, err := s.Get("platform:1", KindKeychain)
	if err != nil || got != "v" {
		t.Fatalf("Get = %q, %v", got, err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("nenhum arquivo deveria existir, achei %d", len(entries))
	}
}

func TestPutSemChaveiroVaiParaArquivo(t *testing.T) {
	keyring.MockInitWithError(semChaveiro())
	dir := filepath.Join(t.TempDir(), "secrets")
	s := New(dir)
	kind, err := s.Put("platform:7", "segredo")
	if err != nil || kind != KindFile {
		t.Fatalf("Put = %q, %v; quero file", kind, err)
	}
	got, err := s.Get("platform:7", KindFile)
	if err != nil || got != "segredo" {
		t.Fatalf("Get = %q, %v", got, err)
	}
	path := filepath.Join(dir, "platform-7.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !contem(string(raw), "segredo") {
		t.Fatal("o arquivo deveria conter o valor")
	}
	if runtime.GOOS != "windows" {
		fi, _ := os.Stat(path)
		if fi.Mode().Perm() != 0o600 {
			t.Fatalf("arquivo com %v, quero 0600", fi.Mode().Perm())
		}
		di, _ := os.Stat(dir)
		if di.Mode().Perm() != 0o700 {
			t.Fatalf("pasta com %v, quero 0700", di.Mode().Perm())
		}
	}
}

func TestPastaExistenteAbertaEApertada(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sem permissões POSIX")
	}
	keyring.MockInitWithError(semChaveiro())
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := New(dir).Put("platform:2", "x"); err != nil {
		t.Fatal(err)
	}
	di, _ := os.Stat(dir)
	if di.Mode().Perm() != 0o700 {
		t.Fatalf("pasta com %v, quero 0700", di.Mode().Perm())
	}
}

func TestChaveiroBloqueadoEErro(t *testing.T) {
	keyring.MockInitWithError(errors.New("prompt dismissed"))
	dir := t.TempDir()
	if _, err := New(dir).Put("platform:1", "v"); err == nil {
		t.Fatal("chaveiro bloqueado deveria dar erro")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("fileDir deveria ficar vazio, achei %d", len(entries))
	}
}

func TestDeleteENotFound(t *testing.T) {
	keyring.MockInit()
	s := New(t.TempDir())
	for _, k := range []Kind{KindKeychain, KindFile} {
		if err := s.Delete("platform:9", k); !errors.Is(err, ErrNotFound) {
			t.Errorf("Delete(%s) = %v; quero ErrNotFound", k, err)
		}
		if _, err := s.Get("platform:9", k); !errors.Is(err, ErrNotFound) {
			t.Errorf("Get(%s) = %v; quero ErrNotFound", k, err)
		}
	}
}

func TestDeleteRemove(t *testing.T) {
	keyring.MockInitWithError(semChaveiro())
	s := New(t.TempDir())
	if _, err := s.Put("platform:3", "v"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete("platform:3", KindFile); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get("platform:3", KindFile); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get após Delete = %v", err)
	}
}

func TestErroNaoMostraValor(t *testing.T) {
	keyring.MockInit()
	dir := t.TempDir()
	conteudo := "SEGREDO-NO-ARQUIVO {{{"
	if err := os.WriteFile(filepath.Join(dir, "platform-1.json"), []byte(conteudo), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := New(dir).Get("platform:1", KindFile)
	if err == nil {
		t.Fatal("JSON inválido deveria falhar")
	}
	if contem(err.Error(), "SEGREDO") {
		t.Fatalf("erro cita o conteúdo: %v", err)
	}
}

func TestUnavailable(t *testing.T) {
	if unavailable(nil) {
		t.Error("nil não é indisponível")
	}
	if unavailable(errors.New("prompt dismissed")) {
		t.Error("erro genérico não é indisponível")
	}
	if !unavailable(semChaveiro()) {
		t.Error("ServiceUnknown é indisponível")
	}
}

func contem(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
