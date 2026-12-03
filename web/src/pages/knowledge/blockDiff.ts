import type { KnowledgeDocBlock } from '../../api/knowledge'

// blockDiff: os blocos atuais sem igual na versão nova (saíram) e os da nova
// sem igual nos atuais (entraram), pelo hash, contando repetidos como o
// servidor (multiconjunto). A ordem não conta: um bloco que só mudou de lugar
// não sai nem entra. Cada lista fica na ordem da página.
export function blockDiff(current: KnowledgeDocBlock[], pending: KnowledgeDocBlock[]) {
  const left = (from: KnowledgeDocBlock[], other: KnowledgeDocBlock[]) => {
    const pool = new Map<string, number>()
    for (const b of other) pool.set(b.hash, (pool.get(b.hash) ?? 0) + 1)
    return from.filter((b) => {
      const n = pool.get(b.hash) ?? 0
      if (n > 0) pool.set(b.hash, n - 1)
      return n === 0
    })
  }
  return { out: left(current, pending), in: left(pending, current) }
}
