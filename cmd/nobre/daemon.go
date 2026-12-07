package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/client"
)

// daemonOps abstrai os comandos de serviço para testes.
type daemonOps struct {
	goos        string
	uid         int
	run         func(name string, args ...string) (string, error)
	signalStop  func(addr string) bool
	health      func(addr string) (version string, ok bool)
	sleep       func(time.Duration)
	stopTimeout time.Duration
	waitTimeout time.Duration
}

func defaultDaemonOps() *daemonOps {
	return &daemonOps{
		goos: runtime.GOOS,
		uid:  os.Getuid(),
		run: func(name string, args ...string) (string, error) {
			out, err := exec.Command(name, args...).CombinedOutput()
			return strings.TrimSpace(string(out)), err
		},
		signalStop: signalDaemonStop,
		health: func(addr string) (string, bool) {
			cx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			var out struct {
				OK      bool   `json:"ok"`
				Version string `json:"version"`
			}
			if err := client.NewBare(addr).Do(cx, "GET", "/api/health", nil, &out); err != nil || !out.OK {
				return "", false
			}
			return out.Version, true
		},
		sleep:       time.Sleep,
		stopTimeout: 8 * time.Second,
		waitTimeout: 10 * time.Second,
	}
}

// daemon implementa `nobre daemon status|start|stop|restart` em Linux, macOS e Windows.
func (c *cli) daemon(args []string) error {
	if len(args) != 1 {
		return usagef("uso: nobre daemon <status|start|stop|restart>")
	}
	ops := c.dm
	if ops == nil {
		ops = defaultDaemonOps()
	}
	addr := c.addr()
	switch args[0] {
	case "status":
		return c.daemonStatus(ops, addr)
	case "start":
		return c.daemonStart(ops, addr)
	case "stop":
		return c.daemonStop(ops, addr)
	case "restart":
		return c.daemonRestart(ops, addr)
	default:
		return usagef("uso: nobre daemon <status|start|stop|restart>")
	}
}

func (c *cli) daemonStatus(ops *daemonOps, addr string) error {
	svc := "não instalado"
	switch ops.goos {
	case "darwin":
		target := fmt.Sprintf("gui/%d/%s", ops.uid, launchdLabel)
		if out, err := ops.run("launchctl", "print", target); err == nil {
			if strings.Contains(out, "state = running") {
				svc = "active"
			} else {
				svc = "inactive"
			}
		}
	case "windows":
		if out, err := ops.run("schtasks", "/Query", "/TN", windowsTaskName, "/FO", "LIST"); err == nil {
			if strings.Contains(strings.ToLower(out), "running") || strings.Contains(strings.ToLower(out), "executando") {
				svc = "active"
			} else {
				svc = "ready"
			}
		}
	default:
		if out, err := ops.run("systemctl", "--user", "is-active", "nobred"); err == nil {
			svc = out
		} else if _, catErr := ops.run("systemctl", "--user", "cat", "nobred"); catErr == nil {
			svc = "inactive"
		}
	}
	fmt.Fprintf(c.out, "Serviço nobred: %s\n", svc)
	if ver, ok := ops.health(addr); ok {
		if ver != "" {
			fmt.Fprintf(c.out, "API: ok (%s) em http://%s\n", ver, addr)
		} else {
			fmt.Fprintf(c.out, "API: ok em http://%s\n", addr)
		}
		return nil
	}
	fmt.Fprintf(c.out, "API: não respondeu em http://%s\n", addr)
	return nil
}

func (c *cli) daemonStart(ops *daemonOps, addr string) error {
	switch ops.goos {
	case "darwin":
		target := fmt.Sprintf("gui/%d/%s", ops.uid, launchdLabel)
		if out, err := ops.run("launchctl", "kickstart", target); err != nil {
			return fmt.Errorf("launchctl kickstart: %v: %s", err, out)
		}
	case "windows":
		// A API cai antes de o processo antigo sair, e o Task Scheduler ignora o
		// /Run com a instância ainda viva (IgnoreNew): pede de novo até subir.
		deadline := time.Now().Add(ops.waitTimeout)
		for {
			if out, err := ops.run("schtasks", "/Run", "/TN", windowsTaskName); err != nil {
				return fmt.Errorf("schtasks /Run %s: %v: %s (rode nobre setup primeiro)", windowsTaskName, err, out)
			}
			if waitHealth(ops, addr, true, min(2*time.Second, ops.waitTimeout)) || !time.Now().Before(deadline) {
				break
			}
		}
	default:
		if out, err := ops.run("systemctl", "--user", "start", "nobred"); err != nil {
			return fmt.Errorf("systemctl --user start nobred: %v: %s", err, out)
		}
	}
	if waitHealth(ops, addr, true, ops.waitTimeout) {
		fmt.Fprintf(c.out, "nobred ativo em http://%s\n", addr)
		return nil
	}
	return fmt.Errorf("nobred não respondeu em http://%s após iniciar", addr)
}

func (c *cli) daemonStop(ops *daemonOps, addr string) error {
	switch ops.goos {
	case "darwin":
		target := fmt.Sprintf("gui/%d/%s", ops.uid, launchdLabel)
		if out, err := ops.run("launchctl", "bootout", target); err != nil {
			return fmt.Errorf("launchctl bootout: %v: %s", err, out)
		}
	case "windows":
		// Tenta desligamento gracioso via evento nomeado; cai para schtasks /End.
		signaled := ops.signalStop != nil && ops.signalStop(addr)
		if signaled && waitHealth(ops, addr, false, ops.stopTimeout) {
			fmt.Fprintln(c.out, "nobred parado.")
			return nil
		}
		_, _ = ops.run("schtasks", "/End", "/TN", windowsTaskName)
		if !waitHealth(ops, addr, false, ops.stopTimeout) {
			return fmt.Errorf("nobred ainda responde em http://%s após tentativa de parada", addr)
		}
	default:
		if out, err := ops.run("systemctl", "--user", "stop", "nobred"); err != nil {
			return fmt.Errorf("systemctl --user stop nobred: %v: %s", err, out)
		}
	}
	fmt.Fprintln(c.out, "nobred parado.")
	return nil
}

func (c *cli) daemonRestart(ops *daemonOps, addr string) error {
	switch ops.goos {
	case "darwin":
		target := fmt.Sprintf("gui/%d/%s", ops.uid, launchdLabel)
		if out, err := ops.run("launchctl", "kickstart", "-k", target); err != nil {
			return fmt.Errorf("launchctl kickstart -k: %v: %s", err, out)
		}
	case "windows":
		if err := c.daemonStop(ops, addr); err != nil {
			return err
		}
		return c.daemonStart(ops, addr)
	default:
		if out, err := ops.run("systemctl", "--user", "restart", "nobred"); err != nil {
			return fmt.Errorf("systemctl --user restart nobred: %v: %s", err, out)
		}
	}
	if waitHealth(ops, addr, true, ops.waitTimeout) {
		fmt.Fprintf(c.out, "nobred reiniciado em http://%s\n", addr)
		return nil
	}
	return fmt.Errorf("nobred não respondeu em http://%s após reiniciar", addr)
}

func waitHealth(ops *daemonOps, addr string, wantUp bool, timeout time.Duration) bool {
	if timeout <= 0 {
		_, ok := ops.health(addr)
		return ok == wantUp
	}
	deadline := time.Now().Add(timeout)
	for {
		_, ok := ops.health(addr)
		if ok == wantUp {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		if ops.sleep != nil {
			ops.sleep(150 * time.Millisecond)
		}
	}
}
