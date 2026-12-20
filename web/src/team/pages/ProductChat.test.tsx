import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { ProductChat } from './ProductChat'
import { ana, beto, gate, mockFetch, wrap } from '../testutil'
import type { CardTriage } from '../types'

afterEach(() => vi.unstubAllGlobals())

const SAUDACAO = 'Oi! Me conte o que você quer pedir para engenharia. Eu ajudo a refinar e monto o card pronto para enviar ao engenheiro.'
const projetos = [{ id: 3, name: 'Portal' }, { id: 4, name: 'App' }]
const triagem = (o: Partial<CardTriage> = {}): CardTriage => ({
  id: 7, card_id: 1, card_key: 'PRD-7', card_title: 'Exportar CSV', project_id: 3, project_name: 'Portal', assignee_id: 2, assignee_name: 'Beto',
  status: 'done', summary: 'Mexe em 3 arquivos do relatório.', error: '', requested_by: 1, requested_by_name: 'Ana',
  requested_at: '2026-11-22T08:00:00Z', started_at: '2026-11-22T08:00:05Z', completed_at: '2026-11-22T08:01:00Z', seen_by_product_at: null, ...o,
})
const rascunho = { title: 'Exportar relatórios em CSV', goal: 'Baixar os dados do mês', done_when: '', type: 'tarefa', criteria: ['Botão na tela de relatórios', 'Arquivo abre no Excel'] }
function routes(extra: Record<string, unknown> = {}, triages: CardTriage[] = []) {
  return { 'GET /api/projects': projetos, 'GET /api/members': [ana, beto], 'GET /api/triages': triages, ...extra }
}
const bodyOf = (f: ReturnType<typeof mockFetch>, call: string) => {
  const c = f.mock.calls.find((x) => `${x[1]?.method ?? 'GET'} ${x[0]}` === call)
  return c ? JSON.parse(c[1]!.body as string) : undefined
}
const campo = () => screen.getByLabelText('Mensagem para o assistente')
const abaRetorno = () => screen.getByRole('tab', { name: /Retorno dos agentes/ })
const abaRascunho = () => screen.getByRole('tab', { name: 'Rascunho' })

