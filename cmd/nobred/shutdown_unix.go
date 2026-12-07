//go:build unix

package main

func hideConsoleWindow() {}

func startStopListener(addr string, stop func()) func() {
	return func() {}
}
