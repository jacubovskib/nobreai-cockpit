//go:build windows

package main

import (
	"errors"
	"net"

	"golang.org/x/sys/windows"
)

var (
	kernel32DLL     = windows.NewLazySystemDLL("kernel32.dll")
	user32DLL       = windows.NewLazySystemDLL("user32.dll")
	procGetConsole  = kernel32DLL.NewProc("GetConsoleWindow")
	procFreeConsole = kernel32DLL.NewProc("FreeConsole")
	procShowWindow  = user32DLL.NewProc("ShowWindow")
)

const swHide = 0

// hideConsoleWindow esconde e solta o console quando nobred.exe sobe em
// segundo plano pela Task Scheduler, mantendo o binário como console normal
// para execuções manuais (ex.: nobred.exe --seed-demo).
func hideConsoleWindow() {
	if hwnd, _, _ := procGetConsole.Call(); hwnd != 0 {
		_, _, _ = procShowWindow.Call(hwnd, swHide)
	}
	_, _, _ = procFreeConsole.Call()
}

// startStopListener cria o evento nomeado Local\NobreAICockpitStop-<porta>
// para que `nobre daemon stop` peça desligamento gracioso no Windows (salvando
// estado e liberando o .exe para atualização).
func startStopListener(addr string, stop func()) func() {
	_, port, err := net.SplitHostPort(addr)
	if err != nil || port == "" {
		return func() {}
	}
	name, err := windows.UTF16PtrFromString(`Local\NobreAICockpitStop-` + port)
	if err != nil {
		return func() {}
	}
	// Evento já existente (outro processo ainda o segura) vem com o handle e
	// ERROR_ALREADY_EXISTS: vale escutar assim mesmo.
	ev, err := windows.CreateEvent(nil, 1, 0, name)
	if ev == 0 || (err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS)) {
		return func() {}
	}
	// O evento é de reinício manual e o nobred anterior pode ainda segurá-lo
	// sinalizado: sem zerar, o novo desligaria assim que subisse.
	_ = windows.ResetEvent(ev)
	// quit é só deste processo: encerrar a escuta não pode sinalizar o evento
	// compartilhado.
	quit, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		_ = windows.CloseHandle(ev)
		return func() {}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		r, _ := windows.WaitForMultipleObjects([]windows.Handle{ev, quit}, false, windows.INFINITE)
		if r == windows.WAIT_OBJECT_0 {
			stop()
		}
	}()
	return func() {
		_ = windows.SetEvent(quit)
		<-done
		_ = windows.CloseHandle(quit)
		_ = windows.CloseHandle(ev)
	}
}
