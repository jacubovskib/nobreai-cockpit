import '@testing-library/jest-dom/vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Card, Project } from '../../api/types'
import { NewTerminal } from './NewTerminal'

const proj = (id: number, name: string, path: string, parent_id: number | null = null): Project => ({ id, name, path, capture: true, base_branch: 'main', parent_id, kind: 'repo' })
const PROJECTS = [proj(1, 'loja', '/w/loja'), proj(2, 'web', '/w/loja/web', 1), proj(3, 'solo', '/w/solo')]
const card = (key: string, project_id: number, column = 'backlog') => ({ key, title: 'T ' + key, project_id, column, updated_at: '2026-01-01T00:00:00Z' }) as unknown as Card
const CARDS = [card('NAC-1', 1), card('NAC-2', 2), card('NAC-9', 1, 'concluido'), card('NAC-5', 3)]
const AGENTS = [
  { agent: 'claude', detection: { found: true } },
  { agent: 'codex', detection: { found: false } },
]
const json = (v: unknown, status = 200) => new Response(JSON.stringify(v), { status })

type Handler = (url: string, init?: RequestInit) => Response
function stub(agents: unknown = AGENTS, post: Handler = () => json({ id: 'new1' }, 201)) {
  const f = vi.fn(async (url: string, init?: RequestInit) => {
    if (url === '/api/agents') return typeof agents === 'number' ? json({}, agents) : json(agents)
    return post(url, init)
  })
  vi.stubGlobal('fetch', f)
  return f
}
const posts = (f: ReturnType<typeof stub>) =>
  f.mock.calls.filter(([, i]) => (i as RequestInit | undefined)?.method === 'POST').map(([u, i]) => ({ url: u as string, body: JSON.parse(String((i as RequestInit).body)) }))

function setup(o: { defaultProjectId?: number | null; projects?: Project[] } = {}) {
  const onCreated = vi.fn()
  const onClose = vi.fn()
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <NewTerminal projects={o.projects ?? PROJECTS} cards={CARDS} defaultProjectId={o.defaultProjectId === undefined ? null : o.defaultProjectId} onCreated={onCreated} onClose={onClose} />
    </QueryClientProvider>,
  )
  return { onCreated, onClose }
}
const create = () => screen.getByRole('button', { name: 'Criar terminal' })
const ready = async () => { await waitFor(() => expect(create()).toBeEnabled()) }

afterEach(() => vi.unstubAllGlobals())

