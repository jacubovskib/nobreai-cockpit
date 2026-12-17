package codex

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
)

// Paths são os caminhos que o adaptador lê e escreve. Tudo é injetável: os
// testes apontam para pastas temporárias e nunca para o ~/.codex real.
type Paths struct {
	Home           string // $CODEX_HOME ou ~/.codex
	HooksFile      string // <Home>/hooks.json
	RulesFile      string // <Home>/rules/nobreai-cockpit.rules
	AgentsFile     string // <Home>/AGENTS.md
	AgentsOverride string // <Home>/AGENTS.override.md
	// SearchPATH devolve o PATH onde procurar o codex e o nobre; nil = o PATH
	// do processo.
	SearchPATH func() string
	// Nobre é o caminho absoluto do nobre gravado nos ganchos.
	Nobre string
}

// DefaultPaths usa $CODEX_HOME ou, sem ele, ~/.codex. O nobre fica ao lado do
// executável atual ou no PATH.
func DefaultPaths() Paths {
	home := os.Getenv("CODEX_HOME")
	if home == "" {
		if h, err := os.UserHomeDir(); err == nil {
			home = filepath.Join(h, ".codex")
		}
	}
	return withDefaults(Paths{Home: home, Nobre: adapter.FindNobre(nil)})
}

// withDefaults completa os arquivos vazios a partir de Home.
func withDefaults(p Paths) Paths {
	if p.Home == "" {
		return p
	}
	if p.HooksFile == "" {
		p.HooksFile = filepath.Join(p.Home, "hooks.json")
	}
	if p.RulesFile == "" {
		p.RulesFile = filepath.Join(p.Home, "rules", rulesName)
	}
	if p.AgentsFile == "" {
		p.AgentsFile = filepath.Join(p.Home, "AGENTS.md")
	}
	if p.AgentsOverride == "" {
		p.AgentsOverride = filepath.Join(p.Home, "AGENTS.override.md")
	}
	return p
}

// SetPaths troca os caminhos do adaptador (testes e configuração do daemon);
// os arquivos vazios saem de Home.
func (a *Adapter) SetPaths(p Paths) {
	a.nobreMu.Lock()
	defer a.nobreMu.Unlock()
	a.paths = withDefaults(p)
}

func (a *Adapter) currentPaths() Paths {
	a.nobreMu.Lock()
	defer a.nobreMu.Unlock()
	return a.paths
}

// runCLI executa o codex com prazo e devolve stdout e stderr juntos (não foi
// confirmado em qual dos dois o `codex login status` escreve). WaitDelay
// garante a volta mesmo se um processo filho segurar os pipes depois do prazo.
func runCLI(ctx context.Context, bin string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.WaitDelay = time.Second
	return cmd.CombinedOutput()
}

// runFor executa o codex com o prazo dado.
func (a *Adapter) runFor(timeout time.Duration, bin string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := a.run(ctx, bin, args...)
	return strings.TrimSpace(string(out)), err
}

// Binary acha o `codex` no PATH ou em ~/.local/bin, sem resolver symlinks (o
// processo tem de continuar se chamando codex). "" = não encontrado.
func (a *Adapter) Binary() string {
	return adapter.FindCLI("codex", a.currentPaths().SearchPATH)
}

// Detect monta o checklist de saúde do Codex: binário e versão, ganchos,
// regra de liberação, instruções, login e ganchos aprovados.
func (a *Adapter) Detect() adapter.Detection {
	d := adapter.Detection{Checks: []adapter.Check{}}
	bin := a.Binary()
	d.Found = bin != ""
	d.Path = bin
	if d.Found {
		if out, err := a.runFor(3*time.Second, bin, "--version"); err == nil {
			d.Version = firstLine(out)
		}
	}
	cs := a.checks(bin, d.Version)
	d.Checks = append(cs, a.loginCheck(bin), a.trustCheck())
	return d
}

// Health é o checklist barato do monitor: sem executar o codex (versão e
// login ficam só no Detect).
func (a *Adapter) Health() []adapter.Check {
	return append(a.checks(a.Binary(), ""), a.trustCheck())
}

// WatchedFiles são os arquivos cuja mudança pede uma conferência completa.
func (a *Adapter) WatchedFiles() []string {
	p := a.currentPaths()
	var fs []string
	for _, f := range []string{p.HooksFile, p.RulesFile, p.AgentsFile, p.AgentsOverride, p.Nobre} {
		if f != "" {
			fs = append(fs, f)
		}
	}
	return fs
}

