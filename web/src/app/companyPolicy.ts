import type { Company, Project } from '../api/types'

export function companyOfProject(project: Project | null | undefined, companies: Company[]): Company | null {
  if (!project?.company_id) return null
  return companies.find((c) => c.id === project.company_id) ?? null
}

export function isProviderAllowed(agent: string, company: Company | null | undefined): boolean {
  if (!company || company.allowed_providers.length === 0) return true
  return company.allowed_providers.includes(agent)
}
