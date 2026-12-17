package codex

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
)

// agentSubcommands são os subcomandos do nobre que a regra libera para rodar
// fora da área restrita do Codex: só os que as instruções mandam o agente usar
// para registrar o trabalho no card (todos só falam com o nobred, que roda git de leitura na pasta do
// projeto com core.fsmonitor desligado: veja gitinfo.noFsmonitor; outras
// configurações do repositório, como filtro clean, ainda fazem esse git
// executar programa: limite conhecido, descrito no manual). Ficam de
// fora run (executa outro programa), setup (muda a instalação), daemon, hook
// e shell-init. Em ordem alfabética.
var agentSubcommands = []string{
	"answer", "app", "ask", "block", "blocos", "branch", "card", "decide", "done", "file",
	"note", "plan", "project", "resume", "start", "status", "task", "test", "todo",
}

// rulesContent é o arquivo de regra: uma regra só, com os subcomandos
// liberados como alternativas do segundo elemento do padrão (o shell do agente
// não alcança o nobred de dentro da área restrita). `nobre` sozinho, ou com
// outro subcomando, não casa com a regra e segue as regras normais do Codex.
var rulesContent = rulesText(agentSubcommands)

func rulesText(subs []string) string {
	q := make([]string, len(subs))
	for i, s := range subs {
		q[i] = `"` + s + `"`
	}
	return "# NobreAI Cockpit: libera fora da área restrita só os subcomandos do nobre que registram o trabalho no card.\n" +
		`prefix_rule(pattern=["nobre", [` + strings.Join(q, ", ") + `]], decision="allow")` + "\n"
}

// hookEvents são os eventos do Codex que o Cockpit escuta.
var hookEvents = []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "PostModelRequest", "Stop", "SessionEnd"}

const (
	// rulesName é o arquivo de regra do Cockpit em <Home>/rules.
	rulesName = "nobreai-cockpit.rules"

	// markStart e markEnd cercam o bloco do Cockpit no AGENTS.md.
	markStart = "<!-- nobreai-cockpit:início -->"
	markEnd   = "<!-- nobreai-cockpit:fim -->"

	// hookMarker separa o nobre do evento no comando gravado. O comando tem
	// de ficar igual entre versões do Cockpit: o Codex liga a aprovação ao
	// hash da definição e ignora em silêncio o gancho alterado.
	hookMarker = " hook codex "

	msgNoPaths = "caminhos não configurados"
	msgNoNobre = "não achei o binário nobre (coloque-o ao lado do nobred ou no PATH)"
	msgApprove = "Abra o codex e rode /hooks para aprovar os ganchos do Cockpit."
	msgSkip    = "Codex não encontrado (codex fora do PATH e de ~/.local/bin); pulei"
)

func isHookEvent(ev string) bool {
	for _, e := range hookEvents {
		if e == ev {
			return true
		}
	}
	return false
}

// resolveNobre acha o nobre agora: um caminho que ainda existe vale como
// está; senão procura de novo (o de quando o daemon subiu pode ter sumido
// num make install). "" = não achou.
func (a *Adapter) resolveNobre() string {
	a.nobreMu.Lock()
	defer a.nobreMu.Unlock()
	if cur := a.paths.Nobre; cur != "" {
		if st, err := os.Stat(cur); err == nil && !st.IsDir() {
			return cur
		}
	}
	if found := adapter.FindNobre(a.paths.SearchPATH); found != "" {
		a.paths.Nobre = found
		return found
	}
	return ""
}

// NobreBinary é o nobre atual em disco ("" = não achou), para o monitor.
func (a *Adapter) NobreBinary() string { return a.resolveNobre() }

func pathsSet(p Paths) bool {
	return p.HooksFile != "" && p.RulesFile != "" && p.AgentsFile != "" && p.AgentsOverride != ""
}

// change é uma escrita planejada num arquivo do Codex.
type change struct {
	key, path string
	data      []byte
	remove    bool
	// backup é o conteúdo atual, guardado ao lado antes da escrita: o
	// hooks.json e o AGENTS.md (ou AGENTS.override.md) com conteúdo do
	// usuário. A regra é só do Cockpit e não tem cópia.
	backup     []byte
	plan, done string
}

// apply grava as mudanças na ordem e devolve os backups feitos, na ordem.
func apply(cs []change, now time.Time) (backups []string, err error) {
	for _, c := range cs {
		if len(bytes.TrimSpace(c.backup)) > 0 {
			bak, err := adapter.WriteBackup(c.path+".bak-"+now.Format("20060102150405"), c.backup)
			if err != nil {
				return backups, err
			}
			backups = append(backups, bak)
		}
		if c.remove {
			// O erro do os já cita o caminho.
			if err := os.Remove(c.path); err != nil {
				return backups, err
			}
			continue
		}
		if err := adapter.WriteFileAtomic(c.path, c.data); err != nil {
			return backups, fmt.Errorf("%s: %w", c.path, err)
		}
	}
	return backups, nil
}

