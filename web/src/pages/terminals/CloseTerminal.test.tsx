import { act, renderHook } from '@testing-library/react'
import { useCloseTerminal } from './CloseTerminal'
import { draftFor, saveText, resetDrafts } from './inputDrafts'

afterEach(() => { vi.unstubAllGlobals(); resetDrafts() })

describe('useCloseTerminal', () => {
  it('segundo confirm durante o pedido é ignorado; sucesso limpa o rascunho', async () => {
    let reply!: (r: Response) => void
    const fn = vi.fn(() => new Promise<Response>((res) => { reply = res }))
    vi.stubGlobal('fetch', fn)
    saveText('t1', 'oi')
    const onClosed = vi.fn()
    const { result } = renderHook(() => useCloseTerminal({ id: 't1', live: true, onClosed }))
    act(() => result.current.request())
    expect(result.current.confirming).toBe(true)
    act(() => { result.current.confirm(); result.current.confirm() })
    expect(fn).toHaveBeenCalledOnce()
    expect(result.current.busy).toBe(true)
    await act(async () => { reply(new Response('{}', { status: 200 })) })
    expect(onClosed).toHaveBeenCalledOnce()
    expect(draftFor('t1').text).toBe('')
  })
})
