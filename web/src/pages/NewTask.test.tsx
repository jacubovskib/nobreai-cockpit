import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { Link, MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { NewTask } from './NewTask'

const projects = [
  { id: 1, name: 'api', path: '/w/api', capture: true, kind: 'repo', parent_id: null },
  { id: 2, name: 'web', path: '/w/web', capture: true, kind: 'repo', parent_id: null },
  { id: 3, name: 'job', path: '/w/job', capture: true, kind: 'repo', parent_id: null },
]
const allProjects = [...projects, { id: 9, name: 'grupo', path: '', capture: false, kind: 'group', parent_id: null }]
const cardsList = [
  { key: 'NAC-7', title: 'Plataforma', type: 'epico', column: 'backlog' },
  { key: 'NAC-8', title: 'Velho', type: 'epico', column: 'concluido' },
  { key: 'NAC-9', title: 'Tarefa comum', type: 'tarefa', column: 'backlog' },
  { key: 'NAC-10', title: 'Do job', type: 'epico', column: 'backlog', project_id: 3 },
  { key: 'NAC-11', title: 'Do grupo', type: 'epico', column: 'backlog', project_id: 9 },
]
let fetchMock: ReturnType<typeof vi.fn>
let qcRef: QueryClient
function wrap(at: string, props: { epic?: string; label?: string } = {}, data: { projects?: object[]; cards?: () => object[] | Promise<object[]>; companies?: object[] } = {}) {
  fetchMock = vi.fn(async (url: string, init?: { method?: string }) =>
    url === '/api/projects' ? new Response(JSON.stringify(data.projects ?? allProjects), { status: 200 })
      : url === '/api/companies' && data.companies ? new Response(JSON.stringify(data.companies), { status: 200 })
      : url === '/api/cards' && (init?.method ?? 'GET') === 'GET' ? new Response(JSON.stringify(await (data.cards?.() ?? cardsList)), { status: 200 })
      : url === '/api/cards' ? new Response('{}', { status: 201 })
      : new Response('{}', { status: 404 }))
  vi.stubGlobal('fetch', fetchMock)
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  qcRef = qc
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[at]}>
        <Link to="/?projeto=2">filtro web</Link>
        <Link to="/?projeto=3">filtro job</Link>
        <NewTask {...props} />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}
afterEach(() => vi.unstubAllGlobals())

const select = async () => {
  fireEvent.click(await screen.findByRole('button', { name: 'Nova tarefa' }))
  return (await screen.findByLabelText('Projeto')) as HTMLSelectElement
}

describe('NewTask · projeto', () => {
  it('abre com o projeto do seletor global pré-selecionado', async () => {
    wrap('/?projeto=2')
    const sel = await select()
    await screen.findByRole('option', { name: 'web' })
    expect(sel.value).toBe('2')
  })
  it('sem mexer no select, segue o seletor global', async () => {
    wrap('/?projeto=1')
    const sel = await select()
    await screen.findByRole('option', { name: 'web' })
    expect(sel.value).toBe('1')
    fireEvent.click(screen.getByText('filtro web'))
    expect(sel.value).toBe('2')
  })
  it('depois de uma escolha manual, a escolha fica', async () => {
    wrap('/?projeto=1')
    const sel = await select()
    await screen.findByRole('option', { name: 'web' })
    fireEvent.change(sel, { target: { value: '2' } })
    fireEvent.click(screen.getByText('filtro job'))
    expect(sel.value).toBe('2')
  })
})

const sent = () => JSON.parse(fetchMock.mock.calls.find(([u, i]) => u === '/api/cards' && i?.method === 'POST')![1].body)

