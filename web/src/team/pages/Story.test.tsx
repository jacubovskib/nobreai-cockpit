import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Route, Routes } from 'react-router-dom'
import { Story } from './Story'
import { CAN_MEMBRO, ana, beto, card, field, mockFetch, sprintBoardFixture, storyFixture, wrap, type Handler } from '../testutil'
import type { Card, Criterion, StoryView } from '../types'

afterEach(() => vi.unstubAllGlobals())

const settings = { name: 'Nobre Dev', key_prefix: 'PRD', timezone: 'America/Sao_Paulo', po_member_id: 1 }
const ativo = sprintBoardFixture.sprint
const planejado = { ...ativo, id: 2, number: 2, name: 'Sprint 2', state: 'planejado' as const, started_at: null, start_date: '', end_date: '' }
const epico = card({ id: 9, key: 'PRD-9', type: 'epico', title: field('Acesso'), epic_color: 'azul' }) as Card

// História base: item no sprint ativo, com épico, responsável e objetivo no formato "Como X".
function story(o: Partial<StoryView> = {}, item: Partial<Card> = {}): StoryView {
  return {
    ...storyFixture,
    item: { ...storyFixture.item, parent_id: 9, parent_key: 'PRD-9', assignee_id: 2, priority: 'alta',
      goal: field('Como usuário sem acesso, quero recuperar a senha, para voltar a entrar'), ...item },
    ...o,
  }
}

const URL_STORY = 'GET /api/cards/PRD-2/story'

function routes(s: StoryView | Handler = story(), extra: Record<string, unknown> = {}) {
  return {
    'GET /api/me': ana,
    'GET /api/members': [ana, beto],
    'GET /api/settings': settings,
    'GET /api/projects': [{ id: 1, name: 'Portal', repo_url: '', created_at: '2026-11-01T00:00:00Z' }],
    'GET /api/cards': [epico],
    'GET /api/sprints': [ativo, planejado],
    [URL_STORY]: s,
    ...extra,
  }
}

const render = () => wrap(<Routes><Route path="/historia/:key" element={<Story />} /></Routes>, '/historia/PRD-2')
const body = (fn: ReturnType<typeof mockFetch>, key: string) => {
  const call = fn.mock.calls.find(([url, init]) => `${init?.method ?? 'GET'} ${url}` === key)
  return call ? JSON.parse(String(call[1]?.body ?? 'null')) : undefined
}
const chamou = (fn: ReturnType<typeof mockFetch>, key: string) => fn.mock.calls.some(([url, init]) => `${init?.method ?? 'GET'} ${url}` === key)