// withBackups põe os backups no relatório: Backup fica com o primeiro (o do
// hooks.json, quando houve) e cada um ganha uma linha nas mensagens.
func withBackups(rep adapter.InstallReport, backups []string) adapter.InstallReport {
	if len(backups) > 0 {
		rep.Backup = backups[0]
	}
	for _, b := range backups {
		rep.Messages = append(rep.Messages, "Backup: "+b)
	}
	return rep
}

// report monta o relatório: com write as mudanças já foram gravadas.
func report(cs []change, unchanged []string, write bool) adapter.InstallReport {
	rep := adapter.InstallReport{Changed: []string{}, Messages: append([]string{}, unchanged...)}
	for _, c := range cs {
		if !containsStr(rep.Changed, c.key) {
			rep.Changed = append(rep.Changed, c.key)
		}
		if write {
			rep.Messages = append(rep.Messages, c.done)
		} else {
			rep.Messages = append(rep.Messages, c.plan)
		}
	}
	return rep
}

func containsStr(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// PlanInstall calcula o que Install mudaria, sem escrever nada.
func (a *Adapter) PlanInstall() (adapter.InstallReport, error) { return a.install(false) }

// Install mescla os ganchos do Cockpit no hooks.json (com backup), grava a
// regra de liberação do nobre e põe o bloco de instruções no AGENTS.md ativo
// (com backup se ele tem conteúdo do usuário). O que o usuário tem fica; sem mudança, nada é regravado. Sem codex na
// máquina, pula numa linha.
func (a *Adapter) Install() (adapter.InstallReport, error) { return a.install(true) }

// SetupInstall é o passo do Codex no `nobre setup` (adapter.SetupInstaller):
// grava com o nobre dado ou, com dry, só diz o que gravaria.
func (a *Adapter) SetupInstall(nobre string, dry bool) (adapter.InstallReport, error) {
	if nobre != "" {
		a.nobreMu.Lock()
		a.paths.Nobre = nobre
		a.nobreMu.Unlock()
	}
	return a.install(!dry)
}

// install planeja tudo primeiro e só grava se os três passos deram certo:
// um hooks.json inválido não deixa nada escrito.
func (a *Adapter) install(write bool) (adapter.InstallReport, error) {
	empty := adapter.InstallReport{Changed: []string{}, Messages: []string{}}
	if a.Binary() == "" {
		empty.Messages = append(empty.Messages, msgSkip)
		return empty, nil
	}
	nobre := a.resolveNobre()
	p := a.currentPaths()
	if !pathsSet(p) {
		return empty, errors.New(msgNoPaths)
	}
	if nobre == "" {
		return empty, errors.New(msgNoNobre)
	}
	var cs []change
	var unchanged []string
	for _, plan := range []func(Paths, string) (*change, string, error){planHooks, planRules, planInstructions} {
		c, msg, err := plan(p, nobre)
		if err != nil {
			return empty, err
		}
		if c != nil {
			cs = append(cs, *c)
		} else {
			unchanged = append(unchanged, msg)
		}
	}
	rep := report(cs, unchanged, write)
	if write && len(cs) > 0 {
		backups, err := apply(cs, a.now())
		if err != nil {
			return empty, err
		}
		rep = withBackups(rep, backups)
	}
	rep.Messages = append(rep.Messages, msgApprove)
	return rep, nil
}

func planHooks(p Paths, nobre string) (*change, string, error) {
	root, raw, exists, err := loadHooks(p.HooksFile)
	if err != nil {
		return nil, "", err
	}
	evs, err := mergeHooks(root, nobre)
	if err != nil {
		return nil, "", invalidHooks(p.HooksFile)
	}
	if len(evs) == 0 {
		return nil, "Ganchos do Codex já instalados em " + p.HooksFile + "; nada a alterar.", nil
	}
	c := &change{key: "hooks", path: p.HooksFile, data: encodeHooks(root),
		plan: "Ganchos do Codex seriam gravados em " + p.HooksFile + " (" + strings.Join(evs, ", ") + ").",
		done: "Ganchos do Codex gravados em " + p.HooksFile + " (" + strings.Join(evs, ", ") + ")."}
	if exists {
		c.backup = raw
	}
	return c, "", nil
}

func planRules(p Paths, _ string) (*change, string, error) {
	b, err := os.ReadFile(p.RulesFile)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, "", err
	}
	if err == nil && string(b) == rulesContent {
		return nil, "Regra de liberação do nobre já instalada em " + p.RulesFile + "; nada a alterar.", nil
	}
	return &change{key: "rules", path: p.RulesFile, data: []byte(rulesContent),
		plan: "Regra de liberação do nobre seria gravada em " + p.RulesFile + ".",
		done: "Regra de liberação do nobre gravada em " + p.RulesFile + "."}, "", nil
}

func planInstructions(p Paths, _ string) (*change, string, error) {
	target, err := activeAgentsFile(p)
	if err != nil {
		return nil, "", err
	}
	b, err := os.ReadFile(target)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, "", err
	}
	next, err := withBlock(string(b))
	if err != nil {
		return nil, "", fmt.Errorf("%s: %w", target, err)
	}
	if next == string(b) {
		return nil, "Instruções do Cockpit já instaladas em " + target + "; nada a alterar.", nil
	}
	c := &change{key: "instructions", path: target, data: []byte(next),
		plan: "Instruções do Cockpit seriam gravadas em " + target + ".",
		done: "Instruções do Cockpit gravadas em " + target + "."}
	if userContent(string(b)) {
		c.backup = b
	}
	return c, "", nil
}

