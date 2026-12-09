import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ComponentProps } from 'react'
import type { Project } from '../../api/types'
import { InlineCreate } from './InlineCreate'

const p = (id: number, name: string, o: Partial<Project> = {}) =>
  ({ id, name, path: `/w/${name}`, capture: true, kind: 'repo', parent_id: null, ...o }) as Project
const projects = [p(1, 'api'), p(2, 'web'), p(9, 'grupo', { path: '', kind: 'group' })]
const epics = [
  { key: 'NAC-1', title: 'Plataforma', project_id: 2 },
  { key: 'NAC-5', title: 'Do grupo', project_id: 9 },
]

let fetchMock: ReturnType<typeof vi.fn>
function wrap(props: Partial<ComponentProps<typeof InlineCreate>> = {}) {
  fetchMock = vi.fn(async () => new Response('{}', { status: 201 }))
  vi.stubGlobal('fetch', fetchMock)
  const onCreated = vi.fn()
  const qc = new QueryClient()
  const ui = (next: Partial<ComponentProps<typeof InlineCreate>>) => (
    <QueryClientProvider client={qc}>
      <InlineCreate projects={projects} defaultProjectId={null} epics={epics} defaultEpic="" onCreated={onCreated} {...next} />
    </QueryClientProvider>
  )
  const view = render(ui(props))
  return Object.assign(onCreated, { change: (next: Partial<ComponentProps<typeof InlineCreate>>) => view.rerender(ui({ ...props, ...next })) })
}
afterEach(() => vi.unstubAllGlobals())

const open = (name = '+ Criar') => fireEvent.click(screen.getByRole('button', { name }))
const field = (name: string) => screen.getByLabelText(name) as HTMLSelectElement
const set = (name: string, value: string) => fireEvent.change(field(name), { target: { value } })
const posts = () => fetchMock.mock.calls.map(([, i]) => JSON.parse(i.body))
const send = async () => {
  set('Título do novo card', 'Algo')
  fireEvent.click(screen.getByRole('button', { name: 'Criar' }))
  await waitFor(() => expect(posts()).toHaveLength(1))
  return posts()[0]
}

describe('InlineCreate', () => {
  it('pede título, tipo e épico', async () => {
    const onCreated = wrap()
    open()
    expect(field('Tipo do novo card').value).toBe('tarefa')
    expect(field('Épico do novo card').value).toBe('')
    set('Épico do novo card', 'NAC-1')
    expect(await send()).toEqual({ title: 'Algo', type: 'tarefa', project_id: 2, parent_key: 'NAC-1' })
    await waitFor(() => expect(onCreated).toHaveBeenCalled())
  })

  it('com tipo Épico o campo de épico some e parent_key não vai', async () => {
    wrap({ defaultEpic: 'NAC-1' })
    open()
    set('Tipo do novo card', 'epico')
    expect(screen.queryByLabelText('Épico do novo card')).toBeNull()
    expect(await send()).not.toHaveProperty('parent_key')
  })

  it('o épico padrão vem escolhido e o projeto padrão é o dele', async () => {
    wrap({ defaultEpic: 'NAC-1' })
    open()
    expect(field('Épico do novo card').value).toBe('NAC-1')
    expect(field('Projeto do novo card').value).toBe('2')
    expect(await send()).toMatchObject({ project_id: 2, parent_key: 'NAC-1' })
  })

  it('épico padrão fora da lista não vai escondido', async () => {
    wrap({ defaultEpic: 'NAC-99' })
    open()
    expect(field('Épico do novo card').value).toBe('')
    expect(await send()).not.toHaveProperty('parent_key')
  })

  it('épico de um grupo sem pasta: o seletor de projeto continua visível, sem o grupo', async () => {
    wrap({ projects: [p(1, 'api'), p(9, 'grupo', { path: '', kind: 'group' })], defaultEpic: 'NAC-5' })
    open()
    expect(field('Projeto do novo card').value).toBe('1')
    expect(screen.queryByRole('option', { name: 'grupo' })).toBeNull()
    expect(await send()).toMatchObject({ project_id: 1, parent_key: 'NAC-5' })
  })

  it('projeto fixado que recebe cards manda no projeto do épico e some o seletor', async () => {
    wrap({ defaultProjectId: 1, defaultEpic: 'NAC-1' })
    open()
    expect(screen.queryByLabelText('Projeto do novo card')).toBeNull()
    expect(await send()).toMatchObject({ project_id: 1 })
  })

  it('projeto fixado em grupo sem pasta mostra o seletor, com um filho dele escolhido', async () => {
    wrap({ projects: [...projects, p(10, 'app', { parent_id: 9 })], defaultProjectId: 9 })
    open()
    expect(field('Projeto do novo card').value).toBe('10')
    set('Tipo do novo card', 'epico')
    expect(screen.queryByLabelText('Projeto do novo card')).toBeNull()
    expect(await send()).toMatchObject({ project_id: 9, type: 'epico' })
  })

  it('com prioridade e rótulo da raia', async () => {
    wrap({ defaultPriority: 'alta', laneLabel: 'Alta' })
    open('+ Criar em Alta')
    expect(await send()).toMatchObject({ priority: 'alta' })
  })

  it('enviar duas vezes seguidas cria um card só', async () => {
    wrap()
    open()
    set('Título do novo card', 'Algo')
    const form = screen.getByLabelText('Título do novo card').closest('form')!
    fireEvent.submit(form)
    fireEvent.submit(form)
    await waitFor(() => expect(screen.getByRole('button', { name: '+ Criar' })).toBeInTheDocument())
    expect(posts()).toHaveLength(1)
  })
})