describe('História', () => {
  it('mostra trilha, chips e metadados', async () => {
    mockFetch(routes())
    render()
    expect(await screen.findByRole('heading', { level: 1, name: 'Recuperar senha' })).toBeInTheDocument()
    const trilha = screen.getByRole('navigation', { name: 'Trilha' })
    expect(within(trilha).getByRole('link', { name: 'Sprint 1' })).toHaveAttribute('href', '/sprint')
    expect(trilha).toHaveTextContent('Sprint 1 / PRD-2')

    const chips = screen.getByRole('list', { name: 'Classificação' })
    expect(chips).toHaveTextContent('PRD-2')
    expect(chips).toHaveTextContent('História')
    expect(chips).toHaveTextContent('Revisão')
    expect(await within(chips).findByText('Acesso')).toBeInTheDocument()

    const meta = screen.getByRole('group', { name: 'Metadados' })
    expect(meta).toHaveTextContent('Sprint 1')
    expect(meta).toHaveTextContent('Pontos 5')
    expect(meta).toHaveTextContent('Prioridade alta')
    expect(await within(meta).findByText('PO Ana')).toBeInTheDocument()
    expect(meta).toHaveTextContent('Responsável Beto')
    expect(meta).toHaveTextContent('Épico Acesso')
    expect(meta).toHaveTextContent('Projeto Portal')
    expect(meta).toHaveTextContent('Criada por Ana no Claude, via MCP, em 19 nov')
    // O PO é só texto.
    expect(within(meta).queryByRole('button', { name: /PO/ })).not.toBeInTheDocument()

    const historia = screen.getByRole('region', { name: 'História' })
    expect(within(historia).getByText('usuário sem acesso').tagName).toBe('STRONG')
    expect(historia).toHaveTextContent('Como usuário sem acesso, quero recuperar a senha, para voltar a entrar')
  })

  it('trilha leva ao backlog fora do sprint ativo', async () => {
    mockFetch(routes(story({ sprint: planejado })))
    render()
    const trilha = await screen.findByRole('navigation', { name: 'Trilha' })
    expect(within(trilha).getByRole('link', { name: 'Sprint 2' })).toHaveAttribute('href', '/backlog')
  })

  it('item no backlog mostra Backlog na trilha', async () => {
    mockFetch(routes(story({ sprint: null })))
    render()
    const trilha = await screen.findByRole('navigation', { name: 'Trilha' })
    expect(within(trilha).getByRole('link', { name: 'Backlog' })).toHaveAttribute('href', '/backlog')
    expect(trilha).toHaveTextContent('Backlog / PRD-2')
  })

  it('edita pontos e prioridade no lugar', async () => {
    const fn = mockFetch(routes(story(), { 'PATCH /api/cards/PRD-2': {} }))
    render()
    await userEvent.click(await screen.findByRole('button', { name: 'Pontos 5' }))
    const pts = screen.getByRole('spinbutton', { name: 'Pontos' })
    await userEvent.clear(pts)
    await userEvent.type(pts, '8{Enter}')
    await waitFor(() => expect(body(fn, 'PATCH /api/cards/PRD-2')).toEqual({ points: 8 }))

    fn.mockClear()
    await userEvent.click(screen.getByRole('button', { name: 'Prioridade alta' }))
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Prioridade' }), 'baixa')
    expect(chamou(fn, 'PATCH /api/cards/PRD-2')).toBe(false)
    await userEvent.click(screen.getByRole('button', { name: 'Salvar' }))
    await waitFor(() => expect(body(fn, 'PATCH /api/cards/PRD-2')).toEqual({ priority: 'baixa' }))
  })

  it('seletores salvam com Enter e Esc fecha sem salvar', async () => {
    const fn = mockFetch(routes(story(), { 'PATCH /api/cards/PRD-2': {} }))
    render()
    await userEvent.click(await screen.findByRole('button', { name: 'Responsável Beto' }))
    const sel = screen.getByRole('combobox', { name: 'Responsável' })
    await userEvent.selectOptions(sel, '')
    await userEvent.keyboard('{Escape}')
    expect(screen.queryByRole('combobox', { name: 'Responsável' })).not.toBeInTheDocument()
    expect(chamou(fn, 'PATCH /api/cards/PRD-2')).toBe(false)

    await userEvent.click(screen.getByRole('button', { name: 'Responsável Beto' }))
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Responsável' }), '1')
    await userEvent.keyboard('{Enter}')
    await waitFor(() => expect(body(fn, 'PATCH /api/cards/PRD-2')).toEqual({ assignee_id: 1 }))
  })

  it('seletor de sprint tira do ativo e põe no planejado', async () => {
    const fn = mockFetch(routes(story(), {
      'DELETE /api/sprints/1/items/PRD-2': () => ({ status: 204 }),
      'PUT /api/sprints/2/items/PRD-2': () => ({ status: 204 }),
    }))
    render()
    await userEvent.click(await screen.findByRole('button', { name: 'Sprint 1' }))
    const sel = screen.getByRole('combobox', { name: 'Sprint' })
    expect(within(sel).getAllByRole('option').map((o) => o.textContent)).toEqual(['Sprint 1', 'Sprint 2', 'backlog'])
    // Escolher (ou passar pelas opções com as setas) não move: só o Mover.
    await userEvent.selectOptions(sel, '2')
    sel.focus()
    await userEvent.keyboard('{ArrowDown}{ArrowUp}')
    expect(screen.getByRole('combobox', { name: 'Sprint' })).toBeInTheDocument()
    expect(fn.mock.calls.some(([url]) => String(url).includes('/items/'))).toBe(false)
    await userEvent.selectOptions(sel, '2')
    await userEvent.click(screen.getByRole('button', { name: 'Mover' }))
    await waitFor(() => expect(chamou(fn, 'PUT /api/sprints/2/items/PRD-2')).toBe(true))
    const ordem = fn.mock.calls.map(([url, init]) => `${init?.method ?? 'GET'} ${url}`).filter((k) => k.includes('/items/'))
    expect(ordem).toEqual(['DELETE /api/sprints/1/items/PRD-2', 'PUT /api/sprints/2/items/PRD-2'])
  })

  it('sem editar_backlog nem estimar, os metadados são só texto', async () => {
    mockFetch(routes(story(), { 'GET /api/me': { ...beto, can: [] } }))
    render()
    const meta = await screen.findByRole('group', { name: 'Metadados' })
    expect(await within(meta).findByText('Pontos 5')).toBeInTheDocument()
    expect(within(meta).queryAllByRole('button')).toHaveLength(0)
    expect(screen.queryByRole('button', { name: 'Editar objetivo' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Editar critérios' })).not.toBeInTheDocument()
    expect(screen.getByRole('checkbox', { name: 'Link expira em 1 hora' })).toBeDisabled()
  })

  it('sem editar_criterios não há Editar critérios, mas marcar continua', async () => {
    mockFetch(routes(story(), { 'GET /api/me': { ...ana, can: ana.can.filter((a) => a !== 'editar_criterios') } }))
    render()
    const crit = await screen.findByRole('region', { name: 'Critérios de aceite' })
    expect(within(crit).getByRole('checkbox', { name: 'Link expira em 1 hora' })).toBeEnabled()
    expect(screen.queryByRole('button', { name: 'Editar critérios' })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Editar objetivo' })).toBeInTheDocument()
  })

  it('edita o objetivo', async () => {
    const fn = mockFetch(routes(story(), { 'PATCH /api/cards/PRD-2': {} }))
    render()
    await userEvent.click(await screen.findByRole('button', { name: 'Editar objetivo' }))
    const txt = screen.getByRole('textbox', { name: 'Objetivo' })
    await userEvent.clear(txt)
    await userEvent.type(txt, 'Como PO, quero isto, para aquilo')
    await userEvent.click(screen.getByRole('button', { name: 'Salvar objetivo' }))
    await waitFor(() => expect(body(fn, 'PATCH /api/cards/PRD-2')).toEqual({ goal: 'Como PO, quero isto, para aquilo' }))
  })

  it('marca critério e mostra aceito por', async () => {
    let atual = story()
    const fn = mockFetch(routes(() => ({ body: atual }), {
      'POST /api/criteria/2/check': () => {
        const criteria: Criterion[] = atual.criteria.map((c) => (c.id === 2 ? { ...c, checked_at: '2026-11-23T10:00:00Z', checked_by: 1, checked_origin: 'web' } : c))
        atual = { ...atual, criteria }
        return { body: criteria[1] }
      },
    }))
    render()
    const crit = await screen.findByRole('region', { name: 'Critérios de aceite' })
    expect(within(crit).getByText('1 de 2')).toBeInTheDocument()
    expect(await within(crit).findByText('aceito por Beto')).toBeInTheDocument()
    expect(within(crit).getByText('falta aceite de produto')).toBeInTheDocument()

    await userEvent.click(within(crit).getByRole('checkbox', { name: 'Link expira em 1 hora' }))
    await waitFor(() => expect(body(fn, 'POST /api/criteria/2/check')).toEqual({ checked: true }))
    expect(await within(crit).findByText('aceito por Ana')).toBeInTheDocument()
    expect(within(crit).getByText('2 de 2')).toBeInTheDocument()
    expect(within(crit).queryByText('falta aceite de produto')).not.toBeInTheDocument()
  })

  it('critério sem marca mostra a nota do agente quando há', async () => {
    const criteria = storyFixture.criteria.map((c) => (c.id === 2 ? { ...c, note: 'em andamento no NAC-61' } : c))
    mockFetch(routes(story({ criteria })))
    render()
    const crit = await screen.findByRole('region', { name: 'Critérios de aceite' })
    expect(within(crit).getByText('em andamento no NAC-61')).toBeInTheDocument()
    expect(within(crit).queryByText('falta aceite de produto')).not.toBeInTheDocument()
    expect(await within(crit).findByText('aceito por Beto')).toBeInTheDocument()
  })

  it('edita, reordena, acrescenta e remove critérios com o PUT', async () => {
    const fn = mockFetch(routes(story(), { 'PUT /api/cards/PRD-2/criteria': { criteria: [] } }))
    render()
    await userEvent.click(await screen.findByRole('button', { name: 'Editar critérios' }))
    const t2 = screen.getByRole('textbox', { name: 'Critério 2' })
    await userEvent.clear(t2)
    await userEvent.type(t2, 'Link expira em 30 minutos')
    await userEvent.click(screen.getByRole('button', { name: 'Subir critério 2' }))
    await userEvent.click(screen.getByRole('button', { name: 'Acrescentar critério' }))
    await userEvent.type(screen.getByRole('textbox', { name: 'Critério 3' }), 'Avisa por e-mail')
    await userEvent.click(screen.getByRole('button', { name: 'Remover critério 2' }))
    await userEvent.click(screen.getByRole('button', { name: 'Salvar critérios' }))
    await waitFor(() => expect(body(fn, 'PUT /api/cards/PRD-2/criteria')).toEqual([
      { id: 2, text: 'Link expira em 30 minutos' },
      { text: 'Avisa por e-mail' },
    ]))
  })

  it('aceitar em revisão pede confirmação simples', async () => {
    const fn = mockFetch(routes(story(), { 'POST /api/cards/PRD-2/accept': {} }))
    render()
    await userEvent.click(await screen.findByRole('button', { name: 'Aceitar' }))
    const dlg = screen.getByRole('dialog', { name: 'Aceitar PRD-2 e mover para Concluído?' })
    expect(dlg).not.toHaveTextContent('nenhum card de implementação chegou a Revisão')
    expect(dlg).toContainElement(document.activeElement as HTMLElement)
    expect(chamou(fn, 'POST /api/cards/PRD-2/accept')).toBe(false)
    await userEvent.click(within(dlg).getByRole('button', { name: 'Aceitar' }))
    await waitFor(() => expect(chamou(fn, 'POST /api/cards/PRD-2/accept')).toBe(true))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  it('aceitar fora de revisão avisa', async () => {
    mockFetch(routes(story({ state: 'em_andamento' })))
    render()
    await userEvent.click(await screen.findByRole('button', { name: 'Aceitar' }))
    const dlg = screen.getByRole('dialog', { name: 'nenhum card de implementação chegou a Revisão; aceitar mesmo assim?' })
    expect(dlg).not.toHaveTextContent('e mover para Concluído?')
    await userEvent.click(within(dlg).getByRole('button', { name: 'Voltar' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('mostra o 409 de critérios', async () => {
    mockFetch(routes(story(), {
      'POST /api/cards/PRD-2/accept': () => ({ status: 409, body: { error: 'marque o critério que falta antes de aceitar' } }),
    }))
    render()
    await userEvent.click(await screen.findByRole('button', { name: 'Aceitar' }))
    const dlg = screen.getByRole('dialog')
    await userEvent.click(within(dlg).getByRole('button', { name: 'Aceitar' }))
    expect(await within(dlg).findByRole('alert')).toHaveTextContent('marque o critério que falta antes de aceitar')
  })

  it('devolver exige motivo', async () => {
    const fn = mockFetch(routes(story(), { 'POST /api/cards/PRD-2/return': {} }))
    render()
    await userEvent.click(await screen.findByRole('button', { name: 'Devolver' }))
    const dlg = screen.getByRole('dialog', { name: 'Devolver PRD-2 ao dev' })
    const motivo = within(dlg).getByRole('textbox', { name: 'Motivo' })
    expect(motivo).toHaveFocus()
    await userEvent.click(within(dlg).getByRole('button', { name: 'Devolver' }))
    expect(within(dlg).getByRole('alert')).toHaveTextContent('explique por que está devolvendo')
    expect(chamou(fn, 'POST /api/cards/PRD-2/return')).toBe(false)
    await userEvent.type(motivo, 'O link não expira')
    await userEvent.click(within(dlg).getByRole('button', { name: 'Devolver' }))
    await waitFor(() => expect(body(fn, 'POST /api/cards/PRD-2/return')).toEqual({ reason: 'O link não expira' }))
  })

  it('devolver só aparece com card de implementação em revisão', async () => {
    const impl = storyFixture.impl.map((c) => ({ ...c, status: 'concluido' as const }))
    mockFetch(routes(story({ impl })))
    render()
    expect(await screen.findByRole('button', { name: 'Aceitar' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Devolver' })).not.toBeInTheDocument()
  })

  it('esconde Aceitar sem aceitar em can', async () => {
    mockFetch(routes(story(), { 'GET /api/me': { ...beto, can: CAN_MEMBRO.filter((a) => a !== 'aceitar') } }))
    render()
    expect(await screen.findByRole('button', { name: 'Devolver' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Aceitar' })).not.toBeInTheDocument()
  })

  it('reabrir só em concluído', async () => {
    const fn = mockFetch(routes(story({ state: 'concluido' }, { accepted_at: '2026-11-23T10:00:00Z', accepted_by: 1 }), {
      'POST /api/cards/PRD-2/reopen': {},
    }))
    render()
    await userEvent.click(await screen.findByRole('button', { name: 'Reabrir' }))
    expect(screen.queryByRole('button', { name: 'Aceitar' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Devolver' })).not.toBeInTheDocument()
    await waitFor(() => expect(chamou(fn, 'POST /api/cards/PRD-2/reopen')).toBe(true))
  })

  it('reabrir não aparece fora do sprint ativo', async () => {
    const aceito = { accepted_at: '2026-11-23T10:00:00Z', accepted_by: 1 }
    for (const sprint of [planejado, null]) {
      mockFetch(routes(story({ state: 'concluido', sprint }, aceito)))
      const { qc, unmount } = render()
      expect(await screen.findByRole('button', { name: 'Cancelar item' })).toBeInTheDocument()
      await waitFor(() => expect(qc.getQueryData(['me'])).toBeDefined())
      expect(screen.queryByRole('button', { name: 'Reabrir' })).not.toBeInTheDocument()
      unmount()
    }
  })

  it('cancelar pede confirmação e usa a rota existente', async () => {
    const fn = mockFetch(routes(story(), { 'POST /api/cards/PRD-2/cancel': {} }))
    render()
    await userEvent.click(await screen.findByRole('button', { name: 'Cancelar item' }))
    const dlg = screen.getByRole('dialog', { name: 'Cancelar PRD-2?' })
    await userEvent.click(within(dlg).getByRole('button', { name: 'Cancelar item' }))
    await waitFor(() => expect(chamou(fn, 'POST /api/cards/PRD-2/cancel')).toBe(true))
  })

  it('item cancelado não tem ações nem edição', async () => {
    mockFetch(routes(story({}, { canceled_at: '2026-11-23T10:00:00Z' })))
    const { qc } = render()
    expect(await screen.findByText('cancelado')).toBeInTheDocument()
    await waitFor(() => expect(qc.getQueryData(['me'])).toBeDefined())
    for (const n of ['Aceitar', 'Devolver', 'Reabrir', 'Cancelar item', 'Editar objetivo', 'Editar critérios']) {
      expect(screen.queryByRole('button', { name: n })).not.toBeInTheDocument()
    }
    expect(within(screen.getByRole('group', { name: 'Metadados' })).queryAllByRole('button')).toHaveLength(0)
    expect(screen.getByRole('checkbox', { name: 'Link expira em 1 hora' })).toBeDisabled()
  })

  it('aceitar recarrega história, sprint e backlog', async () => {
    mockFetch(routes(story(), { 'POST /api/cards/PRD-2/accept': {} }))
    const { qc } = render()
    const inval = vi.spyOn(qc, 'invalidateQueries')
    await userEvent.click(await screen.findByRole('button', { name: 'Aceitar' }))
    await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Aceitar' }))
    await waitFor(() => expect(inval).toHaveBeenCalledWith({ queryKey: ['story', 'PRD-2'] }))
    expect(inval).toHaveBeenCalledWith({ queryKey: ['sprint'] })
    expect(inval).toHaveBeenCalledWith({ queryKey: ['backlog'] })
  })

  it('item trazido de um dispositivo mostra o dono na origem', async () => {
    mockFetch(routes(story({}, { created_origin: 'sync', owner_member_id: 2, backlog_by: 1, local_key: 'NAC-61' })))
    render()
    const meta = await screen.findByRole('group', { name: 'Metadados' })
    expect(meta).toHaveTextContent('Aberto pelo agente de Beto, aprovado por Ana, em 19 nov')
  })

  it('mostra perguntas, atividade e a coluna lateral', async () => {
    const s = story({
      activity: [
        ...storyFixture.activity,
        // Devolver dois cards de uma vez: uma linha só.
        { at: '2026-11-22T09:00:00Z', kind: 'change', card_key: 'PRD-3', local_key: 'NAC-61', member_id: 1, agent: '', field: 'column', old: 'revisao', new: 'pausado', origin: 'web', text: '' },
        { at: '2026-11-22T09:00:00Z', kind: 'change', card_key: 'PRD-4', local_key: 'NAC-62', member_id: 1, agent: '', field: 'column', old: 'revisao', new: 'pausado', origin: 'web', text: '' },
      ],
    })
    mockFetch(routes(s))
    render()
    expect(await screen.findByRole('region', { name: 'Perguntas entre produto e dev' })).toBeInTheDocument()
    const atividade = screen.getByRole('region', { name: 'Atividade' })
    const linhas = within(atividade).getAllByRole('listitem').map((li) => li.textContent ?? '')
    expect(linhas).toHaveLength(4)
    expect(linhas[0]).toContain('Ana criou a história no Claude, pelo conector do Cockpit')
    expect(linhas[1]).toContain('o Cockpit local de Beto criou NAC-61')
    expect(linhas[2]).toContain('Claude Code perguntou para produto sobre O link vale para qualquer navegador?')
    expect(linhas[3]).toContain('Ana devolveu')
    const lateral = screen.getByRole('complementary', { name: 'Lateral da história' })
    expect(within(lateral).getByRole('region', { name: 'Cards de implementação' })).toHaveTextContent('Plano · 2 de 4 tarefas')
    expect(within(lateral).getByRole('region', { name: 'Esforço até agora' })).toHaveTextContent('agente trabalhando 30min · parado esperando o dev 30min')
  })

  it('épico no cabeçalho: a cor fica só no ponto, o nome usa a cor de texto do tema', async () => {
    mockFetch(routes())
    render()
    const chips = await screen.findByRole('list', { name: 'Classificação' })
    const nome = await within(chips).findByText('Acesso')
    await waitFor(() => expect(nome.querySelector<HTMLElement>('.team-epic-dot')?.style.getPropertyValue('--team-epic')).toBe('#4a7fd4'))
    expect(nome.getAttribute('style')).toBeNull()
    expect(nome.querySelector('.team-epic-dot')).toHaveAttribute('aria-hidden', 'true')
  })
})
