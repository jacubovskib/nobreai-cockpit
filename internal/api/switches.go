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
	// autoWherePrefix abre o "Onde parei" que a troca grava sozinha; autoWhereLast
	// separa nele a última nota do card.
	autoWherePrefix = "Troca de conta por limite"
	autoWhereLast   = "Última nota: "
	// switchIdle é quanto tempo sem eventos faz uma sessão contar como parada:
	// a troca dela roda sem esperar o fim do turno.
	switchIdle         = 60 * time.Second
	msgNoSwitchAccount = "Nenhuma outra conta do Claude disponível para trocar."
)

func (s *server) switchRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/account-switches", s.listSwitches)
	mux.HandleFunc("POST /api/account-switches/{session}/cancel", s.cancelSwitch)
	mux.HandleFunc("POST /api/account-switches/{session}/reopen", s.reopenSwitch)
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

// switchBusyMsg explica por que uma troca não aceita mais cancelar nem reabrir.
func switchBusyMsg(st accounts.SwitchState) string {
	if st == accounts.SwitchDone || st == accounts.SwitchFailed {
		return "a troca já terminou"
	}
	return "a troca já começou"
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
	for _, c := range []struct {
		name string
		w    *domain.PlanWindow
	}{{domain.PlanFiveHour, rd.FiveHour}, {domain.PlanSevenDay, rd.SevenDay}} {
		if c.w == nil || (c.w.ResetsAt != nil && !c.w.ResetsAt.After(now)) {
			continue
		}
		if c.w.UsedPct > pct {
			window, pct = c.name, c.w.UsedPct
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
	if s.deps.Terminals != nil && sess.PID > 0 {
		for _, t := range s.deps.Terminals.List() {
			if t.PID == sess.PID && t.EndedAt == nil {
				platform = true
				break
			}
		}
	}
	if s.deps.Switches.Offer(accounts.Switch{SessionID: sess.ID, CardKey: card.Key, From: from, To: to,
		Window: window, Pct: pct, Platform: platform}) {
		s.publish("switches")
	}
}

// switchAlerts são os avisos das trocas aguardando o fim do turno ou a ação do usuário.
func (s *server) switchAlerts() []Alert {
	if s.deps.Switches == nil {
		return nil
	}
	var out []Alert
	for _, sw := range s.deps.Switches.List() {
		if sw.State != accounts.SwitchPending && sw.State != accounts.SwitchHeld {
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

// runSwitch faz a troca já marcada running e a encerra no livro: done com o
// terminal novo; failed com a mensagem se a falha veio depois de desligar o
// card (o card fica pausado, para Continuar); fora do livro se falhou antes
// de qualquer efeito (a sessão segue como estava e pode receber outra troca).
// Um pânico vira falha: nunca derruba o daemon nem deixa a troca presa em running.
func (s *server) runSwitch(sw accounts.Switch, closeOld bool) (term string, code int, msg string) {
	s.publish("switches")
	applied := false
	defer func() {
		panicked := false
		if r := recover(); r != nil {
			log.Printf("troca de conta da sessão %s: pânico: %v", sw.SessionID, r)
			term, code, msg = "", http.StatusInternalServerError, fmt.Sprintf("erro interno na troca de conta: %v", r)
			panicked = true
		}
		if s.deps.Switches != nil {
			if msg != "" && !applied && !panicked {
				log.Printf("troca de conta da sessão %s não feita: %s", sw.SessionID, msg)
				s.deps.Switches.Drop(sw.SessionID)
			} else {
				s.deps.Switches.Finish(sw.SessionID, term, msg)
			}
		}
		s.publish("switches")
	}()
	return s.performSwitch(sw, closeOld, &applied)
}

// performSwitch recalcula a conta de destino, confere que o Continuar abriria
// e só então mexe: grava a nota e (se falta) o "Onde parei" no card, desliga o
// card da sessão antiga, fecha o terminal da plataforma dela (closeOld) e
// reabre o card pelo Continuar em segundo plano. O contas.map já aponta o
// projeto para a conta ativa, que o terminal novo recebe. *applied vira true
// depois de desligar o card: daí em diante a falha deixa efeito.
func (s *server) performSwitch(sw accounts.Switch, closeOld bool, applied *bool) (string, int, string) {
	sess, err := s.st.GetSession(sw.SessionID)
	if err != nil {
		return "", http.StatusNotFound, "sessão não encontrada"
	}
	if sess.CardID == nil || sess.ProjectID == nil {
		return "", http.StatusConflict, "a sessão não tem mais card"
	}
	c, err := s.st.GetCardByID(*sess.CardID)
	if err != nil {
		return "", http.StatusNotFound, msgCardNotFound
	}
	// Sessão que já terminou deixou o card pausado; se outra sessão já o
	// pegou, reabrir duplicaria o agente.
	if !sess.Live() {
		if live, err := s.st.HasLiveSession(c.ID); err == nil && live {
			return "", http.StatusConflict, c.Key + " já está aberto em outra sessão."
		}
	}
	s.recheckRotation()
	s.RefreshAccountMap()
	to, msg := s.switchTarget(*sess.ProjectID, sw.From)
	if msg != "" {
		return "", http.StatusConflict, msg
	}
	oldTerm := ""
	if closeOld && s.deps.Terminals != nil && sess.PID > 0 {
		for _, t := range s.deps.Terminals.List() {
			if t.PID == sess.PID && t.EndedAt == nil {
				oldTerm = t.ID
				break
			}
		}
	}
	if s.deps.Switches != nil {
		s.deps.Switches.SetTarget(sw.SessionID, to, oldTerm)
		// A grade precisa do terminal antigo antes de ele sair da lista: é a
		// vaga que o novo vai ocupar.
		s.publish("switches")
	}
	in := continueInput{Agent: "claude", Mode: "background", Force: true}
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
	*applied = true
	s.publish("sessions", "cards")
	if oldTerm != "" {
		if err := s.deps.Terminals.Remove(oldTerm); err != nil && !errors.Is(err, pty.ErrNotFound) {
			log.Printf("troca de conta de %s: fechar o terminal %s: %v", c.Key, oldTerm, err)
		}
		s.publish("terminals")
	}
	term, code, msg := s.continueStart(c.Key, in)
	if msg != "" {
		return "", code, msg + restartLaunchFailed
	}
	return term, code, ""
}

// lastNote é a última nota do card para o "Onde parei" automático, sem ponto
// final. Se o atual já é automático de outra troca, vale a nota que ele trazia
// (sem aninhar); sem nota, "nenhuma".
func lastNote(where string) string {
	last := strings.TrimSpace(where)
	if strings.HasPrefix(last, autoWherePrefix) {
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
// msg != "" explica por que não há destino.
func (s *server) switchTarget(projectID int64, from string) (to, msg string) {
	set, err := s.st.GetSettings()
	if err != nil {
		return "", "erro interno: " + err.Error()
	}
	ps, err := s.st.ListProjects()
	if err != nil {
		return "", "erro interno: " + err.Error()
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
		return "", fmt.Sprintf("A conta %s voltou a ficar abaixo do limite; a troca não é mais necessária.", from)
	}
	to, ok := accounts.Next(list, from, usage, loggedIn, set.AccountSwitchPct, now)
	if !ok {
		return "", msgNoSwitchAccount
	}
	return to, ""
}

// sweepSwitches dispara, sem segurar o turno, as trocas da plataforma
// pendentes ou seguradas cuja sessão está parada (sem eventos há switchIdle)
// e: sem turno aberto (o fim de turno nunca chegaria); ou com o turno aberto,
// mas a conta de origem em 100% agora (o agente parou por limite e o Stop não
// vem) ou a troca forçada. Troca de terminal do sistema espera o usuário reabrir.
// Também limpa as trocas ainda não iniciadas de sessões encerradas: o fim pela
// reconciliação (processo morto, sem gancho) não passa pelo livro.
func (s *server) sweepSwitches(now time.Time) {
	if s.deps.Switches == nil {
		return
	}
	dropped := false
	for _, sw := range s.deps.Switches.List() {
		if sw.State != accounts.SwitchPending && sw.State != accounts.SwitchHeld && sw.State != accounts.SwitchCancelled {
			continue
		}
		sess, err := s.st.GetSession(sw.SessionID)
		if errors.Is(err, store.ErrNotFound) || (err == nil && sess.EndedAt != nil) {
			s.deps.Switches.SessionEnded(sw.SessionID)
			dropped = true
			continue
		}
		if err != nil || !sess.Live() || !sw.Platform || sw.State == accounts.SwitchCancelled {
			continue
		}
		if now.Sub(sess.LastEventAt) < switchIdle {
			continue
		}
		open, err := s.st.TurnOpen(sess.ID)
		if err != nil {
			continue
		}
		if open && !sw.Forced && s.companyUsage([]string{sw.From})[sw.From].UsedPct(now) < 100 {
			continue // o turno segue: a troca espera o fim dele
		}
		s.deps.Switches.Start(sw.SessionID)
	}
	if dropped {
		s.publish("switches")
	}
}