describe('InlineCreate · padrões', () => {
  const cancel = () => fireEvent.click(screen.getByRole('button', { name: 'Cancelar' }))
  const escape = () => fireEvent.keyDown(screen.getByLabelText('Título do novo card'), { key: 'Escape' })

  it.each([['Cancelar', cancel], ['Esc', escape]])('%s esquece o épico e o projeto escolhidos à mão', (_, close) => {
    wrap({ defaultEpic: 'NAC-1' })
    open()
    set('Épico do novo card', '')
    set('Projeto do novo card', '1')
    close()
    open()
    expect(field('Épico do novo card').value).toBe('NAC-1')
    expect(field('Projeto do novo card').value).toBe('2')
  })

  it.each([['Cancelar', cancel], ['Esc', escape]])('%s volta o tipo para Tarefa', (_, close) => {
    wrap()
    open()
    set('Tipo do novo card', 'epico')
    close()
    open()
    expect(field('Tipo do novo card').value).toBe('tarefa')
  })

  it('criar volta o tipo para Tarefa', async () => {
    wrap()
    open()
    set('Tipo do novo card', 'epico')
    await send()
    await waitFor(() => expect(screen.getByRole('button', { name: '+ Criar' })).toBeInTheDocument())
    open()
    expect(field('Tipo do novo card').value).toBe('tarefa')
  })

  it('criar esquece o projeto escolhido à mão', async () => {
    wrap({ defaultEpic: 'NAC-1' })
    open()
    set('Projeto do novo card', '1')
    await send()
    await waitFor(() => expect(screen.getByRole('button', { name: '+ Criar' })).toBeInTheDocument())
    open()
    expect(field('Projeto do novo card').value).toBe('2')
  })

  it('mudar o filtro esquece as escolhas e mantém o título', () => {
    const view = wrap()
    open()
    set('Título do novo card', 'Rascunho')
    set('Épico do novo card', '')
    set('Projeto do novo card', '1')
    view.change({ defaultEpic: 'NAC-1' })
    expect(field('Título do novo card').value).toBe('Rascunho')
    expect(field('Épico do novo card').value).toBe('NAC-1')
    expect(field('Projeto do novo card').value).toBe('2')
  })

  it('mudar o projeto do filtro também esquece as escolhas', () => {
    const view = wrap({ defaultEpic: 'NAC-1' })
    open()
    set('Épico do novo card', '')
    view.change({ defaultProjectId: 1 })
    expect(field('Épico do novo card').value).toBe('NAC-1')
  })

  const family = [...projects, p(10, 'sub-a', { parent_id: 9 }), p(11, 'sub-b', { parent_id: 9 })]
  const withB = [...epics, { key: 'NAC-6', title: 'Do sub-b', project_id: 11 }]

  it('filtro num grupo sem pasta prefere o sub-projeto do épico ao primeiro', () => {
    wrap({ projects: family, epics: withB, defaultProjectId: 9, defaultEpic: 'NAC-6' })
    open()
    expect(field('Projeto do novo card').value).toBe('11')
  })

  it('filtro num grupo sem pasta com épico de fora usa o primeiro sub-projeto', () => {
    wrap({ projects: family, defaultProjectId: 9, defaultEpic: 'NAC-1' })
    open()
    expect(field('Projeto do novo card').value).toBe('10')
  })

  it('épico de um grupo sem pasta começa por um sub-projeto do grupo', async () => {
    wrap({ projects: family, defaultEpic: 'NAC-5' })
    open()
    expect(field('Projeto do novo card').value).toBe('10')
    expect(await send()).toMatchObject({ project_id: 10, parent_key: 'NAC-5' })
  })
})
