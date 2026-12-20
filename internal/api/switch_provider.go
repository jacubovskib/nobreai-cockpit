package api

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"github.com/nobretech/nobreai-cockpit/internal/domain"
	"github.com/nobretech/nobreai-cockpit/internal/pty"
)

const providerWherePrefix = "Troca de agente pedida"

// companyOfProject devolve a empresa do projeto (subindo pela cadeia de grupos
// pais com proteção contra ciclo se o sub-projeto não tiver empresa própria).
func companyOfProject(projectID int64, ps []domain.Project, cs []domain.Company) *domain.Company {
	if projectID == 0 {
		return nil
	}
	projByID := make(map[int64]domain.Project, len(ps))
	for _, p := range ps {
		projByID[p.ID] = p
	}
	var compID *int64
	seen := map[int64]bool{}
	for curID := projectID; curID != 0 && !seen[curID]; {
		seen[curID] = true
		p, ok := projByID[curID]
		if !ok {
			break
		}
		if p.CompanyID != nil {
			compID = p.CompanyID
			break
		}
		if p.ParentID == nil {
			break
		}
		curID = *p.ParentID
	}
	if compID == nil {
		return nil
	}
	for i := range cs {
		if cs[i].ID == *compID {
			return &cs[i]
		}
	}
	return nil
}

// claudeTargetsForProject devolve as contas do Claude permitidas ao migrar de
// outro agente para o Claude num projeto: ligação própria se houver; senão a
// lista da empresa; senão a conta padrão do cadastro.
func claudeTargetsForProject(projectID int64, reg accounts.Registry, byID map[int64]accounts.ProjectRef) []string {
	if !reg.Managed() {
		return nil
	}
	if projectID > 0 {
		eff, fromCompany := reg.EffectiveFrom(projectID, byID)
		if !fromCompany && eff != "" {
			return []string{eff}
		}
		if list := accounts.CompanyAccountsOf(projectID, byID); len(list) > 0 {
			return list
		}
	}
	if reg.DefaultName != "" {
		return []string{reg.DefaultName}
	}
	return nil
}

// agentPct devolve o maior uso vigente entre os grupos de um agente não-Claude
// (ex.: Antigravity) e se existe alguma leitura válida.
func (s *server) agentPct(agent string, now time.Time) (float64, bool) {
	groups, err := s.st.PlanLimitGroups(agent)
	if err != nil {
		return 0, false
	}
	if len(groups) == 0 {
		groups = []string{""}
	}
	maxPct := 0.0
	hasAny := false
	for _, g := range groups {
		m, err := s.st.LatestPlanLimitsFor(agent, "", g)
		if err != nil || len(m) == 0 {
			continue
		}
		u := accounts.Usage(m)
		if !u.HasReading(now) {
			continue
		}
		pct := u.UsedPct(now)
		if !hasAny || pct > maxPct {
			maxPct = pct
			hasAny = true
		}
	}
	return maxPct, hasAny
}

