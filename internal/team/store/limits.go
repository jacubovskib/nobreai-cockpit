package store

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

// Limites de texto, em caracteres (runes). Valem para todo escritor do store.
// Os que também valem para o retrato do card vêm de syncproto (fonte única).
const (
	MaxTitle    = syncproto.MaxTitle
	MaxText     = syncproto.MaxText     // objetivo e critério de pronto
	MaxQuestion = syncproto.MaxQuestion // pergunta e resposta
	MaxProjName = 120
	MaxRepoURL  = 500
	MaxName     = 120 // nome de membro e nome do time
)

func checkMax(campo, v string, max int) error {
	if utf8.RuneCountInString(v) > max {
		return fmt.Errorf("%w: %s: no máximo %d caracteres", ErrInvalid, campo, max)
	}
	return nil
}

func checkTitle(v string) error {
	if strings.ContainsAny(v, "\r\n") {
		return fmt.Errorf("%w: o título deve ter uma linha só", ErrInvalid)
	}
	return checkMax("título", v, MaxTitle)
}

// checkCardText confere os campos de produto presentes (nil = ausente).
func checkCardText(title, goal, done *string) error {
	if title != nil {
		if err := checkTitle(*title); err != nil {
			return err
		}
	}
	if goal != nil {
		if err := checkMax("objetivo", *goal, MaxText); err != nil {
			return err
		}
	}
	if done != nil {
		return checkMax("critério de pronto", *done, MaxText)
	}
	return nil
}

func checkProject(name, repoURL string) error {
	if err := checkMax("nome do projeto", name, MaxProjName); err != nil {
		return err
	}
	return checkMax("URL do repositório", repoURL, MaxRepoURL)
}

// checkMemberName exige nome não vazio, de uma linha e até MaxName caracteres.
func checkMemberName(v string) error {
	if strings.TrimSpace(v) == "" {
		return fmt.Errorf("%w: o nome não pode ser vazio", ErrInvalid)
	}
	if strings.ContainsAny(v, "\r\n") {
		return fmt.Errorf("%w: o nome deve ter uma linha só", ErrInvalid)
	}
	return checkMax("nome", v, MaxName)
}

func checkTeamName(v string) error {
	if strings.TrimSpace(v) == "" {
		return fmt.Errorf("%w: o nome do time não pode ser vazio", ErrInvalid)
	}
	return checkMax("nome do time", v, MaxName)
}

// MaxListItems é o teto de itens de cada lista de um retrato de card.
const MaxListItems = syncproto.MaxListItems

func checkList(campo string, n int) error {
	if n > MaxListItems {
		return fmt.Errorf("%w: %s: no máximo %d itens", ErrInvalid, campo, MaxListItems)
	}
	return nil
}

// checkDev confere os limites dos campos do dev de um retrato.
func checkDev(d *syncproto.Dev) error {
	for _, l := range []struct {
		campo string
		n     int
	}{
		{"decisões", len(d.Decisions)}, {"arquivos", len(d.Files)},
		{"pendências", len(d.Todos)}, {"sessões", len(d.Sessions)},
	} {
		if err := checkList(l.campo, l.n); err != nil {
			return err
		}
	}
	for _, t := range []struct {
		campo, v string
		max      int
	}{
		{"onde parei", d.WhereStopped, MaxText}, {"como testar", d.HowToTest, MaxText},
		{"branch", d.Branch, syncproto.MaxShort}, {"motivo da pausa", d.PauseReason, syncproto.MaxShort},
		{"bloqueado por", d.BlockedBy, syncproto.MaxShort},
	} {
		if err := checkMax(t.campo, t.v, t.max); err != nil {
			return err
		}
	}
	for _, x := range d.Decisions {
		if err := checkMax("decisão", x.What, MaxText); err != nil {
			return err
		}
		if err := checkMax("motivo da decisão", x.Why, MaxText); err != nil {
			return err
		}
	}
	for _, x := range d.Files {
		if err := checkMax("caminho do arquivo", x.Path, syncproto.MaxPath); err != nil {
			return err
		}
		if err := checkMax("linhas do arquivo", x.Lines, syncproto.MaxLines); err != nil {
			return err
		}
		if err := checkMax("motivo do arquivo", x.Why, MaxText); err != nil {
			return err
		}
	}
	for _, x := range d.Todos {
		if err := checkMax("pendência", x.Text, MaxText); err != nil {
			return err
		}
	}
	for _, x := range d.Sessions {
		if err := checkMax("agente", x.Agent, syncproto.MaxLabel); err != nil {
			return err
		}
		if err := checkMax("modelo", x.Model, syncproto.MaxLabel); err != nil {
			return err
		}
		if x.ActiveS != nil && *x.ActiveS < 0 {
			return fmt.Errorf("%w: tempo ativo da sessão negativo", ErrInvalid)
		}
	}
	return checkPlan(d.Plan)
}

// planStatus são os status de tarefa do banco local do dev.
var planStatus = map[string]bool{"a_fazer": true, "em_andamento": true, "em_revisao": true, "concluida": true}

// planRisk são os riscos do plano; "" = sem risco.
var planRisk = map[string]bool{"": true, "baixo": true, "medio": true, "alto": true}

// checkPlan confere o plano do card (nil = sem plano). O dev corta a lista em
// MaxPlanTasks, mas o total conta todas: total e lista só batem até o limite.
func checkPlan(p *syncproto.Plan) error {
	if p == nil {
		return nil
	}
	if len(p.Tasks) > syncproto.MaxPlanTasks {
		return fmt.Errorf("%w: plano: no máximo %d tarefas", ErrInvalid, syncproto.MaxPlanTasks)
	}
	if !planRisk[p.Risk] {
		return fmt.Errorf("%w: risco do plano inválido", ErrInvalid)
	}
	if p.Done < 0 || p.Done > p.Total {
		return fmt.Errorf("%w: tarefas feitas fora do total do plano", ErrInvalid)
	}
	if p.Total <= syncproto.MaxPlanTasks && p.Total != len(p.Tasks) {
		return fmt.Errorf("%w: o total do plano não bate com as tarefas", ErrInvalid)
	}
	for _, t := range p.Tasks {
		if err := checkMax("tarefa do plano", t.Title, MaxTitle); err != nil {
			return err
		}
		if !planStatus[t.Status] {
			return fmt.Errorf("%w: status de tarefa inválido", ErrInvalid)
		}
	}
	return nil
}
