package api

import (
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/pty"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

const (
	// autoWherePrefix abre o "Onde parei" que a troca grava sozinha; autoWhereLast
	// separa nele a última nota do card.
	autoWherePrefix = "Troca de conta por limite"
	autoWhereLast   = "Última nota: "
	// switchIdle é quanto tempo sem eventos faz uma sessão contar como parada:
	// a troca dela roda sem esperar o fim do turno.
	switchIdle = 60 * time.Second
	// switchKillWait é quanto a troca espera o terminal antigo encerrar: o
	// SIGKILL vem 3 s depois do SIGTERM e a saída final leva até 2 s.
	switchKillWait     = 6 * time.Second
	msgNoSwitchAccount = "Nenhuma outra conta do Claude disponível para trocar."
	msgSwitchOff       = "A troca automática está desligada (limite 0 em Configuração › Contas); a troca não é mais feita."
)

func (s *server) switchRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/account-options", s.listAccountOptions)
	mux.HandleFunc("GET /api/account-switches", s.listSwitches)
	mux.HandleFunc("POST /api/account-switches", s.requestSwitch)
	mux.HandleFunc("POST /api/account-switches/{session}/cancel", s.cancelSwitch)
	mux.HandleFunc("POST /api/account-switches/{session}/reopen", s.reopenSwitch)
	mux.HandleFunc("POST /api/account-switches/{session}/retry", s.retrySwitch)
	mux.HandleFunc("POST /api/account-switches/{session}/dismiss", s.dismissSwitch)
}

