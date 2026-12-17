package codex

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/adapter"
)

// hookEvents são os eventos do Codex que o Cockpit escuta.
var hookEvents = []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "PostModelRequest", "Stop", "SessionEnd"}

const (
	// rulesName é o arquivo de regra do Cockpit em <Home>/rules.
	rulesName = "nobreai-cockpit.rules"
	// rulesContent libera o comando nobre para rodar fora da área restrita
	// do Codex (o shell do agente não alcança o nobred de dentro dela).
	rulesContent = `prefix_rule(pattern=["nobre"], decision="allow")` + "\n"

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

// instructionsContent são as instruções do nobre para o Codex, gravadas
// entre os marcadores no AGENTS.md global.
//
//go:embed instructions.md
var instructionsContent string

// instructionsBlock é o bloco do Cockpit inteiro, marcadores inclusive.
func instructionsBlock() string { return markStart + "\n" + instructionsContent + markEnd + "\n" }

var (
	errInvalidHooks = errors.New("não é um JSON válido de ganchos do Codex; nada foi alterado")
	errBrokenBlock  = errors.New("o bloco do Cockpit tem o marcador de início sem o de fim; nada foi alterado")
)

func isHookEvent(ev string) bool {
	for _, e := range hookEvents {
		if e == ev {
			return true
		}
	}
	return false
}

// ---- hooks.json ----

// isOurs reconhece um comando de gancho do Cockpit: "<...>/nobre hook codex <Evento>".
func isOurs(cmd string) bool {
	i := strings.Index(cmd, hookMarker)
	return i >= 0 && adapter.IsNobreBinary(cmd[:i])
}

// hookEntry é a entrada do Cockpit para o evento: só type e command, sem
// timeout nem matcher, para a definição (e a aprovação) não mudar à toa.
func hookEntry(nobre, ev string) map[string]any {
	return map[string]any{"hooks": []any{map[string]any{
		"type": "command", "command": adapter.QuoteCommandBin(nobre) + hookMarker + ev,
	}}}
}

// loadHooks lê o hooks.json. Arquivo ausente ou vazio vira {}; JSON inválido
// vira erro que cita o arquivo.
func loadHooks(path string) (root map[string]any, raw []byte, exists bool, err error) {
	raw, err = os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]any{}, nil, false, nil
	}
	if err != nil {
		return nil, nil, false, err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return map[string]any{}, raw, true, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&root); err != nil || root == nil || dec.More() {
		return nil, raw, true, invalidHooks(path)
	}
	return root, raw, true, nil
}

func invalidHooks(path string) error { return fmt.Errorf("%s %w", path, errInvalidHooks) }

// hooksOf devolve root["hooks"] (nil se ausente); erro se não for objeto.
func hooksOf(root map[string]any) (map[string]any, error) {
	v, present := root["hooks"]
	if !present || v == nil {
		return nil, nil
	}
	h, ok := v.(map[string]any)
	if !ok {
		return nil, errInvalidHooks
	}
	return h, nil
}

// entriesOf devolve a lista do evento; erro se não for lista.
func entriesOf(hooks map[string]any, ev string) ([]any, error) {
	cur, present := hooks[ev]
	if !present || cur == nil {
		return nil, nil
	}
	entries, ok := cur.([]any)
	if !ok {
		return nil, errInvalidHooks
	}
	return entries, nil
}

// ourCommands lista os comandos do Cockpit nas entradas, na ordem.
func ourCommands(entries []any) []string {
	var out []string
	for _, e := range entries {
		m, _ := e.(map[string]any)
		hs, _ := m["hooks"].([]any)
		for _, h := range hs {
			hm, _ := h.(map[string]any)
			if c, _ := hm["command"].(string); isOurs(c) {
				out = append(out, c)
			}
		}
	}
	return out
}

// stripOurs tira os ganchos do Cockpit das entradas. Entradas que ficam sem
// ganchos somem; as do usuário ficam como estavam.
func stripOurs(entries []any) []any {
	out := make([]any, 0, len(entries))
	for _, e := range entries {
		m, ok := e.(map[string]any)
		if !ok {
			out = append(out, e)
			continue
		}
		hs, ok := m["hooks"].([]any)
		if !ok {
			out = append(out, e)
			continue
		}
		kept := make([]any, 0, len(hs))
		for _, h := range hs {
			if hm, ok := h.(map[string]any); ok {
				if c, _ := hm["command"].(string); isOurs(c) {
					continue
				}
			}
			kept = append(kept, h)
		}
		switch {
		case len(kept) == len(hs):
			out = append(out, e)
		case len(kept) > 0:
			cp := make(map[string]any, len(m))
			for k, v := range m {
				cp[k] = v
			}
			cp["hooks"] = kept
			out = append(out, cp)
		}
	}
	return out
}

