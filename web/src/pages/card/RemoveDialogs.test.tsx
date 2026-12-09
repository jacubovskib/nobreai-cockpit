import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { ArchiveDialog, DeleteDialog } from './RemoveDialogs'

const card = { key: 'NAC-1', title: 'Card errado', type: 'tarefa' as const, children: null }
const epic = { key: 'NAC-7', title: 'Plataforma', type: 'epico' as const, children: { total: 3, done: 1 } }

// Recusas literais do servidor (internal/api/archive.go).
const HISTORY = 'NAC-1 tem histórico de agente e não pode ser excluído. Arquive-o: o histórico e o custo ficam.'
const CHILDREN = 'NAC-7 tem filhas (arquivadas ou não) e não pode ser excluído. Tire as filhas antes ou arquive-o.'
const TERMINAL = 'NAC-1 tem um terminal aberto; feche-o antes de excluir.'

function stub(reply: (method: string, url: string) => Response = () => new Response('{}', { status: 200 })) {
  const fn = vi.fn(async (url: string, init?: { method?: string; headers?: Record<string, string> }) => reply(init?.method ?? 'GET', url))
  vi.stubGlobal('fetch', fn)
  return fn
}
const refuse = (msg: string) => new Response(JSON.stringify({ error: msg }), { status: 409 })
const writes = (fn: ReturnType<typeof stub>) => fn.mock.calls.map(([u, i]) => `${i?.method ?? 'GET'} ${u}`)

function wrap(ui: React.ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const invalidate = vi.spyOn(qc, 'invalidateQueries')
  render(<QueryClientProvider client={qc}>{ui}</QueryClientProvider>)
  return invalidate
}
afterEach(() => vi.unstubAllGlobals())

describe('ArchiveDialog', () => {
  it('explica o arquivamento e só chama o servidor após confirmar', async () => {
    const fn = stub()
    const onDone = vi.fn()
    const invalidate = wrap(<ArchiveDialog card={card} onClose={() => {}} onDone={onDone} />)
    const dialog = screen.getByRole('dialog', { name: 'Arquivar NAC-1' })
    expect(dialog).toHaveAttribute('aria-modal', 'true')
    expect(dialog).toHaveTextContent('O card sai do board; histórico e custo ficam. Dá para restaurar.')
    expect(dialog).toHaveTextContent('Card errado')
    expect(dialog).not.toHaveTextContent('junto')
    expect(fn).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Arquivar' }))
    await waitFor(() => expect(onDone).toHaveBeenCalled())
    expect(writes(fn)).toEqual(['POST /api/cards/NAC-1/archive'])
    expect(invalidate.mock.calls.map(([f]) => f?.queryKey)).toEqual([['cards'], ['card'], ['overview']])
  })

  it('épico avisa que as filhas vão junto', () => {
    stub()
    wrap(<ArchiveDialog card={epic} onClose={() => {}} onDone={() => {}} />)
    expect(screen.getByRole('dialog')).toHaveTextContent('As 3 filhas vão junto.')
  })

  it('épico com uma filha usa o singular', () => {
    stub()
    wrap(<ArchiveDialog card={{ ...epic, children: { total: 1, done: 0 } }} onClose={() => {}} onDone={() => {}} />)
    expect(screen.getByRole('dialog')).toHaveTextContent('A filha vai junto.')
  })

  it('mostra a recusa do servidor e continua aberto', async () => {
    stub(() => refuse('NAC-1 tem um terminal aberto; feche-o antes de arquivar.'))
    const onDone = vi.fn()
    wrap(<ArchiveDialog card={card} onClose={() => {}} onDone={onDone} />)
    fireEvent.click(screen.getByRole('button', { name: 'Arquivar' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('NAC-1 tem um terminal aberto; feche-o antes de arquivar.')
    expect(onDone).not.toHaveBeenCalled()
  })

  it('foca o primeiro botão e fecha com Esc e clique fora, não com clique dentro', () => {
    stub()
    const onClose = vi.fn()
    wrap(<ArchiveDialog card={card} onClose={onClose} onDone={() => {}} />)
    const dialog = screen.getByRole('dialog')
    expect(screen.getByRole('button', { name: 'Cancelar' })).toHaveFocus()
    fireEvent.mouseDown(dialog)
    expect(onClose).not.toHaveBeenCalled()
    fireEvent.keyDown(dialog, { key: 'Escape' })
    expect(onClose).toHaveBeenCalledTimes(1)
    fireEvent.mouseDown(dialog.parentElement!)
    expect(onClose).toHaveBeenCalledTimes(2)
  })
})

describe('DeleteDialog', () => {
  it('mostra chave, título e o aviso; exclui com Content-Type JSON', async () => {
    const fn = stub(() => new Response(null, { status: 204 }))
    const onDone = vi.fn()
    wrap(<DeleteDialog card={card} onClose={() => {}} onDone={onDone} />)
    const dialog = screen.getByRole('dialog', { name: 'Excluir NAC-1' })
    expect(dialog).toHaveTextContent('NAC-1 · Card errado')
    expect(dialog).toHaveTextContent('Não dá para desfazer.')
    expect(fn).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Excluir de vez' }))
    await waitFor(() => expect(onDone).toHaveBeenCalled())
    expect(writes(fn)).toEqual(['DELETE /api/cards/NAC-1'])
    expect(fn.mock.calls[0][1]?.headers).toEqual({ 'Content-Type': 'application/json' })
  })

  it.each([['histórico', card, HISTORY], ['filhas', epic, CHILDREN]])(
    'recusa por %s mostra a mensagem e oferece arquivar, com confirmação',
    async (_, c, msg) => {
      const fn = stub((m) => (m === 'DELETE' ? refuse(msg) : new Response('{}', { status: 200 })))
      const onClose = vi.fn()
      const onDone = vi.fn()
      wrap(<DeleteDialog card={c} onClose={onClose} onDone={onDone} />)
      fireEvent.click(screen.getByRole('button', { name: 'Excluir de vez' }))
      expect(await screen.findByRole('alert')).toHaveTextContent(msg)
      fireEvent.click(screen.getByRole('button', { name: 'Arquivar em vez disso' }))
      expect(screen.getByRole('dialog', { name: `Arquivar ${c.key}` })).toBeInTheDocument()
      expect(writes(fn)).toEqual([`DELETE /api/cards/${c.key}`])
      fireEvent.click(screen.getByRole('button', { name: 'Arquivar' }))
      // Arquivou em vez de excluir: só fecha (onDone é "excluído").
      await waitFor(() => expect(onClose).toHaveBeenCalled())
      expect(writes(fn)).toEqual([`DELETE /api/cards/${c.key}`, `POST /api/cards/${c.key}/archive`])
      expect(onDone).not.toHaveBeenCalled()
    },
  )

  it('terminal aberto mostra só a mensagem', async () => {
    stub(() => refuse(TERMINAL))
    wrap(<DeleteDialog card={card} onClose={() => {}} onDone={() => {}} />)
    fireEvent.click(screen.getByRole('button', { name: 'Excluir de vez' }))
    expect(await screen.findByRole('alert')).toHaveTextContent(TERMINAL)
    expect(screen.queryByRole('button', { name: 'Arquivar em vez disso' })).toBeNull()
  })
})
