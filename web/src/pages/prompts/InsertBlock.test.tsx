import '@testing-library/jest-dom/vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { Prompts } from '../Prompts'

const json = (v: unknown, status = 200) => new Response(JSON.stringify(v), { status })
const block = (o: object) => ({
  id: 7, document_id: 1, section_n: 1, section_path: 'Limites', section_anchor: '', ordinal: 0, text: 'x', hash: 'h', archived: false,
  doc_title: 'Guia', space_key: 'ENG', url: '', doc_status: 'verificado', review_reason: '', version: 1, line: 'linha', ...o,
})
const prompt = { id: 1, name: 'Revisar', slug: 'revisar', tag: '', description: '', body: 'antes depois', agents: ['claude'], project_id: null, is_default_handoff: false, uses: 0, last_used_at: null }

const projects = [
  { id: 1, name: 'loja', path: '/l', capture: true, base_branch: 'main', parent_id: null, kind: 'repo' },
  { id: 2, name: 'web', path: '/l/web', capture: true, base_branch: 'main', parent_id: null, kind: 'repo' },
]
let blocksUrls: string[]
beforeEach(() => {
  blocksUrls = []
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url === '/api/prompts') return json([prompt])
    if (url.startsWith('/api/knowledge/blocks')) {
      blocksUrls.push(url)
      return json([block({}), block({ id: 8, archived: true }), block({ id: 9, doc_status: 'para_revisar' })])
    }
    if (url === '/api/projects') return json(projects)
    return json([])
  }))
})
afterEach(() => vi.unstubAllGlobals())

function openEditor(at = '/') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={[at]}><Prompts /></MemoryRouter></QueryClientProvider>)
}

