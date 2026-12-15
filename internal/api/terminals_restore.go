package api

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/accounts"
	"github.com/nobretech/nobreai-cockpit/internal/adapter"
	"github.com/nobretech/nobreai-cockpit/internal/pty"
	"github.com/nobretech/nobreai-cockpit/internal/store"
)

// DefaultRestoreMaxAge é o tempo máximo entre o shutdown e o startup do nobred
// para que os terminais salvos sejam reabertos (cobre make update / restart e
// evita reabrir terminais antigos depois de reiniciar a máquina).
const DefaultRestoreMaxAge = 2 * time.Minute

// RestoreFilePath devolve o arquivo de snapshot de terminais ao lado do banco.
func RestoreFilePath(dbPath string) string {
	return filepath.Join(filepath.Dir(dbPath), "terminals-restore.json")
}

// TerminalSnapshot é o estado salvo no desligamento do nobred para reabrir os
// terminais da plataforma logo após um reinício.
type TerminalSnapshot struct {
	SavedAt   time.Time       `json:"saved_at"`
	Terminals []SavedTerminal `json:"terminals"`
}

// SavedTerminal descreve um terminal aberto no momento do desligamento.
type SavedTerminal struct {
	Agent     string `json:"agent"`
	Dir       string `json:"dir"`
	CardKey   string `json:"card_key,omitempty"`
	SessionID string `json:"session_id,omitempty"`
	Title     string `json:"title,omitempty"`
	Cols      uint16 `json:"cols,omitempty"`
	Rows      uint16 `json:"rows,omitempty"`
	Account   string `json:"account,omitempty"`
}

// SaveTerminalsSnapshot anota em cada terminal vivo o card e a conversa atuais
// (para que `nobre run` receba na mensagem de saída do daemon) e grava em path
// os terminais que o próprio nobred deve reabrir ao voltar (plataforma e
// `nobre run` solto com Ctrl+]). Deve rodar antes de mgr.Close().
func SaveTerminalsSnapshot(st *store.Store, mgr *pty.Manager, path string, now time.Time) error {
	if mgr == nil {
		return nil
	}
	var saved []SavedTerminal
	for _, info := range mgr.List() {
		if info.EndedAt != nil {
			continue
		}
		cardKey, sessionID := resolveTerminalSession(st, info)
		mgr.SetResumeHint(info.ID, cardKey, sessionID)
		// `nobre run` com CLI conectado reabre sozinho na janela do SO.
		if info.Origin == termOriginRun && mgr.HasCLI(info.ID) {
			continue
		}
		title := ""
		if info.CustomTitle {
			title = info.Title
		}
		saved = append(saved, SavedTerminal{
			Agent:     info.Agent,
			Dir:       info.Dir,
			CardKey:   cardKey,
			SessionID: sessionID,
			Title:     title,
			Cols:      info.Cols,
			Rows:      info.Rows,
			Account:   info.Account,
		})
	}
	if len(saved) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	b, err := json.Marshal(TerminalSnapshot{SavedAt: now, Terminals: saved})
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// resolveTerminalSession descobre o card e o id de conversa atuais do processo
// do terminal a partir da sessão viva no banco, caindo para info.CardKey.
func resolveTerminalSession(st *store.Store, info pty.Info) (cardKey, sessionID string) {
	cardKey = info.CardKey
	if st == nil || info.PID <= 0 {
		return cardKey, ""
	}
	sess, err := st.SessionByPID(info.PID)
	if err != nil || sess == nil {
		return cardKey, ""
	}
	sessionID = sess.ProviderSessionID
	if sess.CardID != nil {
		if c, err := st.GetCardByID(*sess.CardID); err == nil && c.Key != "" {
			cardKey = c.Key
		}
	}
	return cardKey, sessionID
}

// RestoreTerminalsSnapshot lê e apaga path (consumo único) e reabre cada
// terminal salvo se o snapshot for recente (até maxAge). Devolve quantos
// terminais foram reabertos.
func RestoreTerminalsSnapshot(st *store.Store, deps Deps, path string, maxAge time.Duration, logf func(string, ...any)) int {
	if deps.Terminals == nil || deps.Agents == nil {
		return 0
	}
	if logf == nil {
		logf = func(string, ...any) {}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			logf("restaurar terminais: ler %s: %v", path, err)
		}
		return 0
	}
	// Consumo único: mesmo em erro parcial ou queda rápida, não entra em loop.
	_ = os.Remove(path)

	var snap TerminalSnapshot
	if err := json.Unmarshal(b, &snap); err != nil {
		logf("restaurar terminais: json inválido: %v", err)
		return 0
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}
	now := deps.Now()
	if maxAge > 0 && (now.Sub(snap.SavedAt) > maxAge || snap.SavedAt.Sub(now) > time.Minute) {
		logf("restaurar terminais: snapshot expirado (%s), descartando %d terminal(is)", snap.SavedAt.Format(time.RFC3339), len(snap.Terminals))
		return 0
	}
	if len(snap.Terminals) == 0 {
		return 0
	}
	if deps.Hub == nil {
		deps.Hub = NewHub()
	}
	s := &server{st: st, deps: deps, hub: deps.Hub}
	sessionPath := s.sessionPATH(0)

	restored := 0
	for _, item := range snap.Terminals {
		if item.Dir == "" {
			continue
		}
		if fi, err := os.Stat(item.Dir); err != nil || !fi.IsDir() {
			logf("restaurar terminais: pasta indisponível (%s), pulando", item.Dir)
			continue
		}
		ad, ok := deps.Agents.Get(item.Agent)
		if !ok {
			logf("restaurar terminais: agente %q indisponível, pulando", item.Agent)
			continue
		}
		bin := ad.Binary()
		if bin == "" {
			logf("restaurar terminais: binário de %q não encontrado, pulando", item.Agent)
			continue
		}
		argv := adapter.ResumeCommand(ad, bin, item.SessionID)
		env := s.terminalEnv(sessionPath)
		if deps.AccountMap != "" {
			env = accounts.Apply(env, deps.AccountMap, item.Dir, s.cardProjectPath(item.CardKey))
		}
		if item.Agent == "claude" && item.Account != "" {
			env = s.applyAccountOverride(env, item.Account)
		}
		if item.CardKey != "" {
			env = setEnv(env, "NOBRE_RESUME", item.CardKey)
		}
		_, err := s.startTerminal(pty.StartSpec{
			Argv:    argv,
			Dir:     item.Dir,
			Env:     env,
			Cols:    item.Cols,
			Rows:    item.Rows,
			CardKey: item.CardKey,
			Agent:   item.Agent,
			Origin:  termOriginPlatform,
			Title:   item.Title,
		})
		if err != nil {
			logf("restaurar terminais: abrir %s em %s: %v", item.Agent, item.Dir, err)
			continue
		}
		restored++
	}
	return restored
}