func (a *Adapter) checks(bin, version string) []adapter.Check {
	bc := adapter.Check{Key: "binary", Label: "codex encontrado", State: bin}
	if bin == "" {
		bc.Code = "not_found"
		bc.Detail = "codex não está no PATH nem em ~/.local/bin"
	} else {
		bc.OK = true
		bc.Detail = strings.TrimSpace(bin + " " + version)
	}
	p := a.currentPaths()
	return []adapter.Check{bc, a.hooksCheck(p), a.rulesCheck(p), a.instructionsCheck(p)}
}

func (a *Adapter) hooksCheck(p Paths) adapter.Check {
	c := adapter.Check{Key: "hooks", Label: "Ganchos instalados"}
	root, _, exists, err := loadHooks(p.HooksFile)
	switch {
	case err != nil:
		c.Code = "unreadable"
		c.Detail = err.Error()
		return c
	case !exists:
		c.Code = "missing"
		c.Detail = "não encontrados em " + p.HooksFile
		c.State = "missing"
		return c
	}
	missing, extra, bins, err := inspectHooks(root)
	c.State = strings.Join(bins, ",")
	switch {
	case err != nil:
		c.Code = "unreadable"
		c.Detail = p.HooksFile + ": " + err.Error()
		return c
	case len(missing) > 0:
		c.Code = "missing"
		c.Detail = "faltam: " + strings.Join(missing, ", ")
		return c
	case extra:
		c.Code = "outdated"
		c.Detail = "há ganchos do Cockpit repetidos (desatualizado: rode nobre setup)"
		return c
	}
	cur := a.resolveNobre()
	for _, bin := range bins {
		switch {
		case cur != "" && bin != cur:
			c.Code = "outdated"
			c.Detail = "aponta para outro nobre: " + bin + " (atual: " + cur + ")"
			return c
		case !adapter.BinaryExists(bin):
			c.Code = "dead_binary"
			c.Detail = "aponta para um binário que não existe: " + bin
			return c
		}
	}
	c.OK = true
	c.Detail = strings.Join(hookEvents, ", ") + " (" + p.HooksFile + ")"
	return c
}

// fileState resume data e tamanho do arquivo para a impressão de "Ignorar".
func fileState(path string) string {
	if st, err := os.Stat(path); err == nil {
		return fmt.Sprintf("%d-%d", st.ModTime().UnixNano(), st.Size())
	}
	return "missing"
}

func (a *Adapter) rulesCheck(p Paths) adapter.Check {
	c := adapter.Check{Key: "rules", Label: "Regra de liberação do nobre", State: fileState(p.RulesFile)}
	b, err := os.ReadFile(p.RulesFile)
	switch {
	case errors.Is(err, os.ErrNotExist):
		c.Code = "missing"
		c.Detail = "não encontrada em " + p.RulesFile
	case err != nil:
		c.Code = "unreadable"
		c.Detail = err.Error()
	case string(b) != rulesContent:
		c.Code = "outdated"
		c.Detail = p.RulesFile + " (desatualizada: rode nobre setup)"
	default:
		c.OK = true
		c.Detail = p.RulesFile + " (os comandos do card rodam fora da área restrita)"
	}
	return c
}

func (a *Adapter) instructionsCheck(p Paths) adapter.Check {
	target, err := activeAgentsFile(p)
	c := adapter.Check{Key: "instructions", Label: "Instruções do Cockpit no AGENTS.md", State: fileState(target)}
	if err != nil {
		c.Code = "unreadable"
		c.Detail = err.Error()
		return c
	}
	b, err := os.ReadFile(target)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		c.Code = "unreadable"
		c.Detail = err.Error()
		return c
	}
	block, found, err := currentBlock(string(b))
	switch {
	case err != nil:
		c.Code = "unreadable"
		c.Detail = target + ": " + err.Error()
	case !found:
		c.Code = "missing"
		c.Detail = "bloco do Cockpit não encontrado em " + target
	case block != instructionsBlock():
		c.Code = "outdated"
		c.Detail = target + " (desatualizadas: rode nobre setup)"
	default:
		c.OK = true
		c.Detail = target
	}
	return c
}

// loginCheck roda `codex login status` (prazo de 5 s).
func (a *Adapter) loginCheck(bin string) adapter.Check {
	c := adapter.Check{Key: "login", Label: "Login no Codex"}
	if bin == "" {
		c.Code = "not_found"
		c.Detail = "codex não encontrado"
		return c
	}
	out, err := a.runFor(5*time.Second, bin, "login", "status")
	switch {
	case strings.Contains(out, "Logged in"):
		c.OK = true
		c.Detail = firstLine(out)
	case err != nil && out == "":
		c.Code = "unreadable"
		c.Detail = "codex login status falhou: " + err.Error()
	default:
		c.Code = "logged_out"
		c.Detail = strings.TrimSpace(firstLine(out) + " (rode codex login)")
	}
	c.State = c.Code
	return c
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(s)
}

