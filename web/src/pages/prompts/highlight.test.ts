import { isKnownVar, splitVars } from './highlight'

describe('splitVars', () => {
  it('separa texto e variável', () => {
    expect(splitVars('a {{card.id}} b')).toEqual([
      { text: 'a ', isVar: false },
      { text: '{{card.id}}', isVar: true },
      { text: ' b', isVar: false },
    ])
  })
  it('texto vazio e sem variáveis', () => {
    expect(splitVars('')).toEqual([])
    expect(splitVars('oi')).toEqual([{ text: 'oi', isVar: false }])
  })
  it('variáveis coladas', () => {
    expect(splitVars('{{a}}{{b}}').map((p) => p.isVar)).toEqual([true, true])
  })
})

describe('isKnownVar', () => {
  it('conhece as do card e bloco.<número>', () => {
    expect(isKnownVar('card.id')).toBe(true)
    expect(isKnownVar('bloco.12')).toBe(true)
  })
  it('não conhece o resto', () => {
    for (const n of ['bloco.x', 'bloco.', 'bloco.1a', 'bloco.-1', 'card.x1', 'xbloco.1', 'bloco.1 ']) expect(isKnownVar(n)).toBe(false)
  })
})
