// Package runner executa uma etapa isolada com orçamento e autorização.
package runner

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/nobretech/nobreai-cockpit/internal/store"
	"go.opentelemetry.io/otel/trace"
)

type Capabilities struct{ Isolated, Structured, Bounded bool }
type StepRequest struct {
	Route                                               store.RouteReservation
	Run, Attempt, Maximum                               int64
	Card, Step, Revision, Prompt, Model, Account, Group string
	Deadline                                            time.Time
}
type ExecEvent struct {
	Sequence                        int
	Kind, Origin, Summary, Revision string
	MicroUSD                        int64
}
type ExecutionProvider interface {
	Kind() string
	Name() string
	Capabilities() Capabilities
	Run(context.Context, StepRequest) (<-chan ExecEvent, error)
}

var ErrBeforeStart = errors.New("falha antes da partida")
var ErrUncertain = errors.New("resultado incerto, reconciliar antes de repetir")
var ErrBlocked = errors.New("execução sem autorização, isolamento ou limite verificável")

type Runner struct {
	Store  *store.Store
	Tracer trace.Tracer
	// Resolve novamente o acesso da conta e as regras do projeto no despacho.
	Authorize func(context.Context, StepRequest, string) error
}

func (r Runner) Execute(ctx context.Context, p ExecutionProvider, q StepRequest) (string, error) {
	caps := p.Capabilities()
	if !caps.Isolated || !caps.Structured || !caps.Bounded || r.Authorize == nil || q.Card == "" || q.Revision == "" || q.Deadline.IsZero() {
		return "", ErrBlocked
	}
	ctx, cancel := context.WithDeadline(ctx, q.Deadline)
	defer cancel()
	if e := ctx.Err(); e != nil {
		return "", e
	}
	if e := r.Authorize(ctx, q, p.Name()); e != nil {
		return "", e
	}
	windows, e := r.Store.LatestPlanLimitsFor(p.Name(), q.Account, q.Group)
	if e != nil {
		return "", e
	}
	for _, w := range windows {
		if w.Expired || w.UsedPct >= 100 || w.ResetsAt != nil && !w.ResetsAt.After(time.Now()) {
			return "", ErrBlocked
		}
	}
	ctx, step := r.Tracer.Start(ctx, "orch.step")
	defer step.End()
	q.Attempt, e = r.Store.ReserveRoute(q.Run, q.Step, q.Maximum, q.Route)
	if e != nil {
		return "", e
	}
	ctx, attempt := r.Tracer.Start(ctx, "orch.attempt")
	defer attempt.End()
	events, e := p.Run(ctx, q)
	if e != nil {
		// Run só devolve erro síncrono quando não houve partida.
		if err := r.Store.Meter(q.Attempt, p.Name(), "no-start", 0, true); err != nil {
			return "", err
		}
		return "", errors.Join(ErrBeforeStart, e)
	}
	seen := map[int]ExecEvent{}
	var result string
	var total int64
	var measured, terminal bool
	for {
		select {
		case <-ctx.Done():
			return "", errors.Join(ctx.Err(), ErrUncertain)
		case ev, ok := <-events:
			if !ok {
				if !terminal || result == "" {
					return "", ErrUncertain
				}
				if measured {
					if e = r.Store.Meter(q.Attempt, p.Name(), "final", total, true); e != nil {
						return "", e
					}
				}
				return result, nil
			}
			if prev, ok := seen[ev.Sequence]; ok && prev == ev {
				continue
			}
			if terminal || ev.Sequence != len(seen)+1 {
				return "", ErrUncertain
			}
			seen[ev.Sequence] = ev
			switch ev.Kind {
			case "usage":
				total = ev.MicroUSD
				measured = true
				if ev.Origin == "" {
					return "", ErrUncertain
				}
				if e = r.Store.Meter(q.Attempt, p.Name(), "usage:"+ev.Origin, total, false); e != nil {
					return "", e
				}
				if total > q.Maximum {
					return "", store.ErrBudget
				}
			case "artifact":
				if ev.Revision != q.Revision || strings.TrimSpace(ev.Summary) == "" || result != "" {
					return "", ErrUncertain
				}
				result = ev.Summary
			case "done":
				terminal = true
			default:
				return "", ErrUncertain
			}
		}
	}
}
