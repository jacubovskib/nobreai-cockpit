import { useEffect, useState, type CSSProperties } from 'react'
import { useSetClaudeAssignments } from '../../api/queries'
import type { AccountsResp, Company, Project } from '../../api/types'
import { ErrorLine, btn, btnPrimary, input, muted, panel } from '../card/shared'

// Diálogo "Atribuir…" de uma conta do Claude: empresas (com a ordem de troca)
// e projetos com conta própria. Salvar substitui tudo numa chamada só.

// Mesma regra de Companies.tsx: lista vazia permite todos os providers.
const allowsClaude = (c: Company) => (c.allowed_providers ?? []).length === 0 || c.allowed_providers.includes('claude')

const overlay: CSSProperties = { position: 'fixed', inset: 0, zIndex: 50, display: 'flex', alignItems: 'center', justifyContent: 'center', background: 'rgba(0, 0, 0, 0.55)', padding: 16 }
const row: CSSProperties = { display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 8, padding: '6px 0', borderBottom: '1px solid var(--border)', fontSize: 14 }
const group: CSSProperties = { border: 0, padding: 0, margin: 0, display: 'flex', flexDirection: 'column' }
const legend: CSSProperties = { fontSize: 12, textTransform: 'uppercase', letterSpacing: '0.06em', color: 'var(--text-2)', marginBottom: 4 }
const small: CSSProperties = { ...btn, minHeight: 30, padding: '0 10px', fontSize: 13 }

const role = (i: number) => (i === 0 ? 'principal' : `reserva ${i + 1}`)

export function AssignDialog({ account, data, companies, projects, onClose }: { account: string; data: AccountsResp; companies: Company[]; projects: Project[]; onClose(): void }) {
  const save = useSetClaudeAssignments()
  const own = data.projects ?? {}
  // Lista de troca de cada empresa como ficará; a conta entra no fim ao marcar.
  const [lists, setLists] = useState<Record<number, string[]>>(() => Object.fromEntries(companies.map((c) => [c.id, [...(c.claude_accounts ?? [])]])))
  const [chosen, setChosen] = useState<Set<number>>(() => new Set(Object.entries(own).filter(([, a]) => a === account).map(([id]) => Number(id))))
  const [q, setQ] = useState('')
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') onClose() }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onClose])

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
  const pick = (id: number) => setChosen((s) => {
    const n = new Set(s)
    if (n.has(id)) n.delete(id)
    else n.add(id)
    return n
  })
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
  const term = q.trim().toLowerCase()
  const rows = projects.filter((p) => p.path && (term === '' || p.name.toLowerCase().includes(term)))

  return (
    <div style={overlay}>
      <div role="dialog" aria-modal="true" aria-labelledby="assign-t" style={{ ...panel, width: 'min(640px, 100%)', maxHeight: '85vh', overflowY: 'auto' }}>
        <h2 id="assign-t" style={{ fontSize: 15, fontWeight: 600 }}>Atribuir “{account}” (Claude)</h2>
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
        <fieldset style={group}>
          <legend style={legend}>Projetos (conta própria, no lugar da empresa)</legend>
          <input style={{ ...input, marginBottom: 4 }} aria-label="Buscar projeto" placeholder="Buscar projeto" value={q} onChange={(e) => setQ(e.target.value)} />
          {rows.map((p) => {
            const comp = p.company_id != null ? compById.get(p.company_id)?.name : undefined
            const bound = own[String(p.id)]
            const note = chosen.has(p.id) ? '' : bound && bound !== account ? `conta própria ${bound}` : `hoje herda ${inherited(p)}`
            return (
              <div key={p.id} style={row}>
                <label style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                  <input type="checkbox" checked={chosen.has(p.id)} onChange={() => pick(p.id)} />
                  {p.parent_id ? '↳ ' : ''}{p.name}
                </label>
                <span style={muted}>{[comp, note].filter(Boolean).join(' · ')}</span>
              </div>
            )
          })}
          {rows.length === 0 && <p style={{ ...muted, margin: '6px 0 0' }}>Nenhum projeto encontrado.</p>}
        </fieldset>
        <div style={{ display: 'flex', gap: 8 }}>
          <button type="button" style={btnPrimary} disabled={save.isPending} onClick={submit}>{save.isPending ? 'Salvando…' : 'Salvar'}</button>
          <button type="button" style={btn} onClick={onClose}>Cancelar</button>
        </div>
        <ErrorLine error={save.error} />
      </div>
    </div>
  )
}