// mergeHooks põe a entrada do Cockpit em cada evento e devolve os eventos
// alterados; root é modificado. Um evento com exatamente um gancho nosso, já
// com o comando certo, fica como está (mesmo que o usuário tenha mexido nos
// outros campos dele).
func mergeHooks(root map[string]any, nobre string) ([]string, error) {
	hooks, err := hooksOf(root)
	if err != nil {
		return nil, err
	}
	if hooks == nil {
		hooks = map[string]any{}
	}
	var changed []string
	for _, ev := range hookEvents {
		entries, err := entriesOf(hooks, ev)
		if err != nil {
			return nil, err
		}
		want := adapter.QuoteCommandBin(nobre) + hookMarker + ev
		if cmds := ourCommands(entries); len(cmds) == 1 && cmds[0] == want {
			continue
		}
		hooks[ev] = append(stripOurs(entries), hookEntry(nobre, ev))
		changed = append(changed, ev)
	}
	if len(changed) > 0 {
		root["hooks"] = hooks
	}
	return changed, nil
}

// removeHooks tira os ganchos do Cockpit de todos os eventos e devolve os
// eventos alterados, em ordem; eventos e "hooks" que ficam vazios saem.
func removeHooks(root map[string]any) ([]string, error) {
	hooks, err := hooksOf(root)
	if err != nil || hooks == nil {
		return nil, err
	}
	var changed []string
	for ev, cur := range hooks {
		entries, ok := cur.([]any)
		if !ok || len(ourCommands(entries)) == 0 {
			continue
		}
		changed = append(changed, ev)
		if kept := stripOurs(entries); len(kept) > 0 {
			hooks[ev] = kept
		} else {
			delete(hooks, ev)
		}
	}
	sort.Strings(changed)
	if len(changed) > 0 && len(hooks) == 0 {
		delete(root, "hooks")
	}
	return changed, nil
}

// inspectHooks confere os ganchos instalados: eventos sem gancho do Cockpit,
// eventos com mais de um e os nobres citados (sem repetição, na ordem).
func inspectHooks(root map[string]any) (missing []string, extra bool, bins []string, err error) {
	hooks, err := hooksOf(root)
	if err != nil {
		return nil, false, nil, err
	}
	seen := map[string]bool{}
	for _, ev := range hookEvents {
		entries, err := entriesOf(hooks, ev)
		if err != nil {
			return nil, false, nil, err
		}
		cmds := ourCommands(entries)
		switch {
		case len(cmds) == 0:
			missing = append(missing, ev)
		case len(cmds) > 1:
			extra = true
		}
		for _, c := range cmds {
			b := adapter.UnquoteCommandBin(c[:strings.Index(c, hookMarker)])
			if !seen[b] {
				seen[b] = true
				bins = append(bins, b)
			}
		}
	}
	return missing, extra, bins, nil
}

// encodeHooks é o hooks.json com recuo de dois espaços e sem escapar &, < e >.
func encodeHooks(root map[string]any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(root)
	return buf.Bytes()
}

// ---- AGENTS.md ----

// activeAgentsFile é o arquivo global de instruções que o Codex lê:
// AGENTS.override.md se existe e não é vazio (só espaços conta como vazio),
// senão AGENTS.md.
func activeAgentsFile(p Paths) (string, error) {
	b, err := os.ReadFile(p.AgentsOverride)
	switch {
	case err == nil && len(bytes.TrimSpace(b)) > 0:
		return p.AgentsOverride, nil
	case err == nil || errors.Is(err, os.ErrNotExist):
		return p.AgentsFile, nil
	default:
		return "", err
	}
}

// blockEnd é o fim do bloco que começa em i (o marcador de fim e a quebra de
// linha seguinte); -1 = sem marcador de fim.
func blockEnd(s string, i int) int {
	j := strings.Index(s[i:], markEnd)
	if j < 0 {
		return -1
	}
	end := i + j + len(markEnd)
	if strings.HasPrefix(s[end:], "\r\n") {
		end += 2
	} else if strings.HasPrefix(s[end:], "\n") {
		end++
	}
	return end
}

// stripBlocks tira todos os blocos do Cockpit de s; pos é onde estava o
// primeiro (-1 = nenhum). Início sem fim é erro: nunca corta até o fim do
// arquivo.
func stripBlocks(s string) (string, int, error) {
	pos := -1
	for {
		i := strings.Index(s, markStart)
		if i < 0 {
			return s, pos, nil
		}
		end := blockEnd(s, i)
		if end < 0 {
			return "", -1, errBrokenBlock
		}
		s = s[:i] + s[end:]
		if pos < 0 {
			pos = i
		}
	}
}

// currentBlock devolve o primeiro bloco do Cockpit em s, marcadores inclusive.
func currentBlock(s string) (string, bool, error) {
	i := strings.Index(s, markStart)
	if i < 0 {
		return "", false, nil
	}
	end := blockEnd(s, i)
	if end < 0 {
		return "", false, errBrokenBlock
	}
	return s[i:end], true, nil
}

