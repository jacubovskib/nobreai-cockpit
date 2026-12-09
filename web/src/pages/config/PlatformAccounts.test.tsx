import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { PlatformAccounts } from './PlatformAccounts'
import type { Company, PlatformAccount, PlatformProvider, Project } from '../../api/types'

// Tokens de teste curtos e obviamente falsos (o repositório é público).
type Reply = unknown | { status: number; body: unknown }
function mock(routes: Record<string, Reply | ((body: unknown) => Reply)>) {
  const fn = vi.fn(async (url: string, init?: { method?: string; body?: string }) => {
    const m = init?.method ?? 'GET'
    let r = routes[`${m} ${url}`] ?? (m === 'GET' ? routes[url] : undefined)
    if (typeof r === 'function') r = (r as (b: unknown) => Reply)(JSON.parse(init?.body ?? '{}'))
    if (r === undefined) return new Response('{"error":"404"}', { status: 404 })
    if (r && typeof r === 'object' && 'status' in r && 'body' in r) {
      const o = r as { status: number; body: unknown }
      return o.status === 204 ? new Response(null, { status: 204 }) : new Response(JSON.stringify(o.body), { status: o.status })
    }
    return new Response(JSON.stringify(r), { status: 200 })
  })
  vi.stubGlobal('fetch', fn)
  return fn
}
const calls = (fn: ReturnType<typeof mock>, method: string, url: string) =>
  fn.mock.calls.filter(([u, i]) => (i?.method ?? 'GET') === method && u === url).map(([, i]) => JSON.parse(i?.body ?? '{}'))

const company = (id: number, name: string): Company =>
  ({ id, name, color: '', allowed_providers: ['codex'], claude_accounts: [], claude_account: '', created_at: '' })
const companies = [company(3, 'NobreTech'), company(4, 'Bravonix')]
const projects: Project[] = [
  { id: 10, name: 'turing-back', path: '/w/turing-back', capture: true, base_branch: '', parent_id: null, company_id: 4, kind: 'repo' },
  { id: 11, name: 'mscloud', path: '/w/mscloud', capture: true, base_branch: '', parent_id: null, company_id: 3, kind: 'repo' },
]
const acc = (o: Partial<PlatformAccount> = {}): PlatformAccount => ({
  id: 1, provider: 'github', name: 'nobretech', login: 'octo', hint: 'abcd', storage: 'keychain',
  checked_at: '2026-12-08T09:12:00Z', check_error: '', created_at: '2026-12-08T09:00:00Z', companies: [3], projects: [], ...o,
})
const LIST = '/api/platform-accounts'

function show(adding: PlatformProvider | null = null) {
  const onAdded = vi.fn()
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(<QueryClientProvider client={qc}><PlatformAccounts companies={companies} projects={projects} adding={adding} onAdded={onAdded} /></QueryClientProvider>)
  return { onAdded }
}
afterEach(() => vi.unstubAllGlobals())