describe('NewTask · tipo e épico', () => {
  it('padrão envia type tarefa e nenhum parent_key', async () => {
    wrap('/?projeto=1')
    await select()
    await screen.findByRole('option', { name: 'web' })
    fireEvent.change(screen.getByLabelText('Título'), { target: { value: 'Algo' } })
    fireEvent.click(screen.getByRole('button', { name: 'Criar tarefa' }))
    await waitFor(() => expect(sent()).toEqual({ title: 'Algo', project_id: 1, type: 'tarefa', priority: 'media', assignee: '', due_at: '', goal: '', done_when: '' }))
  })
  it('escolher tipo e épico envia type e parent_key; épicos concluídos não aparecem', async () => {
    wrap('/?projeto=1')
    await select()
    await screen.findByRole('option', { name: 'NAC-7 · Plataforma' })
    expect(screen.queryByRole('option', { name: /NAC-8/ })).toBeNull()
    expect(screen.getByRole('option', { name: 'sem épico' })).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Título'), { target: { value: 'Algo' } })
    fireEvent.change(screen.getByLabelText('Tipo'), { target: { value: 'bug' } })
    fireEvent.change(screen.getByLabelText('Épico'), { target: { value: 'NAC-7' } })
    fireEvent.click(screen.getByRole('button', { name: 'Criar tarefa' }))
    await waitFor(() => expect(sent()).toMatchObject({ type: 'bug', parent_key: 'NAC-7' }))
  })
  it('com type épico, grupos sem pasta aparecem e o seletor de épico some', async () => {
    wrap('/?projeto=1')
    await select()
    await screen.findByRole('option', { name: 'web' })
    expect(screen.queryByRole('option', { name: 'grupo' })).toBeNull()
    fireEvent.change(screen.getByLabelText('Tipo'), { target: { value: 'epico' } })
    expect(screen.getByRole('option', { name: 'grupo' })).toBeInTheDocument()
    expect(screen.queryByLabelText('Épico')).toBeNull()
  })
  it('Nova filha de épico concluído mostra o épico escolhido, não "sem épico"', async () => {
    wrap('/?projeto=1', { epic: 'NAC-8', label: 'Nova filha' })
    fireEvent.click(await screen.findByRole('button', { name: 'Nova filha' }))
    await screen.findByRole('option', { name: 'NAC-8 · Velho' })
    const sel = screen.getByLabelText('Épico') as HTMLSelectElement
    expect(sel.value).toBe('NAC-8')
    expect(sel.selectedOptions[0].textContent).toBe('NAC-8 · Velho')
  })
  it('Nova filha abre com o épico preenchido e o projeto escolhível', async () => {
    wrap('/?projeto=1', { epic: 'NAC-7', label: 'Nova filha' })
    fireEvent.click(await screen.findByRole('button', { name: 'Nova filha' }))
    await screen.findByRole('option', { name: 'NAC-7 · Plataforma' })
    expect((screen.getByLabelText('Épico') as HTMLSelectElement).value).toBe('NAC-7')
    fireEvent.change(await screen.findByLabelText('Projeto'), { target: { value: '3' } })
    fireEvent.change(screen.getByLabelText('Título'), { target: { value: 'Filha' } })
    fireEvent.click(screen.getByRole('button', { name: 'Criar tarefa' }))
    await waitFor(() => expect(sent()).toMatchObject({ project_id: 3, parent_key: 'NAC-7' }))
  })
  it('Nova filha invalida o card do épico para a lista de filhas atualizar', async () => {
    wrap('/?projeto=1', { epic: 'NAC-7', label: 'Nova filha' })
    const spy = vi.spyOn(qcRef, 'invalidateQueries')
    fireEvent.click(await screen.findByRole('button', { name: 'Nova filha' }))
    await screen.findByRole('option', { name: 'NAC-7 · Plataforma' })
    fireEvent.change(screen.getByLabelText('Título'), { target: { value: 'Filha' } })
    fireEvent.click(screen.getByRole('button', { name: 'Criar tarefa' }))
    await waitFor(() => expect(spy).toHaveBeenCalledWith({ queryKey: ['card', 'NAC-7'] }))
  })
})

