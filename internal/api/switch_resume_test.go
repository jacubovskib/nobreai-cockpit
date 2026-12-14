package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"github.com/nobretech/nobreai-cockpit/internal/board"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

func (e *execEnv) conversation(t *testing.T) string {
	t.Helper()
	tm, ok := e.mgr.Get(e.oldTerm)
	if !ok {
		t.Fatal("terminal antigo não encontrado")
	}
	dir := tm.Info().Dir
	slug, ok := accounts.ProjectSlug(dir)
	if !ok {
		t.Fatalf("ProjectSlug(%q) falhou", dir)
	}
	p := filepath.Join(e.brav, "projects", slug, e.sid+".jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"user","uuid":"u1","cwd":"` + filepath.ToSlash(dir) + `","message":{"content":"oi"}}` + "\n"
	if err := os.WriteFile(p, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.DB.Exec(`UPDATE sessions SET transcript_path=?, cwd=? WHERE id='s1'`, p, dir); err != nil {
		t.Fatal(err)
	}
	return p
}

func (e *execEnv) hookStart(t *testing.T) {
	t.Helper()
	// Espera o novo claude gravar argsOut e reabre a sessão com o PID do novo terminal.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(e.argsOut); err == nil && len(strings.TrimSpace(string(b))) > 0 {
			for _, info := range e.mgr.List() {
				if info.ID != e.oldTerm && info.EndedAt == nil && info.PID > 0 {
					if err := e.st.ReopenSession("s1", info.PID, e.now.Add(time.Second)); err != nil {
						t.Errorf("ReopenSession: %v", err)
					}
					return
				}
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Errorf("timeout esperando o novo terminal gravar argsOut")
}

func (e *execEnv) readArgs(t *testing.T) []string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(e.argsOut); err == nil && len(strings.TrimSpace(string(b))) > 0 {
			return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("argsOut não foi escrito")
	return nil
}

func (e *execEnv) readEnvOut(t *testing.T) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(e.envOut); err == nil && len(strings.TrimSpace(string(b))) > 0 {
			return strings.TrimSpace(string(b))
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("envOut não foi escrito")
	return ""
}

func TestResumeLevaAConversa(t *testing.T) {
	e := newExecEnv(t, true)
	origPath := e.conversation(t)
	origBytes, err := os.ReadFile(origPath)
	if err != nil {
		t.Fatal(err)
	}
	e.offer(t)

	go e.hookStart(t)
	sw := e.run(t)
	if sw.State != accounts.SwitchDone {
		t.Fatalf("estado = %s erro=%q", sw.State, sw.Error)
	}

	args := e.readArgs(t)
	if len(args) < 4 || args[0] != "--resume" || args[1] != e.sid || args[2] != "--" {
		t.Fatalf("args inesperados: %q", args)
	}
	if !strings.Contains(args[3], `mudou de "bravonix" para "nobretech"`) || !strings.Contains(args[3], `nobre note`) {
		t.Fatalf("prompt inesperado: %q", args[3])
	}
	if got := e.readEnvOut(t); got != e.nobre+"|"+e.cardKey {
		t.Fatalf("env = %q, quero %q", got, e.nobre+"|"+e.cardKey)
	}

	// Destino existe e origem está intacta
	slug := filepath.Base(filepath.Dir(origPath))
	dstPath := filepath.Join(e.nobre, "projects", slug, e.sid+".jsonl")
	if _, err := os.Stat(dstPath); err != nil {
		t.Fatalf("destino não existe: %v", err)
	}
	gotOrig, _ := os.ReadFile(origPath)
	if string(gotOrig) != string(origBytes) {
		t.Fatal("origem foi alterada")
	}

	// s1 continua com o card; card em em_andamento após o hook
	sess, err := e.st.GetSession("s1")
	if err != nil || sess.CardID == nil || *sess.CardID != e.cardID {
		t.Fatalf("s1 perdeu o card: %+v (err=%v)", sess, err)
	}
	card, err := e.st.GetCardByID(e.cardID)
	if err != nil || card.Column != domain.EmAndamento {
		t.Fatalf("card = %+v (err=%v), quero em_andamento", card, err)
	}

	// Nota no card
	evs, err := e.st.SessionEvents([]string{"s1"}, 20)
	if err != nil {
		t.Fatal(err)
	}
	wantNote := "Conta trocada de bravonix para nobretech (limite de 5h em 92%)."
	foundNote := false
	for _, ev := range evs {
		if strings.Contains(string(ev.Data), wantNote) {
			foundNote = true
			break
		}
	}
	if !foundNote {
		t.Fatalf("nota esperada %q não encontrada nos eventos: %+v", wantNote, evs)
	}
}

func TestResumeCardVoltaPeloGanchoEPeloReconcile(t *testing.T) {
	for _, mode := range []string{"gancho", "reconcile"} {
		t.Run(mode, func(t *testing.T) {
			e := newExecEnv(t, true)
			e.conversation(t)
			e.offer(t)

			oldTm, _ := e.mgr.Get(e.oldTerm)
			emptyProc := t.TempDir()

			go func() {
				<-oldTm.Done()
				if mode == "gancho" {
					_ = board.FinishSession(e.st, "s1", "exit", e.now)
				} else {
					live := board.Liveness{ProcRoot: emptyProc}
					_, _ = board.Reconcile(e.st, live, e.now, domain.Settings{})
					_, _ = board.Reconcile(e.st, live, e.now.Add(time.Second), domain.Settings{})
				}
				e.hookStart(t)
			}()

			sw := e.run(t)
			if sw.State != accounts.SwitchDone {
				t.Fatalf("estado = %s erro=%q", sw.State, sw.Error)
			}
			card, err := e.st.GetCardByID(e.cardID)
			if err != nil || card.Column != domain.EmAndamento {
				t.Fatalf("card.Column = %s (err=%v), quero em_andamento", card.Column, err)
			}
		})
	}
}

func TestResumeFalhaComCardAbreConversaNova(t *testing.T) {
	e := newExecEnv(t, true)
	origPath := e.conversation(t)
	if err := os.WriteFile(e.failResume, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.offer(t)

	sw := e.run(t)
	if sw.State != accounts.SwitchDone {
		t.Fatalf("estado = %s erro=%q", sw.State, sw.Error)
	}
	if !strings.Contains(sw.Notice, "não leva o histórico") {
		t.Fatalf("Notice = %q, esperava aviso de fallback", sw.Notice)
	}

	tm, ok := e.mgr.Get(sw.NewTerminalID)
	if !ok || tm.Info().EndedAt != nil {
		t.Fatalf("terminal substituto não está vivo: %v", sw.NewTerminalID)
	}
	if tm.Info().Account != "nobretech" || tm.Info().CardKey != e.cardKey {
		t.Fatalf("terminal substituto = %+v", tm.Info())
	}
	args := e.readArgs(t)
	for _, a := range args {
		if a == "--resume" {
			t.Fatalf("fallback com card não deveria usar --resume: %q", args)
		}
	}

	// Destino desfeito e transcript_path de volta à origem
	slug := filepath.Base(filepath.Dir(origPath))
	dstPath := filepath.Join(e.nobre, "projects", slug, e.sid+".jsonl")
	if _, err := os.Stat(dstPath); !os.IsNotExist(err) {
		t.Fatalf("destino deveria ter sido desfeito: %v", err)
	}
	sess, err := e.st.GetSession("s1")
	if err != nil || sess.TranscriptPath != origPath {
		t.Fatalf("transcript_path = %q (err=%v), quero %q", sess.TranscriptPath, err, origPath)
	}
}

func TestResumeFalhaSemCardVoltaParaAOrigem(t *testing.T) {
	e := newExecEnv(t, true)
	e.conversation(t)
	if err := e.st.DetachSessionCard("s1"); err != nil {
		t.Fatal(err)
	}
	// Falha --resume apenas na conta de destino (nobretech); na origem (bravonix) abre normalmente.
	if err := os.WriteFile(e.failResume, []byte(e.nobre), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := e.s.deps.Switches.Request(accounts.Switch{
		SessionID: "s1", From: "bravonix", To: "nobretech", TerminalID: e.oldTerm, OverLimit: true,
	}); err != nil {
		t.Fatal(err)
	}
	sw := e.run(t)
	if sw.State != accounts.SwitchDone {
		t.Fatalf("estado = %s erro=%q", sw.State, sw.Error)
	}
	if sw.Pinned {
		t.Fatalf("reserva voltando para a origem não deveria fixar Pinned: %+v", sw)
	}
	tm, ok := e.mgr.Get(sw.NewTerminalID)
	if !ok || tm.Info().EndedAt != nil {
		t.Fatalf("terminal de volta à origem não está vivo")
	}
	if tm.Info().Account != "bravonix" {
		t.Fatalf("Account = %q, quero bravonix", tm.Info().Account)
	}
	args := e.readArgs(t)
	if len(args) != 2 || args[0] != "--resume" || args[1] != e.sid {
		t.Fatalf("args = %q, quero [--resume %s]", args, e.sid)
	}
	if !strings.Contains(sw.Notice, "voltou para a conta bravonix") {
		t.Fatalf("Notice = %q", sw.Notice)
	}
}

func TestResumeSemConfirmacao(t *testing.T) {
	e := newExecEnv(t, true)
	e.conversation(t)
	e.s.resumeWait = 300 * time.Millisecond
	e.offer(t)

	// Sem chamar hookStart -> timeout de 300ms -> done com Notice
	sw := e.run(t)
	if sw.State != accounts.SwitchDone {
		t.Fatalf("estado = %s erro=%q", sw.State, sw.Error)
	}
	if !strings.Contains(sw.Notice, "Não consegui confirmar a retomada") {
		t.Fatalf("Notice = %q", sw.Notice)
	}
}

func TestCopiaFalhaNaoFechaNada(t *testing.T) {
	e := newExecEnv(t, true)
	e.conversation(t)
	// Destino projects/ é um arquivo -> PrepareCarry falha antes de encerrar qualquer coisa
	if err := os.WriteFile(filepath.Join(e.nobre, "projects"), []byte("bloqueio"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.offer(t)

	sw := e.run(t)
	if sw.State != accounts.SwitchRefused {
		t.Fatalf("estado = %s erro=%q, quero refused", sw.State, sw.Error)
	}
	tm, ok := e.mgr.Get(e.oldTerm)
	if !ok || tm.Info().EndedAt != nil {
		t.Fatal("terminal antigo deveria continuar vivo")
	}
	card, err := e.st.GetCardByID(e.cardID)
	if err != nil || card.Column != domain.EmAndamento {
		t.Fatalf("card alterado: %+v (err=%v)", card, err)
	}
}

func TestAutoSemConversaSegueOPacote(t *testing.T) {
	e := newExecEnv(t, true)
	// Sem e.conversation(t) -> automática segue o caminho atual (pacote de retomada)
	e.offer(t)

	sw := e.run(t)
	if sw.State != accounts.SwitchDone {
		t.Fatalf("estado = %s erro=%q", sw.State, sw.Error)
	}
	args := e.readArgs(t)
	for _, a := range args {
		if a == "--resume" {
			t.Fatalf("automática sem .jsonl não deveria usar --resume: %q", args)
		}
	}
}

func TestConversaEmDuasJanelasUsaOPacote(t *testing.T) {
	e := newExecEnv(t, true)
	e.conversation(t)
	e.offer(t)
	// Segunda sessão viva com o mesmo provider_session_id
	if err := e.st.StartSession(domain.Session{
		ID: "s2", Agent: "claude", ProviderSessionID: e.sid, ProjectID: &e.proj.ID, PID: 9999,
		StartedAt: e.now, LastEventAt: e.now,
	}); err != nil {
		t.Fatal(err)
	}

	sw := e.run(t)
	if sw.State != accounts.SwitchDone {
		t.Fatalf("estado = %s erro=%q", sw.State, sw.Error)
	}
	args := e.readArgs(t)
	for _, a := range args {
		if a == "--resume" {
			t.Fatalf("conversa em duas janelas deveria usar o pacote sem --resume: %q", args)
		}
	}
}
