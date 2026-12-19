import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Pulse, saudacao } from './Pulse'
import { storyKey } from '../queries'
import { ana, beto, card, dev, field, mockFetch, sprintBoardFixture, storyFixture, wrap } from '../testutil'
import type { SprintBoard } from '../types'

afterEach(() => vi.unstubAllGlobals())

const agora = () => new Date().toISOString()
const base = {
  'GET /api/me': beto, 'GET /api/members': [ana, beto], 'GET /api/settings': { name: 'Nobre Dev', key_prefix: 'PRD', stale_after_min: 10 },
  'GET /api/cards': [], 'GET /api/triages': [], 'GET /api/sprint': sprintBoardFixture, 'GET /api/cards/PRD-2/story': storyFixture,
}
const semSprint = { ...base, 'GET /api/sprint': () => ({ status: 204 }) }
const board = (o: Partial<SprintBoard>): SprintBoard => ({ ...sprintBoardFixture, ...o })

describe('Pulse', () => {
  it('saudação segue a hora', () => {
    expect([saudacao(8), saudacao(14), saudacao(21)]).toEqual(['Bom dia', 'Boa tarde', 'Boa noite'])
  })

  it('cabeçalho com time, sprint e saudação; indicadores do sprint', async () => {
    mockFetch(base)
    wrap(<Pulse />, '/pulse')
    expect(await screen.findByRole('heading', { level: 1, name: 'Pulse do time · Nobre Dev' })).toBeInTheDocument()
    expect(screen.getByText('Sprint 1 em andamento')).toBeInTheDocument()
    expect(await screen.findByText(/^(Bom dia|Boa tarde|Boa noite), Beto\. Meta do sprint: Login funcionando$/)).toBeInTheDocument()
    const kpis = screen.getByRole('region', { name: 'Indicadores do sprint' })
    const pontos = within(kpis).getByRole('group', { name: 'Pontos aceitos' })
    expect(pontos).toHaveTextContent('3 de 8 pts')
    expect(pontos).toHaveTextContent('38%')
    expect(pontos).toHaveTextContent('1 sem estimativa')
    expect(within(pontos).getByRole('progressbar')).toHaveAttribute('aria-valuenow', '3')
    expect(within(pontos).getByRole('progressbar')).toHaveAttribute('aria-valuemax', '8')
    const revisao = within(kpis).getByRole('group', { name: 'Em revisão' })
    expect(revisao).toHaveTextContent('5 pts')
    expect(revisao).toHaveTextContent('1 história esperando aceite')
    const dias = within(kpis).getByRole('group', { name: 'Dias do sprint' })
    expect(dias).toHaveTextContent('6 dias úteis restantes')
    expect(dias).toHaveTextContent('19 nov – 28 nov')
    const custo = within(kpis).getByRole('group', { name: 'Custo de IA no sprint' })
    expect(custo).toHaveTextContent('US$ 6,50 de US$ 300')
    expect(custo).toHaveTextContent('parcial')
    expect(within(custo).getByRole('progressbar', { name: 'Custo de IA contra o orçamento' })).toHaveAttribute('aria-valuenow', '6.5')
    expect(screen.getByRole('link', { name: 'Abrir sprint ativo' })).toHaveAttribute('href', '/sprint')
  })

  it('custo acima do orçamento avisa', async () => {
    const s = sprintBoardFixture.summary
    mockFetch({ ...base, 'GET /api/sprint': board({ summary: { ...s, cost: { cost_usd: 350, cost_restricted: false } } }) })
    wrap(<Pulse />, '/pulse')
    const custo = await screen.findByRole('group', { name: 'Custo de IA no sprint' })
    expect(custo).toHaveTextContent('acima do orçamento')
    expect(custo).toHaveTextContent('117%')
  })

  it('custo restrito não mostra valor nem barra', async () => {
    const s = sprintBoardFixture.summary
    mockFetch({ ...base, 'GET /api/sprint': board({ summary: { ...s, cost: { cost_usd: null, cost_restricted: true } } }) })
    wrap(<Pulse />, '/pulse')
    const custo = await screen.findByRole('group', { name: 'Custo de IA no sprint' })
    expect(custo).toHaveTextContent('custo visível só ao dono e ao admin')
    expect(custo).not.toHaveTextContent('US$')
    expect(within(custo).queryByRole('progressbar')).toBeNull()
  })

  it('fila mostra a pergunta aberta para produto com o campo de resposta', async () => {
    mockFetch(base)
    wrap(<Pulse />, '/pulse')
    const fila = await screen.findByRole('region', { name: 'Fila de decisão de produto' })
    expect(await within(fila).findByText('O link vale para qualquer navegador?')).toBeInTheDocument()
    expect(within(fila).getByText('1 pergunta')).toBeInTheDocument()
    expect(within(fila).getByRole('link', { name: 'Recuperar senha' })).toHaveAttribute('href', '/historia/PRD-2')
    expect(within(fila).getByRole('link', { name: 'Abrir história' })).toHaveAttribute('href', '/historia/PRD-2')
    expect(within(fila).getByRole('button', { name: 'Enviar resposta' })).toBeDisabled()
  })

  it('história em revisão sem pergunta entra na fila como pronta para aceite', async () => {
    const itens = sprintBoardFixture.items.map((i, n) => (n === 0 ? { ...i, key: 'PRD-9', title: 'Exportar fatura', state: 'revisao' as const, product_questions: 0 } : i))
    mockFetch({ ...base, 'GET /api/sprint': board({ items: itens }) })
    wrap(<Pulse />, '/pulse')
    const fila = await screen.findByRole('region', { name: 'Fila de decisão de produto' })
    expect(await within(fila).findByText('Pronta para aceite')).toBeInTheDocument()
    expect(within(fila).getByRole('link', { name: 'Exportar fatura' })).toHaveAttribute('href', '/historia/PRD-9')
    expect(within(fila).getByRole('link', { name: 'Revisar' })).toHaveAttribute('href', '/historia/PRD-9')
  })

  it('pergunta respondida ou endereçada ao dev fica fora da fila', async () => {
    const q = storyFixture.questions[0]
    mockFetch({ ...base, 'GET /api/cards/PRD-2/story': { ...storyFixture, questions: [
      { ...q, id: 2, text: 'Já respondida', answer: 'Sim', answered_by: 1, answered_at: '2026-11-22T09:00:00Z' },
      { ...q, id: 3, text: 'Para o dev', addressed_to: 'dev' },
    ] } })
    wrap(<Pulse />, '/pulse')
    const fila = await screen.findByRole('region', { name: 'Fila de decisão de produto' })
    expect(await within(fila).findByText('Nenhuma pergunta esperando produto.')).toBeInTheDocument()
    expect(within(fila).queryByText('Já respondida')).toBeNull()
    expect(within(fila).queryByText('Para o dev')).toBeNull()
  })

  it('responder envia a resposta e a pergunta sai da fila', async () => {
    let respondida = false
    const q = storyFixture.questions[0]
    const fetchMock = mockFetch({
      ...base,
      'GET /api/sprint': () => ({ body: respondida
        ? board({ items: sprintBoardFixture.items.map((i) => ({ ...i, product_questions: 0 })), attention: { ...sprintBoardFixture.attention, product_questions: 0 } })
        : sprintBoardFixture }),
      'GET /api/cards/PRD-2/story': () => ({ body: respondida
        ? { ...storyFixture, questions: [{ ...q, answer: 'Vale sim', answered_by: 2, answered_at: agora() }] }
        : storyFixture }),
      'POST /api/questions/1/answer': () => { respondida = true; return { body: { ...q, answer: 'Vale sim' } } },
    })
    wrap(<Pulse />, '/pulse')
    const campo = await screen.findByLabelText('Resposta para PRD-2')
    await userEvent.type(campo, 'Vale sim{Enter}')
    await waitFor(() => expect(screen.queryByText('O link vale para qualquer navegador?')).toBeNull())
    expect(await screen.findByText('Nenhuma pergunta esperando produto.')).toBeInTheDocument()
    const post = fetchMock.mock.calls.find(([url, init]) => url === '/api/questions/1/answer' && init?.method === 'POST')
    expect(JSON.parse(String(post?.[1]?.body))).toEqual({ answer: 'Vale sim' })
    // Sprint e história foram buscados de novo depois da resposta.
    expect(fetchMock.mock.calls.filter(([url, init]) => url === '/api/sprint' && !init?.method).length).toBeGreaterThan(1)
  })

  it('servidor recusa a resposta (sem permissão): mostra o erro e mantém a pergunta com o link', async () => {
    mockFetch({ ...base, 'POST /api/questions/1/answer': () => ({ status: 403, body: { error: 'sem permissão para responder' } }) })
    wrap(<Pulse />, '/pulse')
    await userEvent.type(await screen.findByLabelText('Resposta para PRD-2'), 'Vale sim')
    await userEvent.click(screen.getByRole('button', { name: 'Enviar resposta' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('sem permissão para responder')
    expect(screen.getByText('O link vale para qualquer navegador?')).toBeInTheDocument()
    expect(screen.getByLabelText('Resposta para PRD-2')).toHaveValue('Vale sim')
    expect(screen.getByRole('link', { name: 'Abrir história' })).toHaveAttribute('href', '/historia/PRD-2')
  })

  it('história que não carrega: mostra a contagem e o link, sem campo de resposta', async () => {
    mockFetch({ ...base, 'GET /api/cards/PRD-2/story': () => ({ status: 403, body: { error: 'sem acesso' } }) })
    wrap(<Pulse />, '/pulse')
    const fila = await screen.findByRole('region', { name: 'Fila de decisão de produto' })
    expect(await within(fila).findByText('1 pergunta esperando produto')).toBeInTheDocument()
    expect(within(fila).getByRole('link', { name: 'Abrir história' })).toHaveAttribute('href', '/historia/PRD-2')
    expect(within(fila).queryByRole('textbox')).toBeNull()
  })

  it('sem sprint ativo: estado vazio com atalho para o Backlog e as seções que não dependem do sprint', async () => {
    mockFetch({ ...base, 'GET /api/sprint': () => ({ status: 204, headers: { 'X-Sprint-Planejado': '2' } }),
      'GET /api/cards': [card({ id: 9, key: 'PRD-9', type: 'epico', title: field('Acesso') })] })
    wrap(<Pulse />, '/pulse')
    expect(await screen.findByText('Nenhum sprint ativo')).toBeInTheDocument()
    expect(screen.getByText(/Sprint 2 está pronto para começar/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Ir para o Backlog' })).toHaveAttribute('href', '/backlog')
    expect(await screen.findByRole('heading', { level: 1, name: 'Pulse do time · Nobre Dev' })).toBeInTheDocument()
    expect(screen.queryByRole('region', { name: 'Indicadores do sprint' })).toBeNull()
    expect(screen.queryByRole('region', { name: 'Fila de decisão de produto' })).toBeNull()
    expect(screen.queryByRole('region', { name: 'Atenção' })).toBeNull()
    expect(screen.queryByRole('link', { name: 'Abrir sprint ativo' })).toBeNull()
    expect(screen.getByRole('region', { name: 'Agentes ao vivo' })).toHaveTextContent('Nenhuma sessão de agente ao vivo agora.')
    expect(await within(screen.getByRole('region', { name: 'Épicos' })).findByRole('link', { name: 'Acesso' })).toBeInTheDocument()
  })

  it('épicos mostram o progresso pelos filhos concluídos', async () => {
    mockFetch({ ...semSprint, 'GET /api/cards': [
      card({ id: 9, key: 'PRD-9', type: 'epico', title: field('Acesso'), is_item: true }),
      card({ id: 10, key: 'PRD-10', parent_id: 9, parent_key: 'PRD-9', column: 'concluido' }),
      card({ id: 11, key: 'PRD-11', parent_id: 9, parent_key: 'PRD-9', column: 'em_andamento' }),
      card({ id: 12, key: 'PRD-12', parent_id: 9, parent_key: 'PRD-9', column: 'backlog' }),
      card({ id: 20, key: 'PRD-20', type: 'epico', title: field('Relatórios') }),
      card({ id: 21, key: 'PRD-21', type: 'epico', title: field('Épico fechado'), column: 'concluido' }),
      card({ id: 22, key: 'PRD-22', type: 'epico', title: field('Épico cancelado'), canceled_at: '2026-11-20T10:00:00Z' }),
    ] })
    wrap(<Pulse />, '/pulse')
    const epicos = screen.getByRole('region', { name: 'Épicos' })
    expect(await within(epicos).findByRole('link', { name: 'Acesso' })).toHaveAttribute('href', '/historia/PRD-9')
    expect(epicos).toHaveTextContent('1 de 3 concluídos')
    const barra = within(epicos).getByRole('progressbar', { name: 'Progresso de PRD-9' })
    expect(barra).toHaveAttribute('aria-valuenow', '1')
    expect(barra).toHaveAttribute('aria-valuemax', '3')
    expect(within(epicos).getByRole('link', { name: 'Relatórios' })).toHaveAttribute('href', '/card/PRD-20')
    expect(epicos).toHaveTextContent('sem filhos')
    expect(within(epicos).queryByText('Épico fechado')).toBeNull()
    expect(within(epicos).queryByText('Épico cancelado')).toBeNull()
  })

  it('agentes ao vivo: só card com sessão viva, sincronizado e com notícia recente', async () => {
    const sessao = { agent: 'claude', model: 'm', started_at: agora(), ended_at: null, duration_s: 60, input: null, output: null, cache_read: null, cache_write: null, cost_usd: null, cost_restricted: false }
    const vivo = { ...dev, last_seen: agora(), sessions: [sessao], where_stopped: 'Ajustando a rota de reset' }
    mockFetch({ ...semSprint, 'GET /api/cards': [
      card({ id: 3, key: 'PRD-3', local_key: 'NAC-61', story_key: 'PRD-2', title: field('Fluxo de reset'), column: 'em_andamento',
        owner_member_id: 2, synced: true, live: true, dev: vivo }),
      card({ id: 4, key: 'PRD-4', title: field('Sessão velha'), column: 'em_andamento', synced: true, live: true,
        dev: { ...vivo, last_seen: '2026-11-01T10:00:00Z' } }),
      card({ id: 5, key: 'PRD-5', title: field('Sem sessão'), column: 'em_andamento', synced: true, live: false, dev: vivo }),
    ] })
    wrap(<Pulse />, '/pulse')
    const vivos = screen.getByRole('region', { name: 'Agentes ao vivo' })
    expect(await within(vivos).findByRole('link', { name: 'Fluxo de reset' })).toHaveAttribute('href', '/card/PRD-3')
    expect(vivos).toHaveTextContent('Claude Code')
    expect(vivos).toHaveTextContent('Beto')
    expect(vivos).toHaveTextContent('Ajustando a rota de reset')
    expect(within(vivos).getByRole('link', { name: 'história PRD-2' })).toHaveAttribute('href', '/historia/PRD-2')
    expect(within(vivos).getByRole('link', { name: /Ver board/ })).toHaveAttribute('href', '/agentes')
    expect(within(vivos).queryByText('Sessão velha')).toBeNull()
    expect(within(vivos).queryByText('Sem sessão')).toBeNull()
  })

  it('atenção: cards sem notícia e triagens não vistas, com links', async () => {
    const itens = sprintBoardFixture.items.map((i) => (i.key === 'PRD-1'
      ? { ...i, state: 'em_andamento' as const, signal: { kind: 'sem_noticia' as const, dot: 'amarela' as const, since: '2026-11-22T07:00:00Z' } } : i))
    const triagem = { id: 7, card_id: 30, card_key: 'PRD-30', card_title: 'Investigar lentidão', project_id: null, project_name: '', assignee_id: 2, assignee_name: 'Beto',
      status: 'done', summary: 'ok', error: '', requested_by: 1, requested_by_name: 'Ana', requested_at: agora(), started_at: null, completed_at: agora(), seen_by_product_at: null }
    mockFetch({ ...base, 'GET /api/sprint': board({ items: itens }),
      'GET /api/triages': [triagem, { ...triagem, id: 8, card_key: 'PRD-31', card_title: 'Já vista', seen_by_product_at: agora() }] })
    wrap(<Pulse />, '/pulse')
    const at = await screen.findByRole('region', { name: 'Atenção' })
    expect(at).toHaveTextContent('1 card sem notícia há 3 h')
    expect(within(at).getByRole('link', { name: 'PRD-1 Login social' })).toHaveAttribute('href', '/historia/PRD-1')
    expect(await within(at).findByRole('link', { name: 'PRD-30 Investigar lentidão' })).toHaveAttribute('href', '/card/PRD-30')
    expect(within(at).getByRole('link', { name: 'Abrir no Assistente' })).toHaveAttribute('href', '/chat')
    expect(within(at).queryByText(/Já vista/)).toBeNull()
  })

  it('erro ao carregar o sprint aparece e as outras seções continuam', async () => {
    mockFetch({ ...base, 'GET /api/sprint': () => ({ status: 500, body: { error: 'erro interno' } }) })
    wrap(<Pulse />, '/pulse')
    expect(await screen.findByRole('alert')).toHaveTextContent('erro interno')
    expect(screen.getByRole('region', { name: 'Épicos' })).toBeInTheDocument()
  })

  it('recarga da história que falha, com a pergunta já na tela: a pergunta aparece uma vez só', async () => {
    let falha = false
    mockFetch({ ...base, 'GET /api/cards/PRD-2/story': () => (falha ? { status: 500, body: { error: 'erro interno' } } : { body: storyFixture }) })
    const { qc } = wrap(<Pulse />, '/pulse')
    const fila = await screen.findByRole('region', { name: 'Fila de decisão de produto' })
    await within(fila).findByText('O link vale para qualquer navegador?')
    falha = true
    await qc.refetchQueries({ queryKey: storyKey('PRD-2') })
    await waitFor(() => expect(qc.getQueryState(storyKey('PRD-2'))?.status).toBe('error'))
    expect(within(fila).getByText('1 pergunta')).toBeInTheDocument()
    expect(within(fila).getAllByRole('listitem')).toHaveLength(1)
    expect(within(fila).getByLabelText('Resposta para PRD-2')).toBeInTheDocument()
    expect(within(fila).queryByText(/Não foi possível carregar as perguntas aqui/)).toBeNull()
  })
})
