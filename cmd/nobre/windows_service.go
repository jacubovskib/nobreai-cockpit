package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"
)

// windowsTaskName identifica a tarefa agendada do nobred no Task Scheduler do Windows.
const windowsTaskName = `\NobreAICockpit\nobred`

func (d *setupDeps) windowsTaskXMLPath() string {
	base := d.LogDir
	if base == "" {
		base = "."
	}
	return filepath.Join(filepath.Dir(base), "nobred-task.xml")
}

// windowsTaskXML monta a definição XML do Task Scheduler (v1.2) para rodar o
// nobred.exe na sessão interativa do usuário atual, sem exigir UAC/Admin, com
// reinício em falha e log em arquivo. userID restringe o gatilho de logon ao
// próprio usuário: sem ele o gatilho vale para qualquer um e exige Admin.
func windowsTaskXML(nobred, logFile, userID string) string {
	args := `--background --log-file "` + logFile + `"`
	workDir := dirOfAny(nobred)
	user := ""
	if userID != "" {
		user = "\n      <UserId>" + xmlEscape(userID) + "</UserId>"
	}
	return `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>NobreAI Cockpit (nobred)</Description>
  </RegistrationInfo>
  <Triggers>
    <LogonTrigger>
      <Enabled>true</Enabled>` + user + `
    </LogonTrigger>
  </Triggers>
  <Principals>
    <Principal id="Author">` + user + `
      <LogonType>InteractiveToken</LogonType>
      <RunLevel>LeastPrivilege</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <AllowHardTerminate>true</AllowHardTerminate>
    <StartWhenAvailable>true</StartWhenAvailable>
    <RunOnlyIfNetworkAvailable>false</RunOnlyIfNetworkAvailable>
    <AllowStartOnDemand>true</AllowStartOnDemand>
    <Enabled>true</Enabled>
    <Hidden>true</Hidden>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <RestartOnFailure>
      <Interval>PT1M</Interval>
      <Count>3</Count>
    </RestartOnFailure>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>` + xmlEscape(nobred) + `</Command>
      <Arguments>` + xmlEscape(args) + `</Arguments>
      <WorkingDirectory>` + xmlEscape(workDir) + `</WorkingDirectory>
    </Exec>
  </Actions>
</Task>
`
}

// utf16File codifica s como o schtasks exige o XML: UTF-16 LE com BOM.
func utf16File(s string) []byte {
	units := utf16.Encode([]rune("\ufeff" + s))
	out := make([]byte, 0, 2*len(units))
	for _, u := range units {
		out = binary.LittleEndian.AppendUint16(out, u)
	}
	return out
}

// currentUserID é "DOMINIO\usuario" no Windows; vazio se não der para saber.
func currentUserID() string {
	u, err := user.Current()
	if err != nil {
		return ""
	}
	return u.Username
}