func (s *server) listSwitches(w http.ResponseWriter, r *http.Request) {
	out := []accounts.Switch{}
	if s.deps.Switches != nil {
		out = s.deps.Switches.List()
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) cancelSwitch(w http.ResponseWriter, r *http.Request) {
	if s.deps.Switches == nil {
		writeError(w, http.StatusNotFound, "troca não encontrada")
		return
	}
	id := r.PathValue("session")
	if s.deps.Switches.Cancel(id) {
		s.publish("switches")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	cur, ok := s.deps.Switches.Get(id)
	switch {
	case !ok:
		writeError(w, http.StatusNotFound, "troca não encontrada")
	case cur.State == accounts.SwitchCancelled:
		w.WriteHeader(http.StatusNoContent) // já cancelada: nada a fazer
	default:
		writeError(w, http.StatusConflict, switchBusyMsg(cur.State))
	}
}

// switchBusyMsg explica, pelo estado, por que a troca não aceita a ação pedida
// (cancelar, reabrir, tentar de novo ou dispensar).
func switchBusyMsg(st accounts.SwitchState) string {
	switch st {
	case accounts.SwitchDone, accounts.SwitchFailed:
		return "a troca já terminou"
	case accounts.SwitchRunning:
		return "a troca já começou"
	case accounts.SwitchRefused:
		return "a troca foi recusada: use Tentar de novo"
	case accounts.SwitchCancelled:
		return "a troca foi cancelada"
	default: // pending, held
		return "a troca ainda não começou"
	}
}

// retrySwitch: POST /api/account-switches/{session}/retry tenta de novo uma
// troca recusada. Da plataforma (204), ela volta a pendente e só roda já, em
// segundo plano, se a sessão está sem turno aberto: com o turno aberto (ou sem
// conseguir lê-lo), espera o fim dele, que volta a segurar uma vez, ou a
// varredura; fechar o terminal no meio do turno perderia trabalho. Do
// sistema, é o mesmo recomeço do reopen e devolve {terminal_id}. Se falhar de
// novo antes de qualquer efeito, volta a recusada com o motivo novo.
func (s *server) retrySwitch(w http.ResponseWriter, r *http.Request) {
	if s.deps.Switches == nil {
		writeError(w, http.StatusNotFound, "troca não encontrada")
		return
	}
	id := r.PathValue("session")
	// Platform não muda; lido antes porque, da plataforma, a troca já pode ter
	// terminado (e até saído do livro) depois do Start.
	cur, _ := s.deps.Switches.Get(id)
	if !s.deps.Switches.Retry(id) {
		s.switchRefusedAction(w, id)
		return
	}
	if cur.Platform {
		if isTermSwitchID(id) {
			s.deps.Switches.Start(id)
		} else if open, err := s.st.TurnOpen(id); err == nil && !open {
			s.deps.Switches.Start(id)
		}
		s.publish("switches")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s.publish("switches")
	sw, ok := s.deps.Switches.Claim(id)
	if !ok {
		s.switchRefusedAction(w, id)
		return
	}
	term, code, msg := s.runSwitch(sw, false)
	if msg != "" {
		writeError(w, code, msg)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"terminal_id": term})
}

// dismissSwitch: POST /api/account-switches/{session}/dismiss esconde uma troca
// recusada (vira cancelada: some a faixa e o alerta, sem nova oferta abaixo
// de 100%) e tira do livro uma cancelada ou terminada.
func (s *server) dismissSwitch(w http.ResponseWriter, r *http.Request) {
	if s.deps.Switches == nil {
		writeError(w, http.StatusNotFound, "troca não encontrada")
		return
	}
	id := r.PathValue("session")
	if !s.deps.Switches.Dismiss(id) {
		s.switchRefusedAction(w, id)
		return
	}
	s.publish("switches")
	w.WriteHeader(http.StatusNoContent)
}

// switchRefusedAction responde à ação que o livro recusou: 404 sem troca,
// 409 com o motivo pelo estado atual.
func (s *server) switchRefusedAction(w http.ResponseWriter, id string) {
	cur, ok := s.deps.Switches.Get(id)
	if !ok {
		writeError(w, http.StatusNotFound, "troca não encontrada")
		return
	}
	writeError(w, http.StatusConflict, switchBusyMsg(cur.State))
}

// offerSwitch cria a troca de conta pendente da sessão quando a leitura do
// Claude passa do limite configurado e a conta veio da lista da empresa.
func (s *server) offerSwitch(sess domain.Session, accountKey string, rd domain.PlanReading) {
	if s.deps.Switches == nil || rd.Agent != "claude" || sess.CardID == nil || sess.ProjectID == nil {
		return
	}
	set, err := s.st.GetSettings()
	if err != nil || set.AccountSwitchPct <= 0 {
		return
	}
	now := s.now()
	window, pct := "", -1.0
	var resetsAt *time.Time
	for _, c := range []struct {
		name string
		w    *domain.PlanWindow
	}{{domain.PlanFiveHour, rd.FiveHour}, {domain.PlanSevenDay, rd.SevenDay}} {
		if c.w == nil || (c.w.ResetsAt != nil && !c.w.ResetsAt.After(now)) {
			continue
		}
		if c.w.UsedPct > pct {
			window, pct, resetsAt = c.name, c.w.UsedPct, nil
			if c.w.ResetsAt != nil {
				r := *c.w.ResetsAt
				resetsAt = &r
			}
		}
	}
	if window == "" || pct < float64(set.AccountSwitchPct) {
		return
	}
	card, err := s.st.GetCardByID(*sess.CardID)
	if err != nil {
		return
	}
	ps, err := s.st.ListProjects()
	if err != nil {
		return
	}
	refs := s.projectAccountRefs(ps)
	byID := make(map[int64]accounts.ProjectRef, len(refs))
	for _, r := range refs {
		byID[r.ID] = r
	}
	reg, _ := s.loadRegistry()
	_, fromCompany := reg.EffectiveFrom(*sess.ProjectID, byID)
	list := accounts.CompanyAccountsOf(*sess.ProjectID, byID)
	if !fromCompany || len(list) < 2 {
		return
	}
	from := ""
	for _, name := range list {
		if acc, ok := reg.Find(name); ok && s.normalizeAccountKeyWith(reg, acc.ConfigDir) == accountKey {
			from = name
			break
		}
	}
	if from == "" {
		return
	}
	to, ok := accounts.Next(list, from, s.companyUsage(list), s.loginFunc(reg), set.AccountSwitchPct, now)
	if !ok {
		return
	}
	platform := false
	termID := ""
	if s.deps.Terminals != nil && sess.PID > 0 {
		for _, t := range s.deps.Terminals.List() {
			if t.PID == sess.PID && t.EndedAt == nil {
				platform = true
				termID = t.ID
				break
			}
		}
	}
	if s.deps.Switches.Offer(accounts.Switch{SessionID: sess.ID, CardKey: card.Key, From: from, To: to,
		Window: window, WindowResetsAt: resetsAt, Pct: pct, Platform: platform, TerminalID: termID}) {
		s.publish("switches")
	}
}

// switchAlerts são os avisos das trocas aguardando o fim do turno ou a ação do
// usuário, e das recusadas (com o motivo).
func (s *server) switchAlerts() []Alert {
	if s.deps.Switches == nil {
		return nil
	}
	var out []Alert
	for _, sw := range s.deps.Switches.List() {
		if sw.State == accounts.SwitchRefused {
			text := fmt.Sprintf("Troca de conta de %s recusada: %s", sw.CardKey, sw.Error)
			if sw.Manual {
				if sw.IsProviderChange() {
					text = fmt.Sprintf("Troca de agente recusada: %s", sw.Error)
				} else {
					text = fmt.Sprintf("Troca de conta recusada: %s", sw.Error)
				}
			}
			out = append(out, Alert{Kind: "account_switch", CardKey: sw.CardKey, Agent: sw.EffectiveFromAgent(), Account: sw.From, Text: text})
			continue
		}
		if sw.State != accounts.SwitchPending && sw.State != accounts.SwitchHeld {
			continue
		}
		if sw.Manual {
			target := sw.CardKey
			if target == "" {
				target = "terminal sem card"
			}
			dest := sw.To
			if sw.IsProviderChange() {
				dest = providerTargetLabel(sw.EffectiveToAgent(), sw.To)
			}
			text := fmt.Sprintf("Troca de conta de %s para %s ao fim do turno.", target, dest)
			if sw.IsProviderChange() {
				text = fmt.Sprintf("Troca de agente de %s para %s ao fim do turno.", target, dest)
			}
			out = append(out, Alert{Kind: "account_switch", CardKey: sw.CardKey, Agent: sw.EffectiveFromAgent(), Account: sw.From, Text: text})
			continue
		}
		head := fmt.Sprintf("Conta %s em %.0f%% do limite %s: ", sw.From, sw.Pct, switchWindowText(sw.Window))
		text := head + fmt.Sprintf("reabra %s na plataforma para seguir na conta %s.", sw.CardKey, sw.To)
		if sw.Platform {
			text = head + fmt.Sprintf("%s reabre na conta %s ao fim do turno.", sw.CardKey, sw.To)
		}
		out = append(out, Alert{Kind: "account_switch", CardKey: sw.CardKey, Agent: "claude", Account: sw.From, Text: text})
	}
	return out
}

// switchOffAlerts são os avisos de conta esgotada com a troca desligada
// (limite 0): uma conta de empresa com mais de uma conta em 100% numa janela
// não vencida. Um por conta (a mesma conta pode estar em várias empresas);
// some quando a leitura cai abaixo de 100% ou o reset passa. Com as duas
// janelas em 100%, vale a semanal, que demora mais a reiniciar.
func (s *server) switchOffAlerts(now time.Time) []Alert {
	set, err := s.st.GetSettings()
	if err != nil || set.AccountSwitchPct != 0 {
		return nil
	}
	cs, err := s.st.ListCompanies()
	if err != nil {
		return nil
	}
	var out []Alert
	seen := map[string]bool{}
	for _, c := range cs {
		if len(c.ClaudeAccounts) < 2 {
			continue
		}
		usage := s.companyUsage(c.ClaudeAccounts)
		for _, name := range c.ClaudeAccounts {
			if seen[name] {
				continue
			}
			for _, window := range []string{domain.PlanSevenDay, domain.PlanFiveHour} {
				w, ok := usage[name][window]
				if !ok || w.UsedPct < 100 || usage[name].WindowReset(window, now) {
					continue
				}
				seen[name] = true
				out = append(out, Alert{Kind: "account_switch_off", Agent: "claude", Account: name, ResetsAt: w.ResetsAt,
					Text: fmt.Sprintf("Conta do Claude %q esgotada (limite %s). A troca automática está desligada — ligue em Configuração › Contas.",
						name, switchWindowText(window))})
				break
			}
		}
	}
	return out
}

// switchWindowText é a janela da troca como a faixa e o pedido de handoff
// dizem: "de 5h" ou "semanal".
func switchWindowText(window string) string {
	if window == domain.PlanSevenDay {
		return "semanal"
	}
	return "de 5h"
}

// reopenSwitch: POST /api/account-switches/{session}/reopen faz a troca de uma
// sessão num terminal do sistema (Platform=false) pendente, segurada ou
// cancelada: o mesmo recomeço da troca da plataforma, sem fechar terminal
// nenhum (a janela do sistema segue viva, sem card). Devolve {terminal_id}.
func (s *server) reopenSwitch(w http.ResponseWriter, r *http.Request) {
	if s.deps.Switches == nil {
		writeError(w, http.StatusNotFound, "troca não encontrada")
		return
	}
	id := r.PathValue("session")
	cur, ok := s.deps.Switches.Get(id)
	if !ok {
		writeError(w, http.StatusNotFound, "troca não encontrada")
		return
	}
	if cur.Platform {
		writeError(w, http.StatusConflict, "esta sessão está num terminal da plataforma: a troca acontece ao fim do turno")
		return
	}
	sw, ok := s.deps.Switches.Claim(id)
	if !ok {
		writeError(w, http.StatusConflict, switchBusyMsg(cur.State))
		return
	}
	term, code, msg := s.runSwitch(sw, false)
	if msg != "" {
		writeError(w, code, msg)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"terminal_id": term})
}

// executeSwitch é o executor do livro de trocas (SetExecutor em New): roda a
// troca de uma sessão num terminal da plataforma, fechando esse terminal.
func (s *server) executeSwitch(sw accounts.Switch) {
	s.runSwitch(sw, true)
}

// switchRun é o que performSwitch conta a runSwitch sobre uma falha.
type switchRun struct {
	applied bool // o card já foi desligado: a falha deixa efeito
	moot    bool // a conta de origem voltou abaixo do limite ou a troca foi desligada: não há o que trocar
}

// runSwitch faz a troca já marcada running e a encerra no livro: done com o
// terminal novo; failed com a mensagem se a falha veio depois de desligar o
// card (o card fica pausado, para Continuar); refused com o motivo se falhou
// antes de qualquer efeito (a sessão segue como estava; a faixa oferece Tentar
// de novo e Dispensar); fora do livro, sem aviso, se a origem voltou abaixo do
// limite ou a troca foi desligada. Um pânico vira falha: nunca derruba o
// daemon nem deixa a troca presa em running.
func (s *server) runSwitch(sw accounts.Switch, closeOld bool) (term string, code int, msg string) {
	s.publish("switches")
	var run switchRun
	defer func() {
		panicked := false
		if r := recover(); r != nil {
			log.Printf("troca de conta da sessão %s: pânico: %v", sw.SessionID, r)
			term, code, msg = "", http.StatusInternalServerError, fmt.Sprintf("erro interno na troca de conta: %v", r)
			panicked = true
		}
		if s.deps.Switches != nil {
			switch {
			case msg != "" && !run.applied && !panicked && run.moot:
				log.Printf("troca de conta da sessão %s descartada: %s", sw.SessionID, msg)
				s.deps.Switches.Drop(sw.SessionID)
			case msg != "" && !run.applied && !panicked:
				log.Printf("troca de conta da sessão %s recusada: %s", sw.SessionID, msg)
				s.deps.Switches.Refuse(sw.SessionID, msg)
			default:
				s.deps.Switches.Finish(sw.SessionID, term, msg)
			}
		}
		s.publish("switches")
	}()
	return s.performSwitch(sw, closeOld, &run)
}

// performSwitch recalcula a conta de destino, confere que o Continuar abriria
// e só então mexe: grava a nota e (se falta) o "Onde parei" no card, desliga o
// card da sessão antiga, encerra o terminal da plataforma dela (closeOld; ele
// segue na lista, encerrado, até o novo existir) e reabre o card pelo
// Continuar em segundo plano. O contas.map já aponta o
// projeto para a conta ativa, que o terminal novo recebe. run.applied vira
// true depois de desligar o card: daí em diante a falha deixa efeito;
// run.moot marca a origem de volta abaixo do limite ou a troca desligada
// (conferida antes de qualquer efeito).
func (s *server) performSwitch(sw accounts.Switch, closeOld bool, run *switchRun) (string, int, string) {
	var (
		sess      domain.Session
		sessPtr   *domain.Session
		err       error
		c         domain.Card
		hasCard   bool
		projectID int64
		to        string
		oldTerm   string
		oldInfo   pty.Info
	)

	if !isTermSwitchID(sw.SessionID) {
		got, err := s.st.GetSession(sw.SessionID)
		if err != nil {
			return "", http.StatusNotFound, "sessão não encontrada"
		}
		sess = got
		sessPtr = &sess
	}

	if closeOld && s.deps.Terminals != nil {
		if sw.TerminalID != "" {
			if tm, ok := s.deps.Terminals.Get(sw.TerminalID); ok && tm.Info().EndedAt == nil {
				oldInfo = tm.Info()
				oldTerm = oldInfo.ID
			}
		}
		if oldTerm == "" && sessPtr != nil && sess.PID > 0 {
			for _, t := range s.deps.Terminals.List() {
				if t.PID == sess.PID && t.EndedAt == nil {
					oldInfo = t
					oldTerm = t.ID
					break
				}
			}
		}
	}

	if sw.Manual && sw.IsProviderChange() {
		return s.performProviderSwitch(sw, sessPtr, oldTerm, oldInfo, run)
	}
	if sessPtr == nil {
		return "", http.StatusNotFound, "sessão não encontrada"
	}

	if sw.Manual {
		if sess.CardID != nil {
			if card, err := s.st.GetCardByID(*sess.CardID); err == nil {
				c = card
				hasCard = true
			}
		}
		if sess.ProjectID != nil {
			projectID = *sess.ProjectID
		} else {
			dir := oldInfo.Dir
			if dir == "" {
				dir = sess.Cwd
			}
			if dir != "" {
				if p, err := s.st.ProjectForPath(dir); err == nil && p != nil {
					projectID = p.ID
				}
			}
		}
		to = sw.To
		reg, _ := s.loadRegistry()
		ps, err := s.st.ListProjects()
		if err != nil {
			return "", http.StatusInternalServerError, "erro interno: " + err.Error()
		}
		byID := map[int64]accounts.ProjectRef{}
		for _, r := range s.projectAccountRefs(ps) {
			byID[r.ID] = r
		}
		if projectID == 0 || !slices.Contains(accounts.CompanyAccountsOf(projectID, byID), to) {
			return "", http.StatusConflict, fmt.Sprintf("a conta %s não está na lista do espaço do projeto", to)
		}
		if !s.loginFunc(reg)(to) {
			return "", http.StatusConflict, fmt.Sprintf("a conta %s está sem login", to)
		}
		if oldTerm == "" {
			return "", http.StatusConflict, "o terminal já foi encerrado"
		}
	} else {
		// Desligada depois da oferta (o fim de turno ou a varredura a iniciaram
		// antes da limpeza): não há o que trocar.
		if set, err := s.st.GetSettings(); err == nil && set.AccountSwitchPct == 0 {
			run.moot = true
			return "", http.StatusConflict, msgSwitchOff
		}
		if sess.CardID == nil || sess.ProjectID == nil {
			return "", http.StatusConflict, "a sessão não tem mais card"
		}
		c, err = s.st.GetCardByID(*sess.CardID)
		if err != nil {
			return "", http.StatusNotFound, msgCardNotFound
		}
		hasCard = true
		projectID = *sess.ProjectID
		// Sessão que já terminou deixou o card pausado; se outra sessão já o
		// pegou, reabrir duplicaria o agente.
		if !sess.Live() {
			if live, err := s.st.HasLiveSession(c.ID); err == nil && live {
				return "", http.StatusConflict, c.Key + " já está aberto em outra sessão."
			}
		}
		s.recheckRotation()
		s.RefreshAccountMap()
		var msg string
		var moot bool
		to, msg, moot = s.switchTarget(projectID, sw.From)
		if msg != "" {
			run.moot = moot
			return "", http.StatusConflict, msg
		}
	}

	if s.deps.Switches != nil {
		s.deps.Switches.SetTarget(sw.SessionID, to, oldTerm)
		// A grade precisa do terminal antigo antes de ele sair da lista: é a
		// vaga que o novo vai ocupar.
		s.publish("switches")
	}

	shared := s.sharedConversation(sess)
	if sw.Manual && shared {
		return "", http.StatusConflict, "esta conversa está aberta em outra janela"
	}

	var rp *resumePlan
	if oldTerm != "" && !shared {
		rp, err = s.planResume(sess, oldInfo, sw.From, to)
		if err != nil {
			if !sw.Manual && errors.Is(err, accounts.ErrNoConversation) {
				rp = nil
			} else {
				return "", http.StatusConflict, err.Error()
			}
		}
	}

	if rp != nil {
		return s.runResumeSwitch(sw, sess, hasCard, c, projectID, to, oldTerm, rp, run)
	}

	in := continueInput{Agent: "claude", Mode: "background", Force: true, Account: to}
	// O terminal antigo ainda ocupa uma vaga que fechá-lo libera.
	if code, msg := s.continueCheck(c.Key, in); msg != "" &&
		!(oldTerm != "" && code == http.StatusConflict && msg == pty.ErrTooMany.Error()) {
		return "", code, msg
	}
	winText := switchWindowText(sw.Window)
	win := strings.TrimPrefix(winText, "de ") // "5h" | "semanal"
	pct := int(math.Round(sw.Pct))
	now := s.now()
	if s.needsAutoWhereStopped(sess, c) {
		text := fmt.Sprintf("%s (%s → %s, %s em %d%%). %s%s.", autoWherePrefix, sw.From, to, win, pct, autoWhereLast, lastNote(c.WhereStopped))
		if err := s.st.SetWhereStopped(c.ID, text, now); err != nil {
			log.Printf("troca de conta de %s: gravar onde parei: %v", c.Key, err)
		}
	}
	// A nota vai antes de desligar: o evento acha o card pela sessão.
	s.recordEvent(sess.ID, domain.EvNote, map[string]any{
		"text": fmt.Sprintf("Conta trocada de %s para %s (limite %s em %d%%).", sw.From, to, winText, pct)})
	if err := s.st.DetachSessionCard(sess.ID); err != nil {
		s.publish("cards")
		return "", http.StatusInternalServerError, "erro interno: " + err.Error()
	}
	run.applied = true
	s.publish("sessions", "cards")
	if oldTerm != "" {
		// O antigo encerra mas segue na lista até o novo existir: a grade
		// nunca perde a vaga da sessão. Sai da lista no fim, com sucesso,
		// falha ou pânico do Continuar.
		defer func() {
			if err := s.deps.Terminals.Remove(oldTerm); err != nil && !errors.Is(err, pty.ErrNotFound) {
				log.Printf("troca de conta de %s: tirar o terminal %s da lista: %v", c.Key, oldTerm, err)
			}
			s.publish("terminals")
		}()
		s.endOldTerminal(c.Key, oldTerm)
	}
	term, code, msg := s.continueStart(c.Key, in)
	if msg != "" {
		return "", code, msg + restartLaunchFailed
	}
	return term, code, ""
}

// endOldTerminal encerra o terminal antigo da troca sem tirá-lo da lista e
// espera o fim (até switchKillWait): só encerrado ele deixa de contar no
// limite de terminais, e o novo precisa da vaga. Devolve true se o processo
// encerrou a tempo. Se não encerrar a tempo, sai da lista já.
func (s *server) endOldTerminal(cardKey, id string) bool {
	tm, ok := s.deps.Terminals.Get(id)
	if !ok {
		return false
	}
	if err := s.deps.Terminals.Kill(id); err != nil {
		log.Printf("troca de conta de %s: encerrar o terminal %s: %v", cardKey, id, err)
		return false
	}
	select {
	case <-tm.Done():
		return true
	case <-time.After(switchKillWait):
		log.Printf("troca de conta de %s: o terminal %s não encerrou em %s; tirando da lista", cardKey, id, switchKillWait)
		_ = s.deps.Terminals.Remove(id)
		return false
	}
}

// lastNote é a última nota do card para o "Onde parei" automático, sem ponto
// final. Se o atual já é automático de outra troca, vale a nota que ele trazia
// (sem aninhar); sem nota, "nenhuma".
func lastNote(where string) string {
	last := strings.TrimSpace(where)
	if strings.HasPrefix(last, autoWherePrefix) || strings.HasPrefix(last, manualWherePrefix) || strings.HasPrefix(last, providerWherePrefix) {
		_, after, ok := strings.Cut(last, autoWhereLast)
		if !ok {
			after = ""
		}
		last = strings.TrimSpace(after)
	}
	last = strings.TrimRight(last, ".")
	if last == "" {
		return "nenhuma"
	}
	return last
}

// needsAutoWhereStopped diz se a troca grava o "Onde parei" automático: o card
// não tem um, ou a sessão editou arquivos depois dele.
func (s *server) needsAutoWhereStopped(sess domain.Session, c domain.Card) bool {
	if strings.TrimSpace(c.WhereStopped) == "" || c.WhereStoppedAt == nil {
		return true
	}
	edited, err := s.st.SessionEditedAfter(sess.ID, c.ID, c.WhereStoppedAt)
	if err != nil {
		log.Printf("troca de conta de %s: edição depois do onde parei: %v", c.Key, err)
		return false
	}
	return edited
}

// switchTarget é a conta para onde a sessão do projeto sai de from, calculada
// agora (a reserva pode ter chegado ao limite desde a oferta). Também confere
// que o contas.map entrega essa conta: se from voltou a ser a ativa (a janela
// dela venceu), o terminal novo abriria nela e a troca não faz mais sentido.
// msg != "" explica por que não há destino; moot diz que é por from ter
// voltado abaixo do limite (não há o que trocar).
func (s *server) switchTarget(projectID int64, from string) (to, msg string, moot bool) {
	set, err := s.st.GetSettings()
	if err != nil {
		return "", "erro interno: " + err.Error(), false
	}
	ps, err := s.st.ListProjects()
	if err != nil {
		return "", "erro interno: " + err.Error(), false
	}
	byID := map[int64]accounts.ProjectRef{}
	for _, r := range s.projectAccountRefs(ps) {
		byID[r.ID] = r
	}
	list := accounts.CompanyAccountsOf(projectID, byID)
	reg, _ := s.loadRegistry()
	usage, loggedIn, now := s.companyUsage(list), s.loginFunc(reg), s.now()
	if accounts.Active(list, usage, loggedIn, set.AccountSwitchPct, now) == from &&
		loggedIn(from) && accounts.Available(usage[from], set.AccountSwitchPct, now) {
		return "", fmt.Sprintf("A conta %s voltou a ficar abaixo do limite; a troca não é mais necessária.", from), true
	}
	to, ok := accounts.Next(list, from, usage, loggedIn, set.AccountSwitchPct, now)
	if !ok {
		return "", msgNoSwitchAccount, false
	}
	return to, "", false
}

// sweepSwitches dispara, sem segurar o turno, as trocas da plataforma
// pendentes ou seguradas cuja sessão está parada (sem eventos há switchIdle)
// e: sem turno aberto (o fim de turno nunca chegaria); ou com o turno aberto,
// mas a conta de origem em 100% agora (o agente parou por limite e o Stop não
// vem) ou a troca forçada. Troca de terminal do sistema espera o usuário reabrir.
// Também limpa as trocas ainda não iniciadas ou recusadas de sessões
// encerradas (o fim pela reconciliação, processo morto sem gancho, não passa
// pelo livro), as que ainda não rodaram e cuja conta de origem saiu do
// cadastro ou da lista de contas da empresa da sessão (nunca teriam leitura:
// ver switchOriginGone) e as recusadas e canceladas que não têm mais o que
// fazer (valiam só pela janela): ver switchSettled. Com a troca desligada
// (limite 0), tira do livro tudo o que ainda não rodou e não inicia nada.
func (s *server) sweepSwitches(now time.Time) {
	if s.deps.Switches == nil {
		return
	}
	set, setErr := s.st.GetSettings()
	off := setErr == nil && set.AccountSwitchPct == 0
	dropped := false
	// Cadastro, projetos e empresas, lidos uma vez e só se alguma troca
	// precisar; com erro de leitura a regra da origem fica de fora desta
	// varredura. As empresas são lidas uma vez só e passadas adiante: uma
	// segunda leitura que falhasse daria listas vazias e tiraria do livro
	// todas as trocas em espera.
	var (
		originsRead, originsOK bool
		reg                    accounts.Registry
		byID                   map[int64]accounts.ProjectRef
		allProjects            []domain.Project
		allCompanies           []domain.Company
	)
	origins := func() bool {
		if !originsRead {
			originsRead = true
			var err error
			reg, err = s.loadRegistry()
			ps, perr := s.st.ListProjects()
			cs, cerr := s.st.ListCompanies()
			if err == nil && perr == nil && cerr == nil {
				allProjects, allCompanies = ps, cs
				byID = map[int64]accounts.ProjectRef{}
				for _, r := range s.projectAccountRefsWith(ps, cs) {
					byID[r.ID] = r
				}
				originsOK = true
			}
		}
		return originsOK
	}
	for _, sw := range s.deps.Switches.List() {
		if sw.State == accounts.SwitchDone && sw.Pinned {
			alive := false
			if sw.IsProviderChange() {
				// Troca de provider encerra a sessão antiga e abre um terminal novo:
				// a trava Pinned vale enquanto o terminal novo estiver vivo.
				if sw.TerminalID != "" && s.deps.Terminals != nil {
					if tm, ok := s.deps.Terminals.Get(sw.TerminalID); ok && tm.Info().EndedAt == nil {
						alive = true
					}
				}
			} else {
				sess, err := s.st.GetSession(sw.SessionID)
				alive = err == nil && sess.EndedAt == nil
			}
			if !alive {
				if s.deps.Switches.DropBelowLimit(sw.SessionID) {
					dropped = true
				}
				continue
			}
			lim := set.AccountSwitchPct
			if lim == 0 {
				lim = 100
			}
			if setErr == nil && s.switchSettledAccount(sw.To, sw.Window, sw.WindowResetsAt, lim, now) && s.deps.Switches.DropBelowLimit(sw.SessionID) {
				dropped = true
			}
			continue
		}
		if off && !sw.Manual {
			// Troca automática desligada: nada automático do que ainda não rodou executa.
			if s.deps.Switches.DropWaiting(sw.SessionID) {
				dropped = true
			}
			continue
		}
		switch sw.State {
		case accounts.SwitchPending, accounts.SwitchHeld, accounts.SwitchRefused, accounts.SwitchCancelled:
		default:
			continue
		}
		var (
			sess    domain.Session
			err     error
			project *int64
		)
		if isTermSwitchID(sw.SessionID) {
			alive := false
			var tInfo pty.Info
			if sw.TerminalID != "" && s.deps.Terminals != nil {
				if tm, ok := s.deps.Terminals.Get(sw.TerminalID); ok && tm.Info().EndedAt == nil {
					alive = true
					tInfo = tm.Info()
				}
			}
			if !alive {
				s.deps.Switches.SessionEnded(sw.SessionID)
				dropped = true
				continue
			}
			if pid := s.terminalProjectID(tInfo, nil); pid > 0 {
				project = &pid
			}
		} else {
			sess, err = s.st.GetSession(sw.SessionID)
			if errors.Is(err, store.ErrNotFound) || (err == nil && sess.EndedAt != nil) {
				s.deps.Switches.SessionEnded(sw.SessionID)
				dropped = true
				continue
			}
			if err == nil {
				project = sess.ProjectID
				if project == nil && sess.Cwd != "" {
					if p, perr := s.st.ProjectForPath(sess.Cwd); perr == nil && p != nil {
						id := p.ID
						project = &id
					}
				}
			}
		}
		if origins() {
			if sw.Manual && sw.IsProviderChange() {
				toAgent := sw.EffectiveToAgent()
				projID := int64(0)
				if project != nil {
					projID = *project
				}
				dropReason := ""
				if comp := companyOfProject(projID, allProjects, allCompanies); comp != nil && !comp.AllowsProvider(toAgent) {
					dropReason = "não está mais liberado no espaço"
				} else if s.deps.Agents != nil {
					if ad, ok := s.deps.Agents.Get(toAgent); !ok || ad.Binary() == "" {
						dropReason = "não está mais instalado"
					}
				}
				if dropReason == "" && toAgent == "claude" && sw.To != "" && reg.Managed() {
					if !slices.Contains(claudeTargetsForProject(projID, reg, byID), sw.To) {
						dropReason = fmt.Sprintf("a conta %q não está mais liberada para o projeto", sw.To)
					}
				}
				if dropReason != "" && s.deps.Switches.DropWaiting(sw.SessionID) {
					log.Printf("troca de agente da sessão %s descartada: %s %s", sw.SessionID, toAgent, dropReason)
					dropped = true
					continue
				}
			} else {
				checkAcc := sw.From
				if sw.Manual {
					checkAcc = sw.To
				}
				if why := switchOriginGone(checkAcc, project, reg, byID); why != "" && s.deps.Switches.DropWaiting(sw.SessionID) {
					log.Printf("troca de conta da sessão %s descartada: a conta %q %s", sw.SessionID, checkAcc, why)
					dropped = true
					continue
				}
			}
		}
		if sw.State == accounts.SwitchRefused || sw.State == accounts.SwitchCancelled {
			// Manual recusada fica até Tentar de novo ou Dispensar.
			if !sw.Manual && setErr == nil && s.switchSettled(sw, set.AccountSwitchPct, now) && s.deps.Switches.DropBelowLimit(sw.SessionID) {
				dropped = true
			}
			continue
		}
		if isTermSwitchID(sw.SessionID) {
			continue
		}
		if err != nil || !sess.Live() || !sw.Platform {
			continue
		}
		if now.Sub(sess.LastEventAt) < switchIdle {
			continue
		}
		open, err := s.st.TurnOpen(sess.ID)
		if err != nil {
			continue
		}
		if open && (sw.IsProviderChange() || (!sw.Forced && s.accountPct(sw.From, now) < 100)) {
			continue // o turno segue: a troca espera o fim dele
		}
		s.deps.Switches.Start(sw.SessionID)
	}
	if dropped {
		s.publish("switches")
	}
}

// switchOriginGone diz por que a conta de origem from não serve mais à troca
// ("" = serve): saiu do cadastro (a conta padrão sempre está nele) ou da lista
// de contas da empresa do projeto da sessão. Olha só a lista da empresa, sem a
// ligação própria do projeto no cadastro: projeto com ligação própria não
// recebe oferta (offerSwitch exige a conta vinda da empresa). Sem projeto
// conhecido (sessão sem projeto ou não lida), só o cadastro conta.
func switchOriginGone(from string, project *int64, reg accounts.Registry, byID map[int64]accounts.ProjectRef) string {
	if _, ok := reg.Find(from); !ok {
		return "saiu do cadastro"
	}
	if project != nil && !slices.Contains(accounts.CompanyAccountsOf(*project, byID), from) {
		return "saiu da lista de contas do espaço"
	}
	return ""
}

// switchSettled diz se a troca recusada ou cancelada não tem mais o que fazer
// (com a troca ligada): a conta de origem tem leitura e ela está abaixo do
// limite; ou a janela da troca já reiniciou. A janela reiniciou quando a
// última leitura dela venceu ou, com o resets_at guardado na oferta, quando
// ele passou ou a leitura atual da janela traz um resets_at posterior (janela
// nova, mesmo que já acima do limite). Só a janela da troca conta: a semanal
// sempre reinicia depois da de 5h. Sem leitura da origem não é "abaixo do
// limite": a troca fica até chegar leitura ou o reset.
func (s *server) switchSettled(sw accounts.Switch, threshold int, now time.Time) bool {
	return s.switchSettledAccount(sw.From, sw.Window, sw.WindowResetsAt, threshold, now)
}

func (s *server) switchSettledAccount(account, window string, resetsAt *time.Time, threshold int, now time.Time) bool {
	u, ok := s.accountUsage(account, now)
	if (ok && u.UsedPct(now) < float64(threshold)) || (window != "" && u.WindowReset(window, now)) {
		return true
	}
	if resetsAt != nil {
		if !now.Before(*resetsAt) {
			return true
		}
		if w, ok := u[window]; ok && w.ResetsAt != nil && w.ResetsAt.After(*resetsAt) {
			return true
		}
	}
	return false
}