describe('NewTask · diálogo', () => {
  const set = (name: string, value: string) => fireEvent.change(screen.getByLabelText(name), { target: { value } })
  const openDialog = async (at = '/?projeto=1') => {
    wrap(at)
    await select()
    await screen.findByRole('option', { name: 'web' })
    return screen.getByRole('dialog', { name: 'Nova tarefa' })
  }
  const esc = () => fireEvent.keyDown(document, { key: 'Escape' })
  const outside = () => fireEvent.mouseDown(screen.getByRole('dialog').parentElement!)
  const posts = () => fetchMock.mock.calls.filter(([, i]) => i?.method === 'POST')

  it('envia todos os campos', async () => {
    await openDialog()
    await screen.findByRole('option', { name: 'NAC-7 · Plataforma' })
    set('Título', '  Algo ')
    set('Épico', 'NAC-7')
    set('Prioridade', 'alta')
    set('Pessoa (opcional)', ' ana ')
    set('Prazo (opcional)', '2027-01-31')
    set('Objetivo (opcional)', 'Chegar lá')
    set('Pronto quando (opcional)', 'Testes passam')
    fireEvent.click(screen.getByRole('button', { name: 'Criar tarefa' }))
    await waitFor(() => expect(sent()).toEqual({
      title: 'Algo', project_id: 1, type: 'tarefa', parent_key: 'NAC-7', priority: 'alta',
      assignee: 'ana', due_at: '2027-01-31', goal: 'Chegar lá', done_when: 'Testes passam',
    }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  })
  it('escolher um épico leva o projeto padrão para o dele, se receber cards', async () => {
    await openDialog()
    await screen.findByRole('option', { name: 'NAC-10 · Do job' })
    const project = screen.getByLabelText('Projeto') as HTMLSelectElement
    set('Épico', 'NAC-10')
    expect(project.value).toBe('3')
    set('Épico', 'NAC-11')
    expect(project.value).toBe('1')
    set('Projeto', '2')
    set('Épico', 'NAC-10')
    expect(project.value).toBe('2')
  })
  it('grupo escolhido como épico não é enviado depois de voltar para tarefa', async () => {
    await openDialog()
    set('Tipo', 'epico')
    set('Projeto', '9')
    set('Tipo', 'tarefa')
    set('Título', 'Algo')
    fireEvent.click(screen.getByRole('button', { name: 'Criar tarefa' }))
    await waitFor(() => expect(sent()).toMatchObject({ project_id: 1 }))
  })
  it('vazio, fecha com Esc e com clique fora', async () => {
    await openDialog()
    esc()
    expect(screen.queryByRole('dialog')).toBeNull()
    await select()
    outside()
    expect(screen.queryByRole('dialog')).toBeNull()
  })
  it.each(['Título', 'Pessoa (opcional)', 'Prazo (opcional)', 'Objetivo (opcional)', 'Pronto quando (opcional)'])(
    'com %s preenchido, Esc e clique fora não fecham; Cancelar fecha', async (name) => {
      await openDialog()
      set(name, name.startsWith('Prazo') ? '2027-01-31' : 'x')
      esc()
      outside()
      expect(screen.getByRole('dialog')).toBeInTheDocument()
      fireEvent.click(screen.getByRole('button', { name: 'Cancelar' }))
      expect(screen.queryByRole('dialog')).toBeNull()
    })
  it('enviar duas vezes seguidas cria um card só', async () => {
    const dialog = await openDialog()
    set('Título', 'Algo')
    const form = dialog.querySelector('form')!
    fireEvent.submit(form)
    fireEvent.submit(form)
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(posts()).toHaveLength(1)
  })
})

describe('NewTask · padrões', () => {
  const family = [
    ...allProjects,
    { id: 10, name: 'sub-a', path: '/w/a', capture: true, kind: 'repo', parent_id: 9 },
    { id: 11, name: 'sub-b', path: '/w/b', capture: true, kind: 'repo', parent_id: 9 },
  ]
  const openWith = async (at: string, data: Parameters<typeof wrap>[2] = {}, props: Parameters<typeof wrap>[1] = {}) => {
    wrap(at, props, data)
    fireEvent.click(await screen.findByRole('button', { name: props.label ?? 'Nova tarefa' }))
    return (await screen.findByLabelText('Projeto')) as HTMLSelectElement
  }
  const pickEpic = async () => {
    await screen.findByRole('option', { name: 'NAC-11 · Do grupo' })
    await screen.findByRole('option', { name: 'grupo › sub-b' })
    fireEvent.change(screen.getByLabelText('Épico'), { target: { value: 'NAC-11' } })
  }
  const submit = () => {
    fireEvent.change(screen.getByLabelText('Título'), { target: { value: 'Algo' } })
    fireEvent.click(screen.getByRole('button', { name: 'Criar tarefa' }))
  }

  it('épico de um grupo sem pasta leva a um sub-projeto do grupo', async () => {
    const project = await openWith('/?projeto=1', { projects: family })
    await pickEpic()
    expect(project.value).toBe('10')
  })
  it('entre os sub-projetos do grupo, prefere o do seletor global', async () => {
    const project = await openWith('/?projeto=9&app=11', { projects: family })
    await pickEpic()
    expect(project.value).toBe('11')
  })
  it('épico que saiu da lista não é enviado', async () => {
    let list: object[] = cardsList
    await openWith('/?projeto=1', { cards: () => list })
    await screen.findByRole('option', { name: 'NAC-7 · Plataforma' })
    fireEvent.change(screen.getByLabelText('Épico'), { target: { value: 'NAC-7' } })
    list = cardsList.filter((c) => c.key !== 'NAC-7')
    await qcRef.invalidateQueries({ queryKey: ['cards'] })
    await waitFor(() => expect(screen.queryByRole('option', { name: 'NAC-7 · Plataforma' })).toBeNull())
    submit()
    await waitFor(() => expect(sent()).toBeTruthy())
    expect(sent()).not.toHaveProperty('parent_key')
  })
  it('Nova filha de um épico fora da empresa escolhida mostra e envia o épico', async () => {
    const data = {
      companies: [{ id: 5, name: 'Acme', allowed_providers: [] }],
      projects: [{ ...projects[0], company_id: 5 }, { ...projects[2] }],
    }
    await openWith('/?empresa=5', data, { epic: 'NAC-10', label: 'Nova filha' })
    await screen.findByRole('option', { name: 'NAC-10 · Do job' })
    await waitFor(() => expect(screen.queryByRole('option', { name: 'job' })).toBeNull())
    expect((screen.getByLabelText('Épico') as HTMLSelectElement).value).toBe('NAC-10')
    submit()
    await waitFor(() => expect(sent()).toMatchObject({ project_id: 1, parent_key: 'NAC-10' }))
  })
  it('Nova filha enviada antes de a lista carregar mantém o épico', async () => {
    await openWith('/?projeto=1', { cards: () => new Promise<object[]>(() => {}) }, { epic: 'NAC-7', label: 'Nova filha' })
    await screen.findByRole('option', { name: 'web' })
    submit()
    await waitFor(() => expect(sent()).toMatchObject({ parent_key: 'NAC-7' }))
  })
})
