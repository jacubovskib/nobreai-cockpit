package pty

import (
	"regexp"
	"strings"
)

var (
	ansiCSI = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	ansiOSC = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)
	ansiEsc = regexp.MustCompile(`\x1b[@-Z\\-_]`)
)

// stripANSI remove sequências de escape ANSI (CSI, OSC e simples) e normaliza CR.
func stripANSI(b []byte) string {
	s := ansiOSC.ReplaceAllString(string(b), "")
	s = ansiCSI.ReplaceAllString(s, "")
	s = ansiEsc.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return s
}

// waitingHints são expressões exibidas em prompts interativos de permissão,
// confirmação ou perguntas de agentes (Claude Code, Antigravity, Kiro, Codex e CLI).
var waitingHints = []string{
	"do you want to proceed",
	"do you want to make this edit",
	"do you want to create",
	"do you want to run",
	"allow once",
	"allow for this session",
	"allow all",
	"always allow",
	"yes, allow",
	"yes, proceed",
	"no, and tell",
	"esc to cancel",
	"enter to select",
	"enter to confirm",
	"waiting for approval",
	"press enter to continue",
	"(y/n)",
	"[y/n]",
	"(yes/no)",
	"[yes/no]",
	"deseja continuar",
	"confirmar? (s/n)",
	"(s/n)",
	"[s/n]",
}

// LooksLikeWaitingPrompt indica se as últimas linhas visíveis da saída do PTY
// parecem estar paradas aguardando aprovação ou resposta do usuário.
func LooksLikeWaitingPrompt(raw []byte) bool {
	if len(raw) == 0 {
		return false
	}
	clean := stripANSI(raw)
	all := strings.Split(clean, "\n")
	// Considera apenas as últimas 12 linhas não vazias.
	var tail []string
	for i := len(all) - 1; i >= 0 && len(tail) < 12; i-- {
		line := strings.TrimSpace(all[i])
		if line != "" {
			tail = append(tail, strings.ToLower(line))
		}
	}
	if len(tail) == 0 {
		return false
	}
	block := strings.Join(tail, "\n")
	for _, h := range waitingHints {
		if strings.Contains(block, h) {
			return true
		}
	}
	// Seleção interativa com setas + enter/confirmar.
	if (strings.Contains(block, "↑/↓") || strings.Contains(block, "arrow keys")) &&
		(strings.Contains(block, "enter") || strings.Contains(block, "select")) {
		return true
	}
	return false
}
