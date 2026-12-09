import { logPhrase } from './ConfigLog'
import type { ConfigLogEntry, Project } from '../../api/types'

const projects = [{ id: 3, name: 'loja', path: '/w/loja', capture: true, parent_id: null, kind: 'repo' }] as Project[]
const entry = (kind: string, data: Record<string, unknown>) => ({ id: 1, kind, data, at: '2026-12-03T10:42:00Z' }) as ConfigLogEntry
const site = 'https://exemplo.atlassian.net'
const item = { site, id: 7, kind: 'espaco', value: 'ENG', space_key: '', origin: 'base', project_id: null }

describe('logPhrase do Second Brain', () => {
  it.each([
    [entry('knowledge_login', { site, account: 'Pessoa' }), 'Login no Confluence em exemplo.atlassian.net, conta de Pessoa'],
    [entry('knowledge_logout', { site, account: 'Pessoa' }), 'Logout do Confluence em exemplo.atlassian.net, conta de Pessoa'],
    [entry('knowledge_logout', { site: '', account: '' }), 'Logout do Confluence'],
    [entry('knowledge_interest_added', item), 'Entrou na base do Second Brain (todos os projetos): espaço ENG'],
    [entry('knowledge_interest_added', { ...item, kind: 'label', value: 'adr', space_key: 'OPS', project_id: 3 }), 'Entrou na base do Second Brain (loja): label adr em OPS'],
    [entry('knowledge_interest_added', { ...item, kind: 'pagina', value: '12', origin: 'link' }), 'Entrou na base do Second Brain (todos os projetos): link colado (página 12)'],
    [entry('knowledge_interest_removed', { ...item, kind: 'arvore', value: '12', pages: 312 }), 'Saiu da base do Second Brain (todos os projetos): página 12 e filhas; 312 páginas saíram da curadoria'],
    [entry('knowledge_interest_removed', { ...item, project_id: 3, pages: 1 }), 'Saiu da base do Second Brain (loja): espaço ENG; 1 página saiu da curadoria'],
    [entry('knowledge_wiped', { site }), 'Curadoria do Second Brain apagada (exemplo.atlassian.net)'],
  ])('%#', (e, want) => {
    expect(logPhrase(e, projects)).toBe(want)
  })

  it('nenhuma frase tem dois parênteses seguidos', () => {
    for (const k of ['knowledge_interest_added', 'knowledge_interest_removed']) {
      expect(logPhrase(entry(k, { ...item, kind: 'pagina', value: '12', origin: 'link', pages: 2 }), projects)).not.toMatch(/\) \(/)
    }
  })

  it('nenhuma frase mostra o kind cru', () => {
    for (const k of ['knowledge_login', 'knowledge_logout', 'knowledge_interest_added', 'knowledge_interest_removed', 'knowledge_wiped']) {
      expect(logPhrase(entry(k, item), projects)).not.toContain(k)
    }
  })
})

describe('logPhrase das contas', () => {
  it('atribuições da conta do Claude', () => {
    const e = entry('claude_account_assignments', { account: 'bravonix', companies: [3], projects: [] })
    expect(logPhrase(e, projects)).toBe('Atribuições da conta do Claude ‘bravonix’ mudaram')
  })

  it.each([
    ['platform_account_created', { provider: 'github', name: 'nobretech' }, 'Conta do GitHub ‘nobretech’ adicionada'],
    ['platform_account_secret', { provider: 'trello', name: 'pessoal' }, 'Token da conta do Trello ‘pessoal’ trocado'],
    ['platform_account_links', { provider: 'github', name: 'nobretech', companies: [3], projects: [] }, 'Atribuições da conta do GitHub ‘nobretech’ mudaram'],
    ['platform_account_deleted', { provider: 'trello', name: 'pessoal' }, 'Conta do Trello ‘pessoal’ removida'],
  ])('%s', (kind, d, want) => {
    expect(logPhrase(entry(kind, d), projects)).toBe(want)
  })
})

describe('logPhrase do Trello', () => {
  it.each([
    ['trello_connected', 'Quadro do Trello ligado'],
    ['trello_mapped', 'Mapa do Trello salvo'],
    ['trello_imported', 'Cartões do Trello importados'],
    ['trello_disconnected', 'Quadro do Trello desligado'],
  ])('%s', (kind, want) => {
    expect(logPhrase(entry(kind, {}), projects)).toBe(want)
  })
})
