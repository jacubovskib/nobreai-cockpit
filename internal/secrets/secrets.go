// Package secrets guarda os tokens das contas de plataforma: no chaveiro do
// sistema quando ele existe, e num arquivo 0600 quando não existe chaveiro.
package secrets

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/godbus/dbus/v5"
	"github.com/zalando/go-keyring"
)

// Kind diz onde o segredo ficou.
type Kind string

const (
	KindKeychain Kind = "keychain"
	KindFile     Kind = "file"
)

// service é o nome do serviço no chaveiro.
const service = "nobreai-cockpit"

// ErrNotFound: não há segredo para a chave.
var ErrNotFound = errors.New("segredo não encontrado")

// Store guarda e devolve segredos por chave (como "platform:7").
type Store interface {
	// Put tenta o chaveiro; só "não existe chaveiro" cai para arquivo.
	Put(key, value string) (Kind, error)
	// Get devolve ErrNotFound se não houver segredo.
	Get(key string, kind Kind) (string, error)
	// Delete devolve ErrNotFound se não houver segredo.
	Delete(key string, kind Kind) error
}

type store struct{ fileDir string }

// New devolve um Store no chaveiro do sistema (serviço "nobreai-cockpit"),
// com arquivo em fileDir/<chave>.json quando não há chaveiro.
func New(fileDir string) Store { return &store{fileDir: fileDir} }

// filePayload é o conteúdo do arquivo de reserva.
type filePayload struct {
	Value string `json:"value"`
}

func (s *store) path(key string) string {
	return filepath.Join(s.fileDir, strings.ReplaceAll(key, ":", "-")+".json")
}

func (s *store) Put(key, value string) (Kind, error) {
	err := keyring.Set(service, key, value)
	if err == nil {
		return KindKeychain, nil
	}
	if !unavailable(err) {
		// Chaveiro bloqueado ou acesso negado: não rebaixa para arquivo.
		return "", err
	}
	if err := s.putFile(key, value); err != nil {
		return "", err
	}
	return KindFile, nil
}

func (s *store) Get(key string, kind Kind) (string, error) {
	switch kind {
	case KindKeychain:
		v, err := keyring.Get(service, key)
		if errors.Is(err, keyring.ErrNotFound) {
			return "", ErrNotFound
		}
		return v, err
	case KindFile:
		return s.getFile(key)
	}
	return "", errors.New("tipo de segredo desconhecido")
}

func (s *store) Delete(key string, kind Kind) error {
	switch kind {
	case KindKeychain:
		err := keyring.Delete(service, key)
		if errors.Is(err, keyring.ErrNotFound) {
			return ErrNotFound
		}
		return err
	case KindFile:
		err := os.Remove(s.path(key))
		if errors.Is(err, fs.ErrNotExist) {
			return ErrNotFound
		}
		return err
	}
	return errors.New("tipo de segredo desconhecido")
}

// putFile grava com a pasta em 0700 (apertando uma que já existia mais
// aberta) e o arquivo em 0600, num temporário que depois é renomeado.
func (s *store) putFile(key, value string) error {
	if err := os.MkdirAll(s.fileDir, 0o700); err != nil {
		return err
	}
	// O MkdirAll não mexe numa pasta que já existe; esta guarda o segredo.
	if err := os.Chmod(s.fileDir, 0o700); err != nil {
		return err
	}
	raw, err := json.Marshal(filePayload{Value: value})
	if err != nil {
		return errors.New("não foi possível gravar o segredo")
	}
	tmp, err := os.CreateTemp(s.fileDir, ".platform-*.json")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name) // some após o rename; limpa se algo falhar
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, s.path(key))
}

func (s *store) getFile(key string) (string, error) {
	f, err := os.Open(s.path(key))
	if errors.Is(err, fs.ErrNotExist) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return "", errors.New("arquivo de segredo com permissão aberta; rode chmod 600 nele")
	}
	var p filePayload
	if err := json.NewDecoder(f).Decode(&p); err != nil {
		// O erro do JSON pode citar um trecho do arquivo, e o arquivo tem o
		// segredo.
		return "", errors.New("arquivo de segredo inválido")
	}
	if p.Value == "" {
		return "", ErrNotFound
	}
	return p.Value, nil
}

// unavailable diz se o erro é "não existe chaveiro": nenhum serviço de
// segredos no D-Bus, ou (no Linux) nenhuma sessão D-Bus. Chaveiro bloqueado ou
// acesso negado não contam.
func unavailable(err error) bool {
	if err == nil {
		return false
	}
	var de dbus.Error
	if errors.As(err, &de) && de.Name == errServiceUnknown {
		return true
	}
	var dep *dbus.Error
	if errors.As(err, &dep) && dep != nil && dep.Name == errServiceUnknown {
		return true
	}
	return semSessao(err)
}

const errServiceUnknown = "org.freedesktop.DBus.Error.ServiceUnknown"
