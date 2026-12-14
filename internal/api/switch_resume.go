package api

import (
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/pty"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

const (
	defaultResumeWait = 15 * time.Second
	manualWherePrefix = "Troca de conta pedida"
)

type resumePlan struct {
	carry  *accounts.Carry
	bin    string
	dir    string
	convID string
	env    []string
	old    pty.Info
}

type resumeResult int

const (
	resumeOK resumeResult = iota
	resumeExited
	resumeClosed
	resumeUnconfirmed
)

type transcriptRehomer interface {
	RehomeTranscript(sessionID string, files []store.TranscriptFile) error
}

func switchPrompt(from, to string, hasCard bool) string {
	if hasCard {
		return fmt.Sprintf(
			`NobreAI Cockpit: a conta deste terminal mudou de "%s" para "%s" e a conversa veio junto (saídas grandes de ferramentas foram omitidas; leia de novo se precisar). Comandos e subagentes em segundo plano foram encerrados. Registre onde parou com nobre note "<onde parei>". Grave na memória do projeto o que vale guardar e continue o trabalho.`,
			from, to,
		)
	}
	return fmt.Sprintf(
		`NobreAI Cockpit: a conta deste terminal mudou de "%s" para "%s" e a conversa veio junto (saídas grandes de ferramentas foram omitidas; leia de novo se precisar). Comandos e subagentes em segundo plano foram encerrados. Grave na memória do projeto o que vale guardar e continue o trabalho.`,
		from, to,
	)
}

// sharedConversation diz se existe outra sessão viva do mesmo agente usando o
// mesmo provider_session_id (conversa aberta em duas janelas).
func (s *server) sharedConversation(sess domain.Session) bool {
	if sess.ProviderSessionID == "" {
		return false
	}
	live, err := s.st.LiveSessions()
	if err != nil {
		return false
	}
	for _, other := range live {
		if other.ID != sess.ID && other.Agent == sess.Agent && other.ProviderSessionID == sess.ProviderSessionID {
			return true
		}
	}
	return false
}

// planResume prepara a cópia da conversa e os parâmetros para retomar no mesmo
// diretório, sem efeitos além do arquivo temporário de PrepareCarry.
func (s *server) planResume(sess domain.Session, old pty.Info, from, to string) (*resumePlan, error) {
	if sess.ProviderSessionID == "" {
		return nil, accounts.ErrNoConversation
	}
	if s.deps.Agents == nil {
		return nil, errors.New(msgAgentUnavailable)
	}
	ad, ok := s.deps.Agents.Get("claude")
	if !ok {
		return nil, errors.New(msgAgentUnavailable)
	}
	bin := ad.Binary()
	if bin == "" {
		return nil, errors.New(noAgentBinMsg(ad))
	}
	reg, err := s.loadRegistry()
	if err != nil || !reg.Managed() {
		return nil, errors.New("cadastro de contas indisponível")
	}
	srcCfg := s.configDirForAccount(reg, from)
	dstCfg := s.configDirForAccount(reg, to)
	if srcCfg == "" || dstCfg == "" {
		return nil, errors.New("conta de origem ou destino sem pasta configurada")
	}

	carry, err := accounts.PrepareCarry(srcCfg, dstCfg, sess.ProviderSessionID, s.now())
	if err != nil {
		return nil, err
	}
	dir, ok := accounts.ConversationDir(carry.Files[0].From, old.Dir, sess.Cwd)
	if !ok {
		carry.Discard()
		return nil, errors.New("não consegui encontrar o diretório da conversa")
	}

	env := s.terminalEnv(s.sessionPATH(time.Minute))
	if sess.CardID != nil {
		if c, err := s.st.GetCardByID(*sess.CardID); err == nil && c.Key != "" {
			env = setEnv(env, "NOBRE_RESUME", c.Key)
		}
	}
	env = withAccount(env, reg, to)

	return &resumePlan{
		carry:  carry,
		bin:    bin,
		dir:    dir,
		convID: sess.ProviderSessionID,
		env:    env,
		old:    old,
	}, nil
}

// awaitResume espera o novo processo reabrir a sessão no banco com seu PID, ou
// sair antes disso.
func (s *server) awaitResume(tm *pty.Terminal, sessionID string, wait time.Duration) resumeResult {
	if wait <= 0 {
		wait = defaultResumeWait
	}
	pid := tm.Info().PID
	confirmed := func() bool {
		if pid <= 0 {
			return false
		}
		sess, err := s.st.GetSession(sessionID)
		return err == nil && sess.Live() && sess.PID == pid
	}
	if confirmed() {
		return resumeOK
	}

	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	timer := time.NewTimer(wait)
	defer timer.Stop()

	for {
		select {
		case <-tm.Done():
			if tm.Info().EndReason == pty.EndAgent {
				return resumeExited
			}
			return resumeClosed
		case <-tick.C:
			if confirmed() {
				return resumeOK
			}
		case <-timer.C:
			if confirmed() {
				return resumeOK
			}
			return resumeUnconfirmed
		}
	}
}

func (s *server) rehomeAdapter() (transcriptRehomer, bool) {
	if s.deps.Agents == nil {
		return nil, false
	}
	ad, ok := s.deps.Agents.Get("claude")
	if !ok {
		return nil, false
	}
	rh, ok := ad.(transcriptRehomer)
	return rh, ok
}

func carryToStoreFiles(files []accounts.CarryFile) []store.TranscriptFile {
	out := make([]store.TranscriptFile, len(files))
	for i, f := range files {
		out[i] = store.TranscriptFile{
			From:     f.From,
			To:       f.To,
			FromSize: f.FromSize,
			ToSize:   f.ToSize,
		}
	}
	return out
}

func invertStoreFiles(files []store.TranscriptFile) []store.TranscriptFile {
	out := make([]store.TranscriptFile, len(files))
	for i, f := range files {
		out[i] = store.TranscriptFile{
			From:     f.To,
			To:       f.From,
			FromSize: f.ToSize,
			ToSize:   f.FromSize,
		}
	}
	return out
}

func (s *server) runResumeSwitch(
	sw accounts.Switch,
	sess domain.Session,
	hasCard bool,
	c domain.Card,
	projectID int64,
	to, oldTerm string,
	rp *resumePlan,
	run *switchRun,
) (string, int, string) {
	defer rp.carry.Discard()

	label := sess.ID
	if hasCard {
		label = c.Key
	}

	now := s.now()
	if hasCard {
		if !sw.Manual {
			winText := switchWindowText(sw.Window)
			win := strings.TrimPrefix(winText, "de ")
			pct := int(math.Round(sw.Pct))
			if s.needsAutoWhereStopped(sess, c) {
				text := fmt.Sprintf("%s (%s → %s, %s em %d%%). %s%s.", autoWherePrefix, sw.From, to, win, pct, autoWhereLast, lastNote(c.WhereStopped))
				if err := s.st.SetWhereStopped(c.ID, text, now); err != nil {
					log.Printf("troca de conta de %s: gravar onde parei: %v", c.Key, err)
				}
			}
			s.recordEvent(sess.ID, domain.EvNote, map[string]any{
				"text": fmt.Sprintf("Conta trocada de %s para %s (limite %s em %d%%).", sw.From, to, winText, pct),
			})
		} else {
			s.recordEvent(sess.ID, domain.EvNote, map[string]any{
				"text": fmt.Sprintf("Conta trocada de %s para %s.", sw.From, to),
			})
		}
	}
	run.applied = true
	s.publish("sessions", "cards")

	oldRemoved := false
	removeOld := func() {
		if oldTerm == "" || oldRemoved {
			return
		}
		oldRemoved = true
		if err := s.deps.Terminals.Remove(oldTerm); err != nil && !errors.Is(err, pty.ErrNotFound) {
			log.Printf("troca de conta de %s: tirar o terminal %s da lista: %v", label, oldTerm, err)
		}
		s.publish("terminals")
	}
	defer removeOld()

	if !s.endOldTerminal(label, oldTerm) {
		rp.carry.Discard()
		if !hasCard {
			return "", http.StatusInternalServerError, "o terminal antigo não encerrou a tempo"
		}
		return s.fallbackAfterResume(sw, sess, hasCard, c, to, "", rp, nil, false, false)
	}

	committed := false
	rehomed := false
	var storeFiles []store.TranscriptFile

	if err := rp.carry.Commit(); err != nil {
		log.Printf("troca de conta de %s: efetivar cópia: %v", label, err)
		return s.fallbackAfterResume(sw, sess, hasCard, c, to, "", rp, nil, false, false)
	}
	committed = true
	storeFiles = carryToStoreFiles(rp.carry.Files)

	if rh, ok := s.rehomeAdapter(); ok {
		if err := rh.RehomeTranscript(sess.ID, storeFiles); err != nil {
			log.Printf("troca de conta de %s: mover medição: %v", label, err)
			return s.fallbackAfterResume(sw, sess, hasCard, c, to, "", rp, storeFiles, committed, false)
		}
		rehomed = true
	}

	if notice := s.shareMemory(projectID, rp.dir, sw.From, to); notice != "" && s.deps.Switches != nil {
		s.deps.Switches.SetNotice(sw.SessionID, notice)
	}

	title := ""
	if rp.old.CustomTitle {
		title = rp.old.Title
	}
	cardKey := ""
	if hasCard {
		cardKey = c.Key
	}
	argv := []string{rp.bin, "--resume", rp.convID, "--", switchPrompt(sw.From, to, hasCard)}
	tm, err := s.startTerminal(pty.StartSpec{
		Argv:    argv,
		Dir:     rp.dir,
		Env:     rp.env,
		Cols:    rp.old.Cols,
		Rows:    rp.old.Rows,
		CardKey: cardKey,
		Agent:   "claude",
		Origin:  termOriginPlatform,
		Title:   title,
	})
	if err != nil {
		log.Printf("troca de conta de %s: abrir terminal com --resume: %v", label, err)
		return s.fallbackAfterResume(sw, sess, hasCard, c, to, "", rp, storeFiles, committed, rehomed)
	}

	newID := tm.Info().ID
	if s.deps.Switches != nil {
		s.deps.Switches.SetStarted(sw.SessionID, oldTerm, newID)
		s.publish("switches")
	}
	removeOld()

	switch s.awaitResume(tm, sess.ID, s.resumeWait) {
	case resumeOK, resumeClosed:
		return newID, http.StatusOK, ""
	case resumeUnconfirmed:
		if s.deps.Switches != nil {
			s.deps.Switches.SetNotice(sw.SessionID, "Não consegui confirmar a retomada; confira o terminal.")
		}
		return newID, http.StatusOK, ""
	default: // resumeExited
		return s.fallbackAfterResume(sw, sess, hasCard, c, to, newID, rp, storeFiles, committed, rehomed)
	}
}

func (s *server) fallbackAfterResume(
	sw accounts.Switch,
	sess domain.Session,
	hasCard bool,
	c domain.Card,
	to, failedTerm string,
	rp *resumePlan,
	storeFiles []store.TranscriptFile,
	committed, rehomed bool,
) (string, int, string) {
	// Desfaz a medição antes de desfazer os arquivos no disco (para não reler backup restaurado).
	if rehomed {
		if rh, ok := s.rehomeAdapter(); ok {
			if err := rh.RehomeTranscript(sess.ID, invertStoreFiles(storeFiles)); err != nil {
				log.Printf("troca de conta de %s: desfazer medição: %v", sess.ID, err)
			}
		}
	}
	if committed {
		if err := rp.carry.Undo(); err != nil {
			log.Printf("troca de conta de %s: desfazer cópia: %v", sess.ID, err)
		}
	}

	removeFailed := func() {
		if failedTerm == "" || s.deps.Terminals == nil {
			return
		}
		if err := s.deps.Terminals.Remove(failedTerm); err != nil && !errors.Is(err, pty.ErrNotFound) {
			log.Printf("troca de conta de %s: remover terminal falho %s: %v", sess.ID, failedTerm, err)
		}
		s.publish("terminals")
	}

	title := ""
	if rp.old.CustomTitle {
		title = rp.old.Title
	}

	if hasCard {
		if fresh, err := s.st.GetCardByID(c.ID); err == nil {
			c = fresh
		}
		if s.needsAutoWhereStopped(sess, c) {
			text := fmt.Sprintf("%s (%s → %s). %s%s.", manualWherePrefix, sw.From, to, autoWhereLast, lastNote(c.WhereStopped))
			if !sw.Manual {
				winText := switchWindowText(sw.Window)
				win := strings.TrimPrefix(winText, "de ")
				pct := int(math.Round(sw.Pct))
				text = fmt.Sprintf("%s (%s → %s, %s em %d%%). %s%s.", autoWherePrefix, sw.From, to, win, pct, autoWhereLast, lastNote(c.WhereStopped))
			}
			if err := s.st.SetWhereStopped(c.ID, text, s.now()); err != nil {
				log.Printf("troca de conta de %s: gravar onde parei na reserva: %v", c.Key, err)
			}
		}
		if err := s.st.DetachSessionCard(sess.ID); err != nil {
			removeFailed()
			s.publish("cards")
			return "", http.StatusInternalServerError, "erro interno: " + err.Error()
		}
		s.publish("sessions", "cards")

		in := continueInput{Agent: "claude", Mode: "background", Force: true, Account: to, Title: title}
		subID, code, msg := s.continueStart(c.Key, in)
		if msg != "" {
			removeFailed()
			return "", code, msg + restartLaunchFailed
		}
		if s.deps.Switches != nil {
			if failedTerm != "" {
				s.deps.Switches.SetStarted(sw.SessionID, failedTerm, subID)
			}
			s.deps.Switches.SetNotice(sw.SessionID, fmt.Sprintf("A retomada não abriu: a conversa nova na conta %s não leva o histórico.", to))
			s.publish("switches")
		}
		removeFailed()
		return subID, http.StatusOK, ""
	}

	// Sem card: reabrir na conta de origem com a conversa original (sem prompt).
	reg, _ := s.loadRegistry()
	envOrig := withAccount(s.terminalEnv(s.sessionPATH(time.Minute)), reg, sw.From)
	tmBack, err := s.startTerminal(pty.StartSpec{
		Argv:   []string{rp.bin, "--resume", rp.convID},
		Dir:    rp.dir,
		Env:    envOrig,
		Cols:   rp.old.Cols,
		Rows:   rp.old.Rows,
		Agent:  "claude",
		Origin: termOriginPlatform,
		Title:  title,
	})
	if err != nil {
		removeFailed()
		return "", http.StatusInternalServerError, "a retomada falhou e não consegui reabrir na conta original: " + err.Error()
	}
	subID := tmBack.Info().ID
	if s.deps.Switches != nil {
		// Terminal voltou para a conta original: não fixar Pinned na conta de destino.
		s.deps.Switches.ClearOverLimit(sw.SessionID)
		if failedTerm != "" {
			s.deps.Switches.SetStarted(sw.SessionID, failedTerm, subID)
		}
		s.deps.Switches.SetNotice(sw.SessionID, fmt.Sprintf("A retomada na conta %s não abriu: o terminal voltou para a conta %s com a conversa original.", to, sw.From))
		s.publish("switches")
	}
	removeFailed()
	return subID, http.StatusOK, ""
}
