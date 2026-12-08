import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { useState } from 'react'
import { AssignDialog } from './AssignDialog'
import type { AccountsResp, Company, Project } from '../../api/types'

type Reply = unknown | { status: number; body: unknown }
function mock(routes: Record<string, Reply>) {
  const fn = vi.fn(async (url: string, init?: { method?: string; body?: string }) => {
    const m = init?.method ?? 'GET'
    const r = routes[`${m} ${url}`] ?? (m === 'GET' ? routes[url] : undefined)
    if (r === undefined) return new Response('{"error":"404"}', { status: 404 })
    if (r && typeof r === 'object' && 'status' in r && 'body' in r) {
      const o = r as { status: number; body: unknown }
      return new Response(JSON.stringify(o.body), { status: o.status })
    }
    return new Response(JSON.stringify(r), { status: 200 })
  })
  vi.stubGlobal('fetch', fn)
  return fn
}
const calls = (fn: ReturnType<typeof mock>, method: string, url: string) =>
  fn.mock.calls.filter(([u, i]) => (i?.method ?? 'GET') === method && u === url).map(([, i]) => JSON.parse(i?.body ?? '{}'))

const company = (id: number, name: string, accs: string[], allowed: string[] = []): Company =>
  ({ id, name, color: '', allowed_providers: allowed, claude_accounts: accs, claude_account: accs[0] ?? '', created_at: '' })
const companies = [company(3, 'NobreTech', ['nobretech']), company(4, 'Restrita', [], ['codex'])]
const projects: Project[] = [
  { id: 10, name: 'turing-back', path: '/w/turing-back', capture: true, base_branch: '', parent_id: null, company_id: 3, kind: 'repo' },
  { id: 11, name: 'mscloud', path: '/w/mscloud', capture: true, base_branch: '', parent_id: null, company_id: 3, kind: 'repo' },
  { id: 12, name: 'solto', path: '/w/solto', capture: true, base_branch: '', parent_id: null, company_id: null, kind: 'repo' },
]
const logged = { logged_in: true, email: 'eu@x.com', org_name: 'Org', subscription_type: 'max' }
const data = (own: Record<string, string> = {}): AccountsResp => ({
  accounts: [
    { name: 'nobretech', config_dir: '/h/.claude', default: true, projects: 0, status: logged },
    { name: 'bravonix', config_dir: '/h/.nobre/contas/bravonix', default: false, projects: 0, status: logged },
  ],
  projects: own, managed: true,
})
const URL = 'PUT /api/accounts/bravonix/assignments'

function show(d: AccountsResp = data(), cs: Company[] = companies) {
  const onClose = vi.fn()
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(<QueryClientProvider client={qc}><AssignDialog account="bravonix" data={d} companies={cs} projects={projects} onClose={onClose} /></QueryClientProvider>)
  const dialog = screen.getByRole('dialog', { name: 'Atribuir “bravonix” (Claude)' })
  return { onClose, dialog, empresas: within(dialog).getByRole('group', { name: 'Empresas' }), projetos: within(dialog).getByRole('group', { name: /Projetos/ }) }
}
afterEach(() => vi.unstubAllGlobals())

