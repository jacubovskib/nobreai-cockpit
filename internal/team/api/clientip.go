package api

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// ParseTrustedProxies lê a lista do --trusted-proxy: IPs ou CIDRs separados
// por vírgula. Vazio → nenhum proxy confiável.
func ParseTrustedProxies(s string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if strings.Contains(part, "/") {
			p, err := netip.ParsePrefix(part)
			if err != nil {
				return nil, fmt.Errorf("--trusted-proxy inválido: %q", part)
			}
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(part)
		if err != nil {
			return nil, fmt.Errorf("--trusted-proxy inválido: %q", part)
		}
		a = a.Unmap()
		out = append(out, netip.PrefixFrom(a, a.BitLen()))
	}
	return out, nil
}

func confiavel(a netip.Addr, trusted []netip.Prefix) bool {
	for _, p := range trusted {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// ClientIP devolve o IP do cliente para o limite de login. É o host do
// RemoteAddr, a menos que ele seja um proxy confiável: aí vale a entrada mais
// à direita do X-Forwarded-For que não é proxy confiável (as da esquerda o
// próprio cliente pode forjar). Sem entrada aproveitável, fica o RemoteAddr.
func ClientIP(r *http.Request, trusted []netip.Prefix) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	remote, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	remote = remote.Unmap()
	if !confiavel(remote, trusted) {
		return remote.String()
	}
	var entradas []string
	for _, h := range r.Header.Values("X-Forwarded-For") {
		entradas = append(entradas, strings.Split(h, ",")...)
	}
	for i := len(entradas) - 1; i >= 0; i-- {
		a, err := netip.ParseAddr(strings.TrimSpace(entradas[i]))
		if err != nil {
			break // lixo no meio da cadeia: não dá para confiar no que vem antes
		}
		a = a.Unmap()
		if !confiavel(a, trusted) {
			return a.String()
		}
	}
	return remote.String()
}
