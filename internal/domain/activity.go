package domain

// Estados de um terminal com agente, como a API os devolve em "activity".
// Ausente = sem sinal: nunca se inventa um estado.
const (
	// ActivityWorking: o agente está no meio de um turno.
	ActivityWorking = "implementando"
	// ActivityWaiting: o agente parou esperando você (permissão ou pergunta).
	ActivityWaiting = "aguardando"
	// ActivityDone: o agente terminou o turno.
	ActivityDone = "concluido"
)
