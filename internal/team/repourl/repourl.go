// Package repourl normaliza URLs de repositório git para uma chave estável.
package repourl

import (
	"errors"
	"net/url"
	"strings"
)

// ErrInvalida indica uma URL de repositório vazia ou irreconhecível.
var ErrInvalida = errors.New("URL de repositório inválida")

// Normalize converte git@host:org/x.git, ssh://git@host/org/x e
// https://host/org/x(.git) em "host/org/x": minúsculas, sem .git nem barra final.
func Normalize(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ErrInvalida
	}
	var host, path string
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" {
			return "", ErrInvalida
		}
		host, path = u.Hostname(), u.Path
	} else if i := strings.Index(raw, ":"); i >= 0 {
		// forma scp: [usuario@]host:caminho
		host, path = raw[:i], raw[i+1:]
		if j := strings.LastIndex(host, "@"); j >= 0 {
			host = host[j+1:]
		}
	} else if i := strings.Index(raw, "/"); i >= 0 {
		// forma sem esquema: host/org/x
		host, path = raw[:i], raw[i+1:]
	} else {
		return "", ErrInvalida
	}
	path = strings.Trim(path, "/")
	path = strings.TrimSuffix(path, ".git")
	path = strings.Trim(path, "/")
	if host == "" || strings.Contains(host, " ") || len(strings.Split(path, "/")) < 2 {
		return "", ErrInvalida
	}
	for _, seg := range strings.Split(path, "/") {
		if seg == "" {
			return "", ErrInvalida
		}
	}
	return strings.ToLower(host + "/" + path), nil
}
