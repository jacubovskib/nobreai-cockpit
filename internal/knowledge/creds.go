package knowledge

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Creds é o conteúdo de confluence.json. O token mora só aqui, nunca no
// banco.
type Creds struct {
	Site        string `json:"site"` // https://host, como o ValidSite devolve
	Email       string `json:"email"`
	Token       string `json:"token"`
	AccountID   string `json:"account_id"`
	AccountName string `json:"account_name"`
}

// ErrNoCreds: não há login (arquivo ausente, ou sem site ou token).
var ErrNoCreds = errors.New("sem login no Confluence")

// ErrLoosePerms: o arquivo está aberto para o grupo ou para os outros. O
// LoadCreds recusa em vez de apertar sozinho, e a mensagem diz o comando.
var ErrLoosePerms = errors.New("confluence.json com permissão aberta")

// DefaultCredsPath é $XDG_CONFIG_HOME/nobreai-cockpit/confluence.json
// (padrão ~/.config).
func DefaultCredsPath() string {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = "."
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "nobreai-cockpit", "confluence.json")
}

// LoadCreds lê o arquivo. Sem arquivo dá ErrNoCreds; com permissão além de
// 0600 dá ErrLoosePerms, sem ler e sem mexer no arquivo. A mensagem de erro
// nunca mostra o conteúdo.
func LoadCreds(path string) (Creds, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Creds{}, ErrNoCreds
	}
	if err != nil {
		return Creds{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Creds{}, err
	}
	if info.Mode().Perm()&0o077 != 0 {
		return Creds{}, fmt.Errorf("%w; rode chmod 600 %s", ErrLoosePerms, path)
	}
	var c Creds
	if err := json.NewDecoder(f).Decode(&c); err != nil {
		// O erro do JSON pode citar um trecho do arquivo, e o arquivo tem
		// o token.
		return Creds{}, errors.New("confluence.json inválido; faça o login de novo")
	}
	if c.Site == "" || c.Token == "" {
		return Creds{}, ErrNoCreds
	}
	return c, nil
}

// SaveCreds grava com a pasta em 0700 (apertando uma que já existia mais
// aberta) e o arquivo em 0600, num temporário que depois é renomeado.
func SaveCreds(path string, c Creds) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// O MkdirAll não mexe numa pasta que já existe; esta guarda o token.
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".confluence-*.json")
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
	return os.Rename(name, path)
}

// DeleteCreds apaga o arquivo; não é erro se ele não existe.
func DeleteCreds(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