describe('NewTerminal', () => {
  it('abre o diálogo com Projeto, Agente e Card', async () => {
    stub()
    setup()
    expect(screen.getByRole('dialog', { name: 'Novo terminal' })).toBeInTheDocument()
    expect(screen.getByLabelText('Projeto')).toBeInTheDocument()
    expect(screen.getByLabelText('Agente')).toBeInTheDocument()
    expect(screen.getByLabelText('Card')).toBeInTheDocument()
    await ready()
  })

  it('o projeto padrão é o defaultProjectId; sem ele, o primeiro', async () => {
    stub()
    setup({ defaultProjectId: 3 })
    expect(screen.getByLabelText('Projeto')).toHaveValue('3')
    await ready()
  })
  it('sem defaultProjectId usa o primeiro projeto', async () => {
    stub()
    setup()
    expect(screen.getByLabelText('Projeto')).toHaveValue('1')
    await ready()
  })

  it('agente não instalado fica desligado com "(não instalado)"', async () => {
    stub()
    setup()
    await ready()
    const opt = screen.getByRole('option', { name: /Codex.*\(não instalado\)/ })
    expect(opt).toBeDisabled()
    expect(screen.getByLabelText('Agente')).toHaveValue('claude')
  })

  it('sem agente instalado mostra o aviso e desliga o botão', async () => {
    stub([{ agent: 'claude', detection: { found: false } }])
    setup()
    expect(await screen.findByText('Nenhum agente instalado.')).toBeInTheDocument()
    expect(create()).toBeDisabled()
  })
  it('GET /api/agents com erro age como lista vazia', async () => {
    stub(500)
    setup()
    expect(await screen.findByText('Nenhum agente instalado.')).toBeInTheDocument()
    expect(create()).toBeDisabled()
  })

  it('"Outra pasta…" mostra o caminho, esconde o Card e exige caminho absoluto', async () => {
    stub()
    setup()
    await ready()
    fireEvent.change(screen.getByLabelText('Projeto'), { target: { value: 'outra' } })
    expect(screen.queryByLabelText('Card')).not.toBeInTheDocument()
    const path = screen.getByLabelText('Caminho da pasta')
    expect(create()).toBeDisabled()
    fireEvent.change(path, { target: { value: 'relativo/x' } })
    expect(create()).toBeDisabled()
    fireEvent.change(path, { target: { value: '/tmp/x' } })
    expect(create()).toBeEnabled()
  })

  it('o Card lista só os não concluídos do projeto e dos filhos', async () => {
    stub()
    setup()
    await ready()
    const opts = Array.from(screen.getByLabelText('Card').querySelectorAll('option')).map((o) => o.value)
    expect(opts).toEqual(['', 'NAC-1', 'NAC-2'])
  })

  it('sem card manda POST /api/terminals e chama onCreated', async () => {
    const f = stub()
    const { onCreated } = setup({ defaultProjectId: 3 })
    await ready()
    fireEvent.click(create())
    await waitFor(() => expect(onCreated).toHaveBeenCalledWith('new1'))
    expect(posts(f)).toEqual([{ url: '/api/terminals', body: { agent: 'claude', dir: '/w/solo' } }])
  })

  it('outra pasta manda o caminho digitado', async () => {
    const f = stub()
    const { onCreated } = setup()
    await ready()
    fireEvent.change(screen.getByLabelText('Projeto'), { target: { value: 'outra' } })
    fireEvent.change(screen.getByLabelText('Caminho da pasta'), { target: { value: '/tmp/x' } })
    fireEvent.click(create())
    await waitFor(() => expect(onCreated).toHaveBeenCalledWith('new1'))
    expect(posts(f)[0].body).toEqual({ agent: 'claude', dir: '/tmp/x' })
  })

  it('com card usa o continue em background e chama onCreated(terminal_id)', async () => {
    const f = stub(AGENTS, () => json({ terminal_id: 'tc1' }))
    const { onCreated } = setup()
    await ready()
    fireEvent.change(screen.getByLabelText('Card'), { target: { value: 'NAC-2' } })
    fireEvent.click(create())
    await waitFor(() => expect(onCreated).toHaveBeenCalledWith('tc1'))
    expect(posts(f)).toEqual([{ url: '/api/cards/NAC-2/continue', body: { agent: 'claude', mode: 'background' } }])
  })

  it('continue sem terminal_id mostra erro e não chama onCreated', async () => {
    stub(AGENTS, () => json({}))
    const { onCreated } = setup()
    await ready()
    fireEvent.change(screen.getByLabelText('Card'), { target: { value: 'NAC-1' } })
    fireEvent.click(create())
    expect(await screen.findByRole('alert')).toHaveTextContent('O agente abriu fora do Cockpit.')
    expect(onCreated).not.toHaveBeenCalled()
  })

  it('409 mostra a mensagem e "Forçar mesmo assim" reenvia com force', async () => {
    let n = 0
    const f = stub(AGENTS, () => (n++ === 0 ? json({ error: 'card já tem sessão viva', code: 'live_session' }, 409) : json({ terminal_id: 'tf' })))
    const { onCreated } = setup()
    await ready()
    fireEvent.change(screen.getByLabelText('Card'), { target: { value: 'NAC-1' } })
    fireEvent.click(create())
    expect(await screen.findByRole('alert')).toHaveTextContent('card já tem sessão viva')
    fireEvent.click(screen.getByRole('button', { name: 'Forçar mesmo assim' }))
    await waitFor(() => expect(onCreated).toHaveBeenCalledWith('tf'))
    expect(posts(f)[1].body).toEqual({ agent: 'claude', mode: 'background', force: true })
  })

  it('outro erro mostra a mensagem do servidor', async () => {
    stub(AGENTS, () => json({ error: 'pasta inexistente' }, 400))
    const { onCreated } = setup()
    await ready()
    fireEvent.click(create())
    expect(await screen.findByRole('alert')).toHaveTextContent('pasta inexistente')
    expect(screen.queryByRole('button', { name: 'Forçar mesmo assim' })).not.toBeInTheDocument()
    expect(onCreated).not.toHaveBeenCalled()
  })

  it('Esc e Cancelar chamam onClose', async () => {
    stub()
    const { onClose } = setup()
    await ready()
    fireEvent.keyDown(window, { key: 'Escape' })
    expect(onClose).toHaveBeenCalledTimes(1)
    fireEvent.click(screen.getByRole('button', { name: 'Cancelar' }))
    expect(onClose).toHaveBeenCalledTimes(2)
  })
})
