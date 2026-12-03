package knowledge

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/domain"
)

// A agenda do Sweeper: o laço (Run), os pedidos (Trigger) e quando vem a
// próxima varredura. O que uma varredura faz está em sweep.go.

// refused dá ErrAuth quando há login mas a conexão está token_recusado: até
// um login novo (a Tarefa 10 volta a conexão para ok), nada vai ao
// Confluence e nenhuma varredura é registrada. Sem login não recusa: a
// varredura roda e fica sem_credencial.
func (s *Sweeper) refused() error {
	if _, _, err := s.source(); err != nil {
		return nil
	}
	c, err := s.St.GetKnowledgeConnection()
	if err != nil {
		return err
	}
	if c.State == connRefused {
		return ErrAuth
	}
	return nil
}

// Trigger pede uma varredura na hora: scope "" é tudo; senão, o id do item
// em texto. Sem nenhuma rodando, cria a linha rodando, entrega ao laço (Run),
// que a roda assim que puder, e a devolve.
//
// Com uma rodando, devolve essa (R7) e guarda o pedido, que o laço roda logo
// depois dela, a menos que ela já o cubra:
//   - a completa cobre um pedido de tudo, e cobre o de um item enquanto não
//     leu a lista de itens (o item entra nela);
//   - a do próprio item cobre o pedido dele.
//
// Um pedido de tudo guardado absorve os de item. O pedido não espera o
// backoff nem o Retry-After: é o usuário pedindo. Com o token recusado dá
// ErrAuth, sem criar linha. Precisa do Run no ar para a linha sair de
// rodando.
func (s *Sweeper) Trigger(scope string) (domain.KnowledgeSweep, error) {
	if err := s.refused(); err != nil {
		return domain.KnowledgeSweep{}, err
	}
	sw, running, err := s.St.StartSweep(scope, s.now())
	if err != nil {
		return sw, err
	}
	if running {
		s.enqueue(scope, sw)
		return sw, nil
	}
	s.mu.Lock()
	s.pending = &sw
	wake := s.wake
	s.mu.Unlock()
	if wake != nil {
		wake()
	}
	return sw, nil
}

// SweepOnce roda uma varredura agora e devolve como ela terminou. Se já há
// uma rodando, devolve essa (ainda rodando) e guarda o pedido como o
// Trigger. Com o token recusado dá ErrAuth, sem criar linha.
func (s *Sweeper) SweepOnce(ctx context.Context, scope string) (domain.KnowledgeSweep, error) {
	sw, _, err := s.start(ctx, scope)
	return sw, err
}

func (s *Sweeper) start(ctx context.Context, scope string) (sw domain.KnowledgeSweep, ran bool, err error) {
	if err := s.refused(); err != nil {
		return sw, false, err
	}
	sw, running, err := s.St.StartSweep(scope, s.now())
	if err != nil {
		return sw, false, err
	}
	if running {
		s.enqueue(scope, sw)
		return sw, false, nil
	}
	return s.run(ctx, sw), true, nil
}

// enqueue guarda o pedido feito com running rodando, se ela não o cobre.
func (s *Sweeper) enqueue(scope string, running domain.KnowledgeSweep) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case running.Scope == "" && (scope == "" || s.listed != running.ID):
		return
	case running.Scope == scope:
		return
	}
	if s.queued == nil {
		s.queued = map[string]bool{}
	}
	if scope == "" {
		s.queued = map[string]bool{"": true}
		return
	}
	if !s.queued[""] {
		s.queued[scope] = true
	}
}

// listing marca que a varredura vai ler a lista de itens agora: um pedido
// guardado antes disso entra nela. Chamado antes do ListInterests, para que
// o item criado antes de um Trigger nunca fique de fora sem ir para a fila.
func (s *Sweeper) listing(sw domain.KnowledgeSweep) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listed = sw.ID
	if sw.Scope == "" {
		s.queued = nil
		return
	}
	delete(s.queued, sw.Scope)
}

// takeQueued tira o próximo pedido guardado: tudo antes, depois os itens
// pela ordem do id em texto.
func (s *Sweeper) takeQueued() (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.queued) == 0 {
		return "", false
	}
	scope := ""
	if !s.queued[""] {
		keys := make([]string, 0, len(s.queued))
		for k := range s.queued {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		scope = keys[0]
	}
	delete(s.queued, scope)
	return scope, true
}

