import { useEffect, useRef, useState, type CSSProperties, type KeyboardEvent as ReactKeyboardEvent, type ReactNode } from 'react'
import { useSetClaudeAssignments, useSetPlatformLinks } from '../../api/queries'
import type { AccountsResp, Company, PlatformAccount, Project } from '../../api/types'
import { ErrorLine, btn, btnPrimary, input, muted, panel } from '../card/shared'

// Diálogo "Atribuir…" de uma conta do Claude: empresas (com a ordem de troca)
// e projetos com conta própria. Salvar substitui tudo numa chamada só. As
// contas do GitHub e do Trello usam a mesma moldura, sem ordem
// (PlatformAssignDialog).

// Mesma regra de Companies.tsx: lista vazia permite todos os providers.
const allowsClaude = (c: Company) => (c.allowed_providers ?? []).length === 0 || c.allowed_providers.includes('claude')

const overlay: CSSProperties = { position: 'fixed', inset: 0, zIndex: 50, display: 'flex', alignItems: 'center', justifyContent: 'center', background: 'rgba(0, 0, 0, 0.55)', padding: 16 }
const row: CSSProperties = { display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 8, padding: '6px 0', borderBottom: '1px solid var(--border)', fontSize: 14 }
const group: CSSProperties = { border: 0, padding: 0, margin: 0, display: 'flex', flexDirection: 'column' }
const legend: CSSProperties = { fontSize: 12, textTransform: 'uppercase', letterSpacing: '0.06em', color: 'var(--text-2)', marginBottom: 4 }
const small: CSSProperties = { ...btn, minHeight: 30, padding: '0 10px', fontSize: 13 }

const role = (i: number) => (i === 0 ? 'principal' : `reserva ${i + 1}`)
const FOCUSABLE = 'a[href], button:not([disabled]), input:not([disabled]), textarea:not([disabled]), select:not([disabled]), [tabindex]'

// DialogShell: a moldura modal. Foco no primeiro controle ao abrir, Tab preso
// dentro, foco de volta a quem abriu ao fechar (como em NewTerminal). Esc
// fecha, menos com o salvamento pendente: o erro do servidor não se perde.
function DialogShell({ title, pending, error, onSave, onClose, children }: {
  title: string; pending: boolean; error: unknown; onSave(): void; onClose(): void; children: ReactNode
}) {
  const root = useRef<HTMLDivElement>(null)
  const closeRef = useRef(onClose)
  const pendingRef = useRef(pending)
  closeRef.current = onClose
  pendingRef.current = pending
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape' && !pendingRef.current) closeRef.current() }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])
  const before = useRef<Element | null>(typeof document === 'undefined' ? null : document.activeElement)
  useEffect(() => {
    const first = root.current?.querySelector<HTMLElement>(FOCUSABLE)
    ;(first ?? root.current)?.focus()
    return () => {
      const el = before.current
      if (el instanceof HTMLElement && el.isConnected) el.focus()
    }
  }, [])
  // aria-modal não prende o Tab sozinho: o foco volta ao outro extremo.
  const onTab = (e: ReactKeyboardEvent) => {
    if (e.key !== 'Tab' || !root.current) return
    const items = Array.from(root.current.querySelectorAll<HTMLElement>(FOCUSABLE)).filter((el) => el.tabIndex >= 0)
    if (items.length === 0) return
    const first = items[0]
    const last = items[items.length - 1]
    const cur = document.activeElement
    if (e.shiftKey && (cur === first || !root.current.contains(cur))) { e.preventDefault(); last.focus() }
    else if (!e.shiftKey && (cur === last || !root.current.contains(cur))) { e.preventDefault(); first.focus() }
  }
  return (
    <div style={overlay}>
      <div ref={root} role="dialog" aria-modal="true" aria-labelledby="assign-t" tabIndex={-1} onKeyDown={onTab} style={{ ...panel, width: 'min(640px, 100%)', maxHeight: '85vh', overflowY: 'auto' }}>
        <h2 id="assign-t" style={{ fontSize: 15, fontWeight: 600 }}>{title}</h2>
        {children}
        <div style={{ display: 'flex', gap: 8 }}>
          <button type="button" style={btnPrimary} disabled={pending} onClick={onSave}>{pending ? 'Salvando…' : 'Salvar'}</button>
          <button type="button" style={btn} onClick={onClose}>Cancelar</button>
        </div>
        <ErrorLine error={error} />
      </div>
    </div>
  )
}

