import { act, renderHook } from '@testing-library/react'
import {
  addToPack, clearPack, packIds, packName, removeFromPack, resetPack, setPackName, subscribePack, usePack,
} from './packStore'

afterEach(() => resetPack())

describe('packStore', () => {
  it('começa vazio, com o nome Pacote', () => {
    expect(packName()).toBe('Pacote')
    expect(packIds()).toEqual([])
  })

  it('adiciona sem repetir, na ordem em que chegaram', () => {
    addToPack([3, 1])
    addToPack([1, 7, 3, 7])
    expect(packIds()).toEqual([3, 1, 7])
  })

  it('tira um e limpa tudo', () => {
    addToPack([3, 1, 7])
    removeFromPack(1)
    expect(packIds()).toEqual([3, 7])
    clearPack()
    expect(packIds()).toEqual([])
  })

  it('troca o nome, e o reset volta ao padrão', () => {
    setPackName('Deploy')
    expect(packName()).toBe('Deploy')
    resetPack()
    expect(packName()).toBe('Pacote')
  })

  it('avisa os assinantes a cada mudança, e não depois de sair', () => {
    const f = vi.fn()
    const off = subscribePack(f)
    addToPack([1, 2])
    setPackName('Deploy')
    removeFromPack(1)
    clearPack()
    expect(f).toHaveBeenCalledTimes(4)
    off()
    addToPack([2])
    expect(f).toHaveBeenCalledTimes(4)
  })

  it('não avisa quando nada muda', () => {
    addToPack([1])
    const f = vi.fn()
    const off = subscribePack(f)
    addToPack([1])
    removeFromPack(9)
    expect(f).not.toHaveBeenCalled()
    off()
  })

  it('usePack acompanha o pacote', () => {
    const { result } = renderHook(() => usePack())
    expect(result.current).toEqual({ name: 'Pacote', ids: [] })
    const before = result.current
    act(() => addToPack([5]))
    expect(result.current).toEqual({ name: 'Pacote', ids: [5] })
    expect(result.current).not.toBe(before)
    act(() => setPackName('Deploy'))
    expect(result.current.name).toBe('Deploy')
  })
})