// Run é o laço do daemon. Acorda a cada minuto (ou antes, num Trigger) e:
//   - roda o pedido do Trigger, e depois os pedidos guardados durante ela;
//   - varre tudo quando a anterior fechou parcial por leituras e andou (na
//     hora) ou por um 429 longo (depois do Retry-After), quando ficou sem
//     conexão e o backoff passou (30 s, 60 s… até 30 min), ou quando passou
//     knowledge_sweep_minutes desde o fim da última completa.
//
// Ao subir, se a última completa fechou parcial, sem conexão ou com erro (o
// Cockpit reiniciou), varre na hora; senão espera o intervalo dela. Com o
// token recusado não varre. Para quando o ctx acaba.
func (s *Sweeper) Run(ctx context.Context) {
	if err := s.resume(); err != nil {
		s.logf("conhecimento: lendo a última varredura: %v", err)
	}
	for ctx.Err() == nil {
		if sw, ok := s.takePending(); ok {
			s.run(ctx, sw)
			continue
		}
		if scope, ok := s.takeQueued(); ok {
			_, ran, err := s.start(ctx, scope)
			if err != nil {
				s.logf("conhecimento: agendador: %v", err)
			}
			if !ran {
				// Outra rodando: o start devolveu o pedido à fila.
				s.pause(ctx, tickEvery)
			}
			continue
		}
		wait, err := s.untilDue()
		if err != nil {
			s.logf("conhecimento: agendador: %v", err)
			wait = tickEvery
		}
		if wait <= 0 {
			_, ran, err := s.start(ctx, "")
			if err != nil {
				s.logf("conhecimento: agendador: %v", err)
			}
			if ran {
				continue
			}
			// Nada rodou (erro, ou outra varredura rodando): espera o minuto.
			wait = tickEvery
		}
		s.pause(ctx, min(wait, tickEvery))
	}
}

// resume põe a agenda da subida: a última completa que não terminou bem
// pede uma varredura na hora.
func (s *Sweeper) resume() error {
	last, err := s.lastFull(false)
	if err != nil || last == nil {
		return err
	}
	switch last.Status {
	case sweepPartial, sweepOffline, sweepError:
		now := s.now()
		s.mu.Lock()
		s.retryAt = &now
		s.mu.Unlock()
	}
	return nil
}

// lastFull é a última varredura completa (scope "") já terminada (só as ok,
// com okOnly), ou nil.
func (s *Sweeper) lastFull(okOnly bool) (*domain.KnowledgeSweep, error) {
	l, err := s.St.ListSweeps(sweepsLookback)
	if err != nil {
		return nil, err
	}
	for _, sw := range l {
		if sw.Scope == "" && sw.Status != sweepRunning && (!okOnly || sw.Status == sweepOK) {
			return &sw, nil
		}
	}
	return nil, nil
}

func (s *Sweeper) takePending() (domain.KnowledgeSweep, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending == nil {
		return domain.KnowledgeSweep{}, false
	}
	sw := *s.pending
	s.pending = nil
	return sw, true
}

// untilDue diz quanto falta para a próxima completa (≤ 0 = agora).
func (s *Sweeper) untilDue() (time.Duration, error) {
	if err := s.refused(); errors.Is(err, ErrAuth) {
		return tickEvery, nil
	} else if err != nil {
		return 0, err
	}
	now := s.now()
	s.mu.Lock()
	retry := s.retryAt
	s.mu.Unlock()
	if retry != nil {
		return retry.Sub(now), nil
	}
	last, err := s.lastFull(false)
	if err != nil {
		return 0, err
	}
	if last == nil || last.FinishedAt == nil {
		return 0, nil
	}
	set, err := s.St.GetSettings()
	if err != nil {
		return 0, err
	}
	return last.FinishedAt.Add(sweepInterval(set)).Sub(now), nil
}

func sweepInterval(set domain.Settings) time.Duration {
	m := set.KnowledgeSweepMinutes
	if m <= 0 {
		m = domain.DefaultSettings().KnowledgeSweepMinutes
	}
	return time.Duration(min(max(m, 15), 1440)) * time.Minute
}

// pause espera d, ou até um Trigger pôr um pedido na fila.
func (s *Sweeper) pause(ctx context.Context, d time.Duration) {
	wctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.mu.Lock()
	if s.pending != nil {
		s.mu.Unlock()
		return
	}
	s.wake = cancel
	s.mu.Unlock()
	s.sleep(wctx, d)
	s.mu.Lock()
	s.wake = nil
	s.mu.Unlock()
}

// backoff é a espera depois de n falhas de conexão seguidas: 30 s, 60 s,
// 2 min… até 30 min.
func backoff(n int) time.Duration {
	d := BackoffMin
	for i := 1; i < n && d < BackoffMax; i++ {
		d *= 2
	}
	return min(d, BackoffMax)
}

// reschedule ajusta a agenda pelo fim da varredura. retryIn é a espera da
// próxima completa quando ela vem antes do intervalo (parcial que andou: na
// hora; 429 longo: o Retry-After); nil = o intervalo. Sem conexão espera o
// backoff. Uma de item que deu certo não adia a completa que estava marcada.
func (s *Sweeper) reschedule(sw *domain.KnowledgeSweep, retryIn *time.Duration, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case sw.Status == sweepOffline:
		s.failures++
		t := now.Add(backoff(s.failures))
		s.retryAt = &t
		return
	case sw.Status == sweepOK || sw.Status == sweepPartial:
		s.failures = 0
	}
	switch {
	case retryIn != nil:
		t := now.Add(*retryIn)
		s.retryAt = &t
	case sw.Scope == "":
		s.retryAt = nil
	}
}
