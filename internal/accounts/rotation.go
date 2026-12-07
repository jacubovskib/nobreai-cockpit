package accounts

import (
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

// Usage são as últimas leituras de uma conta: chave "five_hour"/"seven_day".
type Usage map[string]domain.PlanWindowState

// UsedPct é o maior uso entre as janelas não vencidas (vencida = ResetsAt <= now);
// sem leitura = 0.
func (u Usage) UsedPct(now time.Time) float64 {
	var maior float64
	for _, w := range u {
		if w.ResetsAt != nil && !w.ResetsAt.After(now) {
			continue
		}
		if w.UsedPct > maior {
			maior = w.UsedPct
		}
	}
	return maior
}

// Available: uso < threshold.
func Available(u Usage, threshold int, now time.Time) bool {
	return u.UsedPct(now) < float64(threshold)
}

// Active devolve a primeira conta de list disponível e logada; nenhuma = list[0];
// list vazia = "".
func Active(list []string, usage map[string]Usage, loggedIn func(name string) bool, threshold int, now time.Time) string {
	if len(list) == 0 {
		return ""
	}
	for _, name := range list {
		if loggedIn(name) && Available(usage[name], threshold, now) {
			return name
		}
	}
	return list[0]
}

// Next devolve a conta para onde from deve ir: Active(list sem from); ok=false se
// não houver nenhuma disponível e logada além de from.
func Next(list []string, from string, usage map[string]Usage, loggedIn func(string) bool, threshold int, now time.Time) (string, bool) {
	var outras []string
	for _, name := range list {
		if name != from {
			outras = append(outras, name)
		}
	}
	ok := false
	for _, name := range outras {
		if loggedIn(name) && Available(usage[name], threshold, now) {
			ok = true
			break
		}
	}
	if !ok {
		return "", false
	}
	return Active(outras, usage, loggedIn, threshold, now), true
}

// LoggedIn diz se a pasta da conta tem login (Linux: .credentials.json existe;
// outras plataformas: true).
func LoggedIn(configDir string) bool {
	if runtime.GOOS != "linux" {
		return true
	}
	_, err := os.Stat(filepath.Join(configDir, ".credentials.json"))
	return err == nil
}
