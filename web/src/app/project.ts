import { useSearchParams } from 'react-router-dom'
import { useCompanies, useProjects } from '../api/queries'
import type { Company, Project } from '../api/types'

const COMPANY_PARAM = 'espaco'
const LEGACY_COMPANY_PARAM = 'empresa'
const PARAM = 'projeto'
const APP_PARAM = 'app'
export const COMPANY_STORAGE_KEY = 'nobre.selectedCompany'

// Paleta fixa por posição (ordem de id), em ciclo. Nunca as cores dos agentes.
export const PROJECT_COLORS = ['#B07CE8', '#C9A227', '#E26D9C', '#4FB3BF', '#9DB255', '#C38D6B']

export function projectColor(projectId: number, projects: Project[]): string {
  const sorted = [...projects].sort((a, b) => a.id - b.id)
  const i = sorted.findIndex((p) => p.id === projectId)
  return PROJECT_COLORS[(i < 0 ? 0 : i) % PROJECT_COLORS.length]
}

// isGroup: grupo organiza sub-projetos e não é um repositório (pode ou não ter pasta).
export function isGroup(p: Project): boolean {
  return p.kind === 'group'
}

// projectOrChild: o próprio projeto, se estiver entre as escolhas; senão o primeiro
// sub-projeto dele (um grupo sem pasta não recebe tarefa).
export function projectOrChild(choices: Project[], id: number | null | undefined): number | undefined {
  if (id == null) return undefined
  return (choices.find((p) => p.id === id) ?? choices.find((p) => p.parent_id === id))?.id
}

// familyIds: o projeto e, se for pai, os filhos. Um filho é só ele mesmo.
export function familyIds(projects: Project[], id: number): number[] {
  return [id, ...projects.filter((p) => p.parent_id === id).map((p) => p.id)]
}

// displayName: "loja › web" para um filho, o nome simples para os demais.
export function displayName(p: Project, projects: Project[]): string {
  const parent = p.parent_id == null ? undefined : projects.find((x) => x.id === p.parent_id)
  return parent ? `${parent.name} › ${p.name}` : p.name
}

export type App = number | 'geral' | null
export type CompanyScope = number | 'none' | null

export function projectsInCompany(projects: Project[], companyId: CompanyScope): Project[] {
  if (companyId === null) return projects
  if (companyId === 'none') return projects.filter((p) => p.company_id == null)
  return projects.filter((p) => p.company_id === companyId)
}

export function withProject(to: string, projectId: number | null, app?: App, companyId?: CompanyScope): string {
  const parts: string[] = []
  if (companyId != null) parts.push(`${COMPANY_PARAM}=${companyId}`)
  if (projectId !== null) {
    parts.push(`${PARAM}=${projectId}`)
    if (app != null) parts.push(`${APP_PARAM}=${app}`)
  }
  if (parts.length === 0) return to
  const sep = to.includes('?') ? '&' : '?'
  return `${to}${sep}${parts.join('&')}`
}

// effectiveIds: o filtro efetivo. Todos (app nulo) é a família, geral só o principal, um app só ele.
export function effectiveIds(projects: Project[], root: Project, app: App): number[] {
  if (app === 'geral') return [root.id]
  if (app !== null) return [app]
  return familyIds(projects, root.id)
}

// Mesma regra de store.ProjectForPath: prefixo mais longo, respeitando o limite de diretório.
export function projectForPath(projects: Project[], dir: string): Project | null {
  let best: Project | null = null
  for (const p of projects) {
    if (p.path === '') continue
    const root = p.path.replace(/\/+$/, '')
    if (dir !== root && !dir.startsWith(root + '/')) continue
    if (best === null || p.path.length > best.path.length) best = p
  }
  return best
}

function readStoredCompany(): string | null {
  try {
    return typeof localStorage === 'undefined' ? null : localStorage.getItem(COMPANY_STORAGE_KEY)
  } catch {
    return null
  }
}

function writeStoredCompany(next: CompanyScope) {
  try {
    if (typeof localStorage === 'undefined') return
    if (next === null) localStorage.removeItem(COMPANY_STORAGE_KEY)
    else localStorage.setItem(COMPANY_STORAGE_KEY, String(next))
  } catch {
    // ignore storage errors in restricted environments
  }
}