describe('Inserir bloco', () => {
  it('põe {{bloco.7}} no cursor, devolve o foco e deixa o cursor depois do texto', async () => {
    openEditor()
    fireEvent.click(await screen.findByRole('button', { name: /Revisar/ }))
    const ta = (await screen.findByLabelText('Texto')) as HTMLTextAreaElement
    ta.setSelectionRange(5, 5) // "antes| depois"
    fireEvent.click(screen.getByRole('button', { name: 'Inserir bloco' }))
    const busca = screen.getByRole('searchbox', { name: 'Buscar bloco Verificado' })
    expect(busca).toHaveFocus()
    fireEvent.change(busca, { target: { value: 'limite' } })
    // só o Verificado e fora do arquivo aparece
    fireEvent.click(await screen.findByRole('button', { name: '#7 Guia › Limites' }))
    expect(screen.queryByText(/#8 /)).toBeNull()
    await waitFor(() => expect(ta.value).toBe('antes{{bloco.7}} depois'))
    expect(ta).toHaveFocus()
    expect(ta.selectionStart).toBe(5 + '{{bloco.7}}'.length)
    expect(screen.queryByRole('group', { name: 'Inserir bloco' })).toBeNull()
  })

  it('Enter escolhe o primeiro e Esc fecha sem mudar o texto', async () => {
    openEditor()
    fireEvent.click(await screen.findByRole('button', { name: /Revisar/ }))
    const ta = (await screen.findByLabelText('Texto')) as HTMLTextAreaElement
    ta.setSelectionRange(0, 0)
    fireEvent.click(screen.getByRole('button', { name: 'Inserir bloco' }))
    fireEvent.change(screen.getByRole('searchbox', { name: 'Buscar bloco Verificado' }), { target: { value: 'limite' } })
    await screen.findByRole('button', { name: '#7 Guia › Limites' })
    fireEvent.keyDown(screen.getByRole('searchbox', { name: 'Buscar bloco Verificado' }), { key: 'Enter' })
    await waitFor(() => expect(ta.value).toBe('{{bloco.7}}antes depois'))

    fireEvent.click(screen.getByRole('button', { name: 'Inserir bloco' }))
    fireEvent.keyDown(screen.getByRole('searchbox', { name: 'Buscar bloco Verificado' }), { key: 'Escape' })
    expect(screen.queryByRole('group', { name: 'Inserir bloco' })).toBeNull()
    expect(ta).toHaveFocus()
    expect(ta.value).toBe('{{bloco.7}}antes depois')
  })

  it('sem o serviço (503) a busca fica vazia e nada quebra', async () => {
    ;(fetch as unknown as ReturnType<typeof vi.fn<(url: string) => Promise<Response>>>).mockImplementation(async (url) =>
      url === '/api/prompts' ? json([prompt]) : json({ error: 'off' }, 503))
    openEditor()
    fireEvent.click(await screen.findByRole('button', { name: /Revisar/ }))
    fireEvent.click(await screen.findByRole('button', { name: 'Inserir bloco' }))
    fireEvent.change(screen.getByRole('searchbox', { name: 'Buscar bloco Verificado' }), { target: { value: 'limite' } })
    expect(await screen.findByText('Nenhum bloco Verificado encontrado.')).toBeInTheDocument()
  })

  it('digitar no texto com o painel aberto: escolher usa o cursor de agora', async () => {
    openEditor()
    fireEvent.click(await screen.findByRole('button', { name: /Revisar/ }))
    const ta = (await screen.findByLabelText('Texto')) as HTMLTextAreaElement
    ta.setSelectionRange(0, 0)
    fireEvent.click(screen.getByRole('button', { name: 'Inserir bloco' }))
    // o usuário volta ao texto, digita e só então escolhe
    ta.focus()
    fireEvent.change(ta, { target: { value: 'novo antes depois' } })
    ta.setSelectionRange(4, 4)
    fireEvent.change(screen.getByRole('searchbox', { name: 'Buscar bloco Verificado' }), { target: { value: 'limite' } })
    fireEvent.click(await screen.findByRole('button', { name: '#7 Guia › Limites' }))
    await waitFor(() => expect(ta.value).toBe('novo{{bloco.7}} antes depois'))
    expect(ta.selectionStart).toBe(4 + '{{bloco.7}}'.length)
  })

  it('Esc depois de digitar devolve o foco ao cursor de agora', async () => {
    openEditor()
    fireEvent.click(await screen.findByRole('button', { name: /Revisar/ }))
    const ta = (await screen.findByLabelText('Texto')) as HTMLTextAreaElement
    ta.setSelectionRange(0, 0)
    fireEvent.click(screen.getByRole('button', { name: 'Inserir bloco' }))
    ta.setSelectionRange(7, 7)
    fireEvent.keyDown(screen.getByRole('searchbox', { name: 'Buscar bloco Verificado' }), { key: 'Escape' })
    expect(ta).toHaveFocus()
    expect(ta.selectionStart).toBe(7)
  })

  it('avisa que o prompt global vale para todos os projetos; o de projeto não', async () => {
    const hint = 'Este prompt vale para todos os projetos: um bloco de projeto só aparece nos cards daquele projeto.'
    openEditor()
    fireEvent.click(await screen.findByRole('button', { name: /Revisar/ }))
    fireEvent.click(await screen.findByRole('button', { name: 'Inserir bloco' }))
    expect(screen.getByText(hint)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Cancelar' }))
    fireEvent.click(screen.getByLabelText(/Só neste projeto/))
    fireEvent.click(screen.getByRole('button', { name: 'Inserir bloco' }))
    expect(screen.queryByText(hint)).toBeNull()
  })

  it('o escopo da busca: projeto do prompt vence o filtro; sem nenhum, sem project', async () => {
    openEditor()
    fireEvent.click(await screen.findByRole('button', { name: /Revisar/ }))
    fireEvent.click(await screen.findByRole('button', { name: 'Inserir bloco' }))
    fireEvent.change(screen.getByRole('searchbox', { name: 'Buscar bloco Verificado' }), { target: { value: 'limite' } })
    await screen.findByRole('button', { name: '#7 Guia › Limites' })
    expect(blocksUrls.length).toBeGreaterThan(0)
    expect(blocksUrls.every((u) => !u.includes('project='))).toBe(true)
  })

  it('com o filtro no projeto 2, o prompt global busca nele; o prompt do projeto 1 busca no 1', async () => {
    openEditor('/?projeto=2')
    fireEvent.click(await screen.findByRole('button', { name: /Revisar/ }))
    fireEvent.click(await screen.findByRole('button', { name: 'Inserir bloco' }))
    fireEvent.change(screen.getByRole('searchbox', { name: 'Buscar bloco Verificado' }), { target: { value: 'limite' } })
    await waitFor(() => expect(blocksUrls.some((u) => u.includes('project=2'))).toBe(true))
    fireEvent.click(screen.getByRole('button', { name: 'Cancelar' }))
    fireEvent.click(screen.getByLabelText(/Só neste projeto/))
    fireEvent.change(await screen.findByLabelText('Projeto do prompt'), { target: { value: '1' } })
    blocksUrls.length = 0
    fireEvent.click(screen.getByRole('button', { name: 'Inserir bloco' }))
    fireEvent.change(screen.getByRole('searchbox', { name: 'Buscar bloco Verificado' }), { target: { value: 'limite' } })
    await waitFor(() => expect(blocksUrls.length).toBeGreaterThan(0))
    expect(blocksUrls.every((u) => u.includes('project=1'))).toBe(true)
  })

  it('na prévia, 422 só marca o que o servidor listou', async () => {
    ;(fetch as unknown as ReturnType<typeof vi.fn<(url: string, init?: { method?: string }) => Promise<Response>>>).mockImplementation(async (url) => {
      if (url === '/api/prompts') return json([{ ...prompt, body: '{{card.foo}} {{card.x1}} {{bloco.7}} {{Foo}}' }])
      if (url === '/api/cards') return json([{ id: 1, key: 'NAC-1', title: 't' }])
      if (url === '/api/projects') return json(projects)
      if (url === '/api/prompts/render') return json({ error: 'x', unknown: ['card.foo'] }, 422)
      return json([])
    })
    openEditor()
    fireEvent.click(await screen.findByRole('button', { name: /Revisar/ }))
    const alert = await screen.findByRole('alert', {}, { timeout: 3000 })
    expect(alert).toHaveTextContent('{{card.foo}}')
    const box = alert.nextElementSibling as HTMLElement
    expect(box.textContent).toBe('{{card.foo}} {{card.x1}} {{bloco.7}} {{Foo}}')
    const marked = Array.from(box.querySelectorAll('span')).filter((e) => e.style.textDecoration.includes('wavy')).map((e) => e.textContent)
    expect(marked).toEqual(['{{card.foo}}'])
  })
})
