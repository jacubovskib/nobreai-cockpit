import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { App } from '../App'
import { Admin } from './Admin'
import { CAN_MEMBRO, ana, beto, gate, mockFetch, wrap } from '../testutil'

afterEach(() => vi.unstubAllGlobals())

const proj = { id: 1, name: 'api', repo_url: 'github.com/o/api', created_at: '' }
const base = (extra: Record<string, unknown> = {}) => ({
  'GET /api/me': ana, 'GET /api/members': [ana, beto], 'GET /api/projects': [proj],
  'GET /api/settings': { name: 'Time X', key_prefix: 'PRD', po_member_id: null, timezone: 'America/Sao_Paulo', sprint_days: 14, forecast_mode: 'nenhuma' }, 'GET /api/devices': [], 'GET /api/invites': [], ...extra,
})
const bodies = (f: ReturnType<typeof mockFetch>, method: string) =>
  f.mock.calls.filter((c) => (c[1] as RequestInit | undefined)?.method === method).map((c) => JSON.parse((c[1] as RequestInit).body as string))

// Com abas, só o conteúdo da aba ativa está visível e acessível (as outras ficam montadas, com hidden):
// cada teste abre a sua antes de verificar.
const abrir = async (nome: string) => userEvent.click(await screen.findByRole('tab', { name: nome }))
const MEMBROS = 'Membros e convites'

