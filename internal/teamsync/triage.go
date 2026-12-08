package teamsync

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/store"
	"github.com/nobretech/nobreai-cockpit/internal/team/syncproto"
)

var triageSummaryTimeout = 2 * time.Minute

const triageReportTimeout = 15 * time.Second

// Summarizer gera um resumo técnico somente-leitura para um card vindo do
// servidor do time, opcionalmente inspecionando projectDir.
type Summarizer interface {
	Summarize(ctx context.Context, projectDir string, task syncproto.TriageTask) (string, error)
}

// CLISummarizer executa um agente CLI local (claude, agy ou kiro-cli) em modo
// somente-leitura para resumir o card no contexto do repositório local.
type CLISummarizer struct{}

func findLocalAgentBin() (kind, bin string) {
	home, _ := os.UserHomeDir()
	localBin := filepath.Join(home, ".local", "bin")
	for _, k := range []string{"claude", "agy", "kiro-cli"} {
		if p, err := exec.LookPath(k); err == nil {
			return k, p
		}
		cand := filepath.Join(localBin, k)
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return k, cand
		}
	}
	return "", ""
}

func triageAgentEnv() []string {
	var out []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		switch k {
		case "NOBRE_RESUME", "NOBRE_AGENT_PID":
			continue
		}
		out = append(out, kv)
	}
	return out
}

func buildTriagePrompt(projectDir string, task syncproto.TriageTask) string {
	var b strings.Builder
	b.WriteString("Você é o agente do engenheiro no NobreAI Cockpit.\n")
	b.WriteString("Produto acabou de enviar um card atribuído a este engenheiro.\n")
	b.WriteString("IMPORTANTE: Modo SOMENTE LEITURA. NÃO crie, edite ou apague nenhum arquivo e NÃO rode comandos que modifiquem o repositório.\n\n")
	fmt.Fprintf(&b, "Card: %s — %s\n", task.CardKey, task.Title)
	if task.ProjectName != "" {
		fmt.Fprintf(&b, "Projeto: %s\n", task.ProjectName)
	}
	if task.RequestedByName != "" {
		fmt.Fprintf(&b, "Enviado por: %s\n", task.RequestedByName)
	}
	if strings.TrimSpace(task.Goal) != "" {
		fmt.Fprintf(&b, "Objetivo: %s\n", strings.TrimSpace(task.Goal))
	}
	if strings.TrimSpace(task.DoneWhen) != "" {
		fmt.Fprintf(&b, "Pronto quando: %s\n", strings.TrimSpace(task.DoneWhen))
	}
	if len(task.Criteria) > 0 {
		b.WriteString("Critérios de aceite:\n")
		for _, c := range task.Criteria {
			fmt.Fprintf(&b, "- %s\n", c)
		}
	}
	b.WriteString("\nTarefa:\n")
	if projectDir != "" {
		b.WriteString("Faça uma inspeção rápida (somente leitura) no repositório atual para localizar os pontos relevantes e gere um resumo técnico conciso em português do Brasil.\n")
	} else {
		b.WriteString("Gere um resumo técnico conciso em português do Brasil a partir da descrição acima.\n")
	}
	b.WriteString("Estruture em 4 tópicos curtos (máx. 12 linhas no total):\n")
	b.WriteString("- **Resumo**: o que foi pedido em 1 frase\n")
	b.WriteString("- **Arquivos prováveis**: caminhos relevantes (se identificados)\n")
	b.WriteString("- **Abordagem**: passos principais sugeridos\n")
	b.WriteString("- **Dúvidas/Riscos**: pontos que merecem confirmação antes de codar\n")
	return b.String()
}

func (CLISummarizer) Summarize(ctx context.Context, projectDir string, task syncproto.TriageTask) (string, error) {
	kind, bin := findLocalAgentBin()
	if bin == "" {
		return "", errors.New("nenhum agente CLI encontrado (claude, agy ou kiro-cli)")
	}
	workDir := projectDir
	if workDir == "" {
		tmp, err := os.MkdirTemp("", "nobre-triage-*")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(tmp)
		workDir = tmp
	}
	prompt := buildTriagePrompt(projectDir, task)

	var argv []string
	switch kind {
	case "claude":
		argv = []string{bin, "-p", prompt,
			"--output-format", "text",
			"--tools", "Read,Grep,Glob",
			"--permission-mode", "default",
			"--strict-mcp-config",
			"--disable-slash-commands",
			"--no-session-persistence",
			"--settings", `{"disableAllHooks":true}`,
		}
	case "agy":
		argv = []string{bin, "-p", prompt,
			"--output-format", "text",
			"--mode", "plan",
			"--disable-slash-commands",
			"--print-timeout", "110s",
		}
	case "kiro-cli":
		argv = []string{bin, "chat", "--no-interactive", prompt}
	}

	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = workDir
	cmd.Env = triageAgentEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("%s: %s", kind, msg)
	}
	res := strings.TrimSpace(stdout.String())
	if res == "" {
		return "", fmt.Errorf("%s retornou saída vazia", kind)
	}
	return res, nil
}

