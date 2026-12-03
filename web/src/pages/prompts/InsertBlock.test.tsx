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

let blocksUrls: string[]
beforeEach(() => {
  blocksUrls = []
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url === '/api/prompts') return json([prompt])
    if (url.startsWith('/api/knowledge/blocks')) {
      blocksUrls.push(url)
      return json([block({}), block({ id: 8, archived: true }), block({ id: 9, doc_status: 'para_revisar' })])
    }
    return json([])
  }))
})
afterEach(() => vi.unstubAllGlobals())

function openEditor() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(<QueryClientProvider client={qc}><MemoryRouter><Prompts /></MemoryRouter></QueryClientProvider>)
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
})
