import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { InboxBell } from './InboxBell'
import { mockFetch, wrap } from '../testutil'
import type { InboxItem } from '../types'

afterEach(() => vi.unstubAllGlobals())

const item = (o: object = {}): InboxItem => ({
  id: 1, seq: 1, kind: 'question_to_product', card_key: 'PRD-1', title: 'O link vale para qualquer navegador?',
  created_at: new Date(Date.now() - 5 * 60_000).toISOString(), read_at: null, ...o,
})

// Servidor falso com estado: ler muda a próxima resposta de GET /api/inbox.
function server(initial: InboxItem[], triages?: object[]) {
  let items = initial
  const unread = () => items.filter((i) => !i.read_at).length
  const f = mockFetch({
    ...(triages ? { 'GET /api/triages': triages } : {}),
    'GET /api/inbox': () => ({ body: { items, unread: unread() } }),
    'POST /api/inbox/1/read': () => {
      items = items.map((i) => (i.id === 1 ? { ...i, read_at: new Date().toISOString() } : i))
      return { status: 204 }
    },
    'POST /api/inbox/read-all': () => {
      items = items.map((i) => ({ ...i, read_at: i.read_at ?? new Date().toISOString() }))
      return { status: 204 }
    },
  })
  return f
}
const three = [item({ id: 1 }), item({ id: 2, seq: 2, kind: 'card_assigned', card_key: 'PRD-2', title: 'Segundo' }), item({ id: 3, seq: 3, kind: 'blocked', card_key: 'PRD-3', title: 'Terceiro' })]

describe('InboxBell', () => {
  it('mostra a contagem de não lidas no sino', async () => {
    server(three)
    wrap(<InboxBell />)
    expect(await screen.findByText('3')).toBeInTheDocument()
  })
  it('a contagem tem aria-label legível', async () => {
    server(three)
    wrap(<InboxBell />)
    expect(await screen.findByRole('button', { name: '3 avisos não lidos' })).toBeInTheDocument()
  })
  it('usa o singular com um aviso', async () => {
    server([item()])
    wrap(<InboxBell />)
    expect(await screen.findByRole('button', { name: '1 aviso não lido' })).toBeInTheDocument()
  })
  it('abre a lista com o texto e o link do card', async () => {
    server([item()])
    wrap(<InboxBell />)
    await userEvent.click(await screen.findByRole('button', { name: '1 aviso não lido' }))
    expect(screen.getByText(/O link vale para qualquer navegador\?/)).toBeInTheDocument()
    expect(screen.getByText(/há 5 min/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /PRD-1/ })).toHaveAttribute('href', '/card/PRD-1')
  })
  it('marcar como lida chama a rota e atualiza a contagem', async () => {
    const f = server(three)
    wrap(<InboxBell />)
    await userEvent.click(await screen.findByRole('button', { name: '3 avisos não lidos' }))
    await userEvent.click(screen.getAllByRole('button', { name: 'Marcar como lida' })[0])
    expect(await screen.findByRole('button', { name: '2 avisos não lidos' })).toBeInTheDocument()
    expect(f.mock.calls.some((c) => c[0] === '/api/inbox/1/read' && (c[1] as RequestInit).method === 'POST')).toBe(true)
  })
  it('marcar todas zera a contagem', async () => {
    server(three)
    wrap(<InboxBell />)
    await userEvent.click(await screen.findByRole('button', { name: '3 avisos não lidos' }))
    await userEvent.click(screen.getByRole('button', { name: 'Marcar todas como lidas' }))
    expect(await screen.findByRole('button', { name: 'Sem avisos novos' })).toBeInTheDocument()
    expect(screen.queryByText('3')).toBeNull()
  })
  it('sem avisos mostra "Nada novo"', async () => {
    server([])
    wrap(<InboxBell />)
    await userEvent.click(await screen.findByRole('button', { name: 'Sem avisos novos' }))
    expect(screen.getByText('Nada novo')).toBeInTheDocument()
  })
  it('Esc fecha o painel', async () => {
    server([item()])
    wrap(<InboxBell />)
    await userEvent.click(await screen.findByRole('button', { name: '1 aviso não lido' }))
    expect(screen.getByRole('dialog', { name: 'Avisos' })).toBeInTheDocument()
    await userEvent.keyboard('{Escape}')
    expect(screen.queryByRole('dialog')).toBeNull()
  })
  it('fora do painel: clicar fecha', async () => {
    server([item()])
    wrap(<InboxBell />)
    await userEvent.click(await screen.findByRole('button', { name: '1 aviso não lido' }))
    expect(screen.getByRole('dialog', { name: 'Avisos' })).toBeInTheDocument()
    await userEvent.click(screen.getByTestId('loc'))
    expect(screen.queryByRole('dialog')).toBeNull()
  })
  it('soma as triagens não vistas aos avisos e mostra as duas listas', async () => {
    server([item()], [{
      id: 7, card_id: 2, card_key: 'PRD-2', card_title: 'Recuperar senha', project_id: 1, project_name: 'Produto', assignee_id: 2, assignee_name: 'Beto',
      status: 'done', summary: 'Falta definir a validade do link.', error: '', requested_by: 1, requested_by_name: 'Ana',
      requested_at: '2026-11-22T08:00:00Z', started_at: null, completed_at: '2026-11-22T08:01:00Z', seen_by_product_at: null,
    }])
    wrap(<InboxBell />)
    await userEvent.click(await screen.findByRole('button', { name: '2 avisos não lidos' }))
    expect(screen.getByText('Resumo do agente de Beto para PRD-2 (Recuperar senha)')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Abrir história' })).toHaveAttribute('href', '/historia/PRD-2')
    expect(screen.getByRole('button', { name: 'Dispensar' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /PRD-1/ })).toHaveAttribute('href', '/card/PRD-1')
  })
})