// pullTriages consulta o servidor do time por novos cards atribuídos a este
// engenheiro e dispara o agente somente-leitura para gerar o resumo.
func (s *Syncer) pullTriages(ctx context.Context, cl *Client, cfg *Config) {
	tasks, err := cl.PendingTriages(ctx)
	if err != nil {
		var he *HTTPError
		if errors.As(err, &he) && he.Status == http.StatusNotFound {
			return // servidor antigo sem rota de triagem
		}
		s.fail(cfg, err)
		return
	}
	if len(tasks) == 0 {
		return
	}
	links, _ := s.St.TeamLinks()
	linkByTeamProj := make(map[int64]store.TeamLink, len(links))
	for _, l := range links {
		linkByTeamProj[l.TeamProjectID] = l
	}
	projs, _ := s.St.ListProjects()
	projPathByID := make(map[int64]string, len(projs))
	for _, p := range projs {
		projPathByID[p.ID] = p.Path
	}

	for _, task := range tasks {
		var projPath, projName string
		projName = task.ProjectName
		if l, ok := linkByTeamProj[task.ProjectID]; ok {
			projPath = projPathByID[l.ProjectID]
			if projName == "" {
				projName = l.TeamProjectName
			}
		}
		_, created, err := s.St.CreateTeamNotificationIfNew(store.TeamNotification{
			TriageID:    task.TriageID,
			CardKey:     task.CardKey,
			ProjectPath: projPath,
			ProjectName: projName,
			Title:       task.Title,
			Goal:        task.Goal,
			DoneWhen:    task.DoneWhen,
			RequestedBy: task.RequestedByName,
			Status:      "summarizing",
			ReceivedAt:  s.now(),
		})
		if err != nil {
			s.logf("time: gravar notificação da triagem %d: %v", task.TriageID, err)
			continue
		}
		if !created {
			continue // já recebido e em andamento/concluído neste dispositivo
		}
		s.changed("team", "notifications")
		_ = cl.UpdateTriage(ctx, task.TriageID, syncproto.TriageUpdate{Status: "summarizing"})

		t := task
		dir := projPath
		clientCopy := &Client{URL: cfg.URL, Token: cfg.Token, HC: s.HC}
		go s.runTriageSummary(clientCopy, dir, t)
	}
}

func (s *Syncer) runTriageSummary(cl *Client, projectDir string, task syncproto.TriageTask) {
	ctx, cancel := context.WithTimeout(context.Background(), triageSummaryTimeout)
	defer cancel()

	sum := s.Summarizer
	if sum == nil {
		sum = CLISummarizer{}
	}
	summary, err := sum.Summarize(ctx, projectDir, task)
	now := s.now()
	// O envio usa um contexto próprio: o do resumo pode ter acabado de expirar.
	sendCtx, sendCancel := context.WithTimeout(context.Background(), triageReportTimeout)
	defer sendCancel()
	if err != nil {
		s.logf("time: resumo da triagem %d (%s) falhou: %v", task.TriageID, task.CardKey, err)
		_ = s.St.UpdateTeamNotification(task.TriageID, "error", "", err.Error(), now)
		s.changed("team", "notifications")
		if err := cl.UpdateTriage(sendCtx, task.TriageID, syncproto.TriageUpdate{Status: "error", Error: err.Error()}); err != nil {
			s.logf("time: enviar erro da triagem %d (%s): %v", task.TriageID, task.CardKey, err)
		}
		return
	}
	_ = s.St.UpdateTeamNotification(task.TriageID, "done", summary, "", now)
	s.changed("team", "notifications")
	if err := cl.UpdateTriage(sendCtx, task.TriageID, syncproto.TriageUpdate{Status: "done", Summary: summary}); err != nil {
		s.logf("time: enviar resumo da triagem %d (%s): %v", task.TriageID, task.CardKey, err)
	}
}