// userContent diz se o arquivo de instruções tem algo além do bloco do
// Cockpit: só então vale guardar uma cópia antes de mexer.
func userContent(s string) bool {
	rest, _, err := stripBlocks(s)
	return err != nil || strings.TrimSpace(rest) != ""
}

// ---- remoção ----

// SetupUninstall é o passo do Codex no `nobre setup --remover`
// (adapter.SetupUninstaller): o mesmo que Uninstall.
func (a *Adapter) SetupUninstall(dry bool) (adapter.InstallReport, error) { return a.Uninstall(dry) }

// Uninstall tira só o que é do Cockpit: as entradas de gancho do hooks.json
// (com backup; o arquivo sai se não sobrar nada nele), o arquivo de regra e o
// bloco marcado do AGENTS.md e do AGENTS.override.md (com backup; o arquivo
// sai se só tinha o bloco). Planeja tudo antes de escrever. dry só informa.
func (a *Adapter) Uninstall(dry bool) (adapter.InstallReport, error) {
	empty := adapter.InstallReport{Changed: []string{}, Messages: []string{}}
	p := a.currentPaths()
	if !pathsSet(p) {
		return empty, errors.New(msgNoPaths)
	}
	var cs []change
	var unchanged []string

	root, raw, exists, err := loadHooks(p.HooksFile)
	if err != nil {
		return empty, err
	}
	evs, err := removeHooks(root)
	if err != nil {
		return empty, invalidHooks(p.HooksFile)
	}
	switch {
	case !exists || len(evs) == 0:
		unchanged = append(unchanged, "Nenhum gancho do Cockpit em "+p.HooksFile+"; nada a remover.")
	default:
		// Sem nada além do Cockpit o arquivo sai, a menos que seja um link do
		// usuário (dotfiles): aí o que sobra ({}) é gravado pelo link.
		c := change{key: "hooks", path: p.HooksFile, backup: raw, remove: len(root) == 0 && !isSymlink(p.HooksFile),
			plan: "Tiraria os ganchos do Cockpit de " + p.HooksFile + " (" + strings.Join(evs, ", ") + ").",
			done: "Ganchos do Cockpit tirados de " + p.HooksFile + " (" + strings.Join(evs, ", ") + ")."}
		if !c.remove {
			c.data = encodeHooks(root)
		}
		cs = append(cs, c)
	}

	if _, err := os.Lstat(p.RulesFile); errors.Is(err, os.ErrNotExist) {
		unchanged = append(unchanged, "Regra de liberação do nobre não instalada; nada a remover.")
	} else if err != nil {
		return empty, err
	} else {
		// O arquivo de regra tem o nome do Cockpit: mesmo sendo um link, sai.
		cs = append(cs, change{key: "rules", path: p.RulesFile, remove: true,
			plan: "Removeria " + p.RulesFile + ".", done: "Removido: " + p.RulesFile + "."})
	}

	found := false
	for _, f := range []string{p.AgentsFile, p.AgentsOverride} {
		b, err := os.ReadFile(f)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return empty, err
		}
		next, had, err := withoutBlock(string(b))
		if err != nil {
			return empty, fmt.Errorf("%s: %w", f, err)
		}
		if !had {
			continue
		}
		found = true
		c := change{key: "instructions", path: f, data: []byte(next), backup: userBackup(b, next),
			plan: "Tiraria as instruções do Cockpit de " + f + ".", done: "Instruções do Cockpit tiradas de " + f + "."}
		// Só com o bloco o arquivo sai, a menos que seja um link do usuário.
		if strings.TrimSpace(next) == "" && !isSymlink(f) {
			c.remove, c.data = true, nil
			c.plan, c.done = "Removeria "+f+" (só tinha as instruções do Cockpit).", "Removido: "+f+" (só tinha as instruções do Cockpit)."
		}
		cs = append(cs, c)
	}
	if !found {
		unchanged = append(unchanged, "Instruções do Cockpit não instaladas; nada a remover.")
	}

	rep := report(cs, unchanged, !dry)
	if dry || len(cs) == 0 {
		return rep, nil
	}
	backups, err := apply(cs, a.now())
	if err != nil {
		return empty, err
	}
	return withBackups(rep, backups), nil
}

// userBackup é a cópia do arquivo de instruções antes da remoção do bloco:
// só quando sobra conteúdo do usuário (next, já sem o bloco).
func userBackup(b []byte, next string) []byte {
	if strings.TrimSpace(next) == "" {
		return nil
	}
	return b
}

// isSymlink diz se path é um link simbólico (o usuário pode manter os
// arquivos do Codex num repositório de dotfiles).
func isSymlink(path string) bool {
	st, err := os.Lstat(path)
	return err == nil && st.Mode()&os.ModeSymlink != 0
}
