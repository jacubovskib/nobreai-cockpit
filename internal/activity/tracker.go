// Package activity guarda, só em memória, o estado de cada agente vivo
// (implementando, aguardando, concluido), chaveado pelo PID do processo do
// agente. Os hooks marcam; a API lê ao listar os terminais.
package activity

import (
	"sync"
	"time"
)

type entry struct {
	state string
	at    time.Time
}

// Tracker é seguro para uso concorrente.
type Tracker struct {
	mu sync.Mutex
	m  map[int]entry
}

// New cria um Tracker vazio.
func New() *Tracker { return &Tracker{m: map[int]entry{}} }

// Mark grava o estado do PID e devolve true se ele mudou (ou é a primeira
// marca). Repetir o mesmo estado não mexe na hora. pid <= 0 e estado vazio são
// ignorados.
func (t *Tracker) Mark(pid int, state string, at time.Time) bool {
	if pid <= 0 || state == "" {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if e, ok := t.m[pid]; ok && e.state == state {
		return false
	}
	t.m[pid] = entry{state: state, at: at}
	return true
}

// Get devolve o estado do PID e a hora da última mudança.
func (t *Tracker) Get(pid int) (state string, at time.Time, ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	e, ok := t.m[pid]
	return e.state, e.at, ok
}

// Forget esquece o PID (processo encerrado: o número pode ser reaproveitado).
func (t *Tracker) Forget(pid int) {
	t.mu.Lock()
	delete(t.m, pid)
	t.mu.Unlock()
}
