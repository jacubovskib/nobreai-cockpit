import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Board } from './Board'
import { ana, beto, card, mockFetch, wrap } from '../testutil'

afterEach(() => vi.unstubAllGlobals())

const q = (o: object) => ({
  id: 1, card_id: 1, author_id: 1, text: 'p', origin: 'web', asked_by_side: 'dev', addressed_to: 'product',
  created_at: '2026-11-18T10:00:00Z', answer: '', answered_by: null, answered_at: null, answer_origin: '', ...o,
})
const detail = (c: object, questions: object[] = []) => ({ card: c, questions, changes: [], members_by_id: {} })

const c1 = card({ id: 1, key: 'PRD-1', column: 'em_andamento', assignee_id: 2, dev: { ...card().dev, last_seen: '2026-11-18T09:00:00Z' } })
const c2 = card({ id: 2, key: 'PRD-2', column: 'revisao', title: { ...card().title, value: 'Segundo card' } })

function routes(extra: Record<string, unknown> = {}) {
  return {
    'GET /api/projects': [{ id: 1, name: 'api', repo_url: '', created_at: '' }, { id: 2, name: 'web', repo_url: '', created_at: '' }],
    'GET /api/members': [ana, beto],
    'GET /api/cards': [c1, c2],
    'GET /api/cards/PRD-1': detail(c1, [q({ id: 1 }), q({ id: 2, addressed_to: 'dev' }), q({ id: 3, answer: 'ok' })]),
    'GET /api/cards/PRD-2': detail(c2),
    ...extra,
  }
}

describe('Board do time', () => {
  it('mostra as cinco colunas na ordem', async () => {
    mockFetch(routes())
    wrap(<Board />)
    await screen.findByText('Segundo card')
    const heads = screen.getAllByRole('heading', { level: 2 }).map((h) => h.textContent)
    expect(heads).toEqual(['Backlog', 'Em andamento', 'Pausado / Handoff', 'Revisão', 'Concluído'])
  })
  it('card mostra chave, título, responsável, notícia e perguntas', async () => {
    mockFetch(routes())
    wrap(<Board />)
    const a1 = await screen.findByRole('article', { name: /PRD-1/ })
    expect(a1).toHaveTextContent('PRD-1')
    expect(a1).toHaveTextContent('Login social')
    expect(a1).toHaveTextContent('Beto')
    expect(a1).not.toHaveTextContent('sem notícia do dev')
    expect(await within(a1).findByText('2 perguntas abertas')).toBeInTheDocument()
    expect(within(a1).getByText('1 espera produto')).toBeInTheDocument()
    const a2 = screen.getByRole('article', { name: /PRD-2/ })
    expect(a2).toHaveTextContent('sem responsável')
    expect(a2).toHaveTextContent('sem notícia do dev')
  })
  it('filtros mudam a busca e a URL', async () => {
    const f = mockFetch(routes({ 'GET /api/cards?project=2': [], 'GET /api/cards?project=2&assignee=2': [], 'GET /api/cards?project=2&assignee=2&canceled=1': [] }))
    wrap(<Board />)
    await screen.findByText('Segundo card')
    await userEvent.selectOptions(screen.getByLabelText('Projeto'), '2')
    expect(screen.getByTestId('loc')).toHaveTextContent('/?projeto=2')
    await userEvent.selectOptions(screen.getByLabelText('Responsável'), '2')
    expect(screen.getByTestId('loc')).toHaveTextContent('projeto=2&responsavel=2')
    await userEvent.click(screen.getByLabelText('Cancelados'))
    expect(screen.getByTestId('loc')).toHaveTextContent('cancelados=1')
    const urls = f.mock.calls.map((c) => c[0])
    expect(urls).toContain('/api/cards?project=2&assignee=2&canceled=1')
  })
})
