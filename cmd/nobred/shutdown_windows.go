//go:build windows

package main

import (
	"net"

	"golang.org/x/sys/windows"
)

var (
	kernel32DLL      = windows.NewLazySystemDLL("kernel32.dll")
	user32DLL        = windows.NewLazySystemDLL("user32.dll")
	procGetConsole   = kernel32DLL.NewProc("GetConsoleWindow")
	procFreeConsole  = kernel32DLL.NewProc("FreeConsole")
	procShowWindow   = user32DLL.NewProc("ShowWindow")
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
	ev, err := windows.CreateEvent(nil, 1, 0, name)
	if err != nil || ev == 0 {
		return func() {}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		r, _ := windows.WaitForSingleObject(ev, windows.INFINITE)
		if r == windows.WAIT_OBJECT_0 {
			stop()
		}
	}()
	return func() {
		_ = windows.SetEvent(ev)
		<-done
		_ = windows.CloseHandle(ev)
	}
}
