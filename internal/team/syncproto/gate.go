package syncproto

// Orchestration acompanha o retrato quando o nobred conhece o orquestrador.
// Ausente = versão antiga, o servidor não muda nada. Presente com Gate nil =
// o card não tem decisão pendente, e a que houver no servidor é encerrada.
type Orchestration struct {
	Gate *Gate `json:"gate,omitempty"`
}

// Gate é o que precisa de decisão humana numa execução local: só o necessário
// para decidir, sem diff, prompt ou saída bruta. A identidade é execução,
// etapa e Digest; Version e Pending mudam a cada aprovação parcial.
type Gate struct {
	RunID   int64    `json:"run_id"`
	Step    string   `json:"step"`
	Title   string   `json:"title"`
	Version int64    `json:"version"`
	Digest  string   `json:"digest"`
	Roles   []string `json:"roles"`   // papéis exigidos: negocio, produto, tecnologia
	Pending []string `json:"pending"` // os que ainda faltam
	Summary string   `json:"summary"`
}

// GateRoles é o conjunto fechado de papéis de aprovação, na ordem de exibição.
var GateRoles = []string{"negocio", "produto", "tecnologia"}