function parseCompanyScope(raw: string | null, companies: Company[]): CompanyScope {
  if (raw === 'none') return 'none'
  if (raw !== null && /^\d+$/.test(raw)) {
    const cid = Number(raw)
    if (companies.some((c) => c.id === cid)) return cid
  }
  return null
}

export function useProjectFilter(): {
  companyId: CompanyScope
  company: Company | null
  visibleProjects: Project[]
  projectId: number | null
  project: Project | null
  root: Project | null
  app: App
  ids: number[] | null
  setCompanyId(id: CompanyScope): void
  setProjectId(id: number | null): void
  setApp(app: App): void
} {
  const [params, setParams] = useSearchParams()
  const projects = useProjects()
  const companiesQ = useCompanies()
  const list = Array.isArray(projects.data) ? projects.data : []
  const companies = Array.isArray(companiesQ.data)
    ? companiesQ.data.filter((c): c is Company => c != null && typeof c.id === 'number' && Array.isArray(c.allowed_providers))
    : []

  const raw = params.get(PARAM)
  const rawCompany = params.get(COMPANY_PARAM) ?? params.get(LEGACY_COMPANY_PARAM)
  // Se não há ?espaco= nem ?projeto= na URL, restaura o último espaço salvo.
  const effectiveRawCompany = rawCompany !== null ? rawCompany : raw === null && companies.length > 0 ? readStoredCompany() : null
  const companyId = parseCompanyScope(effectiveRawCompany, companies)
  const company = typeof companyId === 'number' ? companies.find((c) => c.id === companyId) ?? null : null
  const visibleProjects = projectsInCompany(list, companyId)

  const id = raw !== null && /^\d+$/.test(raw) ? Number(raw) : null
  const found = id === null ? null : list.find((p) => p.id === id) ?? null
  // Link antigo com o id de um filho vale "pai + app".
  const parent = found?.parent_id == null ? null : list.find((p) => p.id === found.parent_id) ?? null
  const root = parent ?? found
  const children = root ? list.filter((p) => p.parent_id === root.id) : []
  const rawApp = params.get(APP_PARAM)
  let app: App = null
  if (parent && found) app = found.id
  else if (rawApp === 'geral' && children.length > 0) app = 'geral'
  else if (rawApp !== null && /^\d+$/.test(rawApp) && children.some((c) => c.id === Number(rawApp))) app = Number(rawApp)

  const ids = root
    ? effectiveIds(list, root, app)
    : companyId !== null
      ? visibleProjects.map((p) => p.id)
      : null

  return {
    companyId,
    company,
    visibleProjects,
    projectId: root ? (typeof app === 'number' ? app : root.id) : null,
    project: root ? (typeof app === 'number' ? list.find((p) => p.id === app) ?? root : root) : null,
    root,
    app,
    ids,
    setCompanyId(next) {
      writeStoredCompany(next)
      setParams((prev) => {
        const q = new URLSearchParams(prev)
        q.delete(PARAM)
        q.delete(APP_PARAM)
        q.delete(LEGACY_COMPANY_PARAM)
        if (next === null) q.delete(COMPANY_PARAM)
        else q.set(COMPANY_PARAM, String(next))
        return q
      }, { replace: true })
    },
    setProjectId(next) {
      setParams((prev) => {
        const q = new URLSearchParams(prev)
        q.delete(APP_PARAM)
        if (next === null) q.delete(PARAM)
        else q.set(PARAM, String(next))
        return q
      }, { replace: true })
    },
    setApp(next) {
      setParams((prev) => {
        const q = new URLSearchParams(prev)
        if (root) q.set(PARAM, String(root.id))
        if (next === null) q.delete(APP_PARAM)
        else q.set(APP_PARAM, String(next))
        return q
      }, { replace: true })
    },
  }
}

// Aplica empresa, projeto e app escolhidos (?empresa=&projeto=&app=) a um link interno, para o filtro acompanhar a navegação.
export function useWithProject(): (to: string) => string {
  const { companyId, root, app } = useProjectFilter()
  return (to) => withProject(to, root ? root.id : null, app, companyId)
}
