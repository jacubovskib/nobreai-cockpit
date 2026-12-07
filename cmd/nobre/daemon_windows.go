//go:build windows

package main

import (
	"net"

	"golang.org/x/sys/windows"
)

// signalDaemonStop dispara o evento Local\NobreAICockpitStop-<porta> criado
// pelo nobred.exe, pedindo desligamento gracioso antes de trocar o binário.
func signalDaemonStop(addr string) bool {
	_, port, err := net.SplitHostPort(addr)
	if err != nil || port == "" {
		return false
	}
	name, err := windows.UTF16PtrFromString(`Local\NobreAICockpitStop-` + port)
	if err != nil {
		return false
	}
	ev, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, name)
	if err != nil || ev == 0 {
		return false
	}
	defer windows.CloseHandle(ev)
	return windows.SetEvent(ev) == nil
}