describe('ProductChat', () => {
  it('abre com a saudação e o envio desligado até digitar', async () => {
    mockFetch(routes())
    wrap(<ProductChat />)
    expect(screen.getByRole('heading', { name: 'Assistente de Produto' })).toBeInTheDocument()
    expect(screen.getByText(SAUDACAO)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Enviar' })).toBeDisabled()
    await userEvent.type(campo(), 'Exportar CSV')
    expect(screen.getByRole('button', { name: 'Enviar' })).toBeEnabled()
  })

  it('envia a conversa inteira e mostra a resposta e o CLI usado', async () => {
    const f = mockFetch(routes({ 'POST /api/chat': { reply: 'Para quem é o relatório?', agent: 'claude' } }))
    wrap(<ProductChat />)
    await userEvent.type(campo(), '  Exportar CSV  {Enter}')
    expect(await screen.findByText('Para quem é o relatório?')).toBeInTheDocument()
    expect(screen.getByText('Exportar CSV')).toBeInTheDocument()
    expect(bodyOf(f, 'POST /api/chat')).toEqual({
      messages: [{ role: 'assistant', content: SAUDACAO }, { role: 'user', content: 'Exportar CSV' }],
    })
    expect(campo()).toHaveValue('')
    expect(screen.getByText(/CLI ativo:/)).toHaveTextContent('CLI ativo: claude')
  })

  it('mostra que o assistente está pensando enquanto a resposta não chega', async () => {
    const g = gate()
    mockFetch(routes({ 'POST /api/chat': async () => { await g.wait; return { body: { reply: 'Pronto.' } } } }))
    wrap(<ProductChat />)
    await userEvent.type(campo(), 'Exportar CSV')
    await userEvent.click(screen.getByRole('button', { name: 'Enviar' }))
    expect(await screen.findByText('Assistente pensando…')).toBeInTheDocument()
    expect(campo()).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Enviando…' })).toBeDisabled()
    g.release()
    expect(await screen.findByText('Pronto.')).toBeInTheDocument()
    expect(screen.queryByText('Assistente pensando…')).not.toBeInTheDocument()
  })

  it('mostra o erro do servidor e mantém a mensagem enviada', async () => {
    mockFetch(routes({ 'POST /api/chat': () => ({ status: 502, body: { error: 'nenhum CLI de IA disponível' } }) }))
    wrap(<ProductChat />)
    await userEvent.type(campo(), 'Exportar CSV{Enter}')
    expect(await screen.findByRole('alert')).toHaveTextContent('nenhum CLI de IA disponível')
    expect(screen.getByText('Exportar CSV')).toBeInTheDocument()
    expect(campo()).toHaveValue('')
    expect(campo()).toBeEnabled()
  })

  it('preenche o card com o rascunho que o assistente devolve', async () => {
    mockFetch(routes({ 'POST /api/chat': { reply: 'Montei o card.', draft: rascunho } }))
    wrap(<ProductChat />)
    await userEvent.type(campo(), 'Exportar CSV{Enter}')
    await waitFor(() => expect(screen.getByLabelText('Título')).toHaveValue('Exportar relatórios em CSV'))
    expect(screen.getByLabelText('Objetivo')).toHaveValue('Baixar os dados do mês')
    expect(screen.getByLabelText('Tipo')).toHaveValue('tarefa')
    expect(screen.getByLabelText('Critérios de aceite (um por linha)')).toHaveValue('Botão na tela de relatórios\nArquivo abre no Excel')
  })

  it('usa o "pronto quando" do rascunho quando não vêm critérios', async () => {
    mockFetch(routes({ 'POST /api/chat': { reply: 'ok', draft: { ...rascunho, criteria: [], done_when: 'CSV baixado' } } }))
    wrap(<ProductChat />)
    await userEvent.type(campo(), 'Exportar CSV{Enter}')
    await waitFor(() => expect(screen.getByLabelText('Critérios de aceite (um por linha)')).toHaveValue('CSV baixado'))
  })

  it('só deixa criar o card com título; projeto e engenheiro começam no primeiro da lista', async () => {
    mockFetch(routes())
    wrap(<ProductChat />)
    await waitFor(() => expect(screen.getByLabelText('Engenheiro')).toHaveValue('1'))
    expect(screen.getByLabelText('Projeto')).toHaveValue('3')
    expect(within(screen.getByLabelText('Projeto')).getByRole('option', { name: 'Sem projeto' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Criar e notificar eng' })).toBeDisabled()
    await userEvent.type(screen.getByLabelText('Título'), 'Exportar CSV')
    expect(screen.getByRole('button', { name: 'Criar e notificar eng' })).toBeEnabled()
  })

  it('cria o card, avisa quem recebeu e limpa o rascunho', async () => {
    const f = mockFetch(routes({
      'POST /api/chat/dispatch': { card: { key: 'PRD-7' }, triage: triagem({ status: 'pending', summary: '' }) },
    }))
    wrap(<ProductChat />)
    await waitFor(() => expect(screen.getByLabelText('Engenheiro')).toHaveValue('1'))
    await userEvent.type(screen.getByLabelText('Título'), '  Exportar CSV ')
    await userEvent.selectOptions(screen.getByLabelText('Tipo'), 'bug')
    await userEvent.selectOptions(screen.getByLabelText('Projeto'), '4')
    await userEvent.selectOptions(screen.getByLabelText('Engenheiro'), '2')
    await userEvent.type(screen.getByLabelText('Objetivo'), ' Baixar os dados ')
    await userEvent.type(screen.getByLabelText('Critérios de aceite (um por linha)'), 'Botão na tela{Enter}{Enter}  Abre no Excel ')
    await userEvent.click(screen.getByRole('button', { name: 'Criar e notificar eng' }))
    expect(await screen.findByRole('status')).toHaveTextContent('Card PRD-7 criado e enviado para Beto. O agente local vai gerar o resumo técnico.')
    expect(bodyOf(f, 'POST /api/chat/dispatch')).toEqual({
      project_id: 4, assignee_id: 2, title: 'Exportar CSV', goal: 'Baixar os dados', type: 'bug', criteria: ['Botão na tela', 'Abre no Excel'],
    })
    expect(screen.getByLabelText('Título')).toHaveValue('')
    expect(screen.getByLabelText('Objetivo')).toHaveValue('')
    expect(screen.getByLabelText('Critérios de aceite (um por linha)')).toHaveValue('')
    // A lista de retornos é recarregada depois do envio.
    await waitFor(() => expect(f.mock.calls.filter((c) => c[0] === '/api/triages').length).toBeGreaterThan(1))
  })

  it('manda o card sem projeto quando a pessoa escolhe "Sem projeto"', async () => {
    const f = mockFetch(routes({ 'POST /api/chat/dispatch': { card: { key: 'PRD-7' }, triage: triagem() } }))
    wrap(<ProductChat />)
    await waitFor(() => expect(screen.getByLabelText('Engenheiro')).toHaveValue('1'))
    await userEvent.type(screen.getByLabelText('Título'), 'Exportar CSV')
    await userEvent.click(screen.getByRole('button', { name: 'Criar e notificar eng' }))
    await screen.findByRole('status')
    // O primeiro projeto volta a ser escolhido sozinho quando o campo fica vazio (comportamento atual).
    expect(bodyOf(f, 'POST /api/chat/dispatch')).toMatchObject({ project_id: 3, assignee_id: 1, type: 'historia', criteria: [] })
  })

  it('mostra o erro do envio e mantém o rascunho', async () => {
    mockFetch(routes({ 'POST /api/chat/dispatch': () => ({ status: 400, body: { error: 'engenheiro sem dispositivo' } }) }))
    wrap(<ProductChat />)
    await waitFor(() => expect(screen.getByLabelText('Engenheiro')).toHaveValue('1'))
    await userEvent.type(screen.getByLabelText('Título'), 'Exportar CSV')
    await userEvent.click(screen.getByRole('button', { name: 'Criar e notificar eng' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('engenheiro sem dispositivo')
    expect(screen.getByLabelText('Título')).toHaveValue('Exportar CSV')
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
  })

  it('lista os retornos dos agentes com estado, resumo e link para a história', async () => {
    mockFetch(routes({}, [
      triagem(),
      triagem({ id: 8, card_key: 'PRD-8', card_title: 'Login social', status: 'pending', summary: '', project_name: '' }),
      triagem({ id: 9, card_key: 'PRD-9', card_title: 'Tema claro', status: 'summarizing', summary: '' }),
      triagem({ id: 10, card_key: 'PRD-10', card_title: 'Busca', status: 'error', summary: '', error: 'agente sem acesso ao repositório' }),
    ]))
    wrap(<ProductChat />)
    await userEvent.click(abaRetorno())
    const a = (await screen.findByRole('link', { name: 'PRD-7 · Exportar CSV' })).closest('article')!
    expect(screen.getByRole('link', { name: 'PRD-7 · Exportar CSV' })).toHaveAttribute('href', '/historia/PRD-7')
    expect(within(a).getByText('Resumo pronto')).toBeInTheDocument()
    expect(within(a).getByText('Eng: Beto · Portal')).toBeInTheDocument()
    expect(within(a).getByText('Mexe em 3 arquivos do relatório.')).toBeInTheDocument()
    const b = screen.getByRole('link', { name: 'PRD-8 · Login social' }).closest('article')!
    expect(within(b).getByText('Aguardando Cockpit do eng…')).toBeInTheDocument()
    expect(within(b).getByText('Eng: Beto')).toBeInTheDocument()
    expect(within(b).queryByRole('button', { name: 'Marcar como visto' })).not.toBeInTheDocument()
    expect(screen.getByText('Agente do eng analisando o repositório…')).toBeInTheDocument()
    const d = screen.getByRole('link', { name: 'PRD-10 · Busca' }).closest('article')!
    expect(within(d).getByText('Erro ao resumir')).toBeInTheDocument()
    expect(within(d).getByText('agente sem acesso ao repositório')).toBeInTheDocument()
    expect(within(d).getByRole('button', { name: 'Marcar como visto' })).toBeInTheDocument()
  })

  it('avisa quando ainda não há retorno', async () => {
    mockFetch(routes())
    wrap(<ProductChat />)
    await userEvent.click(abaRetorno())
    expect(await screen.findByText(/Nenhum card enviado ainda\./)).toBeInTheDocument()
  })

  it('marca um retorno como visto e some com o botão', async () => {
    let list = [triagem()]
    const f = mockFetch({
      ...routes(),
      'GET /api/triages': () => ({ body: list }),
      'POST /api/triages/7/seen': () => {
        list = [triagem({ seen_by_product_at: '2026-11-22T09:00:00Z' })]
        return { status: 204 }
      },
    })
    wrap(<ProductChat />)
    await userEvent.click(abaRetorno())
    await userEvent.click(await screen.findByRole('button', { name: 'Marcar como visto' }))
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Marcar como visto' })).not.toBeInTheDocument())
    expect(f.mock.calls.some((c) => c[0] === '/api/triages/7/seen' && c[1]?.method === 'POST')).toBe(true)
    expect(screen.getByRole('link', { name: 'PRD-7 · Exportar CSV' })).toBeInTheDocument()
  })

  // ---- Abas e conversa do visual novo (NAC-202) ----

  it('abre na aba Rascunho e mostra na outra aba quantos retornos faltam ver', async () => {
    mockFetch(routes({}, [
      triagem(), triagem({ id: 8, status: 'error', summary: '', error: 'x' }), triagem({ id: 9, status: 'pending', summary: '' }),
      triagem({ id: 10, seen_by_product_at: '2026-11-22T09:00:00Z' }),
    ]))
    wrap(<ProductChat />)
    expect(abaRascunho()).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByLabelText('Título')).toBeInTheDocument()
    // Só pronto ou erro ainda não vistos entram na conta (a mesma do sino).
    expect(await screen.findByLabelText('2 não vistos')).toBeInTheDocument()
    expect(within(abaRetorno()).getByLabelText('2 não vistos')).toHaveTextContent('2')
  })

  it('não mostra contador na aba quando tudo já foi visto', async () => {
    const f = mockFetch(routes({}, [triagem({ seen_by_product_at: '2026-11-22T09:00:00Z' }), triagem({ id: 8, status: 'pending' })]))
    wrap(<ProductChat />)
    await waitFor(() => expect(f.mock.calls.some((c) => c[0] === '/api/triages')).toBe(true))
    await userEvent.click(abaRetorno())
    await screen.findAllByRole('article')
    expect(screen.queryByLabelText(/não visto/)).not.toBeInTheDocument()
  })

  it('guarda o rascunho ao trocar de aba', async () => {
    mockFetch(routes())
    wrap(<ProductChat />)
    await userEvent.type(screen.getByLabelText('Título'), 'Exportar CSV')
    await userEvent.click(abaRetorno())
    expect(screen.queryByLabelText('Título')).not.toBeInTheDocument()
    await userEvent.click(abaRascunho())
    expect(screen.getByLabelText('Título')).toHaveValue('Exportar CSV')
  })

  it('volta para a aba Rascunho quando o assistente devolve um rascunho', async () => {
    mockFetch(routes({ 'POST /api/chat': { reply: 'Montei o card.', draft: rascunho } }))
    wrap(<ProductChat />)
    await userEvent.click(abaRetorno())
    await userEvent.type(campo(), 'Exportar CSV{Enter}')
    await waitFor(() => expect(abaRascunho()).toHaveAttribute('aria-selected', 'true'))
    expect(screen.getByLabelText('Título')).toHaveValue('Exportar relatórios em CSV')
  })

  it('sugere começos de conversa que preenchem o campo sem enviar e somem depois da primeira mensagem', async () => {
    const f = mockFetch(routes({ 'POST /api/chat': { reply: 'ok' } }))
    wrap(<ProductChat />)
    const grupo = screen.getByRole('group', { name: 'Sugestões para começar' })
    const sugestoes = within(grupo).getAllByRole('button')
    expect(sugestoes.length).toBeGreaterThan(0)
    await userEvent.click(sugestoes[0])
    expect((campo() as HTMLInputElement).value.length).toBeGreaterThan(10)
    expect(campo()).toHaveFocus()
    expect(f.mock.calls.some((c) => c[0] === '/api/chat')).toBe(false)
    await userEvent.click(screen.getByRole('button', { name: 'Enviar' }))
    await screen.findByText('ok')
    expect(screen.queryByRole('group', { name: 'Sugestões para começar' })).not.toBeInTheDocument()
  })
})
