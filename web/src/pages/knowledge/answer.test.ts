import { highlightWords, splitCitations, tokensLabel } from './answer'

describe('splitCitations', () => {
  it('só vira marcador o [k] com k nas citações; o resto fica texto', () => {
    expect(splitCitations('a [1] b [3]', [1])).toEqual([{ text: 'a ' }, { n: 1 }, { text: ' b [3]' }])
  })

  it('marcadores seguidos e no começo, sem pedaço vazio', () => {
    expect(splitCitations('[2][1] fim.', [1, 2])).toEqual([{ n: 2 }, { n: 1 }, { text: ' fim.' }])
  })

  it('sem citações, o texto inteiro', () => {
    expect(splitCitations('Nada [1] aqui', [])).toEqual([{ text: 'Nada [1] aqui' }])
    expect(splitCitations('', [1])).toEqual([])
  })

  it('não vira marcador o que só parece um ([1a], [ 1 ])', () => {
    expect(splitCitations('x [1a] [ 1 ] [1]', [1])).toEqual([{ text: 'x [1a] [ 1 ] ' }, { n: 1 }])
  })
})

describe('highlightWords', () => {
  it('destaca sem diferenciar acentos nem maiúsculas', () => {
    expect(highlightWords('Ação rápida', 'acao')).toEqual([{ text: 'Ação', hit: true }, { text: ' rápida', hit: false }])
  })

  it('só palavras de 3 letras ou mais da pergunta', () => {
    expect(highlightWords('O deploy de hoje', 'o de deploy')).toEqual([
      { text: 'O ', hit: false }, { text: 'deploy', hit: true }, { text: ' de hoje', hit: false },
    ])
  })

  it('a palavra do texto que começa com a da pergunta também conta', () => {
    expect(highlightWords('Deploys às sextas', 'DEPLOY sexta')).toEqual([
      { text: 'Deploys', hit: true }, { text: ' às ', hit: false }, { text: 'sextas', hit: true },
    ])
  })

  it('sem palavra que conte, o texto inteiro sem destaque', () => {
    expect(highlightWords('Texto qualquer', 'é o')).toEqual([{ text: 'Texto qualquer', hit: false }])
    expect(highlightWords('', 'deploy')).toEqual([])
  })
})

describe('tokensLabel', () => {
  it('~N tokens com ponto de milhar', () => {
    expect(tokensLabel(12340)).toBe('~12.340 tokens')
    expect(tokensLabel(0)).toBe('~0 tokens')
    expect(tokensLabel(1)).toBe('~1 token')
  })
})
