package blocks

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/nobretech/nobreai-cockpit/internal/memory"
)

// Hash é o sha256 em hex do texto normalizado (sem caixa, acento e pontuação),
// para que mudança só de forma não conte como mudança de conteúdo.
func Hash(text string) string {
	sum := sha256.Sum256([]byte(memory.Normalize(text)))
	return hex.EncodeToString(sum[:])
}

// Anchor é a âncora do título. Regra provisória: espaços viram "-" e o resto
// fica como está. O formato real no Confluence Cloud não é documentado
// (achado 1 da Tarefa 1) e deve ser conferido ao vivo.
func Anchor(heading string) string {
	return strings.Join(strings.Fields(heading), "-")
}
