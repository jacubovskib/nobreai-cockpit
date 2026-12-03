import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { KnowledgeSettings } from './KnowledgeSettings'
import type { Settings } from '../../api/types'

type Reply = unknown
function mock(put: Reply) {
  const fn = vi.fn(async (url: string, init?: { method?: string; body?: string }) => {
    if (url === '/api/settings' && init?.method === 'PUT') {
      if (put && typeof put === 'object' && 'status' in put && 'body' in put) {
        const o = put as { status: number; body: unknown }
        return new Response(JSON.stringify(o.body), { status: o.status })
      }
      return new Response(JSON.stringify(put), { status: 200 })
    }
    return new Response('{}', { status: 404 })
  })
  vi.stubGlobal('fetch', fn)
  return fn
}
const puts = (fn: ReturnType<typeof mock>) =>
  fn.mock.calls.filter(([u, i]) => u === '/api/settings' && i?.method === 'PUT').map(([, i]) => JSON.parse(i?.body ?? '{}'))

function show(s: Partial<Settings>) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<QueryClientProvider client={qc}><KnowledgeSettings settings={s as Settings} /></QueryClientProvider>)
}
afterEach(() => vi.unstubAllGlobals())

const settings: Partial<Settings> = {
  rules: { goal: true, how_to_test: false },
  knowledge_agent: 'auto', knowledge_sweep_minutes: 60, knowledge_max_pages: 2000,
  knowledge_go_to_source: true, knowledge_model: '', knowledge_max_usd: 0.5,
}

describe('KnowledgeSettings', () => {
  it('salvar manda os seis campos (com as regras)', async () => {
    const fn = mock(settings)
    show(settings)
    fireEvent.change(screen.getByRole('combobox', { name: 'Quem responde as perguntas' }), { target: { value: 'kiro' } })
    fireEvent.change(screen.getByRole('textbox', { name: 'Atualizar a curadoria a cada (minutos)' }), { target: { value: '120' } })
    fireEvent.change(screen.getByRole('textbox', { name: 'Máximo de páginas na curadoria' }), { target: { value: '5.000' } })
    fireEvent.click(screen.getByRole('checkbox', { name: /Ir ao Confluence/ }))
    fireEvent.change(screen.getByRole('textbox', { name: 'Modelo nas perguntas' }), { target: { value: 'haiku' } })
    fireEvent.change(screen.getByRole('textbox', { name: 'Limite por pergunta (US$, só no Claude Code)' }), { target: { value: '0,25' } })
    fireEvent.click(screen.getByRole('button', { name: 'Salvar Second Brain' }))
    await waitFor(() => expect(puts(fn)).toHaveLength(1))
    expect(puts(fn)[0]).toEqual({
      rules: { goal: true, how_to_test: false },
      knowledge_agent: 'kiro', knowledge_sweep_minutes: 120, knowledge_max_pages: 5000,
      knowledge_go_to_source: false, knowledge_model: 'haiku', knowledge_max_usd: 0.25,
    })
    expect(await screen.findByText('Salvo.')).toBeInTheDocument()
  })

  it('sem os campos no daemon, usa os padrões', async () => {
    mock({})
    show({ rules: {} })
    expect(screen.getByRole('combobox', { name: 'Quem responde as perguntas' })).toHaveValue('auto')
    expect(screen.getByRole('textbox', { name: 'Atualizar a curadoria a cada (minutos)' })).toHaveValue('60')
    expect(screen.getByRole('textbox', { name: 'Máximo de páginas na curadoria' })).toHaveValue('2000')
    expect(screen.getByRole('checkbox', { name: /Ir ao Confluence/ })).toBeChecked()
    expect(screen.getByRole('textbox', { name: 'Limite por pergunta (US$, só no Claude Code)' })).toHaveValue('0,5')
  })

  it('o 400 do daemon aparece na ErrorLine', async () => {
    mock({ status: 400, body: { error: 'knowledge_sweep_minutes deve ficar entre 15 e 1440' } })
    show(settings)
    fireEvent.change(screen.getByRole('textbox', { name: 'Atualizar a curadoria a cada (minutos)' }), { target: { value: '5' } })
    fireEvent.click(screen.getByRole('button', { name: 'Salvar Second Brain' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('knowledge_sweep_minutes deve ficar entre 15 e 1440')
  })

  it('número inválido não chega ao daemon', async () => {
    const fn = mock(settings)
    show(settings)
    fireEvent.change(screen.getByRole('textbox', { name: 'Máximo de páginas na curadoria' }), { target: { value: 'muitas' } })
    fireEvent.click(screen.getByRole('button', { name: 'Salvar Second Brain' }))
    expect(await screen.findByRole('alert')).toBeInTheDocument()
    expect(puts(fn)).toHaveLength(0)
  })

  it('nenhum texto diz "varredura"', () => {
    mock(settings)
    show(settings)
    expect(document.body.textContent).not.toMatch(/varredura/i)
  })
})
