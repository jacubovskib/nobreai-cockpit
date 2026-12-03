package blocks

import (
	"sort"

	"github.com/nobretech/nobreai-cockpit/internal/memory"
)

// SimilarityMin é a semelhança mínima para um bloco editado manter o id.
const SimilarityMin = 0.5

// Current é um bloco atual da página, já com id.
type Current struct {
	ID                int64
	SectionPath       string
	SectionN, Ordinal int
	Hash, Text        string
}

// emptyHash é o hash de um texto que normaliza para vazio ("!!!", "---"):
// muitos blocos assim dividem esse hash, que não serve para casar sozinho.
var emptyHash = Hash("")

// matchKey é a chave do passo 1: o hash, ou o texto exato quando o hash é o
// do texto vazio.
func matchKey(hash, text string) string {
	if hash == emptyHash {
		return "texto:" + text
	}
	return hash
}

// MatchIDs diz que id cada bloco novo herda dos atuais da mesma página; 0 é
// bloco novo. Nenhum id se repete.
//
//  1. Mesmo hash: mantém o id, mesmo que o bloco tenha mudado de lugar. Cada
//     atual é usado uma vez; havendo vários, fica o de posição mais próxima,
//     e os pares de textos iguais não se cruzam.
//  2. Cada trecho de novos sem par numa mesma seção, entre dois blocos casados
//     dessa seção (ou na beira dela), procura entre os atuais sem par da mesma
//     seção que estão entre os parceiros desses dois casados (um casado cujo
//     par é de outra seção conta como a beira). Em ordem, cada novo fica com
//     o candidato ainda sem par de maior Similarity, se for ≥ SimilarityMin;
//     no empate, o de posição menor.
//  3. O resto é bloco novo.
//
// As posições são a ordem da página: os atuais são ordenados por (SectionN,
// Ordinal), sem supor numeração contínua.
func MatchIDs(cur []Current, next []Block) []int64 {
	cs := append([]Current(nil), cur...)
	sort.SliceStable(cs, func(i, j int) bool {
		if cs[i].SectionN != cs[j].SectionN {
			return cs[i].SectionN < cs[j].SectionN
		}
		return cs[i].Ordinal < cs[j].Ordinal
	})
	partner := make([]int, len(next)) // índice em cs, ou -1
	used := make([]bool, len(cs))
	for i := range partner {
		partner[i] = -1
	}
	matchByHash(cs, next, partner, used)
	matchEdited(cs, next, partner, used)

	ids := make([]int64, len(next))
	for i, p := range partner {
		if p >= 0 {
			ids[i] = cs[p].ID
		}
	}
	return ids
}

// matchByHash é o passo 1.
func matchByHash(cs []Current, next []Block, partner []int, used []bool) {
	byKey := map[string][]int{}
	for i, c := range cs {
		k := matchKey(c.Hash, c.Text)
		byKey[k] = append(byKey[k], i)
	}
	for i, b := range next {
		best := -1
		for _, j := range byKey[matchKey(b.Hash, b.Text)] {
			if used[j] {
				continue
			}
			if best < 0 || abs(j-i) < abs(best-i) {
				best = j
			}
		}
		if best >= 0 {
			partner[i], used[best] = best, true
		}
	}
	// Entre textos iguais, qualquer par serve: reparte os atuais escolhidos na
	// ordem dos novos para os pares não se cruzarem (a soma das distâncias não
	// aumenta).
	groups := map[string][]int{}
	for i, b := range next {
		if partner[i] >= 0 {
			k := matchKey(b.Hash, b.Text)
			groups[k] = append(groups[k], i)
		}
	}
	for _, news := range groups {
		if len(news) < 2 {
			continue
		}
		olds := make([]int, len(news))
		for n, i := range news {
			olds[n] = partner[i]
		}
		sort.Ints(olds)
		for n, i := range news {
			partner[i] = olds[n]
		}
	}
}

// matchEdited é o passo 2.
func matchEdited(cs []Current, next []Block, partner []int, used []bool) {
	for s := 0; s < len(next); {
		if partner[s] >= 0 {
			s++
			continue
		}
		path := next[s].SectionPath
		e := s
		for e < len(next) && partner[e] < 0 && next[e].SectionPath == path {
			e++
		}
		// Vizinhos casados da mesma seção, ou a beira. Um vizinho cujo par veio
		// de outra seção (bloco que mudou de seção) conta como a beira.
		anchor := func(n int) bool {
			return n >= 0 && n < len(next) && next[n].SectionPath == path &&
				partner[n] >= 0 && cs[partner[n]].SectionPath == path
		}
		lo, hi := -1, len(cs)
		if anchor(s - 1) {
			lo = partner[s-1]
		}
		if anchor(e) {
			hi = partner[e]
		}
		var cands []int
		for j := lo + 1; j < hi; j++ {
			if !used[j] && cs[j].SectionPath == path {
				cands = append(cands, j)
			}
		}
		for i := s; i < e; i++ {
			best, bestSim := -1, 0.0
			for _, j := range cands {
				if used[j] {
					continue
				}
				// > estrito: no empate fica o de índice menor
				if sim := memory.Similarity(cs[j].Text, next[i].Text); sim >= SimilarityMin && sim > bestSim {
					best, bestSim = j, sim
				}
			}
			if best >= 0 {
				partner[i], used[best] = best, true
			}
		}
		s = e
	}
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
