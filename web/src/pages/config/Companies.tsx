import { useState, type CSSProperties } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { del, get, patch, post } from '../../api/client'
import { useSettings } from '../../api/queries'
import type { Company, Project } from '../../api/types'
import { AGENTS, agentInfo } from '../../ui/agents'
import { ErrorLine, btn, btnPrimary, input, muted, panel, td, th, thead } from '../card/shared'
import type { AccountsResp } from './Accounts'

const PROVIDER_IDS = Object.keys(AGENTS)

// Com o limite de troca em 0 a conta ativa é sempre a primeira: avisado junto
// das empresas com mais de uma conta (aqui e em Limites do plano).
export const SWITCH_OFF_TEXT = 'Troca automática desligada (limite 0 em Configuração)'
const field: CSSProperties = { display: 'flex', flexDirection: 'column', gap: 6, fontSize: 13, color: 'var(--text-2)' }

interface Draft {
  name: string
  restrict: boolean
  providers: string[]
  claude_accounts: string[]
  pick: string
}

function toDraft(c?: Company): Draft {
  if (!c) return { name: '', restrict: false, providers: ['claude'], claude_accounts: [], pick: '' }
  return {
    name: c.name,
    restrict: c.allowed_providers.length > 0,
    providers: c.allowed_providers.length > 0 ? [...c.allowed_providers] : ['claude'],
    claude_accounts: [...(c.claude_accounts ?? [])],
    pick: '',
  }
}

