package codex

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// notReleased são os subcomandos do nobre que as instruções citam mas a regra
// não libera. Todo `nobre <sub>` novo nas instruções tem de entrar na regra
// (agentSubcommands) ou aqui, com o motivo: senão TestInstructionsCommandsDecided falha.
var notReleased = map[string]string{
	// O usuário roda no terminal dele: muda a instalação (ganchos, regra,
	// serviço) e o --remover desfaz tudo.
	"setup": "muda a instalação",
	// Executa qualquer programa: liberado, seria uma saída da área restrita.
	"run": "executa outro programa",
	// Sobe, para e reinicia o nobred.
	"daemon": "controla o daemon",
	// Chamado pelo próprio Codex nos ganchos, nunca pelo agente.
	"hook": "uso interno dos ganchos",
	// Imprime código de shell para o usuário pôr no rc dele.
	"shell-init": "configura o shell do usuário",
	// Registram pasta como projeto e retomam card: o nobred roda git que lê a
	// árvore dessa pasta, e a configuração do repositório (filtro clean) pode
	// fazer o git executar um programa. No Codex pedem aprovação.
	"project": "registra pasta escolhida pelo agente como projeto",
	"resume":  "faz o nobred rodar git na pasta do projeto",
	"start":   "pode registrar o repositório da pasta atual",
}

var (
	nobreSubRe = regexp.MustCompile("\\bnobre ([a-z][a-z-]*)")
	quotedRe   = regexp.MustCompile(`"([^"]+)"`)
)

// ruleSubcommands são os subcomandos liberados no texto da regra gerada.
func ruleSubcommands(t *testing.T) []string {
	t.Helper()
	var rule string
	for _, l := range strings.Split(rulesContent, "\n") {
		if strings.HasPrefix(l, "prefix_rule(") {
			if rule != "" {
				t.Fatalf("mais de uma regra: %q", rulesContent)
			}
			rule = l
		}
	}
	const head = `prefix_rule(pattern=["nobre", [`
	const tail = `]], decision="allow")`
	if !strings.HasPrefix(rule, head) || !strings.HasSuffix(rule, tail) {
		t.Fatalf("regra fora do formato: %q", rule)
	}
	var subs []string
	for _, m := range quotedRe.FindAllStringSubmatch(strings.TrimSuffix(strings.TrimPrefix(rule, head), tail), -1) {
		subs = append(subs, m[1])
	}
	return subs
}

// instructionSubcommands são os subcomandos citados como `nobre <sub>` nas
// instruções gravadas no AGENTS.md.
func instructionSubcommands() map[string]bool {
	out := map[string]bool{}
	for _, m := range nobreSubRe.FindAllStringSubmatch(instructionsContent, -1) {
		out[m[1]] = true
	}
	return out
}

func TestRuleReleasesOnlyAgentSubcommands(t *testing.T) {
	subs := ruleSubcommands(t)
	if !slices.Equal(subs, agentSubcommands) {
		t.Fatalf("regra libera %v, quer %v", subs, agentSubcommands)
	}
	if !slices.IsSorted(agentSubcommands) || len(slices.Compact(slices.Clone(agentSubcommands))) != len(agentSubcommands) {
		t.Fatalf("lista fora de ordem ou repetida: %v", agentSubcommands)
	}
	for _, bad := range []string{"run", "hook", "setup", "daemon", "shell-init"} {
		if slices.Contains(subs, bad) {
			t.Fatalf("regra libera %q", bad)
		}
	}
	used := instructionSubcommands()
	for sub := range used {
		if _, no := notReleased[sub]; !no && !slices.Contains(subs, sub) {
			t.Errorf("as instruções usam nobre %s e a regra não o libera", sub)
		}
	}
	// Nada além do que as instruções usam: cada liberação tem motivo.
	for _, sub := range subs {
		if !used[sub] {
			t.Errorf("regra libera nobre %s, que as instruções não usam", sub)
		}
	}
	// A frase das instruções que explica a regra lista o que ela libera.
	var line string
	for _, l := range strings.Split(instructionsContent, "\n") {
		if strings.Contains(l, "nobreai-cockpit.rules") {
			line = l
		}
	}
	_, list, _ := strings.Cut(line, "os desta página (")
	list, _, _ = strings.Cut(list, ")")
	listed := regexp.MustCompile("`([a-z-]+)`").FindAllStringSubmatch(list, -1)
	var names []string
	for _, m := range listed {
		names = append(names, m[1])
	}
	slices.Sort(names)
	if !slices.Equal(names, agentSubcommands) {
		t.Errorf("as instruções dizem que a regra libera %v, quer %v", names, agentSubcommands)
	}
	if !strings.HasSuffix(rulesContent, "\n") {
		t.Fatalf("regra sem quebra de linha no fim: %q", rulesContent)
	}
}

// TestInstructionsCommandsDecided: todo `nobre <sub>` das instruções foi
// decidido (liberado na regra ou listado em notReleased).
func TestInstructionsCommandsDecided(t *testing.T) {
	for sub := range instructionSubcommands() {
		_, no := notReleased[sub]
		in := slices.Contains(agentSubcommands, sub)
		if no == in {
			t.Errorf("nobre %s: liberado=%v, fora da regra=%v; decida um dos dois", sub, in, no)
		}
	}
	for sub := range notReleased {
		if slices.Contains(agentSubcommands, sub) {
			t.Errorf("nobre %s está liberado e na lista do que não é", sub)
		}
	}
}

// oldBroadRule é a regra da primeira versão, que liberava qualquer nobre.
const oldBroadRule = `prefix_rule(pattern=["nobre"], decision="allow")` + "\n"

func TestOldBroadRuleIsOutdated(t *testing.T) {
	i := newInst(t)
	i.install(t)
	i.write(t, "rules/nobreai-cockpit.rules", oldBroadRule)
	if c := checkOf(t, i.a.Health(), "rules"); c.OK || c.Code != "outdated" {
		t.Fatalf("regra antiga = %+v", c)
	}
	rep := i.install(t)
	if !slices.Equal(rep.Changed, []string{"rules"}) {
		t.Fatalf("Changed = %v, quer só rules", rep.Changed)
	}
	if got := i.read(t, "rules/nobreai-cockpit.rules"); got != rulesContent {
		t.Fatalf("regra depois do setup = %q", got)
	}
	if c := checkOf(t, i.a.Health(), "rules"); !c.OK {
		t.Fatalf("regra nova = %+v", c)
	}
	// A regra é do Cockpit: trocada sem cópia.
	if rep.Backup != "" || i.exists("rules/nobreai-cockpit.rules.bak-20261217150000") {
		t.Fatalf("backup da regra: %q", rep.Backup)
	}
}
