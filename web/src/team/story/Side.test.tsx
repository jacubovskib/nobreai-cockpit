import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Side } from './Side'
import { ana, beto, card, dev, field, mockFetch, storyFixture, wrap } from '../testutil'
import type { Card, Effort, ImplView, Member, StoryView } from '../types'
import { CUSTO_RESTRITO } from '../ui'

afterEach(() => vi.unstubAllGlobals())

const membros = [ana, beto] as Member[]

const impl = (o: Partial<ImplView> = {}, d: Partial<Card['dev']> = {}): ImplView => ({
  ...card({ id: 3, key: 'PRD-3', local_key: 'NAC-61', story_key: 'PRD-2', title: field('Fluxo de reset'), column: 'pausado', owner_member_id: 2, synced: true,
    dev: { ...dev, where_stopped: 'falta a tela de erro', cost_usd: 1.5, cost_restricted: false,
      sessions: [{ agent: 'claude', model: 'opus', started_at: '2026-11-22T07:00:00Z', ended_at: null, duration_s: 60,
        input: 1, output: 1, cache_read: 1, cache_write: 1, cost_usd: 1.5, cost_restricted: false }], ...d } }),
  status: 'pausado', plan: { done: 2, total: 4, tasks: [
    { n: 1, title: 'Rota', status: 'concluida' }, { n: 2, title: 'E-mail', status: 'concluida' },
    { n: 3, title: 'Tela', status: 'em_andamento' }, { n: 4, title: 'Testes', status: 'a_fazer' },
  ] }, sessions: 1, ...o,
} as ImplView)

const esforco = (o: Partial<Effort> = {}): Effort => ({
  cost: { cost_usd: 1.5, cost_restricted: false }, duration_s: 3600, active_s: null, tokens: 36000, tokens_restricted: false, ...o,
})

function story(o: Partial<StoryView> = {}, item: Partial<Card> = {}): StoryView {
  return { ...storyFixture, item: { ...storyFixture.item, assignee_id: 2, ...item }, impl: [impl()], effort: esforco(), ...o }
}

const render = (s: StoryView) => wrap(<Side s={s} membros={membros} />)
const bloco = (nome: string) => screen.getByRole('region', { name: nome })

