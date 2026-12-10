import { useQuery } from '@tanstack/react-query'
import { get } from '../../api/client'
import { useProjects } from '../../api/queries'
import type { ConfigLogEntry, Project } from '../../api/types'
import { displayName } from '../../app/project'
import { interestText, siteHost } from '../../api/knowledge'
import { muted, panel, h2 } from '../card/shared'

const str = (v: unknown) => (typeof v === 'string' ? v : '')

// Itens da integração: uma chave só ("key") ou várias ("keys").
// knowledgeItem: o item da base no histórico ("espaço ENG", "label adr em OPS").
function knowledgeItem(d: Record<string, unknown>): string {
  return interestText({ kind: str(d.kind), value: str(d.value), space_key: str(d.space_key), origin: str(d.origin) })
}

function knowledgeScope(d: Record<string, unknown>, projects: Project[]): string {
  if (typeof d.project_id !== 'number') return 'todos os projetos'
  const p = projects.find((x) => x.id === d.project_id)
  return p ? displayName(p, projects) : `projeto ${d.project_id}`
}

// knowledgeSite: " em exemplo.atlassian.net, conta de Pessoa" (o que houver).
function knowledgeSite(d: Record<string, unknown>): string {
  const host = siteHost(str(d.site))
  const account = str(d.account)
  return `${host ? ` em ${host}` : ''}${account ? `, conta de ${account}` : ''}`
}

function items(d: Record<string, unknown>): string {
  const keys = Array.isArray(d.keys) ? d.keys.map(str).filter(Boolean) : []
  if (keys.length > 0) return keys.join(', ')
  return str(d.key) || 'integração'
}

// platformName: o nome da plataforma de uma conta do GitHub ou do Trello.
const platformNames: Record<string, string> = { github: 'GitHub', trello: 'Trello' }
const platformName = (d: Record<string, unknown>) => platformNames[str(d.provider)] ?? str(d.provider)

export function logPhrase(e: ConfigLogEntry, projects: Project[]): string {
  const d = e.data ?? {}
  switch (e.kind) {
    case 'setting_changed':
      return `Opção ${str(d.key)} alterada`
    case 'project_capture_changed': {
      const p = projects.find((x) => x.id === d.project_id)
      return `Captura do projeto ${p ? displayName(p, projects) : str(d.project)} ${d.capture ? 'ligada' : 'desligada'}`
    }
    case 'integration_broken':
      return `${items(d)}: problema detectado`
    case 'integration_fixed':
      return `${items(d)} corrigido por você`
    case 'integration_ignored':
      return `${items(d)}: alerta ignorado`
    case 'integration_removed':
      return `${items(d)} removido por você`
    case 'rtk_on':
      return 'RTK ativado no Claude Code'
    case 'rtk_off':
      return 'RTK desativado'
    case 'agent_notified':
      return `Sessão ${str(d.session).replace(/^[^:]+:/, '').slice(0, 8)} avisada`
    case 'knowledge_login':
      return `Login no Confluence${knowledgeSite(d)}`
    case 'knowledge_logout':
      return `Logout do Confluence${knowledgeSite(d)}`
    case 'knowledge_interest_added':
      // O escopo antes do item: o item pode terminar em parênteses ("link colado (página 12)").
      return `Entrou na base do Second Brain (${knowledgeScope(d, projects)}): ${knowledgeItem(d)}`
    case 'knowledge_interest_removed': {
      const n = typeof d.pages === 'number' ? d.pages : 0
      const left = n === 1 ? '1 página saiu' : `${n.toLocaleString('pt-BR')} páginas saíram`
      return `Saiu da base do Second Brain (${knowledgeScope(d, projects)}): ${knowledgeItem(d)}; ${left} da curadoria`
    }
    case 'knowledge_wiped': {
      const host = siteHost(str(d.site))
      return `Curadoria do Second Brain apagada${host ? ` (${host})` : ''}`
    }
    case 'claude_account_assignments':
      return `Atribuições da conta do Claude ‘${str(d.account)}’ mudaram`
    case 'platform_account_created':
      return `Conta do ${platformName(d)} ‘${str(d.name)}’ adicionada`
    case 'platform_account_secret':
      return `Token da conta do ${platformName(d)} ‘${str(d.name)}’ trocado`
    case 'platform_account_links':
      return `Atribuições da conta do ${platformName(d)} ‘${str(d.name)}’ mudaram`
    case 'platform_account_deleted':
      return `Conta do ${platformName(d)} ‘${str(d.name)}’ removida`
    case 'trello_connected':
      return 'Quadro do Trello ligado'
    case 'trello_mapped':
      return 'Mapa do Trello salvo'
    case 'trello_imported':
      return 'Cartões do Trello importados'
    case 'trello_disconnected':
      return 'Quadro do Trello desligado'
    default:
      return e.kind
  }
}

const hhmm = (at: string) => new Date(at).toLocaleTimeString('pt-BR', { hour: '2-digit', minute: '2-digit' })

export function ConfigLog() {
  const log = useQuery({ queryKey: ['config-log'], queryFn: () => get<ConfigLogEntry[]>('/api/config-log?limit=50') })
  const projects = useProjects().data ?? []
  const rows = log.data ?? []
  return (
    <section id="historico" aria-labelledby="historico-t" style={panel}>
      <h2 id="historico-t" style={h2}>Histórico de mudanças</h2>
      {log.isError && <p role="alert" style={{ margin: 0, color: 'var(--err)' }}>Não foi possível carregar o histórico.</p>}
      {log.data && rows.length === 0 && <p style={{ ...muted, margin: 0 }}>Nenhuma mudança registrada.</p>}
      {rows.length > 0 && (
        <ul style={{ margin: 0, padding: 0, listStyle: 'none', display: 'flex', flexDirection: 'column', gap: 6, fontSize: 13 }}>
          {rows.map((e) => (
            <li key={e.id}><span className="mono" style={muted}>{hhmm(e.at)}</span> · {logPhrase(e, projects)}</li>
          ))}
        </ul>
      )}
    </section>
  )
}
