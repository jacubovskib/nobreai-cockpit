// Package teamsync é o lado do nobred que sobe os cards ligados ao servidor
// do time: configuração (token), cliente HTTP, retrato do card e worker.
// Hooks, início de sessão e comandos `nobre` nunca esperam por este pacote.
package teamsync

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Member é o membro do time dono do dispositivo.
type Member struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

// Config é o conteúdo de team.json. O token mora só aqui, nunca no banco.
// Sem login (URL, token e membro vazios), o arquivo só existe enquanto houver
// logout pendente.
type Config struct {
	URL      string `json:"url"`
	Token    string `json:"token"`
	DeviceID int64  `json:"device_id"`
	Member   Member `json:"member"`
	// PendingLogouts são os logouts que não chegaram ao servidor do time
	// (rede fora, 5xx, 408, 429); o worker reenvia até o servidor responder.
	PendingLogouts []PendingLogout `json:"pending_logouts,omitempty"`
}

// PendingLogout é um logout ainda não avisado: o servidor e o token do
// dispositivo que saiu.
type PendingLogout struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

// loggedIn diz se o arquivo tem um login (e não só logouts pendentes).
func (c *Config) loggedIn() bool { return c != nil && c.Token != "" }

// DefaultConfigPath é $XDG_CONFIG_HOME/nobreai-cockpit/team.json (padrão ~/.config).
func DefaultConfigPath() string {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = "."
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "nobreai-cockpit", "team.json")
}

// LoadConfig lê o arquivo; nil, nil se não existe. Aperta para 0600 um
// arquivo que esteja mais aberto.
func LoadConfig(path string) (*Config, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Mode().Perm()&0o077 != 0 {
		if err := f.Chmod(0o600); err != nil {
			return nil, err
		}
	}
	var c Config
	if err := json.NewDecoder(f).Decode(&c); err != nil {
		return nil, errors.New("team.json inválido: " + err.Error())
	}
	return &c, nil
}

// SaveConfig grava com a pasta em 0700 e o arquivo em 0600, num temporário
// que depois é renomeado.
func SaveConfig(path string, c Config) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".team-*.json")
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

// RemoveConfig apaga o arquivo; não é erro se ele não existe.
func RemoveConfig(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