describe('Admin', () => {
  it('lista convites pendentes e Revogar chama DELETE e remove a linha', async () => {
    let lista = [
      { id: 7, email: 'novo@x.com', role: 'membro', created_at: '2026-12-01T10:00:00Z', expires_at: '2026-12-08T10:00:00Z' },
      { id: 8, email: 'outro@x.com', role: 'admin', created_at: '2026-12-01T10:00:00Z', expires_at: '2026-12-08T10:00:00Z' },
    ]
    const f = mockFetch(base({
      'GET /api/invites': () => ({ body: lista }),
      'DELETE /api/invites/7': () => { lista = lista.filter((i) => i.id !== 7); return { status: 204 } },
    }))
    wrap(<Admin />)
    await abrir(MEMBROS)
    expect(await screen.findByText('novo@x.com')).toBeInTheDocument()
    expect(screen.getByText('outro@x.com')).toBeInTheDocument()
    const g = screen.getByRole('group', { name: 'Convites pendentes' })
    const apagou = () => f.mock.calls.some((c) => c[0] === '/api/invites/7' && (c[1] as RequestInit).method === 'DELETE')
    await userEvent.click(within(g).getByRole('button', { name: 'Revogar convite de novo@x.com' }))
    expect(within(g).getByText('Revogar convite de novo@x.com?')).toBeInTheDocument()
    await userEvent.click(within(g).getByRole('button', { name: 'Voltar' }))
    expect(apagou()).toBe(false)
    await userEvent.click(within(g).getByRole('button', { name: 'Revogar convite de novo@x.com' }))
    await userEvent.click(within(g).getByRole('button', { name: 'Confirmar revogação' }))
    await waitFor(() => expect(screen.queryByText('novo@x.com')).toBeNull())
    expect(screen.getByText('outro@x.com')).toBeInTheDocument()
    expect(apagou()).toBe(true)
  })
  it('sem convites pendentes mostra a mensagem', async () => {
    mockFetch(base({ 'GET /api/invites': [] }))
    wrap(<Admin />)
    await abrir(MEMBROS)
    expect(await screen.findByText('Nenhum convite pendente')).toBeInTheDocument()
  })
  it('lista membros com papel e projetos', async () => {
    mockFetch(base())
    wrap(<Admin />)
    await abrir(MEMBROS)
    const m = await screen.findByRole('region', { name: 'Membros' })
    expect(await within(m).findByText('Ana')).toBeInTheDocument()
    expect(within(m).getAllByText('admin', { selector: '.team-badge' })).toHaveLength(1)
    expect(within(m).getAllByText('membro', { selector: '.team-badge' })).toHaveLength(1)
    await abrir('Projetos')
    const p = screen.getByRole('region', { name: 'Projetos' })
    expect(await within(p).findByText('api')).toBeInTheDocument()
    expect(within(p).getByText('github.com/o/api')).toBeInTheDocument()
    expect(within(p).queryByRole('link')).toBeNull()
  })
  it('convidar mostra o link e copia', async () => {
    const f = mockFetch(base({ 'POST /api/invites': { link: 'https://t/convite/abc' } }))
    wrap(<Admin />)
    await abrir(MEMBROS)
    const write = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: write }, configurable: true })
    await userEvent.type(await screen.findByLabelText('E-mail do convidado'), 'c@x.com')
    await userEvent.click(screen.getByRole('button', { name: 'Convidar' }))
    expect(await screen.findByLabelText(/Link do convite/)).toHaveValue('https://t/convite/abc')
    expect(bodies(f, 'POST')).toEqual([{ email: 'c@x.com', role: 'membro' }])
    await userEvent.click(screen.getByRole('button', { name: 'Copiar link' }))
    await waitFor(() => expect(write).toHaveBeenCalledWith('https://t/convite/abc'))
  })
  it('o link do convite pode ser dispensado', async () => {
    mockFetch(base({ 'POST /api/invites': { link: 'https://t/convite/abc' } }))
    wrap(<Admin />)
    await abrir(MEMBROS)
    const write = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: write }, configurable: true })
    await userEvent.type(await screen.findByLabelText('E-mail do convidado'), 'c@x.com')
    await userEvent.click(screen.getByRole('button', { name: 'Convidar' }))
    await screen.findByLabelText(/Link do convite/)
    await userEvent.click(screen.getByRole('button', { name: 'Copiar link' }))
    expect(await screen.findByText('Copiado')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Dispensar link' }))
    expect(screen.queryByLabelText(/Link do convite/)).toBeNull()
    expect(screen.queryByRole('button', { name: 'Copiar link' })).toBeNull()
    expect(screen.queryByText('Copiado')).toBeNull()
  })
  it('marca e desmarca papéis de aprovação enviando o conjunto inteiro', async () => {
    let roles = ['produto']
    const f = mockFetch(base({
      'GET /api/members': () => ({ body: [ana, { ...beto, approval_roles: roles }] }),
      [`PUT /api/members/${beto.id}/approval-roles`]: (init?: RequestInit) => { roles = JSON.parse(init!.body as string).roles; return { body: { ...beto, approval_roles: roles } } },
    }))
    wrap(<Admin />)
    await abrir(MEMBROS)
    const produto = await screen.findByRole('checkbox', { name: `Produto: ${beto.name}` })
    expect(produto).toBeChecked()
    expect(screen.getByRole('checkbox', { name: `Negócio: ${ana.name}` })).not.toBeChecked()
    await userEvent.click(screen.getByRole('checkbox', { name: `Tecnologia: ${beto.name}` }))
    await waitFor(() => expect(screen.getByRole('checkbox', { name: `Tecnologia: ${beto.name}` })).toBeChecked())
    await userEvent.click(screen.getByRole('checkbox', { name: `Produto: ${beto.name}` }))
    await waitFor(() => expect(screen.getByRole('checkbox', { name: `Produto: ${beto.name}` })).not.toBeChecked())
    expect(bodies(f, 'PUT')).toEqual([{ roles: ['produto', 'tecnologia'] }, { roles: ['tecnologia'] }])
  })

  it('remover membro pede confirmação na página', async () => {
    const confirm = vi.fn(() => true)
    vi.stubGlobal('confirm', confirm)
    const f = mockFetch(base({ 'DELETE /api/members/2': () => ({ status: 204, text: '' }) }))
    wrap(<Admin />)
    await abrir(MEMBROS)
    await userEvent.click(await screen.findByRole('button', { name: 'Remover Beto' }))
    expect(f.mock.calls.some((c) => (c[1] as RequestInit | undefined)?.method === 'DELETE')).toBe(false)
    expect(screen.getByText('Remover Beto?')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Confirmar remoção' }))
    await waitFor(() => expect(f.mock.calls.some((c) => c[0] === '/api/members/2' && (c[1] as RequestInit).method === 'DELETE')).toBe(true))
    expect(confirm).not.toHaveBeenCalled()
  })
  it('com a remoção pendente, Voltar e os outros Remover ficam desabilitados; o erro não passa para outro membro', async () => {
    const carla = { ...beto, id: 3, email: 'carla@x.com', name: 'Carla' }
    const g = gate()
    mockFetch(base({
      'GET /api/members': [ana, beto, carla],
      'DELETE /api/members/2': async () => { await g.wait; return { status: 409, body: { error: 'Beto não pôde sair' } } },
    }))
    wrap(<Admin />)
    await abrir(MEMBROS)
    const m = await screen.findByRole('region', { name: 'Membros' })
    await userEvent.click(await within(m).findByRole('button', { name: 'Remover Beto' }))
    await userEvent.click(within(m).getByRole('button', { name: 'Confirmar remoção' }))
    expect(within(m).getByRole('button', { name: 'Voltar' })).toBeDisabled()
    expect(within(m).getByRole('button', { name: 'Remover Carla' })).toBeDisabled()
    g.release()
    expect(await within(m).findByRole('alert')).toHaveTextContent('Beto não pôde sair')
    await userEvent.click(within(m).getByRole('button', { name: 'Remover Carla' }))
    expect(within(m).getByText('Remover Carla?')).toBeInTheDocument()
    expect(within(m).queryByRole('alert')).toBeNull()
  })
  it('remover membro atualiza membros e cards', async () => {
    mockFetch(base({ 'DELETE /api/members/2': () => ({ status: 204, text: '' }) }))
    const { qc } = wrap(<Admin />)
    await abrir(MEMBROS)
    const inv = vi.spyOn(qc, 'invalidateQueries')
    await userEvent.click(await screen.findByRole('button', { name: 'Remover Beto' }))
    await userEvent.click(screen.getByRole('button', { name: 'Confirmar remoção' }))
    await waitFor(() => expect(inv).toHaveBeenCalledWith({ queryKey: ['cards'] }))
    expect(inv).toHaveBeenCalledWith({ queryKey: ['members'] })
  })
  it('erro do servidor ao remover aparece na página', async () => {
    mockFetch(base({ 'DELETE /api/members/2': () => ({ status: 409, body: { error: 'não dá para remover o último administrador' } }) }))
    wrap(<Admin />)
    await abrir(MEMBROS)
    await userEvent.click(await screen.findByRole('button', { name: 'Remover Beto' }))
    await userEvent.click(screen.getByRole('button', { name: 'Confirmar remoção' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('último administrador')
  })
  it('o admin não tem o botão de remover a si mesmo', async () => {
    mockFetch(base())
    wrap(<Admin />)
    await abrir(MEMBROS)
    const m = await screen.findByRole('region', { name: 'Membros' })
    expect(await within(m).findByRole('button', { name: 'Remover Beto' })).toBeInTheDocument()
    expect(within(m).queryByRole('button', { name: 'Remover Ana' })).toBeNull()
    expect(within(m).getByText('(você)')).toBeInTheDocument()
  })
  it('cadastrar projeto mostra o erro de repositório duplicado', async () => {
    mockFetch(base({ 'POST /api/projects': () => ({ status: 409, body: { error: 'esse repositório já é um projeto do time' } }) }))
    wrap(<Admin />)
    await abrir('Projetos')
    await userEvent.type(await screen.findByLabelText('Nome do novo projeto'), 'outro')
    await userEvent.type(screen.getByLabelText('URL do repositório'), 'github.com/o/api')
    await userEvent.click(screen.getByRole('button', { name: 'Cadastrar projeto' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('esse repositório já é um projeto do time')
  })
  it('editar projeto envia só o campo alterado', async () => {
    const f = mockFetch(base({ 'PATCH /api/projects/1': proj }))
    wrap(<Admin />)
    await abrir('Projetos')
    await userEvent.click(await screen.findByRole('button', { name: 'Editar api' }))
    const n = screen.getByLabelText('Nome do projeto')
    await userEvent.clear(n)
    await userEvent.type(n, 'api2')
    await userEvent.click(screen.getByRole('button', { name: 'Salvar projeto' }))
    await waitFor(() => expect(bodies(f, 'PATCH')).toEqual([{ name: 'api2' }]))
    // Salvou: o formulário fecha (o GET devolve o mesmo projeto, então o item não remonta).
    await waitFor(() => expect(screen.queryByLabelText('Nome do projeto')).toBeNull())
    expect(screen.getByRole('button', { name: 'Editar api' })).toBeInTheDocument()
  })
  it('com o PATCH pendente, Salvar e Cancelar ficam desabilitados; o erro some ao fechar', async () => {
    const g = gate()
    const f = mockFetch(base({ 'PATCH /api/projects/1': async () => { await g.wait; return { status: 400, body: { error: 'nome recusado' } } } }))
    wrap(<Admin />)
    await abrir('Projetos')
    const p = await screen.findByRole('region', { name: 'Projetos' })
    await userEvent.click(await within(p).findByRole('button', { name: 'Editar api' }))
    const n = within(p).getByLabelText('Nome do projeto')
    await userEvent.clear(n)
    await userEvent.type(n, 'api2')
    await userEvent.click(within(p).getByRole('button', { name: 'Salvar projeto' }))
    // Pendente: não dá para fechar, reabrir e mandar outro PATCH por cima.
    expect(within(p).getByRole('button', { name: 'Cancelar' })).toBeDisabled()
    expect(within(p).getByRole('button', { name: 'Salvar projeto' })).toBeDisabled()
    g.release()
    expect(await within(p).findByRole('alert')).toHaveTextContent('nome recusado')
    expect(bodies(f, 'PATCH')).toHaveLength(1)
    await userEvent.click(within(p).getByRole('button', { name: 'Cancelar' }))
    await userEvent.click(within(p).getByRole('button', { name: 'Editar api' }))
    expect(within(p).getByLabelText('Nome do projeto')).toHaveValue('api')
    expect(within(p).queryByRole('alert')).toBeNull()
  })
  it('edita nome e prefixo do time; prefixo inválido mostra o erro', async () => {
    const f = mockFetch(base({
      'PUT /api/settings': (init: RequestInit | undefined) => {
        const b = JSON.parse(init!.body as string)
        return b.key_prefix === 'x' ? { status: 400, body: { error: 'o prefixo deve ter de 2 a 6 letras maiúsculas' } } : { body: b }
      },
    }))
    wrap(<Admin />)
    const pre = await screen.findByLabelText('Prefixo das chaves')
    await waitFor(() => expect(pre).toHaveValue('PRD'))
    await userEvent.clear(pre)
    await userEvent.type(pre, 'x')
    await userEvent.click(screen.getByRole('button', { name: 'Salvar configurações' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('letras maiúsculas')
    await userEvent.clear(pre)
    await userEvent.type(pre, 'ABC')
    const nome = screen.getByLabelText('Nome do time')
    await userEvent.clear(nome)
    await userEvent.type(nome, 'Novo')
    await userEvent.click(screen.getByRole('button', { name: 'Salvar configurações' }))
    await waitFor(() => expect(bodies(f, 'PUT')[1]).toEqual({ name: 'Novo', key_prefix: 'ABC', po_member_id: null, timezone: 'America/Sao_Paulo', sprint_days: 14 }))
  })
  it('salva PO, fuso e duração', async () => {
    const f = mockFetch(base({ 'PUT /api/settings': (init: RequestInit | undefined) => ({ body: JSON.parse(init!.body as string) }) }))
    wrap(<Admin />)
    const po = await screen.findByLabelText('PO')
    await waitFor(() => expect(within(po).getByRole('option', { name: 'Beto' })).toBeInTheDocument())
    expect(within(po).getByRole('option', { name: 'sem PO' })).toBeInTheDocument()
    await userEvent.selectOptions(po, 'Beto')
    const fuso = screen.getByLabelText('Fuso do time')
    await userEvent.clear(fuso)
    await userEvent.type(fuso, 'America/Manaus')
    const dias = screen.getByLabelText('Duração do sprint (dias)')
    await userEvent.clear(dias)
    await userEvent.type(dias, '10')
    await userEvent.click(screen.getByRole('button', { name: 'Salvar configurações' }))
    await waitFor(() => expect(bodies(f, 'PUT')[0]).toEqual({ name: 'Time X', key_prefix: 'PRD', po_member_id: 2, timezone: 'America/Manaus', sprint_days: 10 }))
  })
  it('PO removido começa em "sem PO" e salvar manda null', async () => {
    const cris = { ...beto, id: 9, name: 'Cris', removed_at: '2026-11-01T00:00:00Z' }
    const f = mockFetch(base({
      'GET /api/members': [ana, beto, cris],
      'GET /api/settings': { name: 'Time X', key_prefix: 'PRD', po_member_id: 9, timezone: 'America/Sao_Paulo', sprint_days: 14, forecast_mode: 'nenhuma' },
      'PUT /api/settings': (init: RequestInit | undefined) => ({ body: JSON.parse(init!.body as string) }),
    }))
    wrap(<Admin />)
    const po = await screen.findByLabelText('PO')
    await waitFor(() => expect(within(po).getByRole('option', { name: 'Beto' })).toBeInTheDocument())
    expect(po).toHaveValue('')
    await userEvent.click(screen.getByRole('button', { name: 'Salvar configurações' }))
    await waitFor(() => expect(bodies(f, 'PUT')[0]).toEqual({ name: 'Time X', key_prefix: 'PRD', po_member_id: null, timezone: 'America/Sao_Paulo', sprint_days: 14 }))
  })
  it('membro com configurar_time vê só a configuração do time', async () => {
    mockFetch(base({ 'GET /api/me': { ...beto, can: [...CAN_MEMBRO, 'configurar_time'] } }))
    wrap(<Admin />)
    expect(await screen.findByRole('region', { name: 'Configuração do time' })).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Membros' })).toBeNull()
    expect(screen.getAllByRole('tab').map((t) => t.textContent)).toEqual(['Geral'])
  })
  it('admin vê as quatro abas e começa em Geral', async () => {
    mockFetch(base())
    wrap(<Admin />)
    expect(await screen.findByRole('region', { name: 'Configuração do time' })).toBeInTheDocument()
    expect(screen.getAllByRole('tab').map((t) => t.textContent)).toEqual(['Geral', 'Membros e convites', 'Projetos', 'Dispositivos'])
    expect(screen.getByRole('tab', { name: 'Geral' })).toHaveAttribute('aria-selected', 'true')
    expect(screen.queryByRole('region', { name: 'Membros' })).toBeNull()
  })
  it('trocar de aba guarda a aba na URL e ?aba= abre direto nela', async () => {
    mockFetch(base())
    const { unmount } = wrap(<Admin />)
    await abrir('Dispositivos')
    expect(screen.getByTestId('loc')).toHaveTextContent('/?aba=dispositivos')
    expect(await screen.findByRole('region', { name: 'Dispositivos' })).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Configuração do time' })).toBeNull()
    await abrir('Geral')
    expect(screen.getByTestId('loc')).toHaveTextContent(/^\/$/)
    unmount()
    wrap(<Admin />, '/?aba=projetos')
    expect(await screen.findByRole('region', { name: 'Projetos' })).toBeInTheDocument()
    expect(screen.getByRole('tab', { name: 'Projetos' })).toHaveAttribute('aria-selected', 'true')
  })
  it('aba sem permissão na URL cai na primeira que a pessoa pode ver', async () => {
    mockFetch(base({ 'GET /api/me': { ...beto, can: [...CAN_MEMBRO, 'configurar_time'] } }))
    wrap(<Admin />, '/?aba=membros')
    expect(await screen.findByRole('region', { name: 'Configuração do time' })).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Membros' })).toBeNull()
  })
  it('o link do convite continua lá depois de ir a outra aba e voltar', async () => {
    mockFetch(base({ 'POST /api/invites': { link: 'https://t/convite/abc' } }))
    wrap(<Admin />)
    await abrir(MEMBROS)
    await userEvent.type(await screen.findByLabelText('E-mail do convidado'), 'c@x.com')
    await userEvent.click(screen.getByRole('button', { name: 'Convidar' }))
    await screen.findByLabelText(/Link do convite/)
    await abrir('Projetos')
    // As abas ficam montadas (keepMounted): a inativa está escondida, não ausente.
    expect(screen.getByLabelText(/Link do convite/)).not.toBeVisible()
    await abrir(MEMBROS)
    expect(await screen.findByLabelText(/Link do convite/)).toHaveValue('https://t/convite/abc')
  })
  it('membros mostram avatar e convite pendente leva o selo', async () => {
    mockFetch(base({ 'GET /api/invites': [{ id: 7, email: 'novo@x.com', role: 'membro', created_at: '2026-12-01T10:00:00Z', expires_at: '2026-12-08T10:00:00Z' }] }))
    wrap(<Admin />)
    await abrir(MEMBROS)
    const m = await screen.findByRole('region', { name: 'Membros' })
    await within(m).findByText('Beto')
    expect(m.querySelectorAll('.team-avatar')).toHaveLength(2)
    const g = screen.getByRole('group', { name: 'Convites pendentes' })
    expect(await within(g).findByText('pendente')).toBeInTheDocument()
  })
  it('membro comum não vê a aba Time', async () => {
    mockFetch({ 'GET /api/me': beto, 'GET /api/projects': [], 'GET /api/members': [], 'GET /api/cards': [] })
    // "/" agora leva ao Pulse; o board fica em /agentes.
    wrap(<App />, '/agentes')
    await screen.findByRole('heading', { name: 'Board dos agentes' })
    expect(screen.queryByRole('link', { name: 'Time' })).toBeNull()
  })
  it('membro comum em /time vê aviso', async () => {
    mockFetch({ 'GET /api/me': beto })
    wrap(<App />, '/time')
    expect(await screen.findByRole('alert')).toHaveTextContent('Só administradores')
  })
  it('com a revogação pendente, Voltar e os outros Revogar ficam desabilitados; o erro não passa para outro dispositivo', async () => {
    const d1 = { id: 5, member_id: 2, member_name: 'Beto', name: 'notebook-beto', created_at: '2026-11-18T10:00:00Z', last_seen_at: null, revoked_at: null }
    const d2 = { ...d1, id: 7, name: 'desktop-beto' }
    const g = gate()
    mockFetch(base({
      'GET /api/devices': [d1, d2],
      'POST /api/devices/5/revoke': async () => { await g.wait; return { status: 409, body: { error: 'não deu para revogar' } } },
    }))
    wrap(<Admin />)
    await abrir('Dispositivos')
    const sec = await screen.findByRole('region', { name: 'Dispositivos' })
    await userEvent.click(await within(sec).findByRole('button', { name: 'Revogar notebook-beto' }))
    await userEvent.click(within(sec).getByRole('button', { name: 'Confirmar revogação' }))
    expect(within(sec).getByRole('button', { name: 'Voltar' })).toBeDisabled()
    expect(within(sec).getByRole('button', { name: 'Revogar desktop-beto' })).toBeDisabled()
    g.release()
    expect(await within(sec).findByRole('alert')).toHaveTextContent('não deu para revogar')
    await userEvent.click(within(sec).getByRole('button', { name: 'Revogar desktop-beto' }))
    expect(within(sec).getByText('Revogar desktop-beto?')).toBeInTheDocument()
    expect(within(sec).queryByRole('alert')).toBeNull()
  })
  it('lista e revoga dispositivo', async () => {
    const dev = { id: 5, member_id: 2, member_name: 'Beto', name: 'notebook-beto', created_at: '2026-11-18T10:00:00Z', last_seen_at: '2026-11-19T10:00:00Z', revoked_at: null }
    const old = { ...dev, id: 6, name: 'antigo', revoked_at: '2026-11-20T10:00:00Z' }
    let n = 0
    const f = mockFetch(base({
      'GET /api/devices': () => ({ body: n++ === 0 ? [dev, old] : [{ ...dev, revoked_at: '2026-11-21T10:00:00Z' }, old] }),
      'POST /api/devices/5/revoke': () => ({ status: 204 }),
    }))
    wrap(<Admin />)
    await abrir('Dispositivos')
    const sec = await screen.findByRole('region', { name: 'Dispositivos' })
    expect(await within(sec).findByText('notebook-beto')).toBeInTheDocument()
    expect(within(sec).getAllByText('Beto')).toHaveLength(2)
    expect(within(sec).getByText('ativo')).toBeInTheDocument()
    expect(within(sec).getByText('revogado')).toBeInTheDocument()
    expect(within(sec).getAllByRole('button', { name: /Revogar/ })).toHaveLength(1)
    await userEvent.click(within(sec).getByRole('button', { name: 'Revogar notebook-beto' }))
    expect(within(sec).getByText('Revogar notebook-beto?')).toBeInTheDocument()
    await userEvent.click(within(sec).getByRole('button', { name: 'Confirmar revogação' }))
    await waitFor(() => expect(f.mock.calls.some((c) => c[0] === '/api/devices/5/revoke' && (c[1] as RequestInit).method === 'POST')).toBe(true))
    await waitFor(() => expect(within(sec).getAllByText('revogado')).toHaveLength(2))
  })
  it('trocar de aba não perde o que estava sendo editado nas outras', async () => {
    mockFetch(base())
    wrap(<Admin />)
    await userEvent.type(await screen.findByLabelText('Nome do time'), ' novo')
    await abrir(MEMBROS)
    await userEvent.type(screen.getByRole('textbox', { name: 'E-mail do convidado' }), 'c@x.com')
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Papel' }), 'admin')
    await abrir('Projetos')
    await userEvent.type(screen.getByRole('textbox', { name: 'Nome do novo projeto' }), 'web')
    await userEvent.type(screen.getByRole('textbox', { name: 'URL do repositório' }), 'github.com/o/web')
    await userEvent.click(await screen.findByRole('button', { name: 'Editar api' }))
    await userEvent.type(screen.getByRole('textbox', { name: 'Nome do projeto' }), '-v2')
    await abrir('Dispositivos')
    // Só a aba ativa é visível e está na árvore de acessibilidade.
    expect(screen.getAllByRole('tabpanel')).toHaveLength(1)
    expect(screen.queryByRole('textbox', { name: 'Nome do projeto' })).toBeNull()
    await abrir('Projetos')
    expect(screen.getByRole('textbox', { name: 'Nome do projeto' })).toHaveValue('api-v2')
    expect(screen.getByRole('textbox', { name: 'Nome do novo projeto' })).toHaveValue('web')
    expect(screen.getByRole('textbox', { name: 'URL do repositório' })).toHaveValue('github.com/o/web')
    await abrir(MEMBROS)
    expect(screen.getByRole('textbox', { name: 'E-mail do convidado' })).toHaveValue('c@x.com')
    expect(screen.getByRole('combobox', { name: 'Papel' })).toHaveValue('admin')
    await abrir('Geral')
    expect(screen.getByRole('textbox', { name: 'Nome do time' })).toHaveValue('Time X novo')
  })
})