// hooksSeenKey é a chave do KV com o último horário de cada gancho recebido.
const hooksSeenKey = "codex_hooks_seen"

// trustEvents são os eventos que todo turno dispara: todos precisam chegar
// depois da última gravação do hooks.json para os ganchos contarem como
// aprovados.
var trustEvents = []string{"SessionStart", "UserPromptSubmit", "PostModelRequest", "Stop"}

// trustHint diz como aprovar. `codex resume <id>` sem prompt não dispara o
// SessionStart: por isso a sessão nova e o prompt.
const trustHint = "abra uma sessão nova do Codex, rode /hooks para aprovar os ganchos do Cockpit e mande um prompt"

// noteHook registra a chegada de um gancho conhecido: na memória sempre e,
// com banco, no KV, no máximo uma vez por evento a cada minuto.
func (a *Adapter) noteHook(event string) {
	if !isHookEvent(event) {
		return
	}
	now := a.now()
	a.seenMu.Lock()
	defer a.seenMu.Unlock()
	a.loadSeenLocked()
	if now.After(a.seen[event]) {
		a.seen[event] = now
	}
	if a.st == nil {
		return
	}
	if last, ok := a.saved[event]; ok && now.Sub(last) < time.Minute && !now.Before(last) {
		return
	}
	snap := make(map[string]time.Time, len(a.seen))
	for k, v := range a.seen {
		snap[k] = v
	}
	if err := a.st.PutKV(hooksSeenKey, snap); err != nil {
		log.Printf("hook codex: gravar a chegada dos ganchos: %v", err)
		return
	}
	a.saved[event] = now
}

// loadSeenLocked junta, uma vez, os horários gravados no KV aos da memória.
// Quem chama segura seenMu.
func (a *Adapter) loadSeenLocked() {
	if a.seenLoaded {
		return
	}
	a.seenLoaded = true
	if a.st == nil {
		return
	}
	var m map[string]time.Time
	if _, err := a.st.GetKV(hooksSeenKey, &m); err != nil {
		log.Printf("hook codex: ler a chegada dos ganchos: %v", err)
		return
	}
	for ev, t := range m {
		if t.After(a.seen[ev]) {
			a.seen[ev] = t
		}
		a.saved[ev] = t
	}
}

// hooksSeen devolve uma cópia do último horário de cada gancho recebido.
func (a *Adapter) hooksSeen() map[string]time.Time {
	a.seenMu.Lock()
	defer a.seenMu.Unlock()
	a.loadSeenLocked()
	out := make(map[string]time.Time, len(a.seen))
	for k, v := range a.seen {
		out[k] = v
	}
	return out
}

// trustCheck só dá OK quando cada evento de trustEvents chegou depois da
// última gravação do hooks.json: gancho novo ou alterado é ignorado em
// silêncio pelo Codex até o usuário aprová-lo no /hooks.
//
// É uma evidência indireta. Chegadas podem contar sem que a definição
// instalada esteja aprovada quando: uma sessão aberta antes da reinstalação
// continua disparando os ganchos antigos; um .codex/hooks.json de projeto
// também chama `nobre hook codex`; o Codex roda com
// --dangerously-bypass-hook-trust; o hooks.json é restaurado com o mtime
// antigo preservado; ou a resolução do mtime do sistema de arquivos é
// grossa (gravação e gancho no mesmo instante).
func (a *Adapter) trustCheck() adapter.Check {
	c := adapter.Check{Key: "hooks_trusted", Label: "Ganchos aprovados no Codex"}
	p := a.currentPaths()
	st, err := os.Stat(p.HooksFile)
	if err != nil {
		c.Code = "missing"
		c.Detail = "ganchos não instalados (" + p.HooksFile + "): rode nobre setup"
		c.State = "missing"
		return c
	}
	since := st.ModTime()
	seen := a.hooksSeen()
	var missing []string
	for _, ev := range trustEvents {
		if !seen[ev].After(since) {
			missing = append(missing, ev)
		}
	}
	c.State = strings.Join(missing, ",")
	switch {
	case len(missing) == 0:
		c.OK = true
		c.Detail = "o Cockpit recebeu " + strings.Join(trustEvents, ", ") + " depois da última instalação"
	case len(missing) == len(trustEvents):
		c.Code = "pending"
		c.Detail = "nenhum gancho do Codex chegou desde a última instalação: " + trustHint
	default:
		c.Code = "pending"
		c.Detail = "faltam " + strings.Join(missing, ", ") + ": " + trustHint
	}
	return c
}
