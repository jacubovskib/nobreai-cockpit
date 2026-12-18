package syncproto

import "time"

// InboxItem é um aviso da caixa de entrada do membro dono do dispositivo.
// Seq é o cursor: o nobred busca "seq > último visto" e recebe avisos novos,
// agrupados ou lidos em outro lugar.
type InboxItem struct {
	ID        int64      `json:"id"`
	Seq       int64      `json:"seq"`
	Kind      string     `json:"kind"`
	CardKey   string     `json:"card_key"`
	Title     string     `json:"title"`
	CreatedAt time.Time  `json:"created_at"`
	ReadAt    *time.Time `json:"read_at"`
}
