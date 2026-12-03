import { blockDiff } from './blockDiff'

const b = (hash: string, ordinal: number) => ({
  id: 0, document_id: 1, section_n: 0, section_path: 'Início', section_anchor: '', ordinal, text: hash, hash,
  archived: false, doc_title: 'Página', space_key: 'ENG', url: '', doc_status: 'para_revisar', review_reason: 'mudou_muito', version: 1,
})
const hashes = (bs: { hash: string }[]) => bs.map((x) => x.hash)

describe('blockDiff', () => {
  it('dois parágrafos iguais e um sai: só um conta como saiu', () => {
    const d = blockDiff([b('a', 0), b('a', 1), b('c', 2)], [b('a', 0), b('c', 1)])
    expect(hashes(d.out)).toEqual(['a'])
    expect(d.in).toEqual([])
  })

  it('um parágrafo repetido que entra conta como entrou', () => {
    const d = blockDiff([b('a', 0)], [b('a', 0), b('a', 1)])
    expect(d.out).toEqual([])
    expect(hashes(d.in)).toEqual(['a'])
  })

  it('a mesma página com os blocos em outra ordem não muda nada', () => {
    const d = blockDiff([b('a', 0), b('b', 1), b('c', 2)], [b('c', 0), b('a', 1), b('b', 2)])
    expect(d.out).toEqual([])
    expect(d.in).toEqual([])
  })

  it('troca: o que saiu e o que entrou, na ordem da página', () => {
    const d = blockDiff([b('a', 0), b('b', 1), b('c', 2)], [b('a', 0), b('x', 1), b('y', 2)])
    expect(hashes(d.out)).toEqual(['b', 'c'])
    expect(hashes(d.in)).toEqual(['x', 'y'])
  })
})
