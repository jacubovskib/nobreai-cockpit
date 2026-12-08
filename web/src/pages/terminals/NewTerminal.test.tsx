import '@testing-library/jest-dom/vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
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
// GET /api/fs/dirs: a home é /h/u, com as subpastas loja e solo; outro caminho volta sem subpastas.
const HOME = '/h/u'
function dirs(url: string) {
  const p = new URL(url, 'http://x').searchParams.get('path') ?? HOME
  const sub = p === HOME ? [{ name: 'loja', path: HOME + '/loja', git: true, registered: false }, { name: 'solo', path: HOME + '/solo', git: false, registered: false }] : []
  return json({ path: p, parent: p === HOME ? '' : HOME, dirs: sub })
}
function stub(agents: unknown = AGENTS, post: Handler = () => json({ id: 'new1' }, 201)) {
  const f = vi.fn(async (url: string, init?: RequestInit) => {
    if (url === '/api/agents') return typeof agents === 'number' ? json({}, agents) : json(agents)
    if (url.startsWith('/api/fs/dirs')) return dirs(url)
    return post(url, init)
  })
  vi.stubGlobal('fetch', f)
  return f
}
const posts = (f: ReturnType<typeof stub>) =>
  f.mock.calls.filter(([, i]) => (i as RequestInit | undefined)?.method === 'POST').map(([u, i]) => ({ url: u as string, body: JSON.parse(String((i as RequestInit).body)) }))

function setup(o: { defaultProjectId?: number | null; projects?: Project[]; qc?: QueryClient; cards?: Card[] } = {}) {
  const onCreated = vi.fn()
  const onClose = vi.fn()
  const qc = o.qc ?? new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const ui = (projects: Project[]) => (
    <QueryClientProvider client={qc}>
      <MemoryRouter>
        <NewTerminal projects={projects} cards={o.cards ?? CARDS} defaultProjectId={o.defaultProjectId === undefined ? null : o.defaultProjectId} onCreated={onCreated} onClose={onClose} />
      </MemoryRouter>
    </QueryClientProvider>
  )
  const r = render(ui(o.projects ?? PROJECTS))
  return { onCreated, onClose, unmount: r.unmount, setProjects: (p: Project[]) => r.rerender(ui(p)) }
}
const create = () => screen.getByRole('button', { name: 'Criar terminal' })
// Escolhe a pasta pelo seletor (abre sozinho em "Outra pasta…" sem pasta;
// depois, por "Trocar pasta…"), colando o caminho.
async function pick(path: string) {
  if (!screen.queryByRole('group', { name: 'Escolher pasta' })) {
    if ((screen.getByLabelText('Projeto') as HTMLSelectElement).value !== 'outra') fireEvent.change(screen.getByLabelText('Projeto'), { target: { value: 'outra' } })
    else fireEvent.click(screen.getByRole('button', { name: /^(Escolher|Trocar) pasta…$/ }))
  }
  fireEvent.change(screen.getByLabelText('Colar caminho'), { target: { value: path } })
  fireEvent.click(screen.getByRole('button', { name: 'Ir' }))
  const name = path.split('/').filter(Boolean).pop()!
  await screen.findByRole('button', { name })
  fireEvent.click(screen.getByRole('button', { name: 'Usar esta pasta' }))
  expect(screen.getByLabelText('Pasta escolhida')).toHaveTextContent(path)
}
const ready = async () => { await waitFor(() => expect(create()).toBeEnabled()) }

afterEach(() => vi.unstubAllGlobals())

