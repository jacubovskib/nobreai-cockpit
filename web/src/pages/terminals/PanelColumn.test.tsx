import '@testing-library/jest-dom/vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { PanelColumn } from './PanelColumn'
import { registerInput, type TileInputHandle } from './inputRegistry'

const json = (v: unknown) => new Response(JSON.stringify(v), { status: 200 })
const PROJECT = { id: 1, name: 'loja', path: '/w/loja', capture: true, base_branch: 'main', parent_id: null, kind: 'repo' as const }
const prompt = (o: object) => ({ id: 1, name: 'Revisar', slug: 'revisar', tag: '', description: '', body: '', agents: ['claude'], project_id: null, is_default_handoff: false, uses: 0, last_used_at: null, ...o })
const card = (o: object) => ({ id: 1, key: 'NAC-7', title: 'Título', where_stopped: 'x', column: 'em_andamento', updated_at: '2026-11-20T10:00:00Z', ...o })
const mem = (o: object) => ({ id: 1, project_id: null, rule: 'regra', do: 'fazer', status: 'ativa', ...o })

let prompts: object[] = []
let cards: object[] = []
let mems: object[] = []

function mount(over: Partial<React.ComponentProps<typeof PanelColumn>> = {}) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <PanelColumn terminalId="t1" agent="claude" project={PROJECT} cardKey="NAC-7" ended={false} {...over} />
    </QueryClientProvider>,
  )
}

const handle = (): TileInputHandle => ({ insert: vi.fn(), pickPrompt: vi.fn(), focus: vi.fn() })
let off: () => void = () => {}
let h: TileInputHandle

beforeEach(() => {
  h = handle()
  off = registerInput('t1', h)
  prompts = [prompt({}), prompt({ id: 2, name: 'Outro agente', slug: 'kiro-only', agents: ['kiro'] })]
  cards = [card({}), card({ id: 2, key: 'NAC-8', title: 'Pronto', column: 'concluido' })]
  mems = [mem({})]
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url === '/api/prompts') return json(prompts)
    if (url === '/api/cards') return json(cards)
    if (url.startsWith('/api/memories')) return json(mems)
    return json([])
  }))
})
afterEach(() => { off(); vi.unstubAllGlobals() })

describe('PanelColumn', () => {
  it('três abas, Prompts selecionada ao abrir', async () => {
    mount()
    expect(screen.getByRole('tablist', { name: 'Tipo de peça' })).toBeInTheDocument()
    expect(screen.getAllByRole('tab').map((t) => t.textContent)).toEqual(['Prompts', 'Memórias', 'Cards'])
    expect(screen.getByRole('tab', { name: 'Prompts' })).toHaveAttribute('aria-selected', 'true')
    await screen.findByText('Revisar')
    expect(screen.queryByText('Outro agente')).toBeNull()
  })

  it('clicar num prompt chama pickPrompt', async () => {
    mount()
    fireEvent.click(await screen.findByText('Revisar'))
    expect(h.pickPrompt).toHaveBeenCalledWith('revisar')
  })

  it('memória aparece sem busca e insere memoryPiece', async () => {
    mount()
    fireEvent.click(screen.getByRole('tab', { name: 'Memórias' }))
    fireEvent.click(await screen.findByText('regra — fazer'))
    expect(h.insert).toHaveBeenCalledWith('regra — fazer')
  })

  it('card insere cardPiece e concluído não aparece', async () => {
    mount()
    fireEvent.click(screen.getByRole('tab', { name: 'Cards' }))
    fireEvent.click(await screen.findByText('NAC-7 · Título'))
    expect(h.insert).toHaveBeenCalledWith('NAC-7 · Título\nOnde parei: x')
    expect(screen.queryByText('NAC-8 · Pronto')).toBeNull()
  })

  it('a busca filtra só a aba ativa; vazio mostra Nada encontrado.', async () => {
    mount()
    await screen.findByText('Revisar')
    fireEvent.change(screen.getByLabelText('Buscar peças'), { target: { value: 'zzz' } })
    expect(screen.getByText('Nada encontrado.')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('tab', { name: 'Cards' }))
    expect(await screen.findByText('NAC-7 · Título')).toBeInTheDocument()
  })

  it('mais de 50 itens mostra 50 e a linha de refinar', async () => {
    cards = Array.from({ length: 60 }, (_, i) => card({ id: i + 1, key: 'NAC-' + (i + 100), title: 'Item' }))
    mount()
    fireEvent.click(screen.getByRole('tab', { name: 'Cards' }))
    await screen.findAllByText(/Item/)
    expect(screen.getAllByRole('button', { name: /Item/ })).toHaveLength(50)
    expect(screen.getByText('Refine a busca para ver mais.')).toBeInTheDocument()
  })

  it('sem handle os itens ficam desligados com o aviso', async () => {
    off()
    mount()
    const b = await screen.findByRole('button', { name: /Revisar/ })
    expect(b).toBeDisabled()
    expect(screen.getByText('Libere a entrada para inserir.')).toBeInTheDocument()
  })

  it('encerrado avisa Terminal encerrado.', async () => {
    off()
    mount({ ended: true })
    expect(await screen.findByText('Terminal encerrado.')).toBeInTheDocument()
    expect(screen.queryByText('Libere a entrada para inserir.')).toBeNull()
  })

  it('tabpanel ligado à aba ativa, ids e roving tabIndex', async () => {
    mount()
    const tab = screen.getByRole('tab', { name: 'Prompts' })
    const panel = screen.getByRole('tabpanel')
    expect(panel).toHaveAttribute('aria-labelledby', tab.id)
    expect(tab).toHaveAttribute('aria-controls', panel.id)
    expect(tab).toHaveAttribute('tabindex', '0')
    expect(screen.getByRole('tab', { name: 'Cards' })).toHaveAttribute('tabindex', '-1')
    expect(screen.getByRole('tablist', { name: 'Tipo de peça' })).toBeInTheDocument()
    await screen.findByText('Revisar')
  })

  it('setas trocam de aba e levam o foco', async () => {
    mount()
    const prompts = screen.getByRole('tab', { name: 'Prompts' })
    prompts.focus()
    fireEvent.keyDown(prompts, { key: 'ArrowRight' })
    const mems = screen.getByRole('tab', { name: 'Memórias' })
    expect(mems).toHaveAttribute('aria-selected', 'true')
    expect(mems).toHaveFocus()
    fireEvent.keyDown(mems, { key: 'ArrowLeft' })
    fireEvent.keyDown(screen.getByRole('tab', { name: 'Prompts' }), { key: 'ArrowLeft' })
    expect(screen.getByRole('tab', { name: 'Cards' })).toHaveFocus()
    await screen.findByText('NAC-7 · Título')
  })

  it('enquanto carrega mostra Carregando…, não Nada encontrado.', async () => {
    vi.stubGlobal('fetch', vi.fn(() => new Promise<Response>(() => {})))
    mount()
    expect(screen.getByText('Carregando…')).toBeInTheDocument()
    expect(screen.queryByText('Nada encontrado.')).toBeNull()
  })

  it('itens levam title com o rótulo', async () => {
    mount()
    expect(await screen.findByRole('button', { name: /Revisar/ })).toHaveAttribute('title', 'Revisar')
  })
})