// withBlock põe o bloco atual em s: no lugar do antigo, se havia, ou no fim,
// separado do texto do usuário por uma linha em branco.
func withBlock(s string) (string, error) {
	stripped, pos, err := stripBlocks(s)
	if err != nil {
		return "", err
	}
	if pos >= 0 {
		return stripped[:pos] + instructionsBlock() + stripped[pos:], nil
	}
	if stripped == "" {
		return instructionsBlock(), nil
	}
	if !strings.HasSuffix(stripped, "\n") {
		stripped += "\n"
	}
	return stripped + "\n" + instructionsBlock(), nil
}

// withoutBlock tira os blocos do Cockpit de s e, se o bloco estava no fim, a
// linha em branco que withBlock pôs antes dele.
func withoutBlock(s string) (string, bool, error) {
	stripped, pos, err := stripBlocks(s)
	if err != nil || pos < 0 {
		return s, false, err
	}
	if pos == len(stripped) && strings.HasSuffix(stripped, "\n\n") {
		stripped = stripped[:len(stripped)-1]
	}
	return stripped, true, nil
}

// ---- instalação ----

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
	// backup é o conteúdo atual, guardado ao lado antes da escrita (só o
	// hooks.json, que é do usuário).
	backup     []byte
	plan, done string
}

// apply grava as mudanças na ordem e devolve o backup feito.
func apply(cs []change, now time.Time) (backup string, err error) {
	for _, c := range cs {
		if len(bytes.TrimSpace(c.backup)) > 0 {
			if backup, err = adapter.WriteBackup(c.path+".bak-"+now.Format("20060102150405"), c.backup); err != nil {
				return "", err
			}
		}
		if c.remove {
			err = os.Remove(c.path)
		} else {
			err = adapter.WriteFileAtomic(c.path, c.data)
		}
		if err != nil {
			return backup, fmt.Errorf("%s: %w", c.path, err)
		}
	}
	return backup, nil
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
// regra de liberação do nobre e põe o bloco de instruções no AGENTS.md ativo.
// O que o usuário tem fica; sem mudança, nada é regravado. Sem codex na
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
		bak, err := apply(cs, a.now())
		if err != nil {
			return empty, err
		}
		if rep.Backup = bak; bak != "" {
			rep.Messages = append(rep.Messages, "Backup: "+bak)
		}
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
		return nil, "", fmt.Errorf("%s: %w", p.RulesFile, err)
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
		return nil, "", fmt.Errorf("%s: %w", p.AgentsOverride, err)
	}
	b, err := os.ReadFile(target)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, "", fmt.Errorf("%s: %w", target, err)
	}
	next, err := withBlock(string(b))
	if err != nil {
		return nil, "", fmt.Errorf("%s: %w", target, err)
	}
	if next == string(b) {
		return nil, "Instruções do Cockpit já instaladas em " + target + "; nada a alterar.", nil
	}
	return &change{key: "instructions", path: target, data: []byte(next),
		plan: "Instruções do Cockpit seriam gravadas em " + target + ".",
		done: "Instruções do Cockpit gravadas em " + target + "."}, "", nil
}

// ---- remoção ----

// SetupUninstall é o passo do Codex no `nobre setup --remover`
// (adapter.SetupUninstaller): o mesmo que Uninstall.
func (a *Adapter) SetupUninstall(dry bool) (adapter.InstallReport, error) { return a.Uninstall(dry) }

// Uninstall tira só o que é do Cockpit: as entradas de gancho do hooks.json
// (com backup; o arquivo sai se não sobrar nada nele), o arquivo de regra e o
// bloco marcado do AGENTS.md e do AGENTS.override.md (o arquivo sai se só
// tinha o bloco). Planeja tudo antes de escrever. dry só informa.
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
		c := change{key: "hooks", path: p.HooksFile, backup: raw, remove: len(root) == 0,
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
		return empty, fmt.Errorf("%s: %w", p.RulesFile, err)
	} else {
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
			return empty, fmt.Errorf("%s: %w", f, err)
		}
		next, had, err := withoutBlock(string(b))
		if err != nil {
			return empty, fmt.Errorf("%s: %w", f, err)
		}
		if !had {
			continue
		}
		found = true
		c := change{key: "instructions", path: f, data: []byte(next),
			plan: "Tiraria as instruções do Cockpit de " + f + ".", done: "Instruções do Cockpit tiradas de " + f + "."}
		if strings.TrimSpace(next) == "" {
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
	bak, err := apply(cs, a.now())
	if err != nil {
		return empty, err
	}
	if rep.Backup = bak; bak != "" {
		rep.Messages = append(rep.Messages, "Backup: "+bak)
	}
	return rep, nil
}