// ProjectPicker: projetos com pasta, com busca; note diz o que fica à direita.
function ProjectPicker({ legend: title, projects, chosen, onToggle, note }: {
  legend: string; projects: Project[]; chosen: Set<number>; onToggle(id: number): void; note(p: Project): string
}) {
  const [q, setQ] = useState('')
  const term = q.trim().toLowerCase()
  const rows = projects.filter((p) => p.path && (term === '' || p.name.toLowerCase().includes(term)))
  return (
    <fieldset style={group}>
      <legend style={legend}>{title}</legend>
      <input style={{ ...input, marginBottom: 4 }} aria-label="Buscar projeto" placeholder="Buscar projeto" value={q} onChange={(e) => setQ(e.target.value)} />
      {rows.map((p) => (
        <div key={p.id} style={row}>
          <label style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <input type="checkbox" checked={chosen.has(p.id)} onChange={() => onToggle(p.id)} />
            {p.parent_id ? '↳ ' : ''}{p.name}
          </label>
          <span style={muted}>{note(p)}</span>
        </div>
      ))}
      {rows.length === 0 && <p style={{ ...muted, margin: '6px 0 0' }}>Nenhum projeto encontrado.</p>}
    </fieldset>
  )
}

const toggled = (s: Set<number>, id: number) => {
  const n = new Set(s)
  if (n.has(id)) n.delete(id)
  else n.add(id)
  return n
}

export function AssignDialog({ account, data, companies, projects, onClose }: { account: string; data: AccountsResp; companies: Company[]; projects: Project[]; onClose(): void }) {
  const save = useSetClaudeAssignments()
  const own = data.projects ?? {}
  // Lista de troca de cada empresa como ficará; a conta entra no fim ao marcar.
  const [lists, setLists] = useState<Record<number, string[]>>(() => Object.fromEntries(companies.map((c) => [c.id, [...(c.claude_accounts ?? [])]])))
  const [chosen, setChosen] = useState<Set<number>>(() => new Set(Object.entries(own).filter(([, a]) => a === account).map(([id]) => Number(id))))

  const listOf = (c: Company) => lists[c.id] ?? []
  const toggle = (c: Company) => setLists((m) => {
    const l = m[c.id] ?? []
    return { ...m, [c.id]: l.includes(account) ? l.filter((a) => a !== account) : [...l, account] }
  })
  const move = (c: Company, d: -1 | 1) => setLists((m) => {
    const l = [...(m[c.id] ?? [])]
    const i = l.indexOf(account)
    const j = i + d
    if (i < 0 || j < 0 || j >= l.length) return m
    ;[l[i], l[j]] = [l[j], l[i]]
    return { ...m, [c.id]: l }
  })
  const pick = (id: number) => setChosen((s) => toggled(s, id))
  const submit = () => {
    // position: índice entre as outras contas da empresa, que é o índice da
    // conta na lista final. Empresa que não permite o Claude nunca vai (o
    // servidor recusaria).
    const cs = companies.filter((c) => allowsClaude(c) && listOf(c).includes(account)).map((c) => ({ id: c.id, position: listOf(c).indexOf(account) }))
    save.mutate({ name: account, body: { companies: cs, projects: [...chosen] } }, { onSuccess: onClose })
  }

  const byId = new Map(projects.map((p) => [p.id, p]))
  const compById = new Map(companies.map((c) => [c.id, c]))
  const defaultName = data.accounts.find((a) => a.default)?.name ?? ''
  // inherited: a conta que o projeto usa hoje sem ligação própria (pai, depois
  // a conta ativa ou principal da empresa, depois a padrão).
  const inherited = (p: Project): string => {
    let companyId = p.company_id
    for (let cur = p.parent_id ? byId.get(p.parent_id) : undefined, n = 0; cur && n < 50; cur = cur.parent_id ? byId.get(cur.parent_id) : undefined, n++) {
      if (own[String(cur.id)]) return own[String(cur.id)]
      companyId ??= cur.company_id
    }
    const c = companyId != null ? compById.get(companyId) : undefined
    return (c && (data.active_by_company?.[String(c.id)] || c.claude_accounts?.[0])) || defaultName || 'atual'
  }
  const note = (p: Project) => {
    const comp = p.company_id != null ? compById.get(p.company_id)?.name : undefined
    const bound = own[String(p.id)]
    const why = chosen.has(p.id) ? '' : bound && bound !== account ? `conta própria ${bound}` : `hoje herda ${inherited(p)}`
    return [comp, why].filter(Boolean).join(' · ')
  }

  return (
    <DialogShell title={`Atribuir “${account}” (Claude)`} pending={save.isPending} error={save.error} onSave={submit} onClose={onClose}>
      <fieldset style={group}>
        <legend style={legend}>Empresas</legend>
        {companies.length === 0 && <p style={{ ...muted, margin: 0 }}>Nenhuma empresa cadastrada.</p>}
        {companies.map((c) => {
          const l = listOf(c)
          const ok = allowsClaude(c)
          const i = l.indexOf(account)
          const on = ok && i >= 0
          const why = ok ? undefined : `A empresa ${c.name} não permite o Claude`
          return (
            <div key={c.id} style={row}>
              <label title={why} style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                <input type="checkbox" checked={on} disabled={!ok} title={why} onChange={() => toggle(c)} />
                {c.name}
              </label>
              <span style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 6 }}>
                {!ok && <span style={muted}>não permite o Claude</span>}
                {on && <span style={muted}>{role(i)}</span>}
                {on && l.length > 1 && (
                  <>
                    <span style={muted}>· ordem: {l.map((a, k) => <span key={a}>{k + 1}. {a === account ? <strong>{a}</strong> : a}{k < l.length - 1 ? '  ' : ''}</span>)}</span>
                    <button type="button" style={small} aria-label={`Subir em ${c.name}`} disabled={i === 0} onClick={() => move(c, -1)}>Subir</button>
                    <button type="button" style={small} aria-label={`Descer em ${c.name}`} disabled={i === l.length - 1} onClick={() => move(c, 1)}>Descer</button>
                  </>
                )}
              </span>
            </div>
          )
        })}
      </fieldset>
      <ProjectPicker legend="Projetos (conta própria, no lugar da empresa)" projects={projects} chosen={chosen} onToggle={pick} note={note} />
    </DialogShell>
  )
}

