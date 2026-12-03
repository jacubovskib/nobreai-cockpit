import type { ActivityEvent, Card, Member } from './types'
import { agente } from './ui'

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
  const generico: [string, string] = [quem, `mudou ${e.field}`]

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
    case 'points': {
      if (e.new === '') return generico
      const n = Number(e.new)
      return [quem, `estimou ${Number.isFinite(n) ? num(n) : e.new} pts`]
    }
    case 'plan': {
      const n = parseInt(e.new, 10)
      if (!Number.isFinite(n)) return generico
      return [quem, `registrou o plano com ${n} ${n === 1 ? 'tarefa' : 'tarefas'}`]
    }
    case 'where_stopped':
      return e.new.trim() ? [quem, `atualizou onde parei: ${inicio(e.new)}`] : generico
    case 'accepted':
      return [quem, e.new ? 'aceitou' : 'reabriu']
    case 'column':
      // Devolver não tem campo próprio: é a saída de revisão para pausado feita por
      // alguém de produto (origem que não é do agente). O dev tirando de revisão não é devolução.
      if (e.old === 'revisao' && e.new === 'pausado' && !doAgente(e.origin)) return [quem, 'devolveu']
      return generico
    case 'criteria': {
      const m = /^([☐☑])\s?(.*)$/su.exec(e.new)
      if (!m) return generico // "N critérios": a lista foi editada
      return [quem, `${m[1] === '☑' ? 'marcou' : 'desmarcou'} o critério ${m[2]}`]
    }
    case 'story_id':
      return e.new ? [quem, `ligou ${chave(e)} à história`] : generico
  }
  return generico
}

// activityText é a linha da atividade da história (Tela 3, R7).
export function activityText(e: ActivityEvent, members: Member[]): string {
  const [quem, oque] = activityParts(e, members)
  return `${quem} ${oque}`
}