func dirOfAny(p string) string {
	p = strings.TrimRight(p, `/\`)
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		return p[:i]
	}
	return "."
}

func (d *setupDeps) windowsTaskExists() bool {
	return d.Run("schtasks", "/Query", "/TN", windowsTaskName) == nil
}

// setupWindowsService registra a tarefa agendada de usuário do nobred.exe e
// garante que o daemon esteja rodando. Idempotente: sem mudança no XML e com
// a tarefa já registrada, só garante que está no ar (sem reiniciar).
func (c *cli) setupWindowsService(d *setupDeps, dry bool, l *checklist) {
	xmlPath := d.windowsTaskXMLPath()
	logFile := filepath.Join(d.LogDir, "nobred.log")
	want := utf16File(windowsTaskXML(d.NobredBin, logFile, currentUserID()))
	cur, _ := os.ReadFile(xmlPath)
	changed := !bytes.Equal(cur, want)
	exists := d.windowsTaskExists()

	if dry {
		if changed {
			l.ok("[dry-run] Gravaria definição da tarefa em %s (Command=%s)", xmlPath, d.NobredBin)
			l.ok("[dry-run] Rodaria: schtasks /Create /TN %s /XML %s /F", windowsTaskName, xmlPath)
		} else {
			l.ok("[dry-run] Tarefa agendada %s já está atualizada", windowsTaskName)
		}
		l.ok("[dry-run] Garantiria o daemon ativo via schtasks /Run /TN %s", windowsTaskName)
		return
	}

	if changed || !exists {
		for _, dir := range []string{filepath.Dir(xmlPath), d.LogDir} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				l.bad("Serviço do nobred (Task Scheduler): %v", err)
				return
			}
		}
		if err := os.WriteFile(xmlPath, want, 0o600); err != nil {
			l.bad("Serviço do nobred (Task Scheduler): %v", err)
			return
		}
		if err := d.Run("schtasks", "/Create", "/TN", windowsTaskName, "/XML", xmlPath, "/F"); err != nil {
			l.bad("schtasks /Create %s: %v", windowsTaskName, err)
			return
		}
		l.ok("Tarefa agendada registrada (%s)", windowsTaskName)
	} else {
		l.ok("Tarefa agendada %s já está atualizada", windowsTaskName)
	}

	// Se o XML mudou com uma instalação anterior, para o processo antigo de
	// forma limpa antes de subir com a definição nova.
	if changed && len(cur) > 0 {
		_ = c.stopWindowsDaemonIfUp()
	}
	if !c.daemonUp() {
		if err := c.runWindowsTask(d); err != nil {
			l.bad("schtasks /Run %s: %v", windowsTaskName, err)
			return
		}
		if changed && len(cur) > 0 {
			l.ok("Daemon nobred reiniciado para usar a definição nova (log em %s)", logFile)
			return
		}
	}
	l.ok("Daemon nobred ativo (Task Scheduler: %s; log em %s)", windowsTaskName, logFile)
}

// removeWindowsService para o nobred.exe e remove a tarefa agendada.
func (c *cli) removeWindowsService(d *setupDeps, dry bool, l *checklist) {
	xmlPath := d.windowsTaskXMLPath()
	exists := d.windowsTaskExists()
	if dry {
		if exists || isFile(xmlPath) {
			l.ok("[dry-run] Pararia o nobred e rodaria: schtasks /Delete /TN %s /F", windowsTaskName)
			l.ok("[dry-run] Apagaria %s", xmlPath)
		} else {
			l.ok("[dry-run] Serviço do nobred não instalado; nada a remover")
		}
		return
	}
	if !exists && !isFile(xmlPath) {
		l.ok("Serviço do nobred não instalado; nada a remover")
		return
	}
	_ = c.stopWindowsDaemonIfUp()
	if exists {
		_ = d.Run("schtasks", "/End", "/TN", windowsTaskName)
		if err := d.Run("schtasks", "/Delete", "/TN", windowsTaskName, "/F"); err != nil {
			l.bad("schtasks /Delete %s: %v", windowsTaskName, err)
			return
		}
	}
	if isFile(xmlPath) {
		if err := os.Remove(xmlPath); err != nil {
			l.bad("Definição da tarefa %s: %v", xmlPath, err)
			return
		}
	}
	l.ok("Serviço do nobred parado e removido (%s)", windowsTaskName)
}

// runWindowsTask roda a tarefa e insiste até a API responder: o /Run é ignorado
// enquanto o processo antigo ainda não saiu.
func (c *cli) runWindowsTask(d *setupDeps) error {
	ops := c.dm
	if ops == nil {
		ops = defaultDaemonOps()
	}
	deadline := time.Now().Add(ops.waitTimeout)
	for {
		if err := d.Run("schtasks", "/Run", "/TN", windowsTaskName); err != nil {
			return err
		}
		if waitHealth(ops, c.addr(), true, min(2*time.Second, ops.waitTimeout)) {
			return nil
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("o nobred não respondeu em http://%s", c.addr())
		}
	}
}

func (c *cli) daemonUp() bool {
	ops := c.dm
	if ops == nil {
		ops = defaultDaemonOps()
	}
	_, ok := ops.health(c.addr())
	return ok
}

func (c *cli) stopWindowsDaemonIfUp() error {
	ops := c.dm
	if ops == nil {
		ops = defaultDaemonOps()
	}
	addr := c.addr()
	if _, ok := ops.health(addr); !ok {
		return nil
	}
	if ops.signalStop != nil && ops.signalStop(addr) {
		waitHealth(ops, addr, false, ops.stopTimeout)
	}
	return nil
}
