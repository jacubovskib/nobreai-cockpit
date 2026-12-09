package secrets

import (
	"errors"
	"net"
	"os/exec"
	"testing"
)

func TestSemSessao(t *testing.T) {
	dial := &net.OpError{Op: "dial", Err: errors.New("connection refused")}
	casos := []struct {
		nome string
		env  string
		err  error
		quer bool
	}{
		{"env vazio e erro ao abrir o barramento", "", errors.New("dbus: couldn't determine address of session bus"), true},
		{"env vazio e dbus-launch ausente", "", &exec.Error{Name: "dbus-launch", Err: exec.ErrNotFound}, true},
		{"dial recusado com env preenchido", "unix:path=/x", dial, true},
		{"dial recusado com env vazio", "", dial, true},
		{"env vazio e chaveiro bloqueado", "", errors.New("prompt dismissed"), false},
		{"env preenchido e chaveiro bloqueado", "unix:path=/x", errors.New("prompt dismissed"), false},
		{"env preenchido e erro do godbus", "unix:path=/x", errors.New("dbus: connection closed"), false},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			t.Setenv("DBUS_SESSION_BUS_ADDRESS", c.env)
			if got := semSessao(c.err); got != c.quer {
				t.Fatalf("semSessao = %v, quero %v", got, c.quer)
			}
		})
	}
}

func TestChaveiroBloqueadoSemSessaoContinuaErro(t *testing.T) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
	if unavailable(errors.New("prompt dismissed")) {
		t.Fatal("erro genérico não pode virar indisponível")
	}
}
