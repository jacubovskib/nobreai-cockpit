package knowledge

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// ValidSite normaliza o endereço do Confluence Cloud para https://host, sem
// caminho, query nem barra final. Aceita o host sozinho
// (exemplo.atlassian.net). http só vale para 127.0.0.1 ou localhost, e só
// com allowLoopbackHTTP (o Confluence simulado dos testes e do roteiro).
func ValidSite(raw string, allowLoopbackHTTP bool) (string, error) {
	raw = strings.TrimSpace(raw)
	invalid := errors.New("site inválido; use algo como exemplo.atlassian.net")
	if raw == "" {
		return "", invalid
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil || u.Opaque != "" {
		return "", invalid
	}
	host := strings.ToLower(u.Host)
	switch u.Scheme {
	case "https":
	case "http":
		if !allowLoopbackHTTP || !isLoopback(u.Hostname()) {
			return "", errors.New("o site precisa começar com https://")
		}
	default:
		return "", invalid
	}
	return u.Scheme + "://" + host, nil
}

func isLoopback(host string) bool {
	return host == "127.0.0.1" || strings.EqualFold(host, "localhost")
}

var (
	longPage  = regexp.MustCompile(`^/wiki/spaces/[^/]+/pages/(\d+)(/.*)?$`)
	shortPage = regexp.MustCompile(`^/wiki/x/[A-Za-z0-9_-]+$`)
)

// ParsePageLink lê um link de página do site (como o ValidSite devolve):
// https://<site>/wiki/spaces/<chave>/pages/<id>/… dá o id, e
// https://<site>/wiki/x/<código> dá short=true (o id sai do ResolveShort).
// Outro host, outro esquema ou caminho desconhecido dá
// "o link precisa ser uma página de <host>".
func ParsePageLink(raw, site string) (id string, short bool, err error) {
	s, perr := url.Parse(site)
	if perr != nil || s.Host == "" {
		return "", false, errors.New("site inválido")
	}
	wrong := fmt.Errorf("o link precisa ser uma página de %s", s.Host)
	u, perr := url.Parse(strings.TrimSpace(raw))
	if perr != nil || u.Scheme != s.Scheme || !strings.EqualFold(u.Host, s.Host) {
		return "", false, wrong
	}
	if m := longPage.FindStringSubmatch(u.Path); m != nil {
		return m[1], false, nil
	}
	if shortPage.MatchString(u.Path) {
		return "", true, nil
	}
	return "", false, wrong
}
