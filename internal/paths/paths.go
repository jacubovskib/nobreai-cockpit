// Package paths resolve os diretórios padrão de dados, configuração e logs
// respeitando XDG no Unix e LOCALAPPDATA/APPDATA no Windows.
package paths

import (
	"os"
	"path/filepath"
	"runtime"
)

const appName = "nobreai-cockpit"

// DataDir retorna o caminho de um item na pasta de dados do Cockpit:
// $XDG_DATA_HOME/nobreai-cockpit/<file> se definido; no Windows,
// %LOCALAPPDATA%\nobreai-cockpit\<file>; nos demais, ~/.local/share/nobreai-cockpit/<file>.
func DataDir(file string) string {
	return dataDirOn(runtime.GOOS, os.Getenv, os.UserHomeDir, file)
}

// ConfigDir retorna o caminho de um item na pasta de configuração do Cockpit:
// $XDG_CONFIG_HOME/nobreai-cockpit/<file> se definido; no Windows,
// %APPDATA%\nobreai-cockpit\<file>; nos demais, ~/.config/nobreai-cockpit/<file>.
func ConfigDir(file string) string {
	return configDirOn(runtime.GOOS, os.Getenv, os.UserHomeDir, file)
}

// LogDir retorna a pasta padrão de logs do daemon.
func LogDir() string {
	return logDirOn(runtime.GOOS, os.Getenv, os.UserHomeDir)
}

func dataDirOn(goos string, getenv func(string) string, userHome func() (string, error), file string) string {
	base := getenv("XDG_DATA_HOME")
	if base == "" {
		if goos == "windows" {
			if local := getenv("LOCALAPPDATA"); local != "" {
				base = local
			} else {
				base = joinOn(goos, homeOrDot(userHome), "AppData", "Local")
			}
		} else {
			base = joinOn(goos, homeOrDot(userHome), ".local", "share")
		}
	}
	if file == "" {
		return joinOn(goos, base, appName)
	}
	return joinOn(goos, base, appName, file)
}

func configDirOn(goos string, getenv func(string) string, userHome func() (string, error), file string) string {
	base := getenv("XDG_CONFIG_HOME")
	if base == "" {
		if goos == "windows" {
			if appData := getenv("APPDATA"); appData != "" {
				base = appData
			} else {
				base = joinOn(goos, homeOrDot(userHome), "AppData", "Roaming")
			}
		} else {
			base = joinOn(goos, homeOrDot(userHome), ".config")
		}
	}
	if file == "" {
		return joinOn(goos, base, appName)
	}
	return joinOn(goos, base, appName, file)
}

func logDirOn(goos string, getenv func(string) string, userHome func() (string, error)) string {
	if goos == "darwin" {
		return joinOn(goos, homeOrDot(userHome), "Library", "Logs")
	}
	return dataDirOn(goos, getenv, userHome, "logs")
}

func homeOrDot(userHome func() (string, error)) string {
	if userHome != nil {
		if h, err := userHome(); err == nil && h != "" {
			return h
		}
	}
	return "."
}

func joinOn(goos string, elems ...string) string {
	if goos == runtime.GOOS {
		return filepath.Join(elems...)
	}
	sep := "/"
	if goos == "windows" {
		sep = `\`
	}
	out := ""
	for _, e := range elems {
		if e == "" {
			continue
		}
		if out == "" {
			out = e
			continue
		}
		if out[len(out)-1] == sep[0] {
			out += e
		} else {
			out += sep + e
		}
	}
	return out
}
