package api

import (
	"bytes"
	"log"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

var escOnly = []byte{0x1b}

// terminalInputHook é o gancho de entrada dos terminais da plataforma. Um Esc
// sozinho (um único byte 0x1b) interrompe o turno do agente (Claude,
// Antigravity, Kiro ou Codex): quando o agente não manda fim de turno, o Cockpit fecha
// o turno aberto e inicia eventual troca manual pendente. Setas e outras
// sequências de escape chegam com mais bytes e não contam. A checagem é barata;
// o banco é consultado numa goroutine para não atrasar a digitação.
func (s *server) terminalInputHook(id string, p []byte) {
	if !bytes.Equal(p, escOnly) {
		return
	}
	s.escWG.Add(1)
	go func() {
		defer s.escWG.Done()
		s.interruptTurn(id)
	}()
}

func (s *server) interruptTurn(termID string) {
	if s.deps.Terminals == nil {
		return
	}
	t, ok := s.deps.Terminals.Get(termID)
	if !ok {
		return
	}
	pid := t.Info().PID
	if pid <= 0 {
		return
	}
	sess, err := s.st.SessionByPID(pid)
	if err != nil {
		log.Printf("esc no terminal %s: %v", termID, err)
		return
	}
	if sess == nil || sess.Agent == "" {
		return
	}
	open, err := s.st.TurnOpen(sess.ID)
	if err != nil || !open {
		return
	}
	if err := s.st.CloseOpenTurn(sess.ID, s.now()); err != nil {
		log.Printf("esc na sessão %s: %v", sess.ID, err)
		return
	}
	s.recordEvent(sess.ID, domain.EvTurnInterrupted, map[string]any{"terminal": termID})
	// O turno interrompido não manda fim de turno: sem esquecer o estado, o
	// terminal ficava em "implementando" ou "aguardando" para sempre. Se o
	// agente seguir trabalhando, o próximo hook marca de novo.
	if s.deps.Activity != nil {
		s.deps.Activity.Forget(pid)
		s.publish("terminals")
	}
	if s.deps.Switches != nil {
		if sw, ok := s.deps.Switches.Get(sess.ID); ok && sw.Manual {
			if s.deps.Switches.Start(sess.ID) {
				s.publish("switches")
			}
		}
	}
}