describe('PlatformAccounts', () => {
  it('lista a conta com o fim do token, o login e onde está atribuída', async () => {
    mock({ [LIST]: [acc(), acc({ id: 2, provider: 'trello', name: 'pessoal', hint: 'wxyz', storage: 'file', companies: [], projects: [10] })] })
    show()
    const gh = await screen.findByRole('article', { name: 'GitHub · nobretech' })
    expect(within(gh).getByText(/conectada · ••••abcd/)).toBeInTheDocument()
    expect(within(gh).getByText(/octo/)).toBeInTheDocument()
    expect(within(gh).getByText('Guardada no chaveiro do sistema')).toBeInTheDocument()
    expect(within(gh).getByText(/^conferida /)).toBeInTheDocument()
    expect(within(gh).getByText('NobreTech')).toBeInTheDocument()
    const tr = screen.getByRole('article', { name: 'Trello · pessoal' })
    expect(within(tr).getByText(/arquivo protegido \(chaveiro indisponível\)/)).toBeInTheDocument()
    expect(within(tr).getByText('projeto turing-back')).toBeInTheDocument()
    expect(within(tr).queryByText('Guardada no chaveiro do sistema')).toBeNull()
  })

  it('conta com erro na conferência mostra o erro no lugar de conectada', async () => {
    mock({ [LIST]: [acc({ check_error: 'token recusado pelo GitHub' })] })
    show()
    const gh = await screen.findByRole('article', { name: 'GitHub · nobretech' })
    expect(within(gh).getByText('erro: token recusado pelo GitHub')).toBeInTheDocument()
    expect(within(gh).queryByText(/conectada/)).toBeNull()
  })

  it('criar um GitHub envia provider, nome e token, e o token não fica na tela', async () => {
    const fn = mock({ [LIST]: [], [`POST ${LIST}`]: { status: 201, body: acc() } })
    const { onAdded } = show('github')
    const form = screen.getByRole('form', { name: 'Adicionar conta do GitHub' })
    expect(within(form).queryByLabelText('Chave da API')).toBeNull()
    const token = within(form).getByLabelText('Token')
    expect(token).toHaveAttribute('type', 'password')
    expect(token).toHaveAttribute('autocomplete', 'off')
    fireEvent.change(within(form).getByLabelText('Nome da conta'), { target: { value: 'nobretech' } })
    fireEvent.change(token, { target: { value: 'tok-falso-1' } })
    fireEvent.click(within(form).getByRole('button', { name: 'Salvar' }))
    await waitFor(() => expect(onAdded).toHaveBeenCalled())
    expect(calls(fn, 'POST', LIST)).toEqual([{ provider: 'github', name: 'nobretech', token: 'tok-falso-1' }])
    expect(token).toHaveValue('')
    expect(screen.queryByDisplayValue('tok-falso-1')).toBeNull()
  })

  it('erro do servidor aparece abaixo e limpa o token, mas mantém o nome', async () => {
    mock({ [LIST]: [], [`POST ${LIST}`]: { status: 400, body: { error: 'token recusado pelo GitHub' } } })
    const { onAdded } = show('github')
    const form = screen.getByRole('form', { name: 'Adicionar conta do GitHub' })
    fireEvent.change(within(form).getByLabelText('Nome da conta'), { target: { value: 'nobretech' } })
    fireEvent.change(within(form).getByLabelText('Token'), { target: { value: 'tok-falso-2' } })
    fireEvent.click(within(form).getByRole('button', { name: 'Salvar' }))
    expect(await within(form).findByRole('alert')).toHaveTextContent('token recusado pelo GitHub')
    expect(within(form).getByLabelText('Token')).toHaveValue('')
    expect(within(form).getByLabelText('Nome da conta')).toHaveValue('nobretech')
    expect(onAdded).not.toHaveBeenCalled()
  })

  it('o Trello exige a chave da API e mostra onde gerar', async () => {
    const fn = mock({ [LIST]: [], [`POST ${LIST}`]: { status: 201, body: acc({ provider: 'trello' }) } })
    const { onAdded } = show('trello')
    const form = screen.getByRole('form', { name: 'Adicionar conta do Trello' })
    expect(within(form).getByRole('link', { name: 'onde gerar a chave e o token' })).toHaveAttribute('href', 'https://trello.com/power-ups/admin')
    const key = within(form).getByLabelText('Chave da API')
    expect(key).toHaveAttribute('type', 'password')
    expect(key).toHaveAttribute('autocomplete', 'off')
    fireEvent.change(within(form).getByLabelText('Nome da conta'), { target: { value: 'pessoal' } })
    fireEvent.change(within(form).getByLabelText('Token'), { target: { value: 'tok-falso-3' } })
    fireEvent.click(within(form).getByRole('button', { name: 'Salvar' }))
    expect(await within(form).findByRole('alert')).toHaveTextContent('informe a chave da API do Trello')
    expect(calls(fn, 'POST', LIST)).toHaveLength(0)
    expect(within(form).getByLabelText('Token')).toHaveValue('')
    fireEvent.change(key, { target: { value: 'chave-falsa' } })
    fireEvent.change(within(form).getByLabelText('Token'), { target: { value: 'tok-falso-3' } })
    fireEvent.click(within(form).getByRole('button', { name: 'Salvar' }))
    await waitFor(() => expect(onAdded).toHaveBeenCalled())
    expect(calls(fn, 'POST', LIST)).toEqual([{ provider: 'trello', name: 'pessoal', token: 'tok-falso-3', key: 'chave-falsa' }])
    expect(key).toHaveValue('')
  })

  it('Conferir chama a rota da conta', async () => {
    const fn = mock({ [LIST]: [acc()], [`POST ${LIST}/1/check`]: acc() })
    show()
    const gh = await screen.findByRole('article', { name: 'GitHub · nobretech' })
    fireEvent.click(within(gh).getByRole('button', { name: 'Conferir' }))
    await waitFor(() => expect(calls(fn, 'POST', `${LIST}/1/check`)).toHaveLength(1))
  })

  it('Remover pede confirmação antes de apagar', async () => {
    const fn = mock({ [LIST]: [acc()], [`DELETE ${LIST}/1`]: { status: 204, body: null } })
    show()
    const gh = await screen.findByRole('article', { name: 'GitHub · nobretech' })
    fireEvent.click(within(gh).getByRole('button', { name: 'Remover' }))
    expect(calls(fn, 'DELETE', `${LIST}/1`)).toHaveLength(0)
    fireEvent.click(within(gh).getByRole('button', { name: 'Cancelar' }))
    expect(within(gh).queryByRole('button', { name: 'Confirmar remoção' })).toBeNull()
    fireEvent.click(within(gh).getByRole('button', { name: 'Remover' }))
    fireEvent.click(within(gh).getByRole('button', { name: 'Confirmar remoção' }))
    await waitFor(() => expect(calls(fn, 'DELETE', `${LIST}/1`)).toHaveLength(1))
  })

  it('Trocar token do Trello envia token e chave e limpa os campos após erro', async () => {
    const fn = mock({ [LIST]: [acc({ id: 2, provider: 'trello', name: 'pessoal' })], [`PUT ${LIST}/2/secret`]: { status: 400, body: { error: 'token recusado pelo Trello' } } })
    show()
    const tr = await screen.findByRole('article', { name: 'Trello · pessoal' })
    fireEvent.click(within(tr).getByRole('button', { name: 'Trocar token' }))
    const form = within(tr).getByRole('form', { name: 'Trocar token de Trello · pessoal' })
    const token = within(form).getByLabelText('Novo token')
    expect(token).toHaveAttribute('type', 'password')
    expect(token).toHaveAttribute('autocomplete', 'off')
    fireEvent.change(within(form).getByLabelText('Chave da API'), { target: { value: 'chave-falsa' } })
    fireEvent.change(token, { target: { value: 'tok-falso-4' } })
    fireEvent.click(within(form).getByRole('button', { name: 'Salvar' }))
    expect(await within(form).findByRole('alert')).toHaveTextContent('token recusado pelo Trello')
    expect(calls(fn, 'PUT', `${LIST}/2/secret`)).toEqual([{ token: 'tok-falso-4', key: 'chave-falsa' }])
    expect(token).toHaveValue('')
    expect(within(form).getByLabelText('Chave da API')).toHaveValue('')
  })

  it('Trocar token do GitHub fecha o formulário ao salvar', async () => {
    const fn = mock({ [LIST]: [acc()], [`PUT ${LIST}/1/secret`]: acc({ hint: 'efgh' }) })
    show()
    const gh = await screen.findByRole('article', { name: 'GitHub · nobretech' })
    fireEvent.click(within(gh).getByRole('button', { name: 'Trocar token' }))
    const form = within(gh).getByRole('form', { name: 'Trocar token de GitHub · nobretech' })
    expect(within(form).queryByLabelText('Chave da API')).toBeNull()
    fireEvent.change(within(form).getByLabelText('Novo token'), { target: { value: 'tok-falso-5' } })
    fireEvent.click(within(form).getByRole('button', { name: 'Salvar' }))
    await waitFor(() => expect(within(gh).queryByRole('form')).toBeNull())
    expect(calls(fn, 'PUT', `${LIST}/1/secret`)).toEqual([{ token: 'tok-falso-5' }])
  })

  it('Atribuir… abre o diálogo sem ordem e salva empresas e projetos', async () => {
    const fn = mock({ [LIST]: [acc()], [`PUT ${LIST}/1/links`]: acc({ companies: [3, 4], projects: [11] }) })
    show()
    const gh = await screen.findByRole('article', { name: 'GitHub · nobretech' })
    fireEvent.click(within(gh).getByRole('button', { name: 'Atribuir…' }))
    const dialog = screen.getByRole('dialog', { name: 'Atribuir “nobretech” (GitHub)' })
    const empresas = within(dialog).getByRole('group', { name: 'Empresas' })
    // allowed_providers é regra dos agentes: aqui nenhuma empresa fica desabilitada.
    expect(within(empresas).getByLabelText('NobreTech')).toBeChecked()
    expect(within(empresas).getByLabelText('Bravonix')).toBeEnabled()
    expect(within(empresas).queryByRole('button', { name: /Subir/ })).toBeNull()
    fireEvent.click(within(empresas).getByLabelText('Bravonix'))
    fireEvent.click(within(within(dialog).getByRole('group', { name: /Projetos/ })).getByLabelText('mscloud'))
    fireEvent.click(within(dialog).getByRole('button', { name: 'Salvar' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(calls(fn, 'PUT', `${LIST}/1/links`)).toEqual([{ companies: [3, 4], projects: [11] }])
  })

  it('sem área segura (503) mostra um aviso e nenhuma ação', async () => {
    mock({ [LIST]: { status: 503, body: { error: 'área segura indisponível' } } })
    const { onAdded } = show('github')
    expect(await screen.findByText(/Área segura indisponível/)).toBeInTheDocument()
    expect(screen.queryByRole('form')).toBeNull()
    expect(screen.queryByRole('button')).toBeNull()
    expect(screen.queryByRole('alert')).toBeNull()
    await waitFor(() => expect(onAdded).toHaveBeenCalled())
  })

  it('sem contas mostra o vazio', async () => {
    mock({ [LIST]: [] })
    show()
    expect(await screen.findByText('Nenhuma conta do GitHub ou do Trello.')).toBeInTheDocument()
  })
})
