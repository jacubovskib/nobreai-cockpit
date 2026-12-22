import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Decisions } from './Decisions'
import { beto, mockFetch, wrap } from '../testutil'

afterEach(() => vi.unstubAllGlobals())

const digest = 'a'.repeat(64)
const gate = (extra: Record<string, unknown> = {}) => ({
  id: 4, card_key: 'PRD-1', card_title: 'Convites', run_id: 3, step: 'arch', title: 'Arquitetura', version: 5, digest,
  roles: ['produto', 'tecnologia'], pending: ['produto', 'tecnologia'], missing: ['produto', 'tecnologia'],
  summary: 'Contrato da API de convites.', decisions: [], created_at: '2026-12-22T10:00:00Z', updated_at: '2026-12-22T10:00:00Z', ...extra,
})
const eu = (roles: string[]) => ({ ...beto, approval_roles: roles })
const bodies = (f: ReturnType<typeof mockFetch>) =>
  f.mock.calls.filter((c) => (c[1] as RequestInit | undefined)?.method === 'POST').map((c) => JSON.parse((c[1] as RequestInit).body as string))

describe('Decisions', () => {
  it('separa o que espera você e só oferece os papéis que você tem', async () => {
    mockFetch({ 'GET /api/me': eu(['produto']), 'GET /api/gates': [gate(), gate({ id: 5, card_key: 'PRD-2', card_title: 'Login', roles: ['tecnologia'], pending: ['tecnologia'], missing: ['tecnologia'] })] })
    wrap(<Decisions />)
    const minhas = await screen.findByRole('region', { name: 'Aguardando você' })
    expect(await within(minhas).findByText('Convites')).toBeInTheDocument()
    expect(within(minhas).getByRole('button', { name: 'Aprovar por Produto' })).toBeInTheDocument()
    expect(within(minhas).queryByRole('button', { name: 'Aprovar por Tecnologia' })).toBeNull()
    const outras = screen.getByRole('region', { name: 'Aguardando outras pessoas' })
    expect(within(outras).getByText('Login')).toBeInTheDocument()
    expect(within(outras).queryByRole('button')).toBeNull()
  })

  it('aprovar envia o papel e o hash exibido e mostra a decisão a caminho', async () => {
    const decidido = gate({ missing: ['tecnologia'], decisions: [{ id: 9, role: 'produto', action: 'approve', comment: '', member_id: 2, member_name: 'Beto', decided_at: '2026-12-22T10:05:00Z', delivered: false, outcome: '' }] })
    const f = mockFetch({ 'GET /api/me': eu(['produto']), 'GET /api/gates': [gate()], 'POST /api/gates/4/decisions': [decidido] })
    wrap(<Decisions />)
    await userEvent.click(await screen.findByRole('button', { name: 'Aprovar por Produto' }))
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Aprovar por Produto' })).toBeNull())
    expect(bodies(f)).toEqual([{ role: 'produto', action: 'approve', comment: '', digest }])
    expect(screen.getByText(/aprovou · Beto/)).toBeInTheDocument()
    expect(screen.getByText('a caminho do Cockpit')).toBeInTheDocument()
  })

  it('pedir ajuste exige justificativa', async () => {
    const f = mockFetch({ 'GET /api/me': eu(['tecnologia']), 'GET /api/gates': [gate()], 'POST /api/gates/4/decisions': [] })
    wrap(<Decisions />)
    await userEvent.click(await screen.findByRole('button', { name: 'Pedir ajuste por Tecnologia' }))
    const enviar = screen.getByRole('button', { name: 'Enviar pedido de ajuste' })
    expect(enviar).toBeDisabled()
    await userEvent.type(screen.getByLabelText('O que precisa mudar (Tecnologia)'), 'Falta o caso repetido.')
    await userEvent.click(enviar)
    await waitFor(() => expect(bodies(f)).toEqual([{ role: 'tecnologia', action: 'adjust', comment: 'Falta o caso repetido.', digest }]))
  })

  it('recusa do servidor aparece na página e a lista é recarregada', async () => {
    const f = mockFetch({
      'GET /api/me': eu(['produto']), 'GET /api/gates': [gate()],
      'POST /api/gates/4/decisions': () => ({ status: 409, body: { error: 'a entrega mudou; recarregue antes de decidir' } }),
    })
    wrap(<Decisions />)
    await userEvent.click(await screen.findByRole('button', { name: 'Aprovar por Produto' }))
    expect(await screen.findByText('a entrega mudou; recarregue antes de decidir')).toBeInTheDocument()
    await waitFor(() => expect(f.mock.calls.filter((c) => c[0] === '/api/gates' && ((c[1] as RequestInit | undefined)?.method ?? 'GET') === 'GET').length).toBeGreaterThan(1))
  })

  it('sem papel de aprovação explica onde isso é definido', async () => {
    mockFetch({ 'GET /api/me': beto, 'GET /api/gates': [gate()] })
    wrap(<Decisions />)
    expect(await screen.findByText(/Você não tem papel de aprovação/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Aprovar/ })).toBeNull()
  })
})
