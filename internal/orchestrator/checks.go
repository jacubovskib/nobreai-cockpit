package orchestrator

import "time"

// Check é definido na configuração do operador, nunca na resposta do modelo.
type Check struct {
	File    string `json:"file"`
	Target  string `json:"target"`
	Seconds int    `json:"seconds"`
}
type Evidence struct {
	Check
	Tree    string    `json:"tree"`
	Started time.Time `json:"started"`
	Millis  int64     `json:"millis"`
	Exit    int       `json:"exit"`
}