describe('AssignDialog', () => {
  it('marcar a NobreTech e salvar envia a empresa no fim da lista, numa chamada só', async () => {
    const fn = mock({ [URL]: data() })
    const { onClose, dialog, empresas } = show()
    fireEvent.click(within(empresas).getByLabelText('NobreTech'))
    fireEvent.click(within(dialog).getByRole('button', { name: 'Salvar' }))
    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(calls(fn, 'PUT', '/api/accounts/bravonix/assignments')).toEqual([{ companies: [{ id: 3, position: 1 }], projects: [] }])
  })

  it('empresa que não permite o Claude aparece desabilitada, com o motivo', () => {
    mock({})
    const { empresas } = show()
    const box = within(empresas).getByLabelText('Restrita')
    expect(box).toBeDisabled()
    expect(box).toHaveAttribute('title', 'A empresa Restrita não permite o Claude')
  })

  it('"Subir" muda a position enviada', async () => {
    const fn = mock({ [URL]: data() })
    const { dialog, empresas } = show()
    expect(within(empresas).queryByRole('button', { name: 'Subir em NobreTech' })).toBeNull()
    fireEvent.click(within(empresas).getByLabelText('NobreTech'))
    fireEvent.click(within(empresas).getByRole('button', { name: 'Subir em NobreTech' }))
    expect(within(empresas).getByText(/principal/)).toBeInTheDocument()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Salvar' }))
    await waitFor(() => expect(calls(fn, 'PUT', '/api/accounts/bravonix/assignments')).toEqual([{ companies: [{ id: 3, position: 0 }], projects: [] }]))
  })

  it('empresa já atribuída segue na posição atual; desmarcar tira', async () => {
    const fn = mock({ [URL]: data() })
    const cs = [company(3, 'NobreTech', ['nobretech', 'bravonix']), company(5, 'Bravonix', ['bravonix', 'nobretech'])]
    const { dialog, empresas } = show(data(), cs)
    expect(within(empresas).getByLabelText('NobreTech')).toBeChecked()
    fireEvent.click(within(empresas).getByLabelText('Bravonix'))
    fireEvent.click(within(dialog).getByRole('button', { name: 'Salvar' }))
    await waitFor(() => expect(calls(fn, 'PUT', '/api/accounts/bravonix/assignments')).toEqual([{ companies: [{ id: 3, position: 1 }], projects: [] }]))
  })

  it('projetos com busca, mostrando a conta que herdam; a busca não perde os marcados', async () => {
    const fn = mock({ [URL]: data() })
    const { dialog, projetos } = show(data({ '12': 'bravonix' }))
    expect(within(projetos).getByLabelText('solto')).toBeChecked()
    expect(within(projetos).getAllByText(/hoje herda nobretech/)).toHaveLength(2)
    fireEvent.change(within(projetos).getByLabelText('Buscar projeto'), { target: { value: 'turing' } })
    expect(within(projetos).queryByLabelText('mscloud')).toBeNull()
    fireEvent.click(within(projetos).getByLabelText('turing-back'))
    fireEvent.click(within(dialog).getByRole('button', { name: 'Salvar' }))
    await waitFor(() => expect(calls(fn, 'PUT', '/api/accounts/bravonix/assignments')).toHaveLength(1))
    expect(calls(fn, 'PUT', '/api/accounts/bravonix/assignments')[0].projects.sort()).toEqual([10, 12])
  })

  it('erro do servidor aparece e o diálogo fica aberto', async () => {
    mock({ [URL]: { status: 400, body: { error: 'a empresa NobreTech não permite o Claude' } } })
    const { onClose, dialog, empresas } = show()
    fireEvent.click(within(empresas).getByLabelText('NobreTech'))
    fireEvent.click(within(dialog).getByRole('button', { name: 'Salvar' }))
    expect(await within(dialog).findByText('a empresa NobreTech não permite o Claude')).toBeInTheDocument()
    expect(onClose).not.toHaveBeenCalled()
  })

  it('Esc fecha, mas não enquanto salva (o erro não se perde)', async () => {
    vi.stubGlobal('fetch', vi.fn(() => new Promise(() => {})))
    const { onClose, dialog, empresas } = show()
    fireEvent.click(within(empresas).getByLabelText('NobreTech'))
    fireEvent.click(within(dialog).getByRole('button', { name: 'Salvar' }))
    await within(dialog).findByRole('button', { name: 'Salvando…' })
    fireEvent.keyDown(window, { key: 'Escape' })
    expect(onClose).not.toHaveBeenCalled()
  })

  it('Esc sem salvamento pendente fecha', () => {
    mock({})
    const { onClose } = show()
    fireEvent.keyDown(window, { key: 'Escape' })
    expect(onClose).toHaveBeenCalled()
  })
})

describe('AssignDialog: foco', () => {
  function Harness() {
    const [open, setOpen] = useState(false)
    return (
      <>
        <button type="button" onClick={() => setOpen(true)}>abrir</button>
        {open && <AssignDialog account="bravonix" data={data()} companies={companies} projects={projects} onClose={() => setOpen(false)} />}
      </>
    )
  }
  function open() {
    mock({})
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(<QueryClientProvider client={qc}><Harness /></QueryClientProvider>)
    const trigger = screen.getByRole('button', { name: 'abrir' })
    trigger.focus()
    fireEvent.click(trigger)
    return { trigger, dialog: screen.getByRole('dialog') }
  }

  it('foca o diálogo ao abrir e devolve o foco ao botão ao fechar', () => {
    const { trigger, dialog } = open()
    expect(dialog.contains(document.activeElement)).toBe(true)
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancelar' }))
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(trigger).toHaveFocus()
  })

  it('Tab fica preso dentro do diálogo', () => {
    const { dialog } = open()
    const cancel = within(dialog).getByRole('button', { name: 'Cancelar' })
    const first = within(within(dialog).getByRole('group', { name: 'Empresas' })).getByLabelText('NobreTech')
    cancel.focus()
    fireEvent.keyDown(cancel, { key: 'Tab' })
    expect(first).toHaveFocus()
    fireEvent.keyDown(first, { key: 'Tab', shiftKey: true })
    expect(cancel).toHaveFocus()
  })
})
