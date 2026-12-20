package domain

import (
	"strings"
	"time"
)

// Content reúne o conteúdo estruturado de um card.
type Content struct {
	Decisions []Decision      `json:"decisions"`
	Files     []EssentialFile `json:"files"`
	Todos     []Todo          `json:"todos"`
	Questions []Question      `json:"questions"`
	// Plan é o plano da entrega; nil quando o card não tem tarefa.
	Plan *Plan `json:"plan"`
}

// Settings são as preferências do usuário, persistidas na tabela settings.
type Settings struct {
	Orchestration         bool            `json:"orchestration"`
	Rules                 map[string]bool `json:"rules"`
	WhereStoppedTTLMin    int             `json:"where_stopped_ttl_min"`
	GraceMin              int             `json:"grace_min"`
	ReminderEditThreshold int             `json:"reminder_edit_threshold"`
	LaunchMode            string          `json:"launch_mode"`
	TerminalCmd           []string        `json:"terminal_cmd"`
	Currency              string          `json:"currency"`
	BRLRate               float64         `json:"brl_rate"`
	IncompleteAction      string          `json:"incomplete_action"` // "ask_agent" ou "mark"
	// PlanWarnPct é o percentual dos limites do plano a partir do qual a sala de controle avisa.
	PlanWarnPct int `json:"plan_warn_pct"`
	// AccountSwitchPct é o percentual de uso do limite da conta do Claude a partir do qual o Cockpit
	// troca para a próxima conta da empresa (0 desliga; senão 50 a 100).
	AccountSwitchPct int `json:"account_switch_pct"`
	// Demo marca o banco de demonstração (nobred --seed-demo): a UI mostra a faixa "Dados de demonstração".
	Demo bool `json:"demo"`
	// AgentCreatesCards: o agente cria card por conta própria; desligado, só quando o usuário pede.
	AgentCreatesCards bool `json:"agent_creates_cards"`
	// InjectPausedCards: o SessionStart lista os cards pausados do repositório.
	InjectPausedCards bool `json:"inject_paused_cards"`
	// MemoryBudgetTokens é o teto de tokens do bloco de memórias injetado na sessão (0 desliga).
	MemoryBudgetTokens int `json:"memory_budget_tokens"`
	// ContextWarnPcts são as faixas (% da janela, crescentes) em que o agente é avisado do tamanho do contexto.
	ContextWarnPcts []int `json:"context_warn_pcts"`
	// BigOutputTokens é o tamanho (tokens) a partir do qual uma saída de ferramenta vira aviso; BigOutputMax
	// é o máximo de avisos desses por sessão (0 desliga).
	BigOutputTokens int `json:"big_output_tokens"`
	BigOutputMax    int `json:"big_output_max"`
	// AgentContextWarnings liga os avisos de contexto e de saída grande ao agente.
	AgentContextWarnings bool `json:"agent_context_warnings"`
	// ModelWindows é a janela de contexto (tokens) por modelo; o que não está aqui usa 200.000
	// (e "[1m]" no nome do modelo, 1.000.000).
	ModelWindows map[string]int `json:"model_windows"`
	// PlanPatterns são os padrões (path.Match, relativos ao projeto) dos arquivos de plano; lista vazia desliga.
	PlanPatterns []string `json:"plan_patterns"`
	// KnowledgeAgent é quem responde as perguntas ao Second Brain: auto (o Claude Code se instalado,
	// senão o Kiro), claude ou kiro.
	KnowledgeAgent string `json:"knowledge_agent"`
	// KnowledgeSweepMinutes é o intervalo entre as varreduras do Confluence (15 a 1440).
	KnowledgeSweepMinutes int `json:"knowledge_sweep_minutes"`
	// KnowledgeMaxPages é o máximo de páginas da curadoria (1 a 20000).
	KnowledgeMaxPages int `json:"knowledge_max_pages"`
	// KnowledgeGoToSource deixa a pergunta ir ao Confluence quando a curadoria tem pouco.
	KnowledgeGoToSource bool `json:"knowledge_go_to_source"`
	// KnowledgeModel é o modelo do agente nas perguntas ("" = o padrão do agente; no Claude, sonnet).
	KnowledgeModel string `json:"knowledge_model"`
	// KnowledgeMaxUSD é o limite de custo por pergunta, só no Claude.
	KnowledgeMaxUSD float64 `json:"knowledge_max_usd"`
	// TerminalSound liga o som das mudanças de estado dos terminais; o volume vai de 0 a 100 e cada
	// estado (implementando, aguardando, concluído) liga e desliga separado.
	TerminalSound        bool `json:"terminal_sound"`
	TerminalSoundVolume  int  `json:"terminal_sound_volume"`
	TerminalSoundWorking bool `json:"terminal_sound_working"`
	TerminalSoundWaiting bool `json:"terminal_sound_waiting"`
	TerminalSoundDone    bool `json:"terminal_sound_done"`
}

