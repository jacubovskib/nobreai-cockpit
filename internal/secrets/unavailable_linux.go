package secrets

import (
	"errors"
	"net"
	"os"
)

// semSessao: no Linux, sem endereço de sessão D-Bus ou com falha ao abrir o
// barramento não há chaveiro.
func semSessao(err error) bool {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
		return true
	}
	var oe *net.OpError
	return errors.As(err, &oe) && oe.Op == "dial"
}
