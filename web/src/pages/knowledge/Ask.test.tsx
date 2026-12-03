import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Ask } from './Ask'
import { packIds, resetPack } from './packStore'
import { bodies, mockApi as mock, reply } from './testutil'

const projects = [{ id: 3, name: 'loja', path: '/w/loja', capture: true, parent_id: null, kind: 'repo' }]

function wrap(at = '/conhecimento?projeto=3') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  // Os projetos já lidos: o project_id da pergunta sai do filtro do topo.
  qc.setQueryData(['projects'], projects)
  return render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={[at]}><Ask /></MemoryRouter></QueryClientProvider>)
}
afterEach(() => {
  vi.unstubAllGlobals()
  resetPack()
  Reflect.deleteProperty(navigator, 'clipboard')
})

const at = '2026-12-03T10:00:00Z'
const url = (id: number) => `https://exemplo.atlassian.net/wiki/spaces/ENG/pages/${id}`
const status = (o: object = {}) => ({
  agent: 'claude', agent_bin: '/usr/bin/claude', installed: ['claude'], kiro_asks: true,
  connection: { site: 'https://exemplo.atlassian.net', account: 'Pessoa', state: 'ok', since: at },
  last_sweep: null, pages: 10, to_review: 0, ...o,
})
const noCreds = { site: '', account: '', state: 'sem_credencial', since: null }

const block = (id: number, o: object = {}) => ({
  id, document_id: 20, section_n: 0, section_path: 'Deploy', section_anchor: 'deploy', ordinal: id, text: `Faça o deploy pelo painel ${id}.`,
  hash: `h${id}`, archived: false, doc_title: 'Arquitetura', space_key: 'ENG', url: url(20), doc_status: 'verificado', review_reason: '',
  version: 7, line: `- bloco ${id}`, ...o,
})
const b1 = block(1)
const b2 = block(2)
const b3 = block(3, { document_id: 21, doc_title: 'Runbook', url: url(21) })
const b4 = block(4, { document_id: 22, doc_title: 'Antiga', url: url(22), doc_status: 'para_revisar', review_reason: 'mudou_muito' })

const ask = (o: object = {}) => ({
  id: 9, project_id: 3, question: 'Como fazer o deploy?', only_verified: false, agent: 'claude', went_to_source: false,
  status: 'pronta', answer: 'Faça o deploy pelo painel [1][2]. Veja o runbook [3]. Mudou [4]. Sem citação [9].',
  citations: [{ n: 1, block_id: 1 }, { n: 2, block_id: 2 }, { n: 3, block_id: 3 }, { n: 4, block_id: 4 }],
  block_ids: [1, 2, 3, 4], error: '', cost: '12.340 tokens', started_at: at, finished_at: at, ...o,
})
const detail = (a = ask(), blocks = [b1, b2, b3, b4]) => ({
  ask: a,
  citations: a.citations.map((c: { n: number; block_id: number }) => ({ n: c.n, block: blocks.find((b) => b.id === c.block_id) ?? null })),
  blocks,
})

const routes = (o: Record<string, unknown> = {}) => ({
  '/api/projects': projects,
  '/api/knowledge/status': status(),
  '/api/knowledge/asks?limit=5': [],
  '/api/terminals': [],
  'POST /api/knowledge/asks': reply(202, { id: 9, blocks: [b1, b2, b3, b4] }),
  '/api/knowledge/asks/9': detail(),
  'PUT /api/settings': { knowledge_agent: 'kiro' },
  'DELETE /api/knowledge/asks/9?cancel=1': { status: 'cancelada' },
  ...o,
})

const field = () => screen.findByRole('textbox', { name: 'Pergunta' })
const ctrlEnter = (el: HTMLElement) => fireEvent.keyDown(el, { key: 'Enter', ctrlKey: true })