function CompanyForm({
  initial,
  accounts,
  submitLabel,
  busy,
  error,
  onSubmit,
  onCancel,
}: {
  initial?: Company
  accounts?: AccountsResp
  submitLabel: string
  busy: boolean
  error: unknown
  onSubmit(body: { name: string; allowed_providers: string[]; claude_accounts: string[] }): void
  onCancel(): void
}) {
  const [d, setD] = useState<Draft>(() => toDraft(initial))
  const claudeAllowed = !d.restrict || d.providers.includes('claude')
  const toggleProvider = (id: string) =>
    setD((cur) => ({
      ...cur,
      providers: cur.providers.includes(id) ? cur.providers.filter((x) => x !== id) : [...cur.providers, id],
    }))
  const valid = d.name.trim() !== '' && (!d.restrict || d.providers.length > 0)
  const available = (accounts?.accounts ?? []).filter((a) => !d.claude_accounts.includes(a.name))
  const move = (i: number, delta: number) =>
    setD((cur) => {
      const l = [...cur.claude_accounts]
      ;[l[i], l[i + delta]] = [l[i + delta], l[i]]
      return { ...cur, claude_accounts: l }
    })
  const defaultAccountName = accounts?.accounts.find((a) => a.default)?.name
  return (
    <form
      aria-label={initial ? `Editar empresa ${initial.name}` : 'Nova empresa'}
      style={{ ...panel, background: 'var(--bg)' }}
      onSubmit={(e) => {
        e.preventDefault()
        if (!valid || busy) return
        onSubmit({
          name: d.name.trim(),
          allowed_providers: d.restrict ? d.providers : [],
          claude_accounts: claudeAllowed ? d.claude_accounts : [],
        })
      }}
    >
      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 12 }}>
        <label style={{ ...field, minWidth: 220, flex: 1 }}>
          Nome da empresa
          <input style={input} value={d.name} onChange={(e) => setD({ ...d, name: e.target.value })} placeholder="Ex.: Bravonix" required />
        </label>
      </div>

      {accounts?.managed && (
        <fieldset aria-label="Contas do Claude" style={{ border: 0, padding: 0, margin: 0, display: 'flex', flexDirection: 'column', gap: 8 }}>
          <legend style={{ ...muted, marginBottom: 4 }}>Contas do Claude (em ordem; a primeira é a principal)</legend>
          {d.claude_accounts.length === 0 && <span style={muted}>padrão ({defaultAccountName || '~/.claude'})</span>}
          {d.claude_accounts.map((name, i) => (
            <div key={name} style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
              <span className="mono">{name}</span>
              {i === 0 && <span className="badge">principal</span>}
              <button type="button" style={btn} aria-label={`Subir ${name}`} disabled={!claudeAllowed || i === 0} onClick={() => move(i, -1)}>Subir</button>
              <button type="button" style={btn} aria-label={`Descer ${name}`} disabled={!claudeAllowed || i === d.claude_accounts.length - 1} onClick={() => move(i, 1)}>Descer</button>
              <button type="button" style={btn} aria-label={`Remover conta ${name}`} disabled={!claudeAllowed} onClick={() => setD((cur) => ({ ...cur, claude_accounts: cur.claude_accounts.filter((x) => x !== name) }))}>Remover</button>
            </div>
          ))}
          <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
            <select aria-label="Adicionar conta do Claude" style={input} value={d.pick} disabled={!claudeAllowed || available.length === 0} onChange={(e) => setD({ ...d, pick: e.target.value })}>
              <option value="">Escolha uma conta</option>
              {available.map((a) => <option key={a.name} value={a.name}>{a.name}</option>)}
            </select>
            <button type="button" style={btn} disabled={!claudeAllowed || d.pick === ''} onClick={() => setD((cur) => ({ ...cur, claude_accounts: [...cur.claude_accounts, cur.pick], pick: '' }))}>Adicionar conta</button>
          </div>
        </fieldset>
      )}

      <fieldset style={{ border: 0, padding: 0, margin: 0, display: 'flex', flexDirection: 'column', gap: 8 }}>
        <legend style={{ ...muted, marginBottom: 4 }}>Providers permitidos</legend>
        <label style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
          <input type="radio" name={initial ? `prov-${initial.id}` : 'prov-new'} checked={!d.restrict} onChange={() => setD({ ...d, restrict: false })} />
          Todos os providers permitidos
        </label>
        <label style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
          <input type="radio" name={initial ? `prov-${initial.id}` : 'prov-new'} checked={d.restrict} onChange={() => setD({ ...d, restrict: true })} />
          Somente os providers marcados:
        </label>
        {d.restrict && (
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: 12, paddingLeft: 24 }}>
            {PROVIDER_IDS.map((id) => {
              const info = agentInfo(id)
              return (
                <label key={id} style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                  <input type="checkbox" checked={d.providers.includes(id)} onChange={() => toggleProvider(id)} />
                  <span aria-hidden="true" style={{ width: 8, height: 8, borderRadius: 2, background: info.color }} />
                  {info.name}
                </label>
              )
            })}
          </div>
        )}
        {d.restrict && d.providers.length === 0 && (
          <span style={{ ...muted, paddingLeft: 24, color: 'var(--warn)' }}>Marque pelo menos um provider.</span>
        )}
      </fieldset>

      <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
        <button type="submit" style={btnPrimary} disabled={!valid || busy}>{busy ? 'Salvando…' : submitLabel}</button>
        <button type="button" style={btn} onClick={onCancel}>Cancelar</button>
      </div>
      <ErrorLine error={error} />
    </form>
  )
}

