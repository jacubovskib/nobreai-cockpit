package scrum

// RankEnd é a posição do fim do backlog (max+1; sem itens, 1).
func RankEnd(max *float64) float64 {
	if max == nil {
		return 1
	}
	return *max + 1
}

// RankBetween devolve o meio entre prev e next (nil = ponta). renumber é true quando
// os vizinhos estão a menos de 1e-6; aí o chamador renumera o backlog 1..n na transação.
func RankBetween(prev, next *float64) (rank float64, renumber bool) {
	switch {
	case prev == nil && next == nil:
		return 1, false
	case prev == nil:
		return *next - 1, false
	case next == nil:
		return *prev + 1, false
	case *next-*prev < 1e-6:
		return 0, true
	}
	return (*prev + *next) / 2, false
}