describe('Coluna lateral da história', () => {
  it('plano 2 de 4 com barra', () => {
    render(story())
    const cards = bloco('Cards de implementação')
    const link = within(cards).getByRole('link', { name: 'NAC-61' })
    expect(link).toHaveAttribute('href', '/card/PRD-3')
    expect(link).toHaveAttribute('title', 'PRD-3')
    expect(cards).toHaveTextContent('pausado')
    expect(cards).toHaveTextContent('Fluxo de reset')
    expect(cards).toHaveTextContent('Onde parei: falta a tela de erro')
    expect(cards).toHaveTextContent('Plano · 2 de 4 tarefas')
    const partes = within(cards).getAllByTestId('parte-plano')
    expect(partes).toHaveLength(4)
    expect(partes.map((p) => p.dataset.feita)).toEqual(['true', 'true', 'false', 'false'])
    expect(cards).toHaveTextContent('Claude Code de Beto · 1 sessão · US$ 1,50')
  })

  it('item que é o próprio card não aponta para outra página', () => {
    render(story({ impl: [impl({ id: storyFixture.item.id, key: 'PRD-2', local_key: 'NAC-50' })] }))
    const cards = bloco('Cards de implementação')
    expect(within(cards).queryByRole('link')).not.toBeInTheDocument()
    expect(within(cards).getByText('NAC-50')).toHaveAttribute('title', 'PRD-2')
  })

  it('card bloqueado mostra o bloqueio', () => {
    render(story({ impl: [impl({ sessions: 0, plan: null }, { sessions: [], blocked_by: 'NAC-60', cost_usd: null })] }))
    expect(bloco('Cards de implementação')).toHaveTextContent('0 sessões · bloqueado por NAC-60')
  })

  it('custo restrito mostra a frase', () => {
    render(story({
      impl: [impl({}, { cost_usd: null, cost_restricted: true })],
      effort: esforco({ cost: { cost_usd: null, cost_restricted: true }, tokens: null, tokens_restricted: true }),
    }))
    const cards = bloco('Cards de implementação')
    expect(cards).toHaveTextContent(CUSTO_RESTRITO)
    expect(cards).not.toHaveTextContent('US$')
    const esf = bloco('Esforço até agora')
    expect(within(esf).getAllByText(CUSTO_RESTRITO)).toHaveLength(2) // custo e tokens
    expect(esf).not.toHaveTextContent('US$')
    expect(esf).not.toHaveTextContent('36')
  })

  it('esforço divide agente e espera quando há active_s', () => {
    render(story({ effort: esforco({ duration_s: 5400, active_s: 1800, tokens: 36000, tokens_partial: true, cost: { cost_usd: 2, cost_restricted: false, partial: true } }) }))
    const esf = bloco('Esforço até agora')
    expect(esf).toHaveTextContent('Custo de IA')
    expect(esf).toHaveTextContent('US$ 2,00')
    expect(esf).toHaveTextContent('Tempo em sessão')
    expect(esf).toHaveTextContent('1h30min')
    expect(esf).toHaveTextContent('agente trabalhando 30min · parado esperando o dev 1h00min')
    expect(esf).toHaveTextContent('Tokens')
    expect(esf).toHaveTextContent('36.000')
    expect(within(esf).getAllByText('parcial').map((p) => p.title)).toEqual(['parte do custo não é compartilhada', 'parte dos tokens não é compartilhada'])
  })

  it('esforço sem active_s não divide', () => {
    render(story({ effort: esforco({ active_s: null }) }))
    expect(bloco('Esforço até agora')).not.toHaveTextContent('agente trabalhando')
  })

  it('projetar mostra o texto do estado', () => {
    const { unmount } = render(story())
    const iniciado = within(bloco('Levar para um agente')).getByRole('button', { name: 'Projetar implementação · já iniciado por Beto' })
    expect(iniciado).toBeDisabled()
    unmount()

    const r2 = render(story({ impl: [] }))
    expect(within(bloco('Levar para um agente')).getByRole('button', { name: 'Projetar implementação · Beto inicia no próprio Cockpit' })).toBeDisabled()
    r2.unmount()

    render(story({ impl: [] }, { assignee_id: null }))
    expect(within(bloco('Levar para um agente')).getByRole('button', { name: 'Projetar implementação · atribua a alguém' })).toBeDisabled()
  })

  it('copiar como markdown vira Markdown copiado', async () => {
    mockFetch({})
    render(story({ markdown: '# PRD-2 · Recuperar senha\n' }))
    const write = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: write }, configurable: true })
    await userEvent.click(screen.getByRole('button', { name: 'Copiar como markdown' }))
    await waitFor(() => expect(write).toHaveBeenCalledWith('# PRD-2 · Recuperar senha\n'))
    expect(await screen.findByRole('button', { name: 'Markdown copiado' })).toBeInTheDocument()
    expect(bloco('Levar para um agente')).toHaveTextContent('O markdown leva história, critérios, decisões e perguntas abertas. Cole no ChatGPT, Gemini ou qualquer assistente.')
  })

  it('pacote de retomada abre só leitura', async () => {
    mockFetch({})
    render(story({ package: '# PRD-2\n\n# NAC-61\n' }))
    await userEvent.click(screen.getByRole('button', { name: 'Ver pacote de retomada' }))
    const dlg = screen.getByRole('dialog', { name: 'Pacote de retomada' })
    const texto = within(dlg).getByRole('textbox', { name: 'Pacote de retomada' })
    expect(texto).toHaveAttribute('readonly')
    expect(texto).toHaveValue('# PRD-2\n\n# NAC-61\n')
    expect(texto).toHaveFocus()
    await userEvent.click(within(dlg).getByRole('button', { name: 'Fechar' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('o que produto vê', () => {
    render(story())
    expect(bloco('O que produto vê')).toHaveTextContent(
      'Sobe para o servidor do time: título, onde parei, plano, decisões, perguntas e custo. Prompts, transcript, comandos e código ficam na máquina do dev.')
  })
})
