package orchestrator

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	Ready       = "ready"
	Running     = "running"
	Waiting     = "waiting"
	Paused      = "paused"
	Reconciling = "reconciling"
	Completed   = "completed"
	Cancelled   = "cancelled"
)

var ErrTransition = errors.New("ação incompatível com a etapa ou versão atual")

type Delivery struct {
	Summary string            `json:"summary"`
	Outcome string            `json:"outcome"`
	Target  string            `json:"target,omitempty"`
	Files   map[string]string `json:"files,omitempty"`
}
type Record struct {
	At     time.Time `json:"at"`
	Step   string    `json:"step"`
	Kind   string    `json:"kind"`
	Detail string    `json:"detail"`
	Actor  string    `json:"actor,omitempty"`
	Role   string    `json:"role,omitempty"`
	Digest string    `json:"digest,omitempty"`
	// Source identifica a decisão que veio de fora do card local (time:<id>).
	Source string `json:"source,omitempty"`
}
type Flow struct {
	Evidence []Evidence `json:"evidence,omitempty"`
	Fixing   bool       `json:"fixing,omitempty"`
	Trace    string     `json:"trace"`
	Owner    string     `json:"owner"`
	ID       int64      `json:"id"`
	Card     string     `json:"card"`
	Version  int64      `json:"version"`
	State    string     `json:"state"`
	Plan     Plan       `json:"plan"`
	Worktree string     `json:"worktree"`
	Base     string     `json:"base"`
	Index    int        `json:"index"`
	Failures int        `json:"failures"`
	Pending  []string   `json:"pending"`
	Question bool       `json:"question"`
	Digest   string     `json:"digest"`
	Tree     string     `json:"tree"`
	History  []Record   `json:"history"`
	Budget   int64      `json:"budget"`
	Spent    int64      `json:"spent"`
	Reserved int64      `json:"reserved"`
}

func (f Flow) Current() Step { return f.Plan.Steps[f.Index] }
func (f *Flow) record(kind, detail, actor, role string) {
	f.History = append(f.History, Record{At: time.Now().UTC(), Step: f.Current().ID, Kind: kind, Detail: detail, Actor: actor, Role: role, Digest: f.Digest})
}
func (f *Flow) Begin() error {
	if f.State != Ready {
		return ErrTransition
	}
	f.State = Running
	f.record("start", "Etapa iniciada", "", "")
	return nil
}
func (f *Flow) advance() {
	if f.Fixing {
		f.Fixing = false
		f.Index = slices.IndexFunc(f.Plan.Steps, func(s Step) bool { return s.ID == "review" })
		f.State = Ready
		return
	}
	if f.Index+1 == len(f.Plan.Steps) {
		f.State = Completed
		return
	}
	f.Index++
	f.State = Ready
}
func (f Flow) Validate(d Delivery) error {
	if f.State != Running || strings.TrimSpace(d.Summary) == "" || len(d.Summary) > 8000 {
		return ErrTransition
	}
	id := f.Current().ID
	if len(d.Files) > 0 && (d.Outcome != "pass" || id != "back" && id != "front") {
		return ErrTransition
	}
	switch d.Outcome {
	case "pass":
	case "question":
		if !slices.Contains([]string{"Negócio", "Produto", "Tecnologia"}, d.Target) {
			return ErrTransition
		}
	case "fix":
		if id != "qa" && id != "review" || d.Target != "back" && d.Target != "front" {
			return ErrTransition
		}
		if !slices.ContainsFunc(f.Plan.Steps, func(s Step) bool { return s.ID == d.Target }) {
			return ErrTransition
		}
	default:
		return ErrTransition
	}
	return nil
}

func (f *Flow) Finish(d Delivery, tree string) error {
	if e := f.Validate(d); e != nil {
		return e
	}
	raw, e := json.Marshal([]any{f.Plan.Hash, f.Digest, f.Index, d, tree, f.Evidence})
	if e != nil {
		return e
	}
	f.Digest = fmt.Sprintf("%x", sha256.Sum256(raw))
	f.Tree = tree
	f.record(d.Outcome, d.Summary, "", "")
	f.State = Waiting
	switch d.Outcome {
	case "question":
		f.Question = true
		f.Pending = []string{d.Target}
	case "fix":
		f.Failures++
		f.Fixing = true
		f.Index = slices.IndexFunc(f.Plan.Steps, func(s Step) bool { return s.ID == d.Target })
		f.State = Ready
		if f.Failures >= 3 {
			f.State = Paused
			f.record("pause", "Três reprovações. Revise as evidências antes de retomar.", "", "")
		}
	default:
		f.Pending = slices.Clone(f.Current().Gates)
		if len(f.Pending) == 0 {
			f.advance()
		}
	}
	return nil
}
func (f *Flow) Decide(actor, role, digest, action, comment string) error {
	if f.State != Waiting || actor == "" || digest == "" || digest != f.Digest || len(comment) > 4000 {
		return ErrTransition
	}
	i := slices.Index(f.Pending, role)
	if i < 0 {
		return ErrTransition
	}
	if f.Question {
		if action != "answer" || strings.TrimSpace(comment) == "" {
			return ErrTransition
		}
		f.record(action, comment, actor, role)
		f.Question = false
		f.Pending = nil
		f.State = Ready
		return nil
	}
	switch action {
	case "adjust":
		if strings.TrimSpace(comment) == "" {
			return ErrTransition
		}
		f.record(action, comment, actor, role)
		f.Pending = nil
		f.State = Ready
		// Uma mudança pedida na entrega exige novo contrato, revisão e QA.
		if f.Current().ID == "summary" {
			f.Index = 0
		}
	case "approve":
		f.record(action, comment, actor, role)
		f.Pending = slices.Delete(f.Pending, i, i+1)
		if len(f.Pending) == 0 {
			f.advance()
		}
	default:
		return ErrTransition
	}
	return nil
}

func (f *Flow) Suspend(reason string) {
	f.State = Reconciling
	f.record("reconcile", reason, "", "")
}
func (f *Flow) Control(action, actor string) error {
	switch action {
	case "pause":
		if f.State != Ready {
			return ErrTransition
		}
		f.State = Paused
	case "resume":
		if f.State != Paused {
			return ErrTransition
		}
		f.State = Ready
		f.Failures = 0
	case "cancel":
		if f.State == Completed || f.State == Cancelled || f.State == Running {
			return ErrTransition
		}
		f.State = Cancelled
		f.Pending = nil
	default:
		return ErrTransition
	}
	f.record(action, "", actor, "")
	return nil
}

func (f *Flow) RecordRoute(provider, model string, account int64, reason string) {
	f.record("route", fmt.Sprintf("%s · %s · conta %d · %s", provider, model, account, reason), "", "")
}

// DecideFrom aplica uma decisão vinda de fora do card local, uma única vez por
// origem: repetir a mesma origem devolve true sem mudar nada.
func (f *Flow) DecideFrom(source, actor, role, action, comment string) (repeated bool, err error) {
	for _, h := range f.History {
		if h.Source == source {
			return true, nil
		}
	}
	if source == "" || f.Question {
		return false, ErrTransition
	}
	if err = f.Decide(actor, role, f.Digest, action, comment); err != nil {
		return false, err
	}
	for i := len(f.History) - 1; i >= 0; i-- {
		if h := &f.History[i]; h.Kind == action && h.Actor == actor && h.Role == role {
			h.Source = source
			break
		}
	}
	return false, nil
}