describe('NewTerminal', () => {
  it('a linha das contas do Claude da empresa traz o link editar em Contas', async () => {
  stub(AGENTS, (url) => (url === '/api/companies'
    ? json([{ id: 7, name: 'Bravonix', color: '', allowed_providers: [], claude_accounts: ['nobretech', 'bravonix'], claude_account: 'nobretech', created_at: '2026-12-04T00:00:00Z' }])
    : json({ id: 'new1' }, 201)))
  setup({ defaultProjectId: 1, projects: [{ ...proj(1, 'loja', '/w/loja'), company_id: 7 }] })
  expect(await screen.findByText('nobretech, bravonix')).toBeInTheDocument()
  expect(screen.getByRole('link', { name: 'editar em Contas' })).toHaveAttribute('href', '/config#contas')
})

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

  it('"Outra pasta…" abre o seletor de pastas na home, esconde o Card e exige uma pasta', async () => {
    stub()
    setup()
    await ready()
    fireEvent.change(screen.getByLabelText('Projeto'), { target: { value: 'outra' } })
    expect(screen.queryByLabelText('Card')).not.toBeInTheDocument()
    expect(screen.queryByPlaceholderText('/caminho/absoluto')).toBeNull()
    expect(screen.getByRole('group', { name: 'Escolher pasta' })).toBeInTheDocument()
    // Com o seletor aberto, os botões dele substituem Cancelar/Criar.
    expect(screen.queryByRole('button', { name: 'Criar terminal' })).toBeNull()
    fireEvent.click(await screen.findByRole('button', { name: /^loja\// }))
    await screen.findByRole('button', { name: 'loja' })
    fireEvent.click(screen.getByRole('button', { name: 'Usar esta pasta' }))
    expect(screen.getByLabelText('Pasta escolhida')).toHaveTextContent('/h/u/loja')
    expect(create()).toBeEnabled()
  })

  it('cancelar o seletor sem pasta deixa o botão Escolher pasta… e Criar desligado', async () => {
    stub()
    setup()
    await ready()
    fireEvent.change(screen.getByLabelText('Projeto'), { target: { value: 'outra' } })
    await screen.findByRole('button', { name: /^loja\// })
    fireEvent.click(screen.getByRole('button', { name: 'Cancelar' }))
    expect(screen.getByLabelText('Pasta escolhida')).toHaveTextContent('Nenhuma pasta escolhida')
    expect(screen.getByRole('button', { name: 'Escolher pasta…' })).toBeInTheDocument()
    expect(create()).toBeDisabled()
  })

  it('com o seletor aberto Esc fecha só o seletor', async () => {
    stub()
    const { onClose } = setup()
    await ready()
    fireEvent.change(screen.getByLabelText('Projeto'), { target: { value: 'outra' } })
    fireEvent.keyDown(window, { key: 'Escape' })
    expect(screen.queryByRole('group', { name: 'Escolher pasta' })).toBeNull()
    expect(onClose).not.toHaveBeenCalled()
    fireEvent.keyDown(window, { key: 'Escape' })
    expect(onClose).toHaveBeenCalled()
  })

  it('o foco vai a Colar caminho ao abrir o seletor e volta ao botão ao fechar', async () => {
    stub()
    setup()
    await ready()
    fireEvent.change(screen.getByLabelText('Projeto'), { target: { value: 'outra' } })
    expect(screen.getByLabelText('Colar caminho')).toHaveFocus()
    await screen.findByRole('button', { name: /^loja\// })
    fireEvent.click(screen.getByRole('button', { name: 'Cancelar' }))
    expect(screen.getByRole('button', { name: 'Escolher pasta…' })).toHaveFocus()
  })

  it('projetos que chegam com o seletor aberto: Esc fecha o diálogo de primeira', async () => {
    stub()
    const { onClose, setProjects } = setup({ projects: [] })
    await waitFor(() => expect(screen.getByLabelText('Agente')).toHaveValue('claude'))
    fireEvent.click(screen.getByRole('button', { name: 'Escolher pasta…' }))
    setProjects(PROJECTS)
    fireEvent.keyDown(window, { key: 'Escape' })
    expect(onClose).toHaveBeenCalled()
  })

  it('Enter em Colar caminho navega no seletor e não cria o terminal', async () => {
    const f = stub()
    setup()
    await ready()
    await pick('/h/u/solo')
    fireEvent.click(screen.getByRole('button', { name: 'Trocar pasta…' }))
    const paste = screen.getByLabelText('Colar caminho')
    fireEvent.change(paste, { target: { value: '/h/u/loja' } })
    const ev = new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true })
    paste.dispatchEvent(ev)
    expect(ev.defaultPrevented).toBe(true)
    await screen.findByRole('button', { name: 'loja' })
    expect(posts(f)).toHaveLength(0)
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

  it('outra pasta manda a pasta escolhida no seletor', async () => {
    const f = stub()
    const { onCreated } = setup()
    await ready()
    await pick('/h/u/loja')
    fireEvent.click(create())
    await waitFor(() => expect(onCreated).toHaveBeenCalledWith('new1'))
    expect(posts(f)[0].body).toEqual({ agent: 'claude', dir: '/h/u/loja' })
  })

  it('com card usa o continue em background e chama onCreated(terminal_id)', async () => {
    const f = stub(AGENTS, () => json({ terminal_id: 'tc1' }))
    const { onCreated } = setup()
    await ready()
    fireEvent.change(screen.getByLabelText('Card'), { target: { value: 'NAC-2' } })
    fireEvent.click(create())
    await waitFor(() => expect(onCreated).toHaveBeenCalledWith('tc1'))
    expect(posts(f)).toEqual([{ url: '/api/cards/NAC-2/continue', body: { agent: 'claude', mode: 'background', title: 'T NAC-2' } }])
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
    expect(posts(f)[1].body).toEqual({ agent: 'claude', mode: 'background', title: 'T NAC-1', force: true })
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

  it('409 sem code de sessão viva mostra só a mensagem, sem "Forçar mesmo assim"', async () => {
    stub(AGENTS, () => json({ error: 'conflito qualquer' }, 409))
    setup()
    await ready()
    fireEvent.change(screen.getByLabelText('Card'), { target: { value: 'NAC-1' } })
    fireEvent.click(create())
    expect(await screen.findByRole('alert')).toHaveTextContent('conflito qualquer')
    expect(screen.queryByRole('button', { name: 'Forçar mesmo assim' })).not.toBeInTheDocument()
  })

  it('409 de sessão viva sem card não oferece "Forçar mesmo assim"', async () => {
    stub(AGENTS, () => json({ error: 'sessão viva', code: 'live_session' }, 409))
    setup()
    await ready()
    fireEvent.click(create())
    expect(await screen.findByRole('alert')).toHaveTextContent('sessão viva')
    expect(screen.queryByRole('button', { name: 'Forçar mesmo assim' })).not.toBeInTheDocument()
  })

  it('o erro some ao mudar projeto, agente, card ou caminho', async () => {
    stub([{ agent: 'claude', detection: { found: true } }, { agent: 'codex', detection: { found: true } }], () => json({ error: 'pasta inexistente' }, 400))
    setup()
    await ready()
    const fail = async () => { fireEvent.click(create()); expect(await screen.findByRole('alert')).toHaveTextContent('pasta inexistente') }
    await fail()
    fireEvent.change(screen.getByLabelText('Card'), { target: { value: 'NAC-1' } })
    expect(screen.queryByRole('alert')).toBeNull()
    await fail()
    fireEvent.change(screen.getByLabelText('Agente'), { target: { value: 'codex' } })
    expect(screen.queryByRole('alert')).toBeNull()
    await fail()
    fireEvent.change(screen.getByLabelText('Projeto'), { target: { value: 'outra' } })
    expect(screen.queryByRole('alert')).toBeNull()
    await pick('/h/u/loja')
    await fail()
    await pick('/h/u/solo')
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('com a criação em andamento Esc, Cancelar e clique no fundo não fecham', async () => {
    stub(AGENTS, () => new Promise<Response>(() => {}) as unknown as Response)
    const { onClose } = setup()
    await ready()
    fireEvent.click(create())
    await waitFor(() => expect(create()).toBeDisabled())
    fireEvent.keyDown(window, { key: 'Escape' })
    fireEvent.click(screen.getByRole('button', { name: 'Cancelar' }))
    fireEvent.mouseDown(screen.getByRole('dialog').parentElement!)
    expect(onClose).not.toHaveBeenCalled()
  })

  it('clique no fundo fecha; Esc já tratado (defaultPrevented) não fecha', async () => {
    stub()
    const { onClose } = setup()
    await ready()
    const ev = new KeyboardEvent('keydown', { key: 'Escape', cancelable: true })
    ev.preventDefault()
    window.dispatchEvent(ev)
    expect(onClose).not.toHaveBeenCalled()
    fireEvent.mouseDown(screen.getByRole('dialog').parentElement!)
    expect(onClose).toHaveBeenCalledOnce()
  })

  it('Título é o primeiro campo e recebe o foco', async () => {
    stub()
    setup()
    const title = screen.getByLabelText('Título')
    expect(title).toHaveFocus()
    const fields = Array.from(screen.getByRole('dialog').querySelectorAll('input, select'))
    expect(fields[0]).toBe(title)
  })
  it('escolher card preenche o título vazio com o do card', async () => {
    stub()
    setup({ defaultProjectId: 1 })
    await ready()
    fireEvent.change(screen.getByLabelText('Card'), { target: { value: 'NAC-1' } })
    expect(screen.getByLabelText('Título')).toHaveValue('T NAC-1')
    fireEvent.change(screen.getByLabelText('Card'), { target: { value: 'NAC-2' } })
    expect(screen.getByLabelText('Título')).toHaveValue('T NAC-2')
    fireEvent.change(screen.getByLabelText('Card'), { target: { value: '' } })
    expect(screen.getByLabelText('Título')).toHaveValue('')
  })
  it('título digitado não é trocado pelo card', async () => {
    stub()
    setup({ defaultProjectId: 1 })
    await ready()
    fireEvent.change(screen.getByLabelText('Título'), { target: { value: 'Meu' } })
    fireEvent.change(screen.getByLabelText('Card'), { target: { value: 'NAC-1' } })
    expect(screen.getByLabelText('Título')).toHaveValue('Meu')
  })
  it('Outra pasta… limpa o título que ainda era a sugestão do card', async () => {
    stub()
    setup({ defaultProjectId: 1 })
    await ready()
    fireEvent.change(screen.getByLabelText('Card'), { target: { value: 'NAC-1' } })
    fireEvent.change(screen.getByLabelText('Projeto'), { target: { value: 'outra' } })
    expect(screen.getByLabelText('Título')).toHaveValue('')
  })
  it('envia o título no POST', async () => {
    const f = stub()
    setup({ defaultProjectId: 3 })
    await ready()
    fireEvent.change(screen.getByLabelText('Título'), { target: { value: 'Meu' } })
    fireEvent.click(create())
    await waitFor(() => expect(posts(f)).toHaveLength(1))
    expect(posts(f)[0].body).toMatchObject({ title: 'Meu' })
  })
  it('com card envia o título do card no continue', async () => {
    const f = stub()
    setup({ defaultProjectId: 1 })
    await ready()
    fireEvent.change(screen.getByLabelText('Card'), { target: { value: 'NAC-1' } })
    fireEvent.click(create())
    await waitFor(() => expect(posts(f)).toHaveLength(1))
    expect(posts(f)[0]).toMatchObject({ url: '/api/cards/NAC-1/continue', body: { title: 'T NAC-1' } })
  })
  it('título longo do card é cortado em 80 caracteres e perde as quebras de linha', async () => {
    const long = 'Primeira\nlinha ' + '🙂'.repeat(70) // 85 code points
    const f = stub()
    setup({ defaultProjectId: 1, cards: [{ ...card('NAC-1', 1), title: long } as Card, card('NAC-2', 1)] })
    await ready()
    fireEvent.change(screen.getByLabelText('Card'), { target: { value: 'NAC-1' } })
    const want = Array.from('Primeira linha ' + '🙂'.repeat(70)).slice(0, 80).join('')
    expect(screen.getByLabelText('Título')).toHaveValue(want)
    // Continua sendo a sugestão: outro card troca.
    fireEvent.change(screen.getByLabelText('Card'), { target: { value: 'NAC-2' } })
    expect(screen.getByLabelText('Título')).toHaveValue('T NAC-2')
    fireEvent.change(screen.getByLabelText('Card'), { target: { value: 'NAC-1' } })
    fireEvent.click(create())
    await waitFor(() => expect(posts(f)).toHaveLength(1))
    expect(Array.from(posts(f)[0].body.title as string)).toHaveLength(80)
    expect(posts(f)[0].body.title).toBe(want)
  })

  it('Título limita a 80 caracteres', () => {
    stub()
    setup()
    expect(screen.getByLabelText('Título')).toHaveAttribute('maxlength', '80')
  })

  it('foco começa no Título, Tab fica preso no diálogo e o foco volta ao fechar', async () => {
    stub()
    const opener = document.createElement('button')
    document.body.appendChild(opener)
    opener.focus()
    const { unmount } = setup()
    expect(screen.getByLabelText('Título')).toHaveFocus()
    await ready()
    const dialog = screen.getByRole('dialog')
    const items = Array.from(dialog.querySelectorAll<HTMLElement>('button:not([disabled]), input, select, textarea, [tabindex]')).filter((e) => e.tabIndex >= 0)
    const first = items[0]
    const last = items[items.length - 1]
    last.focus()
    fireEvent.keyDown(last, { key: 'Tab' })
    expect(first).toHaveFocus()
    fireEvent.keyDown(first, { key: 'Tab', shiftKey: true })
    expect(last).toHaveFocus()
    unmount()
    expect(opener).toHaveFocus()
    opener.remove()
  })

  it('enviar o formulário duas vezes seguidas faz um POST só', async () => {
    const f = stub()
    const { onCreated } = setup()
    await ready()
    await pick('/h/u/loja')
    const form = screen.getByLabelText('Título').closest('form')!
    expect(form).not.toBeNull()
    fireEvent.submit(form)
    fireEvent.submit(form)
    await waitFor(() => expect(onCreated).toHaveBeenCalledWith('new1'))
    expect(posts(f)).toHaveLength(1)
  })

  it('duplo clique em Criar terminal manda um POST só', async () => {
    const f = stub()
    const { onCreated } = setup({ defaultProjectId: 3 })
    await ready()
    fireEvent.click(create())
    fireEvent.click(create())
    await waitFor(() => expect(onCreated).toHaveBeenCalled())
    expect(posts(f)).toHaveLength(1)
  })

  it('trocar de projeto limpa o card', async () => {
    stub()
    setup()
    await ready()
    fireEvent.change(screen.getByLabelText('Card'), { target: { value: 'NAC-1' } })
    expect(screen.getByLabelText('Card')).toHaveValue('NAC-1')
    fireEvent.change(screen.getByLabelText('Projeto'), { target: { value: '3' } })
    fireEvent.change(screen.getByLabelText('Projeto'), { target: { value: '1' } })
    expect(screen.getByLabelText('Card')).toHaveValue('')
  })

  it('projeto sem pasta: sem card avisa e desliga; com card cria pelo continue', async () => {
    const f = stub(AGENTS, () => json({ terminal_id: 'tc' }))
    const { onCreated } = setup({ projects: [proj(1, 'loja', ''), proj(2, 'web', '/w/loja/web', 1)] })
    await waitFor(() => expect(screen.getByLabelText('Agente')).toHaveValue('claude'))
    expect(screen.getByText('Este projeto não tem pasta definida. Use Outra pasta…')).toBeInTheDocument()
    expect(create()).toBeDisabled()
    fireEvent.change(screen.getByLabelText('Card'), { target: { value: 'NAC-1' } })
    expect(screen.queryByText(/não tem pasta definida/)).toBeNull()
    expect(create()).toBeEnabled()
    fireEvent.click(create())
    await waitFor(() => expect(onCreated).toHaveBeenCalledWith('tc'))
    expect(posts(f)[0].url).toBe('/api/cards/NAC-1/continue')
  })

  it('projetos que chegam depois de abrir viram o padrão enquanto o seletor não foi tocado', async () => {
    stub()
    const { setProjects } = setup({ projects: [], defaultProjectId: 3 })
    expect(screen.getByLabelText('Projeto')).toHaveValue('outra')
    setProjects(PROJECTS)
    expect(screen.getByLabelText('Projeto')).toHaveValue('3')
    fireEvent.change(screen.getByLabelText('Projeto'), { target: { value: '1' } })
    setProjects([...PROJECTS, proj(4, 'nova', '/w/nova')])
    expect(screen.getByLabelText('Projeto')).toHaveValue('1')
    await ready()
  })

  it('GET /api/agents com erro avisa sem esperar as novas tentativas', async () => {
    stub(500)
    const qc = new QueryClient({ defaultOptions: { queries: { retry: 3, retryDelay: 60_000 } } })
    setup({ qc })
    expect(await screen.findByText('Nenhum agente instalado.')).toBeInTheDocument()
    expect(create()).toBeDisabled()
    qc.clear()
  })
})
