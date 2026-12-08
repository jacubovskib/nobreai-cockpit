package secrets

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"strings"
)

// semSessao: no Linux, falha ao abrir o barramento (socket ausente ou
// recusado) é "sem chaveiro". Com DBUS_SESSION_BUS_ADDRESS vazio, também conta
// o erro do godbus ao descobrir o endereço ("dbus: ..." ou falha do
// dbus-launch). Qualquer outro erro, mesmo com a variável vazia, é erro de
// verdade (chaveiro bloqueado, acesso negado).
func semSessao(err error) bool {
	var oe *net.OpError
	if errors.As(err, &oe) && oe.Op == "dial" {
		return true
	}
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") != "" {
		return false
	}
	var ee *exec.Error
	var xe *exec.ExitError
	return strings.HasPrefix(err.Error(), "dbus: ") || errors.As(err, &ee) || errors.As(err, &xe)
}
