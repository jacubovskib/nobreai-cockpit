package syncproto

import "time"

// InboxItem é um aviso da caixa de entrada de um membro no servidor do time.
// Seq é o cursor de sincronização: cresce a cada criação, agrupamento ou
// leitura da linha, e o dispositivo busca "seq > último que viu".
type InboxItem struct {
	ID        int64      `json:"id"`
	Seq       int64      `json:"seq"`
	Kind      string     `json:"kind"`
	CardKey   string     `json:"card_key"`
	Title     string     `json:"title"`
	CreatedAt time.Time  `json:"created_at"`
	ReadAt    *time.Time `json:"read_at"`
}
