import { COLUMNS, type ActivityEvent, type Card, type CardType, type Member, type Priority } from './types'
import { PRIORITY_LABEL, TYPE_LABEL, agente } from './ui'

const num = (n: number) => n.toLocaleString('pt-BR', { maximumFractionDigits: 2 })

// Início de um texto longo para caber numa linha da atividade.
export function inicio(t: string, max = 60): string {
  const s = t.trim().replace(/\s+/g, ' ')
  return s.length > max ? `${s.slice(0, max).trimEnd()}…` : s
}

// Origem do Cockpit do dev: o evento é do agente.
export const doAgente = (origin: string) => origin === 'sync' || origin === 'agent'

// Chave que o dev conhece: a local, quando o card veio de um dispositivo.
const chave = (e: Pick<ActivityEvent, 'local_key' | 'card_key'>) => e.local_key || e.card_key

// A criação da história não vem na atividade do servidor: a web monta do item.
// origin leva created_origin, text leva created_via.
export function storyCreatedEvent(item: Card): ActivityEvent {
  return {
    at: item.created_at, kind: 'story_created', card_key: item.key, local_key: item.local_key ?? '', member_id: item.created_by,
    agent: '', field: '', old: '', new: '', origin: item.created_origin ?? '', text: item.created_via ?? '',
  }
}

// Por onde a história nasceu, no fim de "Ana criou a história …".
function porOnde(origin: string, via: string): string {
  switch (origin) {
    case 'web': return 'pela web'
    case 'mcp': return via ? `no ${via}, pelo conector do Cockpit` : 'pelo conector do Cockpit'
    case 'markdown': return via ? `colando um markdown do ${via}` : 'colando um markdown'
    case 'terminal': return 'pelo terminal (nobre team)'
    default: return ''
  }
}

// activityParts separa quem fez do que fez, para a tela pôr o "quem" em negrito.
export function activityParts(e: ActivityEvent, members: Member[]): [string, string] {
  const nome = (id: number | null) => (id == null ? '' : members.find((m) => m.id === id)?.name ?? `membro ${id}`)
  const pessoa = nome(e.member_id) || 'alguém'
  const ag = doAgente(e.origin) ? agente(e.agent) : null
  const quem = ag?.nome ?? pessoa
  // Campo sem texto próprio: nunca o nome cru do campo.
  const generico: [string, string] = [quem, 'editou o card']

  switch (e.kind) {
    case 'story_created':
      if (e.origin === 'sync') return [`o Cockpit local de ${pessoa}`, `criou ${chave(e)}`]
      return [pessoa, `criou a história${porOnde(e.origin, e.text) ? ` ${porOnde(e.origin, e.text)}` : ''}`]
    case 'impl_created':
      return [e.member_id == null ? 'o Cockpit local' : `o Cockpit local de ${pessoa}`, `criou ${chave(e)}`]
    case 'question': {
      // Sem destino (servidor antigo): agente pergunta a produto; membro, ao dev.
      const para = (e.addressed_to ?? (ag ? 'product' : 'dev')) === 'dev' ? 'ao dev' : 'para produto'
      return [quem, `perguntou ${para} sobre ${inicio(e.text)}`]
    }
    case 'answer':
      return [quem, 'respondeu a pergunta']
  }

  switch (e.field) {
    case 'title':
      return [quem, 'mudou o título']
    case 'goal':
      return [quem, 'mudou o objetivo']
    case 'done_when':
      return [quem, e.new.trim() ? 'mudou o pronto quando' : 'tirou o pronto quando']
    case 'assignee_id':
      return [quem, e.new ? `pôs ${nome(Number(e.new))} como responsável` : 'tirou o responsável']
    case 'type':
      return [quem, `mudou o tipo para ${(TYPE_LABEL[e.new as CardType] ?? e.new).toLowerCase()}`]
    case 'priority':
      return [quem, `mudou a prioridade para ${(PRIORITY_LABEL[e.new as Priority] ?? e.new).toLowerCase()}`]
    case 'parent_id':
      return [quem, e.new ? `pôs no épico ${e.new}` : 'tirou do épico']
    case 'labels':
      return [quem, e.new ? `mudou as labels para ${e.new.split(',').join(', ')}` : 'tirou as labels']
    case 'project_id':
      return [quem, e.new ? 'mudou o projeto' : 'tirou do projeto']
    case 'backlog':
      return [quem, e.new ? 'pôs no backlog' : 'tirou do backlog']
    case 'sprint':
      if (e.old && e.new) return [quem, `levou do Sprint ${e.old} para o Sprint ${e.new}`]
      return e.new ? [quem, `pôs no Sprint ${e.new}`] : [quem, `tirou do Sprint ${e.old}`]
    case 'canceled':
      return [quem, 'cancelou']
    case 'points': {
      if (e.new === '') return [quem, 'tirou a estimativa']
      const n = Number(e.new)
      return [quem, `estimou ${Number.isFinite(n) ? num(n) : e.new} pts`]
    }
    case 'plan': {
      const n = parseInt(e.new, 10)
      if (!Number.isFinite(n)) return [quem, 'atualizou o plano']
      return [quem, `registrou o plano com ${n} ${n === 1 ? 'tarefa' : 'tarefas'}`]
    }
    case 'where_stopped':
      return [quem, e.new.trim() ? `atualizou onde parei: ${inicio(e.new)}` : 'limpou onde parei']
    case 'accepted':
      return [quem, e.new ? 'aceitou' : 'reabriu']
    case 'column': {
      // Devolver não tem campo próprio: é a saída de revisão para pausado feita por
      // alguém de produto (origem que não é do agente). O dev tirando de revisão não é devolução.
      if (e.old === 'revisao' && e.new === 'pausado' && !doAgente(e.origin)) return [quem, 'devolveu']
      const col = COLUMNS.find((c) => c.id === e.new)?.label
      return col ? [quem, `moveu ${chave(e)} para ${col}`] : generico
    }
    case 'criteria': {
      const m = /^([☐☑])\s?(.*)$/su.exec(e.new)
      if (!m) return [quem, 'editou os critérios'] // "N critérios": a lista foi editada
      return [quem, `${m[1] === '☑' ? 'marcou' : 'desmarcou'} o critério ${m[2]}`]
    }
    case 'story_id':
      return e.new ? [quem, `ligou ${chave(e)} à história`] : [quem, `desligou ${chave(e)} da história`]
  }
  return generico
}

// activityText é a linha da atividade da história (Tela 3, R7).
export function activityText(e: ActivityEvent, members: Member[]): string {
  const [quem, oque] = activityParts(e, members)
  return `${quem} ${oque}`
}
