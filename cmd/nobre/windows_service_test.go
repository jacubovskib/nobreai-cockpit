package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWindowsTaskXMLContainsRequiredSettings(t *testing.T) {
	xml := windowsTaskXML(`C:\Users\Joao Silva\AppData\Local\nobreai-cockpit\bin\nobred.exe`,
		`C:\Users\Joao Silva\AppData\Local\nobreai-cockpit\logs\nobred.log`, `PC\Joao Silva`)
	for _, want := range []string{
		`<?xml version="1.0" encoding="UTF-16"?>`,
		"<LogonTrigger>\n      <Enabled>true</Enabled>\n      <UserId>PC\\Joao Silva</UserId>",
		"<Principal id=\"Author\">\n      <UserId>PC\\Joao Silva</UserId>",
		`<LogonType>InteractiveToken</LogonType>`,
		`<RunLevel>LeastPrivilege</RunLevel>`,
		`<ExecutionTimeLimit>PT0S</ExecutionTimeLimit>`,
		`<DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>`,
		`<RestartOnFailure>`,
		`<Command>C:\Users\Joao Silva\AppData\Local\nobreai-cockpit\bin\nobred.exe</Command>`,
		`<Arguments>--background --log-file &quot;C:\Users\Joao Silva\AppData\Local\nobreai-cockpit\logs\nobred.log&quot;</Arguments>`,
		`<WorkingDirectory>C:\Users\Joao Silva\AppData\Local\nobreai-cockpit\bin</WorkingDirectory>`,
	} {
		if !strings.Contains(xml, want) {
			t.Fatalf("falta %q no XML:\n%s", want, xml)
		}
	}
}

func TestSetupWindowsServiceInstallIdempotentAndRemove(t *testing.T) {
	root := t.TempDir()
	var ran [][]string
	taskInstalled := false
	daemonRunning := false
	stoppedGracefully := false

	d := &setupDeps{
		GOOS:         "windows",
		SettingsPath: filepath.Join(root, "claude", "settings.json"),
		SkillsDir:    filepath.Join(root, "claude", "skills"),
		LogDir:       filepath.Join(root, "data", "logs"),
		NobreBin:     filepath.Join(root, "bin", "nobre.exe"),
		NobredBin:    filepath.Join(root, "bin", "nobred.exe"),
		DaemonWait:   time.Second,
		Run: func(name string, args ...string) error {
			ran = append(ran, append([]string{name}, args...))
			if name == "schtasks" && len(args) > 0 {
				switch args[0] {
				case "/Query":
					if !taskInstalled {
						return errors.New("not found")
					}
					return nil
				case "/Create":
					taskInstalled = true
					return nil
				case "/Run":
					daemonRunning = true
					return nil
				case "/Delete":
					taskInstalled = false
					return nil
				}
			}
			return nil
		},
	}

	dm := &daemonOps{
		goos: "windows",
		health: func(string) (string, bool) {
			if daemonRunning {
				return "v1.0.0", true
			}
			return "", false
		},
		signalStop: func(string) bool {
			stoppedGracefully = true
			daemonRunning = false
			return true
		},
		sleep:       func(time.Duration) {},
		stopTimeout: time.Second,
	}

	runCLI := func(args ...string) result {
		var out, errb bytes.Buffer
		c := &cli{
			in: strings.NewReader(""), out: &out, err: &errb,
			sd: d, dm: dm,
			getenv: func(k string) string { return "" },
			cwd:    func() (string, error) { return root, nil },
		}
		code := c.run(append([]string{"setup"}, args...))
		return result{code: code, stdout: out.String(), err: errb.String()}
	}

	// 1. Dry-run não cria arquivos nem chama /Create.
	r := runCLI("--dry-run")
	if r.code != 0 || taskInstalled || isFile(d.windowsTaskXMLPath()) {
		t.Fatalf("dry-run mexeu no sistema: %+v", r)
	}

	// 2. Instalação real cria XML, registra tarefa e sobe o daemon.
	ran = nil
	r = runCLI()
	if r.code != 0 || !taskInstalled || !daemonRunning || !isFile(d.windowsTaskXMLPath()) {
		t.Fatalf("install: %+v task=%v running=%v ran=%v", r, taskInstalled, daemonRunning, ran)
	}

	// 3. Reexecução idempotente: não chama /Create nem /Run nem para o daemon.
	ran = nil
	stoppedGracefully = false
	r = runCLI()
	if r.code != 0 || stoppedGracefully {
		t.Fatalf("reexecução: %+v stopped=%v", r, stoppedGracefully)
	}
	for _, cmd := range ran {
		if len(cmd) > 1 && (cmd[1] == "/Create" || cmd[1] == "/Run") {
			t.Fatalf("reexecução idempotente não deveria chamar %v", cmd)
		}
	}

	// 4. Remoção para o daemon, deleta a tarefa e apaga o XML.
	ran = nil
	r = runCLI("--remover")
	if r.code != 0 || !stoppedGracefully || taskInstalled || isFile(d.windowsTaskXMLPath()) {
		t.Fatalf("remover: %+v stopped=%v task=%v ran=%v", r, stoppedGracefully, taskInstalled, ran)
	}
	if _, err := os.Stat(d.windowsTaskXMLPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("XML ainda existe: %v", err)
	}
}

func TestUTF16FileHasBOMAndLittleEndian(t *testing.T) {
	got := utf16File("<é")
	want := []byte{0xff, 0xfe, '<', 0, 0xe9, 0}
	if !bytes.Equal(got, want) {
		t.Fatalf("utf16File = % x, quer % x", got, want)
	}
}
