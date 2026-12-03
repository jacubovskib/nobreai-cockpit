package knowledge

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// Runner roda o agente da pergunta: argv na pasta dir com o ambiente env.
// exit é o código de saída (-1 se morto por sinal). err é a falha para rodar
// ou o fim do ctx; uma saída diferente de 0 não é err.
type Runner interface {
	Run(ctx context.Context, argv []string, dir string, env []string) (stdout, stderr []byte, exit int, err error)
}

const (
	// maxStdout e maxStderr são quanto da saída é lido; o resto é descartado
	// sem parar de ler, para o processo nunca travar no pipe cheio. No
	// stream-json do Kiro, a runFinished (a resposta) e o metadata (os
	// créditos) vêm no fim: uma saída maior que maxStdout os perderia, e a
	// pergunta terminaria "fora do formato". As saídas reais da Tarefa 15
	// tinham de 42 a 60 KB.
	maxStdout = 1 << 20
	maxStderr = 64 << 10
	// pipeWait é quanto o Run espera os pipes fecharem depois do fim do
	// processo (um filho em segundo plano pode segurá-los).
	pipeWait = 2 * time.Second
)

// ExecRunner roda o agente num grupo de processos próprio (Setpgid). Com o
// ctx encerrado (cancelar, tempo esgotado, desligamento), mata o grupo
// inteiro; no fim normal, também mata o que sobrou dele.
type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, argv []string, dir string, env []string) ([]byte, []byte, int, error) {
	if len(argv) == 0 {
		return nil, nil, -1, errors.New("comando vazio")
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir, cmd.Env = dir, env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return killGroup(cmd) }
	cmd.WaitDelay = pipeWait
	out, errOut := &capBuffer{max: maxStdout}, &capBuffer{max: maxStderr}
	cmd.Stdout, cmd.Stderr = out, errOut
	if err := cmd.Start(); err != nil {
		return nil, nil, -1, err
	}
	werr := cmd.Wait()
	_ = killGroup(cmd)
	exit := cmd.ProcessState.ExitCode()
	if err := ctx.Err(); err != nil {
		return out.Bytes(), errOut.Bytes(), exit, err
	}
	var ee *exec.ExitError
	if werr != nil && !errors.As(werr, &ee) && !errors.Is(werr, exec.ErrWaitDelay) {
		return out.Bytes(), errOut.Bytes(), exit, werr
	}
	return out.Bytes(), errOut.Bytes(), exit, nil
}

// killGroup manda SIGKILL ao grupo do processo (pgid = pid, pelo Setpgid).
func killGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}

// capBuffer guarda até max bytes e descarta o resto, sempre aceitando a
// escrita.
type capBuffer struct {
	max int
	buf bytes.Buffer
}

func (c *capBuffer) Write(p []byte) (int, error) {
	if room := c.max - c.buf.Len(); room > 0 {
		c.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

func (c *capBuffer) Bytes() []byte { return c.buf.Bytes() }

// AgentEnv é o ambiente do agente da pergunta: o do daemon sem PATH,
// NOBRE_RESUME e NOBRE_AGENT_PID (que ligariam o agente a um card ou processo
// errado), mais PATH=path. Repete o filtro do terminalEnv da API, que este
// pacote não pode importar.
func AgentEnv(environ []string, path string) []string {
	env := make([]string, 0, len(environ)+1)
	for _, kv := range environ {
		k, _, _ := strings.Cut(kv, "=")
		switch k {
		case "PATH", "NOBRE_RESUME", "NOBRE_AGENT_PID":
			continue
		}
		env = append(env, kv)
	}
	return append(env, "PATH="+path)
}
