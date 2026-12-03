import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Questions } from './Questions'
import { useStory } from '../queries'
import { ana, beto, card, dev, field, mockFetch, storyFixture, wrap } from '../testutil'
import type { ImplView, Member, Question, StoryView } from '../types'

afterEach(() => vi.unstubAllGlobals())

const membros = [ana, beto] as Member[]
const TZ = 'America/Sao_Paulo'

// Card de implementação de Beto (dispositivo), com sessão do Claude.
const impl = (o: Partial<ImplView> = {}): ImplView => ({
  ...card({ id: 3, key: 'PRD-3', local_key: 'NAC-61', story_key: 'PRD-2', title: field('Fluxo de reset'), column: 'revisao', owner_member_id: 2, synced: true,
    dev: { ...dev, sessions: [{ agent: 'claude', model: 'opus', started_at: '2026-11-22T07:00:00Z', ended_at: null, duration_s: 60,
      input: null, output: null, cache_read: null, cache_write: null, cost_usd: null, cost_restricted: true }] } }),
  status: 'revisao', plan: null, sessions: 1, ...o,
} as ImplView)

const pergunta = (o: Partial<Question>): Question => ({
  id: 1, card_id: 1, author_id: 2, text: 'O link vale para qualquer navegador?', origin: 'web', asked_by_side: 'product', addressed_to: 'product',
  created_at: '2026-11-22T08:00:00Z', asked_at: null, answer: '', answered_by: null, answered_at: null, answer_origin: '', from_device: false, ...o,
})

function story(o: Partial<StoryView> = {}): StoryView {
  return { ...storyFixture, impl: [impl()], ...o }
}

const render = (s: StoryView, poId: number | null = 1) => wrap(<Questions s={s} membros={membros} poId={poId} tz={TZ} />)
const body = (fn: ReturnType<typeof mockFetch>, key: string) => {
  const call = fn.mock.calls.find(([url, init]) => `${init?.method ?? 'GET'} ${url}` === key)
  return call ? JSON.parse(String(call[1]?.body ?? 'null')) : undefined
}