export function Companies({ companies, projects }: { companies: Company[]; projects: Project[] }) {
  const qc = useQueryClient()
  const accountsQ = useQuery({ queryKey: ['accounts', false], queryFn: () => get<AccountsResp>('/api/accounts') })
  const switchOff = useSettings().data?.account_switch_pct === 0
  const [adding, setAdding] = useState(false)
  const [editing, setEditing] = useState<number | null>(null)
  const [err, setErr] = useState<unknown>(null)
  const refresh = () => Promise.all([
    qc.invalidateQueries({ queryKey: ['companies'] }),
    qc.invalidateQueries({ queryKey: ['projects'] }),
    qc.invalidateQueries({ queryKey: ['accounts'] }),
    qc.invalidateQueries({ queryKey: ['plan'] }),
    qc.invalidateQueries({ queryKey: ['overview'] }),
  ])

  const create = useMutation({
    mutationFn: (body: { name: string; allowed_providers: string[]; claude_accounts: string[] }) => post<Company>('/api/companies', body),
    onSuccess: async () => { setAdding(false); setErr(null); await refresh() },
  })
  const update = useMutation({
    mutationFn: ({ id, body }: { id: number; body: { name: string; allowed_providers: string[]; claude_accounts: string[] } }) =>
      patch<Company>(`/api/companies/${id}`, body),
    onSuccess: async () => { setEditing(null); setErr(null); await refresh() },
  })
  const remove = useMutation({
    mutationFn: (id: number) => del(`/api/companies/${id}`),
    onSuccess: async () => { setErr(null); await refresh() },
    onError: setErr,
  })

  const rootProjects = projects.filter((p) => p.parent_id == null)
  const countRoots = (id: number) => rootProjects.filter((p) => p.company_id === id).length

  return (
    <section id="empresas" aria-labelledby="empresas-t" style={panel}>
      <div style={{ display: 'flex', flexWrap: 'wrap', justifyContent: 'space-between', gap: 12 }}>
        <div>
          <h2 id="empresas-t" style={{ fontSize: 15, fontWeight: 600 }}>Empresas</h2>
          <p style={{ ...muted, margin: '4px 0 0' }}>Organize os projetos abaixo de cada empresa, defina quais providers ela pode usar e quais contas do Claude ela usa, em ordem.</p>
        </div>
        {!adding && <button type="button" style={btnPrimary} onClick={() => { create.reset(); setEditing(null); setAdding(true) }}>+ Nova empresa</button>}
      </div>

      {adding && (
        <CompanyForm
          accounts={accountsQ.data}
          submitLabel="Criar empresa"
          busy={create.isPending}
          error={create.error}
          onSubmit={(body) => create.mutate(body)}
          onCancel={() => setAdding(false)}
        />
      )}

      {companies.length === 0 ? (
        <p style={muted}>Nenhuma empresa cadastrada.</p>
      ) : (
        <table style={{ width: '100%', borderCollapse: 'collapse', fontSize: 14 }}>
          <thead>
            <tr style={thead}>
              <th style={th}>Empresa</th>
              <th style={th}>Providers permitidos</th>
              <th style={th}>Contas do Claude</th>
              <th style={th}>Projetos</th>
              <th style={th} />
            </tr>
          </thead>
          <tbody>
            {companies.map((c) => (
              <tr key={c.id} style={{ borderTop: '1px solid var(--border)' }}>
                <td style={td}><strong>{c.name}</strong></td>
                <td style={td}>
                  {c.allowed_providers.length === 0 ? (
                    <span style={muted}>Todos</span>
                  ) : (
                    <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>
                      {c.allowed_providers.map((id) => {
                        const info = agentInfo(id)
                        return (
                          <span key={id} className="badge" style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                            <span aria-hidden="true" style={{ width: 7, height: 7, borderRadius: 2, background: info.color }} />
                            {info.name}
                          </span>
                        )
                      })}
                    </div>
                  )}
                </td>
                <td style={td}>
                  {c.claude_accounts?.length ? <span className="mono">{c.claude_accounts.join(', ')}</span> : <span style={muted}>padrão</span>}
                  {switchOff && (c.claude_accounts?.length ?? 0) > 1 && <div style={{ marginTop: 4, fontSize: 12.5, color: 'var(--warn)' }}>{SWITCH_OFF_TEXT}</div>}
                  {c.active_claude_account && (
                    <div style={{ display: 'flex', alignItems: 'center', gap: 6, marginTop: 4 }}>
                      <span className="mono">{c.active_claude_account}</span>
                      <span className="badge">ativa</span>
                    </div>
                  )}
                </td>
                <td style={td}>{countRoots(c.id)}</td>
                <td style={{ ...td, textAlign: 'right', whiteSpace: 'nowrap' }}>
                  <button type="button" style={btn} onClick={() => { update.reset(); setAdding(false); setEditing(editing === c.id ? null : c.id) }}>Editar</button>
                  <button type="button" style={{ ...btn, marginLeft: 8 }} aria-label={`Remover ${c.name}`} disabled={remove.isPending} onClick={() => remove.mutate(c.id)}>Remover</button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}

      {editing != null && companies.find((c) => c.id === editing) && (
        <CompanyForm
          key={editing}
          initial={companies.find((c) => c.id === editing)}
          accounts={accountsQ.data}
          submitLabel="Salvar empresa"
          busy={update.isPending}
          error={update.error}
          onSubmit={(body) => update.mutate({ id: editing, body })}
          onCancel={() => setEditing(null)}
        />
      )}

      {err != null && <ErrorLine error={err} />}
    </section>
  )
}
