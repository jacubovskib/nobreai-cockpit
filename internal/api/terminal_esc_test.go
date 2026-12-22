package api

import (
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"github.com/nobretech/nobreai-cockpit/internal/activity"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/pty"
)

// escEnv: sessão s1 com PID de um terminal real (cat) da plataforma.
func escEnv(t *testing.T, agent string, withCard, openTurn bool) (*switchEnv, *pty.Terminal) {
	t.Helper()
	e := newSwitchEnv(t, false, withCard)
	mgr := pty.NewManager(pty.Options{})
	t.Cleanup(mgr.Close)
	term, err := mgr.Start(pty.StartSpec{Argv: []string{"cat"}, Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	e.s.deps.Terminals = mgr
	mgr.SetInputHook(e.s.terminalInputHook)
	sess, _ := e.st.GetSession("s1")
	sess.PID = term.Info().PID
	sess.Agent = agent
	sess.ID = "s2"
	sess.ProviderSessionID = "outra"
	if err := e.st.StartSession(sess); err != nil {
		t.Fatal(err)
	}
	if openTurn {
		if err := e.st.TurnStart("s2", e.now.Add(-30*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	return e, term
}

func (e *switchEnv) interrupted(t *testing.T) bool {
	t.Helper()
	evs, err := e.st.SessionEvents([]string{"s2"}, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range evs {
		if ev.Kind == domain.EvTurnInterrupted {
			return true
		}
	}
	return false
}

func TestEscFechaOTurnoEGravaEvento(t *testing.T) {
	e, term := escEnv(t, "claude", true, true)
	if err := term.Write([]byte{0x1b}); err != nil {
		t.Fatal(err)
	}
	e.s.escWG.Wait()
	if open, _ := e.st.TurnOpen("s2"); open {
		t.Fatal("turno seguiu aberto")
	}
	if !e.interrupted(t) {
		t.Fatal("sem evento turn_interrupted")
	}
}

func TestEscNaoFechaComOutrasEntradas(t *testing.T) {
	for name, in := range map[string]string{"seta": "\x1b[A", "alt-x": "\x1bx", "colado": "texto colado\x1b", "vazio": ""} {
		t.Run(name, func(t *testing.T) {
			e, term := escEnv(t, "claude", true, true)
			if err := term.Write([]byte(in)); err != nil {
				t.Fatal(err)
			}
			e.s.escWG.Wait()
			if open, _ := e.st.TurnOpen("s2"); !open || e.interrupted(t) {
				t.Fatal("o turno não devia fechar")
			}
		})
	}
}

func TestEscNaoMudaNadaSemTurno(t *testing.T) {
	e, term := escEnv(t, "claude", true, false)
	if err := term.Write([]byte{0x1b}); err != nil {
		t.Fatal(err)
	}
	e.s.escWG.Wait()
	open, _ := e.st.TurnOpen("s2")
	if open || e.interrupted(t) {
		t.Fatalf("estado mudou: open=%v", open)
	}
}

func TestEscAgyFechaOTurnoEIniciaATrocaManual(t *testing.T) {
	e, term := escEnv(t, "agy", true, true)
	ran := make(chan accounts.Switch, 1)
	e.s.deps.Switches.SetExecutor(func(sw accounts.Switch) { ran <- sw })
	if _, err := e.s.deps.Switches.Request(accounts.Switch{
		SessionID: "s2", FromAgent: "agy", ToAgent: "claude", To: "nobretech", TerminalID: term.Info().ID,
	}); err != nil {
		t.Fatal(err)
	}

	if err := term.Write([]byte{0x1b}); err != nil {
		t.Fatal(err)
	}
	e.s.escWG.Wait()
	if open, _ := e.st.TurnOpen("s2"); open {
		t.Fatal("turno agy seguiu aberto após Esc")
	}
	if !e.interrupted(t) {
		t.Fatal("sem evento turn_interrupted para agy")
	}
	select {
	case sw := <-ran:
		if sw.SessionID != "s2" || sw.ToAgent != "claude" {
			t.Fatalf("executor recebeu %+v", sw)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("troca manual agy não iniciou após Esc")
	}
}

func TestEscSemCardFechaOTurnoEIniciaATrocaManual(t *testing.T) {
	e, term := escEnv(t, "claude", false, true)
	ran := make(chan accounts.Switch, 1)
	e.s.deps.Switches.SetExecutor(func(sw accounts.Switch) { ran <- sw })
	if _, err := e.s.deps.Switches.Request(accounts.Switch{
		SessionID: "s2", From: "bravonix", To: "nobretech", TerminalID: term.Info().ID,
	}); err != nil {
		t.Fatal(err)
	}

	if err := term.Write([]byte{0x1b}); err != nil {
		t.Fatal(err)
	}
	e.s.escWG.Wait()
	if open, _ := e.st.TurnOpen("s2"); open {
		t.Fatal("turno sem card seguiu aberto após Esc")
	}
	if !e.interrupted(t) {
		t.Fatal("sem evento turn_interrupted")
	}
	select {
	case sw := <-ran:
		if sw.SessionID != "s2" || !sw.Manual {
			t.Fatalf("executor recebeu %+v", sw)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("troca manual não iniciou após Esc")
	}
}

// Esc numa permissão pendente: o agente não manda fim de turno, e o estado
// "aguardando" do terminal não pode ficar preso.
func TestEscEsqueceOEstadoDoTerminal(t *testing.T) {
	e, term := escEnv(t, "claude", true, true)
	tr := activity.New()
	e.s.deps.Activity = tr
	pid := term.Info().PID
	tr.Mark(pid, domain.ActivityWaiting, e.now)
	if err := term.Write([]byte{0x1b}); err != nil {
		t.Fatal(err)
	}
	e.s.escWG.Wait()
	if st, _, ok := tr.Get(pid); ok {
		t.Fatalf("estado seguiu %q depois do Esc", st)
	}
}

// Sem turno aberto o Esc não interrompe nada: o estado fica como está.
func TestEscSemTurnoAbertoMantemOEstado(t *testing.T) {
	e, term := escEnv(t, "claude", true, false)
	tr := activity.New()
	e.s.deps.Activity = tr
	pid := term.Info().PID
	tr.Mark(pid, domain.ActivityDone, e.now)
	if err := term.Write([]byte{0x1b}); err != nil {
		t.Fatal(err)
	}
	e.s.escWG.Wait()
	if st, _, _ := tr.Get(pid); st != domain.ActivityDone {
		t.Fatalf("estado = %q, quero concluido", st)
	}
}