describe('Perguntas da história', () => {
  it('responde pergunta para produto', async () => {
    const fn = mockFetch({ 'POST /api/questions/1/answer': {}, 'GET /api/cards/PRD-2/story': story() })
    render(story({ questions: [pergunta({})] }))
    const sec = screen.getByRole('region', { name: 'Perguntas entre produto e dev' })
    expect(sec).toHaveTextContent('a resposta volta para o card do agente')
    const item = within(sec).getAllByRole('listitem')[0]
    expect(item).toHaveTextContent('Beto · web')
    expect(item).toHaveTextContent('esperando Ana')
    const campo = within(item).getByRole('textbox', { name: 'Sua resposta' })
    expect(campo).toHaveAttribute('placeholder', 'Escreva para o agente e para o dev…')
    const responder = within(item).getByRole('button', { name: 'Responder e enviar ao card' })
    expect(responder).toBeDisabled()
    await userEvent.type(campo, 'Qualquer navegador.')
    await userEvent.click(responder)
    await waitFor(() => expect(body(fn, 'POST /api/questions/1/answer')).toEqual({ answer: 'Qualquer navegador.' }))
  })

  it('pergunta do agente traz agente, dono e chave local; sem PO espera produto', () => {
    mockFetch({})
    render(story({ questions: [pergunta({ card_id: 3, origin: 'agent', asked_by_side: 'dev', from_device: true })] }), null)
    const item = within(screen.getByRole('region', { name: 'Perguntas entre produto e dev' })).getAllByRole('listitem')[0]
    expect(item).toHaveTextContent('Claude Code de Beto · NAC-61 ·')
    expect(item).toHaveTextContent('esperando produto')
    expect(within(item).getByRole('textbox', { name: 'Sua resposta' })).toBeInTheDocument()
  })

  it('responde pergunta do dispositivo para produto e mostra a caminho do card', async () => {
    const aberta = pergunta({ id: 9, card_id: 3, origin: 'agent', asked_by_side: 'dev', from_device: true })
    let respondeu = false
    const fn = mockFetch({
      'POST /api/questions/9/answer': () => { respondeu = true; return { body: {} } },
      'GET /api/cards/PRD-2/story': () => ({ body: story({ questions: [respondeu
        ? { ...aberta, answer: 'Não.', answered_by: 1, answered_at: '2026-11-22T09:00:00Z', answer_origin: 'web' }
        : aberta] }) }),
    })
    // A página lê a história pela consulta; a resposta invalida e recarrega.
    function Pagina() {
      const q = useStory('PRD-2')
      return q.data ? <Questions s={q.data} membros={membros} poId={1} tz={TZ} /> : null
    }
    wrap(<Pagina />)
    const campo = await screen.findByRole('textbox', { name: 'Sua resposta' })
    expect(screen.queryByText(/a caminho/)).not.toBeInTheDocument()
    await userEvent.type(campo, 'Não.')
    await userEvent.click(screen.getByRole('button', { name: 'Responder e enviar ao card' }))
    await waitFor(() => expect(body(fn, 'POST /api/questions/9/answer')).toEqual({ answer: 'Não.' }))
    expect(await screen.findByText('a caminho do NAC-61')).toBeInTheDocument()
    expect(screen.getByText('respondida')).toBeInTheDocument()
    expect(screen.queryByRole('textbox', { name: 'Sua resposta' })).not.toBeInTheDocument()
  })

  it('recusa do servidor ao responder aparece', async () => {
    mockFetch({
      'POST /api/questions/9/answer': () => ({ status: 409, body: { error: 'a pergunta já foi respondida' } }),
      'GET /api/cards/PRD-2/story': story(),
    })
    render(story({ questions: [pergunta({ id: 9, card_id: 3, origin: 'agent', asked_by_side: 'dev', from_device: true })] }))
    await userEvent.type(screen.getByRole('textbox', { name: 'Sua resposta' }), 'Sim.')
    await userEvent.click(screen.getByRole('button', { name: 'Responder e enviar ao card' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('a pergunta já foi respondida')
    expect(screen.queryByText(/a caminho/)).not.toBeInTheDocument()
  })

  it('pergunta ao dev espera o dev e não tem campo de resposta', () => {
    mockFetch({})
    render(story({ questions: [pergunta({ author_id: 1, addressed_to: 'dev', card_id: 3 })] }))
    const item = within(screen.getByRole('region', { name: 'Perguntas entre produto e dev' })).getAllByRole('listitem')[0]
    expect(item).toHaveTextContent('Ana · web')
    expect(item).toHaveTextContent('esperando o dev')
    expect(within(item).queryByRole('textbox')).not.toBeInTheDocument()
  })

  it('origem da pergunta com rótulo, nunca o valor cru', () => {
    mockFetch({})
    render(story({ questions: [pergunta({ author_id: 1, origin: 'mcp' })] }))
    const item = within(screen.getByRole('region', { name: 'Perguntas entre produto e dev' })).getAllByRole('listitem')[0]
    expect(item).toHaveTextContent('Ana · MCP')
  })

  it('perguntar ao meu agente copia markdown', async () => {
    mockFetch({})
    const s = story({ questions: [pergunta({})], markdown: '# PRD-2 · Recuperar senha\n\n## Critérios de aceite\n\n- [ ] Link expira\n' })
    render(s)
    const write = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: write }, configurable: true })
    await userEvent.click(screen.getByRole('button', { name: 'Perguntar ao meu agente' }))
    await waitFor(() => expect(write).toHaveBeenCalledTimes(1))
    const md = write.mock.calls[0][0] as string
    expect(md).toContain('# PRD-2 · Recuperar senha')
    expect(md).toContain('- [ ] Link expira')
    expect(md).toContain('## Pergunta para produto\n\nO link vale para qualquer navegador?')
    expect(await screen.findByRole('status')).toHaveTextContent('Copiado')
  })

  it('perguntar ao dev vai para o card mais recente', async () => {
    const fn = mockFetch({ 'POST /api/cards/PRD-4/questions': () => ({ status: 201, body: {} }), 'GET /api/cards/PRD-2/story': story() })
    const recente = impl({ id: 4, key: 'PRD-4', local_key: 'NAC-70' })
    render(story({ questions: [], impl: [recente, impl()] }))
    await userEvent.click(screen.getByRole('button', { name: 'Perguntar ao dev' }))
    expect(screen.getByText(/vai para NAC-70/)).toBeInTheDocument()
    await userEvent.type(screen.getByRole('textbox', { name: 'Pergunta para o dev' }), 'Falta o teste?')
    await userEvent.click(screen.getByRole('button', { name: 'Enviar ao dev' }))
    await waitFor(() => expect(body(fn, 'POST /api/cards/PRD-4/questions')).toEqual({ text: 'Falta o teste?', addressed_to: 'dev' }))
  })

  it('perguntar ao dev sem card de implementação fica no item', async () => {
    const fn = mockFetch({ 'POST /api/cards/PRD-2/questions': () => ({ status: 201, body: {} }), 'GET /api/cards/PRD-2/story': story() })
    render(story({ questions: [], impl: [] }))
    await userEvent.click(screen.getByRole('button', { name: 'Perguntar ao dev' }))
    await userEvent.type(screen.getByRole('textbox', { name: 'Pergunta para o dev' }), 'Começa quando?')
    await userEvent.click(screen.getByRole('button', { name: 'Enviar ao dev' }))
    await waitFor(() => expect(body(fn, 'POST /api/cards/PRD-2/questions')).toEqual({ text: 'Começa quando?', addressed_to: 'dev' }))
  })

  it('resposta mostra a caminho do card do dev', () => {
    mockFetch({})
    const respondida = pergunta({ id: 5, card_id: 3, origin: 'agent', asked_by_side: 'dev', from_device: true,
      answer: 'Qualquer navegador.', answered_by: 1, answered_at: '2026-11-22T09:00:00Z', answer_origin: 'web' })
    // Resposta escrita no dispositivo não está "a caminho".
    const doDev = pergunta({ id: 6, card_id: 3, author_id: 1, addressed_to: 'dev',
      answer: 'Sim.', answered_by: 2, answered_at: '2026-11-22T09:30:00Z', answer_origin: 'agent' })
    // Pergunta no item da web: não há card para onde ir.
    const doItem = pergunta({ id: 7, answer: 'Ok.', answered_by: 1, answered_at: '2026-11-22T09:40:00Z', answer_origin: 'web' })
    render(story({ questions: [doItem, doDev, respondida] }))
    const [itemQ, devQ, agenteQ] = within(screen.getByRole('region', { name: 'Perguntas entre produto e dev' })).getAllByRole('listitem')
    expect(agenteQ).toHaveTextContent('respondida')
    expect(agenteQ).toHaveTextContent('Qualquer navegador.')
    expect(agenteQ).toHaveTextContent('a caminho do NAC-61')
    expect(agenteQ).not.toHaveTextContent(/entregue/i)
    expect(within(agenteQ).queryByRole('textbox')).not.toBeInTheDocument()
    expect(devQ).not.toHaveTextContent('a caminho')
    expect(itemQ).not.toHaveTextContent('a caminho')
  })
})