func (s *server) performProviderSwitch(
	sw accounts.Switch,
	sess *domain.Session,
	oldTerm string,
	oldInfo pty.Info,
	run *switchRun,
) (string, int, string) {
	toAgent := sw.EffectiveToAgent()
	if s.deps.Agents == nil {
		return "", http.StatusConflict, msgAgentUnavailable
	}
	ad, ok := s.deps.Agents.Get(toAgent)
	if !ok {
		return "", http.StatusConflict, msgAgentUnavailable
	}
	bin := ad.Binary()
	if bin == "" {
		return "", http.StatusConflict, noAgentBinMsg(ad)
	}
	if oldTerm == "" {
		return "", http.StatusConflict, "o terminal já foi encerrado"
	}

	var c domain.Card
	hasCard := false
	if sess != nil && sess.CardID != nil {
		if card, err := s.st.GetCardByID(*sess.CardID); err == nil {
			c = card
			hasCard = true
		}
	}
	if !hasCard {
		for _, k := range []string{sw.CardKey, oldInfo.CardKey} {
			if k == "" {
				continue
			}
			if card, err := s.st.GetCard(k); err == nil {
				c = card
				hasCard = true
				break
			}
		}
	}

	projID := s.terminalProjectID(oldInfo, sess)
	ps, err := s.st.ListProjects()
	if err != nil {
		return "", http.StatusInternalServerError, "erro interno: " + err.Error()
	}
	cs, err := s.st.ListCompanies()
	if err != nil {
		return "", http.StatusInternalServerError, "erro interno: " + err.Error()
	}
	if comp := companyOfProject(projID, ps, cs); comp != nil && !comp.AllowsProvider(toAgent) {
		return "", http.StatusConflict, fmt.Sprintf("o agente %s não está liberado para o espaço do projeto", providerTargetLabel(toAgent, ""))
	}

	toAccount := ""
	if toAgent == "claude" {
		reg, _ := s.loadRegistry()
		if reg.Managed() {
			byID := map[int64]accounts.ProjectRef{}
			for _, ref := range s.projectAccountRefsWith(ps, cs) {
				byID[ref.ID] = ref
			}
			targets := claudeTargetsForProject(projID, reg, byID)
			toAccount = sw.To
			if toAccount == "" && len(targets) > 0 {
				toAccount = targets[0]
			}
			if toAccount == "" {
				return "", http.StatusConflict, "nenhuma conta do Claude liberada para este projeto"
			}
			if !slices.Contains(targets, toAccount) {
				return "", http.StatusConflict, fmt.Sprintf("a conta %s não está liberada para este projeto", toAccount)
			}
			if !s.loginFunc(reg)(toAccount) {
				return "", http.StatusConflict, fmt.Sprintf("a conta %s está sem login", toAccount)
			}
		}
	}

	dir := oldInfo.Dir
	if dir == "" && sess != nil {
		dir = sess.Cwd
	}
	if dir == "" && hasCard {
		dir = s.cardProjectPath(c.Key)
	}
	if dir == "" {
		return "", http.StatusConflict, "não consegui encontrar o diretório do terminal"
	}

	if s.deps.Switches != nil {
		s.deps.Switches.SetTarget(sw.SessionID, toAccount, oldTerm)
		s.publish("switches")
	}

	fromLabel := providerTargetLabel(sw.EffectiveFromAgent(), sw.From)
	toLabel := providerTargetLabel(toAgent, toAccount)
	excerpt := ""
	if sess != nil {
		excerpt = s.extractRecentExcerpt(*sess)
	}

	label := sw.SessionID
	if sess != nil {
		label = sess.ID
	}
	if hasCard {
		label = c.Key
		if sess != nil {
			if s.needsAutoWhereStopped(*sess, c) {
				text := fmt.Sprintf("%s (%s → %s). %s%s.", providerWherePrefix, fromLabel, toLabel, autoWhereLast, lastNote(c.WhereStopped))
				if err := s.st.SetWhereStopped(c.ID, text, s.now()); err != nil {
					log.Printf("troca de agente de %s: gravar onde parei: %v", c.Key, err)
				}
			}
			s.recordEvent(sess.ID, domain.EvNote, map[string]any{
				"text": fmt.Sprintf("Agente trocado de %s para %s.", fromLabel, toLabel),
			})
			if err := s.st.DetachSessionCard(sess.ID); err != nil {
				s.publish("cards")
				return "", http.StatusInternalServerError, "erro interno: " + err.Error()
			}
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
			log.Printf("troca de agente de %s: tirar o terminal %s da lista: %v", label, oldTerm, err)
		}
		s.publish("terminals")
	}
	defer removeOld()

	s.endOldTerminal(label, oldTerm)

	cardKey := ""
	if hasCard {
		cardKey = c.Key
	}
	prompt := providerSwitchPrompt(fromLabel, toLabel, cardKey, excerpt)
	argv := ad.LaunchCommand(bin, prompt)
	env := s.terminalEnv(s.sessionPATH(time.Minute))
	if cardKey != "" {
		env = setEnv(env, "NOBRE_RESUME", cardKey)
	}
	if toAgent == "claude" {
		if s.deps.AccountMap != "" {
			env = accounts.Apply(env, s.deps.AccountMap, dir, s.cardProjectPath(cardKey))
		}
		if toAccount != "" {
			env = s.applyAccountOverride(env, toAccount)
		}
	}

	title := ""
	if oldInfo.CustomTitle {
		title = oldInfo.Title
	}
	tm, err := s.startTerminal(pty.StartSpec{
		Argv:    argv,
		Dir:     dir,
		Env:     env,
		Cols:    oldInfo.Cols,
		Rows:    oldInfo.Rows,
		CardKey: cardKey,
		Agent:   toAgent,
		Origin:  termOriginPlatform,
		Title:   title,
	})
	if err != nil {
		msg := "não consegui iniciar o novo agente: " + err.Error()
		if hasCard {
			msg += restartLaunchFailed
		}
		return "", http.StatusInternalServerError, msg
	}

	newID := tm.Info().ID
	if s.deps.Switches != nil {
		s.deps.Switches.SetStarted(sw.SessionID, oldTerm, newID)
		s.publish("switches")
	}
	removeOld()
	return newID, http.StatusOK, ""
}
