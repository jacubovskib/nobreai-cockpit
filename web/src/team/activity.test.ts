import { activityText, storyCreatedEvent } from './activity'
import { ana, beto, card, field } from './testutil'
import type { ActivityEvent, Card, Member } from './types'

const membros = [ana, beto] as Member[]
const ev = (o: Partial<ActivityEvent>): ActivityEvent => ({
  at: '2026-11-22T10:00:00Z', kind: 'change', card_key: 'PRD-2', local_key: '', member_id: 1, agent: '', field: '',
  old: '', new: '', origin: 'web', text: '', ...o,
})
const t = (o: Partial<ActivityEvent>) => activityText(ev(o), membros)
// Evento do card de implementação de Beto, de origem sync, com o agente da última sessão.
const doDev = (o: Partial<ActivityEvent>) => t({ card_key: 'PRD-3', local_key: 'NAC-61', member_id: 2, agent: 'claude', origin: 'sync', ...o })

describe('activityText', () => {
  it('criou a história pelo conector', () => {
    const item = card({ key: 'PRD-2', title: field('Recuperar senha'), created_origin: 'mcp', created_via: 'Claude' }) as Card
    expect(activityText(storyCreatedEvent(item), membros)).toBe('Ana criou a história no Claude, pelo conector do Cockpit')
  })
  it('criou a história pela web', () => {
    const item = card({ key: 'PRD-2', created_by: 2, created_origin: 'web' }) as Card
    expect(activityText(storyCreatedEvent(item), membros)).toBe('Beto criou a história pela web')
  })
  it('estimou', () => expect(t({ field: 'points', old: '', new: '5' })).toBe('Ana estimou 5 pts'))
  it('estimou meio ponto', () => expect(t({ field: 'points', old: '3', new: '0.5' })).toBe('Ana estimou 0,5 pts'))
  it('Cockpit local criou o card', () => {
    expect(t({ kind: 'impl_created', card_key: 'PRD-3', local_key: 'NAC-61', member_id: 2, origin: '' })).toBe('o Cockpit local de Beto criou NAC-61')
  })
  it('registrou o plano', () => expect(doDev({ field: 'plan', old: '0 tarefas', new: '4 tarefas' })).toBe('Claude Code registrou o plano com 4 tarefas'))
  it('plano de uma tarefa', () => expect(doDev({ field: 'plan', old: '0 tarefas', new: '1 tarefas' })).toBe('Claude Code registrou o plano com 1 tarefa'))
  it('perguntou para produto', () => {
    expect(doDev({ kind: 'question', origin: 'agent', addressed_to: 'product', text: 'O link vale para qualquer navegador ou só para o que pediu o reset da senha?' }))
      .toBe('Claude Code perguntou para produto sobre O link vale para qualquer navegador ou só para o que pediu o…')
  })
  it('agente perguntou ao dev', () => {
    expect(doDev({ kind: 'question', origin: 'agent', addressed_to: 'dev', text: 'Rodo a migração?' })).toBe('Claude Code perguntou ao dev sobre Rodo a migração?')
  })
  it('membro perguntou ao dev pela web', () => {
    expect(t({ kind: 'question', addressed_to: 'dev', text: 'Falta o teste?' })).toBe('Ana perguntou ao dev sobre Falta o teste?')
  })
  it('atualizou onde parei', () => {
    expect(doDev({ field: 'where_stopped', old: '', new: 'no handler de exportação' })).toBe('Claude Code atualizou onde parei: no handler de exportação')
  })
  it('respondeu', () => expect(t({ kind: 'answer', text: 'Qualquer navegador.' })).toBe('Ana respondeu a pergunta'))
  it('agente respondeu', () => expect(doDev({ kind: 'answer', origin: 'agent', text: 'sim' })).toBe('Claude Code respondeu a pergunta'))
  it('aceitou', () => expect(t({ field: 'accepted', old: '', new: '2026-11-22T10:00:00Z' })).toBe('Ana aceitou'))
  it('reabriu', () => expect(t({ field: 'accepted', old: '2026-11-22T10:00:00Z', new: '' })).toBe('Ana reabriu'))
  it('devolveu', () => {
    expect(t({ card_key: 'PRD-3', local_key: 'NAC-61', field: 'column', old: 'revisao', new: 'pausado' })).toBe('Ana devolveu')
  })
  it('o dev tirar de revisão não é devolver', () => {
    expect(doDev({ field: 'column', old: 'revisao', new: 'pausado' })).toBe('Claude Code moveu NAC-61 para Pausado / Handoff')
  })
  it('marcou o critério', () => expect(t({ field: 'criteria', old: '☐ Link expira', new: '☑ Link expira' })).toBe('Ana marcou o critério Link expira'))
  it('desmarcou o critério', () => expect(t({ field: 'criteria', old: '☑ Link expira', new: '☐ Link expira' })).toBe('Ana desmarcou o critério Link expira'))
  it('ligou o card à história', () => {
    expect(t({ card_key: 'PRD-3', local_key: 'NAC-61', field: 'story_id', old: '', new: 'PRD-2' })).toBe('Ana ligou NAC-61 à história')
  })
  it('ligou card sem chave local', () => {
    expect(t({ card_key: 'PRD-3', field: 'story_id', old: '', new: 'PRD-2' })).toBe('Ana ligou PRD-3 à história')
  })
  it('campo desconhecido cai no texto genérico', () => expect(t({ field: 'cor', old: 'azul', new: 'verde' })).toBe('Ana editou o card'))
  it('lista de critérios editada', () => expect(t({ field: 'criteria', old: '2 critérios', new: '3 critérios' })).toBe('Ana editou os critérios'))

  // Cada campo que o servidor grava em card_changes tem texto em pt-BR.
  it.each<[Partial<ActivityEvent>, string]>([
    [{ field: 'title', old: 'a', new: 'b' }, 'Ana mudou o título'],
    [{ field: 'goal', old: 'a', new: 'b' }, 'Ana mudou o objetivo'],
    [{ field: 'done_when', old: '', new: 'salva' }, 'Ana mudou o pronto quando'],
    [{ field: 'done_when', old: 'salva', new: '' }, 'Ana tirou o pronto quando'],
    [{ field: 'assignee_id', old: '', new: '2' }, 'Ana pôs Beto como responsável'],
    [{ field: 'assignee_id', old: '2', new: '' }, 'Ana tirou o responsável'],
    [{ field: 'type', old: 'tarefa', new: 'historia' }, 'Ana mudou o tipo para história'],
    [{ field: 'priority', old: 'media', new: 'mais_alta' }, 'Ana mudou a prioridade para mais alta'],
    [{ field: 'parent_id', old: '', new: 'PRD-9' }, 'Ana pôs no épico PRD-9'],
    [{ field: 'parent_id', old: 'PRD-9', new: '' }, 'Ana tirou do épico'],
    [{ field: 'labels', old: '', new: 'ux,api' }, 'Ana mudou as labels para ux, api'],
    [{ field: 'labels', old: 'ux', new: '' }, 'Ana tirou as labels'],
    [{ field: 'project_id', old: '1', new: '2' }, 'Ana mudou o projeto'],
    [{ field: 'project_id', old: '1', new: '' }, 'Ana tirou do projeto'],
    [{ field: 'backlog', old: '', new: 'backlog' }, 'Ana pôs no backlog'],
    [{ field: 'backlog', old: 'backlog', new: '' }, 'Ana tirou do backlog'],
    [{ field: 'sprint', old: '', new: '3' }, 'Ana pôs no Sprint 3'],
    [{ field: 'sprint', old: '3', new: '4' }, 'Ana levou do Sprint 3 para o Sprint 4'],
    [{ field: 'sprint', old: '3', new: '' }, 'Ana tirou do Sprint 3'],
    [{ field: 'canceled', old: '', new: 'true' }, 'Ana cancelou'],
    [{ field: 'points', old: '3', new: '' }, 'Ana tirou a estimativa'],
    [{ field: 'story_id', card_key: 'PRD-3', local_key: 'NAC-61', old: 'PRD-2', new: '' }, 'Ana desligou NAC-61 da história'],
    [{ field: 'plan', old: '', new: 'x' }, 'Ana atualizou o plano'],
    [{ field: 'where_stopped', old: 'no handler', new: '  ' }, 'Ana limpou onde parei'],
    [{ field: 'column', card_key: 'PRD-3', local_key: 'NAC-61', old: 'pausado', new: 'revisao' }, 'Ana moveu NAC-61 para Revisão'],
  ])('%o', (o, txt) => {
    const s = t(o)
    expect(s).toBe(txt)
    expect(s).not.toContain(`mudou ${o.field}`)
    expect(s).not.toContain('_')
  })
})