// DefaultSettings devolve os padrões do piloto.
func DefaultSettings() Settings {
	return Settings{
		Rules: map[string]bool{
			"goal": true, "where_stopped": true, "essential_file": true,
			"todo_open": true, "how_to_test": true, "no_open_questions": false,
		},
		WhereStoppedTTLMin:    15,
		GraceMin:              15,
		ReminderEditThreshold: 3,
		LaunchMode:            "terminal",
		TerminalCmd:           []string{"x-terminal-emulator", "-e"},
		Currency:              "USD",
		IncompleteAction:      "ask_agent",
		PlanWarnPct:           80,
		AccountSwitchPct:      90,
		AgentCreatesCards:     true,
		InjectPausedCards:     true,
		MemoryBudgetTokens:    1500,
		ContextWarnPcts:       []int{60, 80},
		BigOutputTokens:       15000,
		BigOutputMax:          3,
		AgentContextWarnings:  true,
		ModelWindows:          map[string]int{"claude-opus-5-5": 1000000},
		PlanPatterns:          DefaultPlanPatterns(),
		KnowledgeAgent:        "auto",
		KnowledgeSweepMinutes: 60,
		KnowledgeMaxPages:     2000,
		KnowledgeGoToSource:   true,
		KnowledgeMaxUSD:       0.50,
		// Implementando é o estado mais frequente: começa mudo e liga com um clique.
		TerminalSound:        true,
		TerminalSoundVolume:  60,
		TerminalSoundWorking: false,
		TerminalSoundWaiting: true,
		TerminalSoundDone:    true,
	}
}

type ReadinessItem struct {
	Rule  string `json:"rule"`
	Label string `json:"label"`
	OK    bool   `json:"ok"`
}

type ReadinessResult struct {
	Items []ReadinessItem `json:"items"`
	Met   int             `json:"met"`
	Total int             `json:"total"`
	Ready bool            `json:"ready"`
}

var readinessRules = []struct{ key, label string }{
	{"goal", "Objetivo e “pronto quando” preenchidos"},
	{"where_stopped", "“Onde parei” atualizado"},
	{"essential_file", "Pelo menos 1 arquivo essencial com motivo"},
	{"todo_open", "Lista “Falta” não está vazia"},
	{"how_to_test", "“Como testar” preenchido"},
	{"no_open_questions", "Nenhuma pergunta em aberto sem resposta"},
}

// Readiness avalia se o card está pronto para handoff. live indica sessão viva;
// lastEdit é o instante da última edição de arquivo registrada para o card.
func Readiness(c Card, ct Content, live bool, lastEdit *time.Time, s Settings, now time.Time) ReadinessResult {
	var r ReadinessResult
	for _, rule := range readinessRules {
		if !s.Rules[rule.key] {
			continue
		}
		var ok bool
		switch rule.key {
		case "goal":
			ok = c.Goal != "" && c.DoneWhen != ""
		case "where_stopped":
			ok = whereStoppedOK(c, live, lastEdit, s, now)
		case "essential_file":
			for _, f := range ct.Files {
				if f.Why != "" {
					ok = true
					break
				}
			}
		case "todo_open":
			ok = ct.Plan.Open() > 0
			for _, t := range ct.Todos {
				if !t.Done {
					ok = true
					break
				}
			}
		case "how_to_test":
			ok = c.HowToTest != ""
		case "no_open_questions":
			// Pergunta para produto não segura a retomada.
			ok = true
			for _, q := range ct.Questions {
				if q.OpenForYou() {
					ok = false
					break
				}
			}
		}
		r.Items = append(r.Items, ReadinessItem{Rule: rule.key, Label: rule.label, OK: ok})
		r.Total++
		if ok {
			r.Met++
		}
	}
	r.Ready = r.Met == r.Total
	return r
}

func whereStoppedOK(c Card, live bool, lastEdit *time.Time, s Settings, now time.Time) bool {
	if c.WhereStoppedAt == nil || strings.TrimSpace(c.WhereStopped) == "" {
		return false
	}
	if live {
		return now.Sub(*c.WhereStoppedAt) <= time.Duration(s.WhereStoppedTTLMin)*time.Minute
	}
	return lastEdit == nil || !lastEdit.After(*c.WhereStoppedAt)
}
