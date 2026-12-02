package scrum

import (
	"regexp"
	"strings"
)

var userStoryRe = regexp.MustCompile(`(?is)^\s*como\b.+\bquero\b.+\bpara\b.+`)

// IsUserStory diz se o objetivo segue "como… quero… para…" (D11).
func IsUserStory(goal string) bool { return userStoryRe.MatchString(goal) }

type ReadyInput struct {
	Type         string // historia | tarefa | bug
	Goal         string
	Criteria     int // critérios não removidos
	Points       *float64
	HasProject   bool
	ForecastMode string // nenhuma | pontos | ai_first
}

type ReadyCheck struct {
	Label string `json:"label"`
	OK    bool   `json:"ok"`
}

type ReadyState struct {
	Ready  bool          `json:"ready"`
	Text   string        `json:"text"` // "pronta" ou o texto da primeira condição que falha
	Tone   string        `json:"tone"` // "verde" | "cinza" | "amarela"
	Checks [4]ReadyCheck `json:"checks"`
}

// Ready avalia as quatro condições, na ordem; a primeira que falha decide o texto e o tom.
func Ready(in ReadyInput) ReadyState {
	goalLabel, goalOK := "Objetivo preenchido", strings.TrimSpace(in.Goal) != ""
	if in.Type == "historia" {
		goalLabel, goalOK = "Objetivo no formato como… quero… para…", IsUserStory(in.Goal)
	}
	st := ReadyState{Checks: [4]ReadyCheck{
		{goalLabel, goalOK},
		{"Pelo menos um critério de aceite", in.Criteria >= 1},
		{"Estimativa em pontos", in.Points != nil || in.ForecastMode == "ai_first"},
		{"Projeto escolhido", in.HasProject},
	}}
	falhas := [4]struct{ text, tone string }{
		{"em refinamento", "cinza"},
		{"falta critério de aceite", "amarela"},
		{"falta estimativa", "amarela"},
		{"falta escolher o projeto", "amarela"},
	}
	for i, c := range st.Checks {
		if !c.OK {
			st.Text, st.Tone = falhas[i].text, falhas[i].tone
			return st
		}
	}
	st.Ready, st.Text, st.Tone = true, "pronta", "verde"
	return st
}
