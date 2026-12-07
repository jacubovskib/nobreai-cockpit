//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/term"
)

type winResizeSignal struct{}

func (winResizeSignal) String() string { return "resize" }
func (winResizeSignal) Signal()        {}

func defaultRunDeps() *runDeps {
	return &runDeps{
		isTTY: func() bool { return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd())) },
		size: func() (int, int) {
			w, h, err := term.GetSize(int(os.Stdout.Fd()))
			if err != nil {
				return 0, 0
			}
			return w, h
		},
		raw: func() (func(), error) {
			oldState, err := term.MakeRaw(int(os.Stdin.Fd()))
			if err != nil {
				return nil, err
			}
			inH := windows.Handle(os.Stdin.Fd())
			outH := windows.Handle(os.Stdout.Fd())
			var inMode, outMode uint32
			haveIn := windows.GetConsoleMode(inH, &inMode) == nil
			haveOut := windows.GetConsoleMode(outH, &outMode) == nil
			if haveIn {
				_ = windows.SetConsoleMode(inH, inMode|windows.ENABLE_VIRTUAL_TERMINAL_INPUT)
			}
			if haveOut {
				_ = windows.SetConsoleMode(outH, outMode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
			}
			return func() {
				if haveIn {
					_ = windows.SetConsoleMode(inH, inMode)
				}
				if haveOut {
					_ = windows.SetConsoleMode(outH, outMode)
				}
				_ = term.Restore(int(os.Stdin.Fd()), oldState)
			}, nil
		},
		winch: func() (<-chan os.Signal, func()) {
			ch := make(chan os.Signal, 1)
			done := make(chan struct{})
			var once sync.Once
			go func() {
				lastW, lastH, _ := term.GetSize(int(os.Stdout.Fd()))
				t := time.NewTicker(200 * time.Millisecond)
				defer t.Stop()
				for {
					select {
					case <-done:
						return
					case <-t.C:
						w, h, err := term.GetSize(int(os.Stdout.Fd()))
						if err == nil && (w != lastW || h != lastH) {
							lastW, lastH = w, h
							select {
							case ch <- winResizeSignal{}:
							default:
							}
						}
					}
				}
			}()
			return ch, func() { once.Do(func() { close(done) }) }
		},
		signals: func() (<-chan os.Signal, func()) {
			ch := make(chan os.Signal, 1)
			signal.Notify(ch, os.Interrupt)
			return ch, func() { signal.Stop(ch) }
		},
		lookPath: exec.LookPath,
		exec: func(path string, argv []string) error {
			var args []string
			if len(argv) > 1 {
				args = argv[1:]
			}
			cmd := exec.Command(path, args...)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			err := cmd.Run()
			if err == nil {
				os.Exit(0)
			}
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				os.Exit(ee.ExitCode())
			}
			return err
		},
	}
}
