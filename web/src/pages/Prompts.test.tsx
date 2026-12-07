import { describe, it, expect, vi, afterEach } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { Prompts } from './Prompts'

afterEach(() => vi.unstubAllGlobals())

function wrap() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={['/prompts']}>
        <Prompts />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

const mkPrompt = (i: number) => ({
  id: i,
  name: `Prompt ${String(i).padStart(2, '0')}`,
  slug: `prompt-${i}`,
  tag: i % 2 === 0 ? 'Revisão' : 'Retomada',
  description: `Descrição ${i}`,
  body: `Corpo do prompt ${i}`,
  agents: ['claude'],
  project_id: null,
  is_default_handoff: i === 1,
  uses: i,
  last_used_at: null,
})

describe('Prompts refatorado (abas, bottom drawer e paginação)', () => {
  it('pagina os prompts cadastrados e abre/fecha o formulário no drawer inferior', async () => {
    const prompts = Array.from({ length: 15 }, (_, idx) => mkPrompt(idx + 1))
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 })
      if (url === '/api/prompts') return ok(prompts)
      if (url === '/api/projects') return ok([])
      if (url === '/api/cards') return ok([{ key: 'NAC-1', title: 'Card teste', id: 1 }])
      if (url === '/api/prompts/render') return ok({ text: 'Prévia ok' })
      return new Response('{}', { status: 404 })
    }))

    wrap()

    // Página 1 mostra 12 prompts (01..12) e não mostra o 13
    expect(await screen.findByRole('button', { name: /Prompt 01/ })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Prompt 12/ })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Prompt 13/ })).toBeNull()
    expect(screen.getByText('Mostrando 1–12 de 15 prompts')).toBeInTheDocument()

    // Navega para página 2
    fireEvent.click(screen.getByRole('button', { name: 'Próxima' }))
    expect(await screen.findByRole('button', { name: /Prompt 13/ })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Prompt 15/ })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Prompt 01/ })).toBeNull()
    expect(screen.getByText('Mostrando 13–15 de 15 prompts')).toBeInTheDocument()

    // Clica em um prompt para abrir o drawer inferior
    fireEvent.click(screen.getByRole('button', { name: /Prompt 13/ }))
    const dialog = screen.getByRole('dialog', { name: 'Editar prompt' })
    expect(dialog).toBeInTheDocument()
    expect(dialog).toHaveClass('prompt-drawer')

    // Fecha com Escape
    fireEvent.keyDown(document, { key: 'Escape' })
    expect(screen.queryByRole('dialog')).toBeNull()

    // Novo prompt abre o drawer em modo criação e insere variável na posição do cursor
    fireEvent.click(screen.getByRole('button', { name: 'Novo prompt' }))
    expect(screen.getByRole('dialog', { name: 'Novo prompt' })).toBeInTheDocument()
    const body = screen.getByLabelText('Texto') as HTMLTextAreaElement
    fireEvent.change(body, { target: { value: 'Inicio fim' } })
    body.setSelectionRange(6, 6)
    fireEvent.click(screen.getByRole('button', { name: '{{card.id}}' }))
    expect(body).toHaveValue('Inicio{{card.id}} fim')
  })

  it('aba Histórico pagina no servidor, filtra por agente e permite salvar um prompt', async () => {
    const prompts = [mkPrompt(1)]
    const now = new Date().toISOString()
    const fn = vi.fn(async (url: string) => {
      const ok = (b: unknown) => new Response(JSON.stringify(b), { status: 200 })
      if (url === '/api/prompts') return ok(prompts)
      if (url === '/api/projects') return ok([])
      if (url === '/api/cards') return ok([{ key: 'NAC-1', title: 'Card teste', id: 1 }])
      if (url === '/api/prompts/history?limit=20&offset=0') {
        return ok({
          items: [
            { id: 21, session_id: 's1', card_id: 1, kind: 'prompt', data: { text: 'Corpo do prompt 1' }, at: now, agent: 'claude', card_key: 'NAC-1' },
            { id: 20, session_id: 's2', card_id: null, kind: 'prompt', data: { text: 'Refatora o componente de tabela' }, at: now, agent: 'codex', card_key: '' },
          ],
          total: 25,
          limit: 20,
          offset: 0,
        })
      }
      if (url === '/api/prompts/history?limit=20&offset=20') {
        return ok({
          items: [
            { id: 5, session_id: 's3', card_id: 1, kind: 'prompt', data: { text: 'Prompt da pagina 2' }, at: now, agent: 'claude', card_key: 'NAC-1' },
          ],
          total: 25,
          limit: 20,
          offset: 20,
        })
      }
      if (url === '/api/prompts/history?limit=20&offset=0&agent=codex') {
        return ok({
          items: [
            { id: 20, session_id: 's2', card_id: null, kind: 'prompt', data: { text: 'Refatora o componente de tabela' }, at: now, agent: 'codex', card_key: '' },
          ],
          total: 1,
          limit: 20,
          offset: 0,
        })
      }
      return new Response('{}', { status: 404 })
    })
    vi.stubGlobal('fetch', fn)

    wrap()

    // Troca para a aba Histórico
    fireEvent.click(screen.getByRole('tab', { name: /Histórico/ }))
    expect(await screen.findByText('Refatora o componente de tabela')).toBeInTheDocument()
    // Prompt já cadastrado mostra o selo de salvo
    expect(screen.getByText('✓ Salvo na biblioteca')).toBeInTheDocument()
    expect(screen.getByText('Mostrando 1–20 de 25 prompts')).toBeInTheDocument()

    // Pagina para a página 2
    fireEvent.click(screen.getByRole('button', { name: 'Próxima' }))
    expect(await screen.findByText('Prompt da pagina 2')).toBeInTheDocument()

    // Filtra por agente (volta para offset=0)
    fireEvent.click(screen.getByRole('button', { name: 'Codex' }))
    await waitFor(() => expect(fn.mock.calls.some(([u]) => u === '/api/prompts/history?limit=20&offset=0&agent=codex')).toBe(true))
    expect(await screen.findByText('Refatora o componente de tabela')).toBeInTheDocument()

    // Abre o drawer a partir do histórico
    fireEvent.click(screen.getByRole('button', { name: /Salvar como prompt/ }))
    expect(screen.getByRole('dialog', { name: 'Novo prompt' })).toBeInTheDocument()
    expect(screen.getByText('Do histórico')).toBeInTheDocument()
    expect(screen.getByLabelText('Texto')).toHaveValue('Refatora o componente de tabela')
  })
})
