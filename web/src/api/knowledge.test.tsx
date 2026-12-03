import { act, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider, focusManager } from '@tanstack/react-query'
import { useKnowledgeInterests, useKnowledgePages, useKnowledgeSpaces } from './knowledge'
import { invalidateForKind } from './useStream'
import { gets, mockApi } from '../pages/knowledge/testutil'

function Probe() {
  const spaces = useKnowledgeSpaces(true)
  const pages = useKnowledgePages('Arquitetura')
  const interests = useKnowledgeInterests()
  const ready = spaces.data && pages.data && interests.data
  return <div>{ready ? 'pronto' : 'carregando'}</div>
}

const SPACES = '/api/knowledge/spaces'
const PAGES = '/api/knowledge/pages?title=Arquitetura'
const INTERESTS = '/api/knowledge/interests'

function setup() {
  const fn = mockApi({ [SPACES]: [{ key: 'ENG', name: 'Engenharia' }], [PAGES]: [], [INTERESTS]: [] })
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(<QueryClientProvider client={qc}><Probe /></QueryClientProvider>)
  return { fn, qc }
}

afterEach(() => {
  vi.unstubAllGlobals()
  focusManager.setFocused(undefined)
})

// Os espaços e a busca por título vão ao Confluence e esperam na fila do
// daemon: nem o stream nem a volta do foco os pedem de novo.
describe('consultas que vão ao Confluence', () => {
  it('o stream (knowledge e config) não relê espaços nem páginas; a lista da base sim', async () => {
    const { fn, qc } = setup()
    await screen.findByText('pronto')
    await act(async () => {
      invalidateForKind(qc, 'knowledge')
      invalidateForKind(qc, 'config')
    })
    await waitFor(() => expect(gets(fn, INTERESTS)).toBeGreaterThan(1))
    expect(gets(fn, SPACES)).toBe(1)
    expect(gets(fn, PAGES)).toBe(1)
  })

  it('a volta do foco não relê espaços nem páginas', async () => {
    const { fn } = setup()
    await screen.findByText('pronto')
    await act(async () => {
      focusManager.setFocused(false)
      focusManager.setFocused(true)
    })
    await waitFor(() => expect(gets(fn, INTERESTS)).toBeGreaterThan(1))
    expect(gets(fn, SPACES)).toBe(1)
    expect(gets(fn, PAGES)).toBe(1)
  })
})