describe('Pergunte', () => {
  it('Ctrl+Enter manda a pergunta com o projeto do filtro e a opção desligada', async () => {
    const fn = mock(routes())
    wrap()
    expect(screen.getByRole('heading', { level: 2, name: 'Pergunte' })).toBeInTheDocument()
    const box = await field()
    await waitFor(() => expect(box).toBeEnabled())
    expect(screen.getByRole('checkbox', { name: 'Só blocos verificados entram na resposta' })).not.toBeChecked()
    fireEvent.change(box, { target: { value: 'Como fazer o deploy?' } })
    ctrlEnter(box)
    await waitFor(() => expect(bodies(fn, 'POST', '/api/knowledge/asks')).toEqual([
      { question: 'Como fazer o deploy?', project_id: 3, only_verified: false },
    ]))
    // A resposta chega pela leitura da pergunta.
    expect(await screen.findByText('Claude Code · 12.340 tokens')).toBeInTheDocument()
  })

  it('Buscar também no Confluence manda source, e Perguntar sem projeto manda project_id null', async () => {
    const fn = mock(routes())
    wrap('/conhecimento')
    const box = await field()
    await waitFor(() => expect(box).toBeEnabled())
    fireEvent.change(box, { target: { value: 'Como fazer o deploy?' } })
    fireEvent.click(screen.getByRole('button', { name: 'Buscar também no Confluence' }))
    await waitFor(() => expect(bodies(fn, 'POST', '/api/knowledge/asks')).toEqual([
      { question: 'Como fazer o deploy?', project_id: null, only_verified: false, source: true },
    ]))
  })

  it('uma pergunta de 2 caracteres não envia', async () => {
    const fn = mock(routes())
    wrap()
    const box = await field()
    await waitFor(() => expect(box).toBeEnabled())
    fireEvent.change(box, { target: { value: 'ab' } })
    ctrlEnter(box)
    expect(screen.getByRole('button', { name: 'Perguntar' })).toBeDisabled()
    await new Promise((r) => setTimeout(r, 20))
    expect(bodies(fn, 'POST', '/api/knowledge/asks')).toEqual([])
  })

  it('o erro mostra a mensagem do daemon', async () => {
    mock(routes({ 'POST /api/knowledge/asks': reply(409, { error: 'já há uma pergunta em andamento' }) }))
    wrap()
    const box = await field()
    await waitFor(() => expect(box).toBeEnabled())
    fireEvent.change(box, { target: { value: 'Como fazer o deploy?' } })
    fireEvent.click(screen.getByRole('button', { name: 'Perguntar' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('já há uma pergunta em andamento')
  })

  describe('campo desligado', () => {
    it('sem credencial e com a curadoria vazia', async () => {
      mock(routes({ '/api/knowledge/status': status({ connection: noCreds, pages: 0 }) }))
      wrap()
      expect(await screen.findByText('A curadoria está vazia e o Confluence precisa de login. O comando está no pé do trilho.')).toBeInTheDocument()
      expect(await field()).toBeDisabled()
    })

    it('sem credencial e com páginas: o campo funciona, sem buscar no Confluence', async () => {
      mock(routes({ '/api/knowledge/status': status({ connection: noCreds }) }))
      wrap()
      const box = await field()
      await waitFor(() => expect(box).toBeEnabled())
      fireEvent.change(box, { target: { value: 'Como fazer o deploy?' } })
      expect(screen.getByRole('button', { name: 'Perguntar' })).toBeEnabled()
      expect(screen.getByRole('button', { name: 'Buscar também no Confluence' })).toBeDisabled()
      expect(screen.getByText('Sem login no Confluence, a pergunta usa só a curadoria.')).toBeInTheDocument()
    })

    it('sem agente', async () => {
      mock(routes({ '/api/knowledge/status': status({ agent: '', agent_bin: '', installed: [] }) }))
      wrap()
      expect(await screen.findByText('A pergunta precisa do Claude Code ou do Kiro instalado')).toBeInTheDocument()
      expect(await field()).toBeDisabled()
    })

    it('só o Kiro, que não pergunta nesta versão', async () => {
      mock(routes({ '/api/knowledge/status': status({ agent: '', agent_bin: '', installed: ['kiro'], kiro_asks: false }) }))
      wrap()
      expect(await screen.findByText('A pergunta precisa do Claude Code nesta versão')).toBeInTheDocument()
      expect(await field()).toBeDisabled()
      expect(screen.queryByRole('combobox', { name: 'Responde:' })).not.toBeInTheDocument()
    })

    it('o agente escolhido saiu, mas há outro: pede a troca, com o select', async () => {
      // Configuração kiro e o Kiro desinstalado.
      const fn = mock(routes({ '/api/knowledge/status': status({ agent: '', agent_bin: '', installed: ['claude'] }) }))
      wrap()
      expect(await screen.findByText('O agente escolhido não está disponível; escolha outro.')).toBeInTheDocument()
      expect(screen.queryByText('A pergunta precisa do Claude Code ou do Kiro instalado')).not.toBeInTheDocument()
      expect(await field()).toBeDisabled()
      const sel = screen.getByRole('combobox', { name: 'Responde:' })
      expect(sel).toHaveValue('')
      expect(within(sel).getAllByRole('option').map((o) => o.textContent)).toEqual(['Escolha', 'Claude Code'])
      fireEvent.change(sel, { target: { value: 'claude' } })
      await waitFor(() => expect(bodies(fn, 'PUT', '/api/settings')).toEqual([{ knowledge_agent: 'claude' }]))
    })

    it('Kiro escolhido sem pergunta nesta versão e o Claude instalado: pede a troca', async () => {
      mock(routes({ '/api/knowledge/status': status({ agent: '', agent_bin: '', installed: ['claude', 'kiro'], kiro_asks: false }) }))
      wrap()
      expect(await screen.findByText('O agente escolhido não está disponível; escolha outro.')).toBeInTheDocument()
      expect(screen.queryByText('A pergunta precisa do Claude Code nesta versão')).not.toBeInTheDocument()
      const sel = screen.getByRole('combobox', { name: 'Responde:' })
      expect(within(sel).getAllByRole('option').map((o) => o.textContent)).toEqual(['Escolha', 'Claude Code'])
    })
  })

  it('a pergunta em andamento mostra o tempo e Cancelar, que manda DELETE ?cancel=1', async () => {
    const running = ask({ status: 'buscando', answer: '', citations: [], cost: '', finished_at: null, started_at: new Date().toISOString() })
    const fn = mock(routes({ '/api/knowledge/asks?limit=5': [running], '/api/knowledge/asks/9': detail(running) }))
    wrap()
    expect(await screen.findByText(/^Montando a resposta… \d+ s$/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Perguntar' })).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'Cancelar' }))
    await waitFor(() => expect(fn.mock.calls.some(([u, i]) => u === '/api/knowledge/asks/9?cancel=1' && i?.method === 'DELETE')).toBe(true))
  })

  it('Cancelar numa pergunta que acabou de terminar: a resposta fica, sem erro', async () => {
    const running = ask({ status: 'buscando', answer: '', citations: [], cost: '', finished_at: null, started_at: new Date().toISOString() })
    const routesNow: Record<string, unknown> = routes({
      '/api/knowledge/asks?limit=5': [running], '/api/knowledge/asks/9': detail(running),
      'DELETE /api/knowledge/asks/9?cancel=1': reply(409, { error: 'a pergunta já terminou' }),
    })
    const fn = mock(routesNow)
    wrap()
    const cancel = await screen.findByRole('button', { name: 'Cancelar' })
    // O fim chegou junto do clique: a releitura traz a resposta.
    routesNow['/api/knowledge/asks/9'] = detail()
    routesNow['/api/knowledge/asks?limit=5'] = [ask()]
    fireEvent.click(cancel)
    expect(await screen.findByText('Claude Code · 12.340 tokens')).toBeInTheDocument()
    expect(screen.getByText('A pergunta terminou antes do cancelamento.')).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(screen.getByRole('region', { name: 'Resposta' })).toHaveTextContent('Faça o deploy pelo painel')
    expect(fn.mock.calls.some(([u, i]) => u === '/api/knowledge/asks/9' && i?.method === 'DELETE')).toBe(false)
  })

  it('entre o 202 e a primeira leitura: Montando a resposta… e Cancelar com o id do POST', async () => {
    let release: () => void = () => {}
    const gate = new Promise<void>((r) => { release = r })
    const fn = mock(routes())
    const base = fn.getMockImplementation()!
    fn.mockImplementation(async (url: string, init?: { method?: string; body?: string }) => {
      if (url === '/api/knowledge/asks/9' && (init?.method ?? 'GET') === 'GET') await gate
      return base(url, init)
    })
    wrap()
    const box = await field()
    await waitFor(() => expect(box).toBeEnabled())
    fireEvent.change(box, { target: { value: 'Como fazer o deploy?' } })
    ctrlEnter(box)
    expect(await screen.findByText(/^Montando a resposta… \d+ s$/)).toBeInTheDocument()
    expect(screen.getByRole('heading', { level: 3, name: 'Como fazer o deploy?' })).toBeInTheDocument()
    // Os blocos do 202 já aparecem.
    expect(within(screen.getByRole('list', { name: 'Blocos encontrados' })).getAllByRole('listitem')).toHaveLength(4)
    fireEvent.click(screen.getByRole('button', { name: 'Cancelar' }))
    await waitFor(() => expect(fn.mock.calls.some(([u, i]) => u === '/api/knowledge/asks/9?cancel=1' && i?.method === 'DELETE')).toBe(true))
    release()
  })

  it('na ida à fonte, Buscando no Confluence…', async () => {
    const running = ask({ status: 'buscando', went_to_source: true, answer: '', citations: [], cost: '', finished_at: null, started_at: new Date().toISOString() })
    mock(routes({ '/api/knowledge/asks?limit=5': [running], '/api/knowledge/asks/9': detail(running) }))
    wrap()
    expect(await screen.findByText(/^Buscando no Confluence… \d+ s$/)).toBeInTheDocument()
  })

  it('o select Responde: troca o agente pela Configuração', async () => {
    const fn = mock(routes({ '/api/knowledge/status': status({ installed: ['claude', 'kiro'] }) }))
    wrap()
    const sel = await screen.findByRole('combobox', { name: 'Responde:' })
    expect(sel).toHaveValue('claude')
    expect(within(sel).getAllByRole('option').map((o) => o.textContent)).toEqual(['Claude Code', 'Kiro'])
    fireEvent.change(sel, { target: { value: 'kiro' } })
    await waitFor(() => expect(bodies(fn, 'PUT', '/api/settings')).toEqual([{ knowledge_agent: 'kiro' }]))
  })

  it('o select não lista o Kiro sem pergunta, nem o que não está instalado', async () => {
    mock(routes({ '/api/knowledge/status': status({ installed: ['claude', 'kiro'], kiro_asks: false }) }))
    wrap()
    const sel = await screen.findByRole('combobox', { name: 'Responde:' })
    expect(within(sel).getAllByRole('option').map((o) => o.textContent)).toEqual(['Claude Code'])
  })

  describe('resposta pronta', () => {
    const open = (o: Record<string, unknown> = {}) => {
      mock(routes({ '/api/knowledge/asks?limit=5': [ask()], ...o }))
      wrap()
    }

    it('marcadores clicáveis, a linha da base e quem respondeu', async () => {
      open()
      expect(await screen.findByText('feita com 3 blocos verificados de 2 páginas, 1 para revisar')).toBeInTheDocument()
      expect(screen.getByText('Claude Code · 12.340 tokens')).toBeInTheDocument()
      const answer = screen.getByRole('region', { name: 'Resposta' })
      expect(within(answer).getAllByRole('button', { name: /^Citação \d$/ }).map((b) => b.textContent)).toEqual(['[1]', '[2]', '[3]', '[4]'])
      // [9] não é citação: fica texto.
      expect(answer).toHaveTextContent('Sem citação [9].')
      fireEvent.click(within(answer).getByRole('button', { name: 'Citação 3' }))
      const found = screen.getByRole('list', { name: 'Blocos encontrados' })
      const target = within(found).getAllByRole('listitem')[2]
      expect(target).toHaveFocus()
      expect(target).toHaveTextContent('citado [3]')
    })

    it('Kiro com créditos e Kiro sem medida', async () => {
      open({ '/api/knowledge/asks?limit=5': [ask({ agent: 'kiro', cost: '0,04 crédito' })], '/api/knowledge/asks/9': detail(ask({ agent: 'kiro', cost: '0,04 crédito' })) })
      expect(await screen.findByText('Kiro · 0,04 crédito')).toBeInTheDocument()
    })

    it('Kiro sem custo: créditos não medidos', async () => {
      open({ '/api/knowledge/asks?limit=5': [ask({ agent: 'kiro', cost: '' })], '/api/knowledge/asks/9': detail(ask({ agent: 'kiro', cost: '' })) })
      expect(await screen.findByText('Kiro · créditos não medidos')).toBeInTheDocument()
    })

    it('o bloco: CONF, Espaço › Página › Seção, versão, texto com as palavras da pergunta', async () => {
      open()
      const found = await screen.findByRole('list', { name: 'Blocos encontrados' })
      const first = within(found).getAllByRole('listitem')[0]
      expect(within(first).getByText('CONF')).toBeInTheDocument()
      expect(within(first).getByText('ENG › Arquitetura › Deploy')).toBeInTheDocument()
      expect(within(first).getByText('versão 7')).toBeInTheDocument()
      expect(within(first).getByText('Verificado')).toBeInTheDocument()
      expect(first.querySelector('mark')?.textContent).toBe('deploy')
      fireEvent.click(within(first).getByRole('button', { name: 'Pôr no pacote' }))
      expect(packIds()).toEqual([1])
      expect(within(first).getByRole('button', { name: 'No pacote' })).toBeDisabled()
    })

    it('o bloco Para revisar não tem Pôr no pacote e mostra o motivo e Revisar', async () => {
      open()
      const found = await screen.findByRole('list', { name: 'Blocos encontrados' })
      const review = within(found).getAllByRole('listitem')[3]
      expect(within(review).getByText('Para revisar')).toBeInTheDocument()
      expect(within(review).getByText('A página mudou muito. Fica fora do pacote e dos agentes até você aceitar a versão nova.')).toBeInTheDocument()
      expect(within(review).queryByRole('button', { name: 'Pôr no pacote' })).not.toBeInTheDocument()
      expect(within(review).getByRole('link', { name: 'Revisar' })).toHaveAttribute('href', '/conhecimento/revisar?doc=22&projeto=3')
    })

    it('o selo diz de quem é o estado: bloco arquivado, página tirada da curadoria', async () => {
      const archived = block(6, { archived: true })
      const gone = block(7, { document_id: 24, doc_status: 'recusado' })
      const a = ask({ citations: [{ n: 1, block_id: 6 }], block_ids: [6, 7], answer: 'Use [1].' })
      open({ '/api/knowledge/asks?limit=5': [a], '/api/knowledge/asks/9': detail(a, [archived, gone]) })
      const items = within(await screen.findByRole('list', { name: 'Blocos encontrados' })).getAllByRole('listitem')
      expect(within(items[0]).getByText('Bloco arquivado')).toBeInTheDocument()
      expect(within(items[0]).queryByRole('button', { name: 'Pôr no pacote' })).not.toBeInTheDocument()
      expect(within(items[1]).getByText('Página tirada da curadoria')).toBeInTheDocument()
    })

    it('fora da base, o motivo da busca no Confluence', async () => {
      const out = block(5, { document_id: 23, doc_status: 'para_revisar', review_reason: 'fora_da_base' })
      const a = ask({ citations: [{ n: 1, block_id: 5 }], block_ids: [5], answer: 'Use [1].' })
      open({ '/api/knowledge/asks?limit=5': [a], '/api/knowledge/asks/9': detail(a, [out]) })
      expect(await screen.findByText('Veio de uma busca no Confluence, fora da sua base. Fica fora do pacote e dos agentes até você aprovar.')).toBeInTheDocument()
    })

    it('Pôr os 3 citados no pacote põe só os Verificados e avisa', async () => {
      const a = ask({ citations: [{ n: 1, block_id: 1 }, { n: 2, block_id: 2 }, { n: 3, block_id: 4 }], answer: 'Painel [1][2]. Mudou [3].' })
      open({ '/api/knowledge/asks?limit=5': [a], '/api/knowledge/asks/9': detail(a) })
      fireEvent.click(await screen.findByRole('button', { name: 'Pôr os 3 citados no pacote' }))
      expect(packIds()).toEqual([1, 2])
      expect(screen.getByText('2 blocos no pacote. 1 ficou de fora por estar Para revisar.')).toBeInTheDocument()
    })

    it('a resposta sem citação mostra só os blocos', async () => {
      const a = ask({ answer: '', citations: [] })
      open({ '/api/knowledge/asks?limit=5': [a], '/api/knowledge/asks/9': detail(a) })
      expect(await screen.findByText('A resposta veio sem citação e não é mostrada.')).toBeInTheDocument()
      expect(screen.queryByRole('region', { name: 'Resposta' })).not.toBeInTheDocument()
      expect(within(await screen.findByRole('list', { name: 'Blocos encontrados' })).getAllByRole('listitem')).toHaveLength(4)
    })

    it('sem resultado mostra o texto do agente, sem marcador', async () => {
      const a = ask({ answer: 'Os blocos achados não bastam para responder.', citations: [] })
      open({ '/api/knowledge/asks?limit=5': [a], '/api/knowledge/asks/9': detail(a) })
      const answer = await screen.findByRole('region', { name: 'Resposta' })
      expect(answer).toHaveTextContent('Os blocos achados não bastam para responder.')
      expect(screen.queryByText(/^feita com/)).not.toBeInTheDocument()
    })

    it('a pergunta com erro mostra a mensagem do daemon', async () => {
      const a = ask({ status: 'erro', answer: '', citations: [], error: 'o agente demorou mais de 120 s' })
      open({ '/api/knowledge/asks?limit=5': [a], '/api/knowledge/asks/9': detail(a) })
      expect(await screen.findByText('o agente demorou mais de 120 s')).toBeInTheDocument()
    })

    it('Copiar resposta copia o texto e anuncia', async () => {
      const writeText = vi.fn(async () => {})
      Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
      open()
      fireEvent.click(await screen.findByRole('button', { name: 'Copiar resposta' }))
      await waitFor(() => expect(writeText).toHaveBeenCalledWith(ask().answer))
      expect(await screen.findByText('Resposta copiada.')).toBeInTheDocument()
    })
  })

  it('Perguntas recentes: as 5 últimas, e um clique reabre a pergunta', async () => {
    const older = ask({ id: 7, question: 'Onde fica o runbook?', answer: 'No espaço OPS [1].', citations: [{ n: 1, block_id: 3 }], block_ids: [3] })
    const fn = mock(routes({ '/api/knowledge/asks?limit=5': [ask(), older], '/api/knowledge/asks/7': detail(older, [b3]) }))
    wrap()
    const recent = await screen.findByRole('list', { name: 'Perguntas recentes' })
    expect(within(recent).getAllByRole('button').map((b) => b.textContent)).toEqual(['Como fazer o deploy?', 'Onde fica o runbook?'])
    fireEvent.click(within(recent).getByRole('button', { name: 'Onde fica o runbook?' }))
    // Até a leitura chegar, a linha de carregamento, nunca o texto com "[1]" sem marcador.
    expect(screen.getByText('Abrindo a pergunta…')).toBeInTheDocument()
    expect(screen.queryByText(/No espaço OPS/)).not.toBeInTheDocument()
    const answer = await screen.findByRole('region', { name: 'Resposta' })
    expect(answer).toHaveTextContent('No espaço OPS')
    expect(within(answer).getByRole('button', { name: 'Citação 1' })).toBeInTheDocument()
    expect(fn.mock.calls.some(([u]) => u === '/api/knowledge/asks/7')).toBe(true)
  })
})