// PlatformAssignDialog: empresas e projetos de uma conta do GitHub ou do
// Trello, sem ordem. allowed_providers é regra dos agentes e não vale aqui.
export function PlatformAssignDialog({ account, label, companies, projects, onClose }: {
  account: PlatformAccount; label: string; companies: Company[]; projects: Project[]; onClose(): void
}) {
  const save = useSetPlatformLinks()
  const [cs, setCs] = useState(() => new Set(account.companies ?? []))
  const [ps, setPs] = useState(() => new Set(account.projects ?? []))
  const compById = new Map(companies.map((c) => [c.id, c]))
  const submit = () => save.mutate(
    { id: account.id, body: { companies: companies.filter((c) => cs.has(c.id)).map((c) => c.id), projects: projects.filter((p) => ps.has(p.id)).map((p) => p.id) } },
    { onSuccess: onClose },
  )
  return (
    <DialogShell title={`Atribuir “${account.name}” (${label})`} pending={save.isPending} error={save.error} onSave={submit} onClose={onClose}>
      <fieldset style={group}>
        <legend style={legend}>Empresas</legend>
        {companies.length === 0 && <p style={{ ...muted, margin: 0 }}>Nenhuma empresa cadastrada.</p>}
        {companies.map((c) => (
          <div key={c.id} style={row}>
            <label style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
              <input type="checkbox" checked={cs.has(c.id)} onChange={() => setCs((s) => toggled(s, c.id))} />
              {c.name}
            </label>
          </div>
        ))}
      </fieldset>
      <ProjectPicker
        legend="Projetos (no lugar da empresa)" projects={projects} chosen={ps} onToggle={(id) => setPs((s) => toggled(s, id))}
        note={(p) => (p.company_id != null ? compById.get(p.company_id)?.name ?? '' : '')}
      />
    </DialogShell>
  )
}
