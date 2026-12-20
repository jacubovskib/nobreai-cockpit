import type { Company, Project } from '../api/types'

export const SPACE_COLOR_PALETTE: { hex: string; label: string }[] = [
  { hex: '#4F8CFF', label: 'Azul' },
  { hex: '#A855F7', label: 'Roxo' },
  { hex: '#10B981', label: 'Esmeralda' },
  { hex: '#F59E0B', label: 'Âmbar' },
  { hex: '#EC4899', label: 'Rosa' },
  { hex: '#06B6D4', label: 'Ciano' },
  { hex: '#F97316', label: 'Laranja' },
  { hex: '#84CC16', label: 'Lima' },
]

const HEX_RE = /^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6})$/

// spaceColor devolve a cor configurada do espaço ou uma cor estável da paleta pelo id.
export function spaceColor(company: Pick<Company, 'id' | 'color'> | null | undefined): string | null {
  if (!company) return null
  const raw = (company.color ?? '').trim()
  if (HEX_RE.test(raw)) return raw
  const idx = Math.abs((company.id || 1) - 1) % SPACE_COLOR_PALETTE.length
  return SPACE_COLOR_PALETTE[idx].hex
}

export function companyOfProject(project: Project | null | undefined, companies: Company[]): Company | null {
  if (!project || project.company_id == null) return null
  return companies.find((c) => c.id === project.company_id) ?? null
}

// hexToRgba converte #RGB ou #RRGGBB em rgba(r, g, b, alpha) para tints suaves de aba/tile.
export function hexToRgba(hex: string, alpha: number): string {
  const m = HEX_RE.exec(hex.trim())
  if (!m) return `rgba(79, 140, 255, ${alpha})`
  let h = m[1]
  if (h.length === 3) h = h[0] + h[0] + h[1] + h[1] + h[2] + h[2]
  const r = parseInt(h.slice(0, 2), 16)
  const g = parseInt(h.slice(2, 4), 16)
  const b = parseInt(h.slice(4, 6), 16)
  return `rgba(${r}, ${g}, ${b}, ${alpha})`
}
