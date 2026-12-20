import { useState, type CSSProperties } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { del, get, patch, post } from '../../api/client'
import { useCards, usePlatformAccounts, useSettings } from '../../api/queries'
import type { AccountsResp, Company, PlatformAccount, Project } from '../../api/types'

interface Suggestion { path: string; rel: string; name: string; source: string }
import { isGroup } from '../../app/project'
import { SPACE_COLOR_PALETTE, spaceColor } from '../../app/spaceColor'
import { AGENTS, agentInfo } from '../../ui/agents'
import { apiProviders } from '../../api/personas'
import { ErrorLine, btn, btnPrimary, h2, input, muted, panel } from '../card/shared'
import { useAccounts } from './Accounts'
import { AddProject } from './AddProject'

export const SWITCH_OFF_TEXT = 'Troca automática desligada (limite 0 em Configuração › Contas)'

// Provedores de API do orquestrador entram na restrição do espaço ao lado dos agentes de CLI.
const PROVIDER_IDS = [...Object.keys(AGENTS), ...Object.keys(apiProviders)]
const providerInfo = (id: string) => apiProviders[id] ? { name: 'API · ' + apiProviders[id], color: '#61988b' } : agentInfo(id)
const field: CSSProperties = { display: 'flex', flexDirection: 'column', gap: 6, fontSize: 13, color: 'var(--text-2)' }
const smallBtn: CSSProperties = { ...btn, minHeight: 30, padding: '0 10px', fontSize: 12.5 }
const dangerBtn: CSSProperties = { ...smallBtn, borderColor: 'rgba(229, 83, 75, 0.5)', color: 'var(--err)' }
const cardBox: CSSProperties = {
  display: 'flex', flexDirection: 'column', gap: 12, padding: 16, borderRadius: 10,
  background: 'var(--bg)', border: '1px solid var(--border)',
}
const subBox: CSSProperties = {
  display: 'flex', flexDirection: 'column', gap: 10, padding: 12, borderRadius: 8,
  background: 'var(--surface)', border: '1px solid var(--border)',
}

interface SpaceDraft {
  name: string
  color: string
  restrict: boolean
  providers: string[]
  claudeAccounts: string[]
}

function toSpaceDraft(c?: Company): SpaceDraft {
  if (!c) return { name: '', color: SPACE_COLOR_PALETTE[0].hex, restrict: false, providers: ['claude'], claudeAccounts: [] }
  return {
    name: c.name,
    color: spaceColor(c) ?? SPACE_COLOR_PALETTE[0].hex,
    restrict: c.allowed_providers.length > 0,
    providers: c.allowed_providers.length > 0 ? [...c.allowed_providers] : ['claude'],
    claudeAccounts: [...(c.claude_accounts ?? [])],
  }
}

function SpaceForm({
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
  onSubmit(body: { name: string; color: string; allowed_providers: string[]; claude_accounts?: string[] }): void
  onCancel(): void
}) {
  const [d, setD] = useState<SpaceDraft>(() => toSpaceDraft(initial))
  const allowsClaude = !d.restrict || d.providers.includes('claude')
  const managedAccounts = accounts?.managed ? accounts.accounts.map((a) => a.name).filter(Boolean) : []

  const toggleProvider = (id: string) =>
    setD((cur) => ({
      ...cur,
      providers: cur.providers.includes(id) ? cur.providers.filter((x) => x !== id) : [...cur.providers, id],
    }))

  const toggleAccount = (name: string) =>
    setD((cur) => ({
      ...cur,
      claudeAccounts: cur.claudeAccounts.includes(name)
        ? cur.claudeAccounts.filter((x) => x !== name)
        : [...cur.claudeAccounts, name],
    }))

  const moveAccount = (name: string, delta: -1 | 1) =>
    setD((cur) => {
      const list = [...cur.claudeAccounts]
      const i = list.indexOf(name)
      const j = i + delta
      if (i < 0 || j < 0 || j >= list.length) return cur
      ;[list[i], list[j]] = [list[j], list[i]]
      return { ...cur, claudeAccounts: list }
    })

  const valid = d.name.trim() !== '' && (!d.restrict || d.providers.length > 0)

  return (
    <form
      aria-label={initial ? `Editar espaço ${initial.name}` : 'Novo espaço'}
      style={subBox}
      onSubmit={(e) => {
        e.preventDefault()
        if (!valid || busy) return
        const body: { name: string; color: string; allowed_providers: string[]; claude_accounts?: string[] } = {
          name: d.name.trim(),
          color: d.color,
          allowed_providers: d.restrict ? d.providers : [],
        }
        if (accounts?.managed) {
          body.claude_accounts = allowsClaude ? d.claudeAccounts : []
        }
        onSubmit(body)
      }}
    >
      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 16, alignItems: 'flex-end' }}>
        <label style={{ ...field, flex: 1, minWidth: 220, maxWidth: 360 }}>
          Nome do espaço
          <input
            style={input}
            value={d.name}
            onChange={(e) => setD({ ...d, name: e.target.value })}
            placeholder="Ex.: Pessoal, Estudos, Labs"
            required
          />
        </label>

        <fieldset style={{ border: 0, padding: 0, margin: 0, display: 'flex', flexDirection: 'column', gap: 6 }}>
          <legend style={{ ...muted, marginBottom: 2, fontSize: 13 }}>Cor nas abas de terminal</legend>
          <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 6 }}>
            {SPACE_COLOR_PALETTE.map((c) => {
              const selected = d.color.toLowerCase() === c.hex.toLowerCase()
              return (
                <button
                  key={c.hex}
                  type="button"
                  aria-label={`Cor ${c.label}`}
                  aria-pressed={selected}
                  title={c.label}
                  onClick={() => setD({ ...d, color: c.hex })}
                  style={{
                    width: 24, height: 24, borderRadius: '50%', padding: 0, cursor: 'pointer',
                    background: c.hex,
                    border: selected ? '2px solid #fff' : '2px solid transparent',
                    boxShadow: selected ? `0 0 0 2px ${c.hex}` : 'none',
                  }}
                />
              )
            })}
            <input
              type="color"
              aria-label="Cor personalizada"
              title="Escolher outra cor"
              value={d.color}
              onChange={(e) => setD({ ...d, color: e.target.value })}
              style={{ width: 28, height: 28, padding: 0, border: '1px solid var(--border)', borderRadius: 6, background: 'transparent', cursor: 'pointer' }}
            />
          </div>
        </fieldset>
      </div>

      <fieldset style={{ border: 0, padding: 0, margin: 0, display: 'flex', flexDirection: 'column', gap: 8 }}>
        <legend style={{ ...muted, marginBottom: 4 }}>Agentes permitidos</legend>
        <label style={{ display: 'inline-flex', alignItems: 'center', gap: 8, fontSize: 13.5 }}>
          <input type="radio" name={initial ? `prov-${initial.id}` : 'prov-new'} checked={!d.restrict} onChange={() => setD({ ...d, restrict: false })} />
          Todos os agentes
        </label>
        <label style={{ display: 'inline-flex', alignItems: 'center', gap: 8, fontSize: 13.5 }}>
          <input type="radio" name={initial ? `prov-${initial.id}` : 'prov-new'} checked={d.restrict} onChange={() => setD({ ...d, restrict: true })} />
          Somente os marcados:
        </label>
        {d.restrict && (
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: 12, paddingLeft: 24 }}>
            {PROVIDER_IDS.map((id) => {
              const info = providerInfo(id)
              return (
                <label key={id} style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 13.5 }}>
                  <input type="checkbox" checked={d.providers.includes(id)} onChange={() => toggleProvider(id)} />
                  <span aria-hidden="true" style={{ width: 8, height: 8, borderRadius: 2, background: info.color }} />
                  {info.name}
                </label>
              )
            })}
          </div>
        )}
        {d.restrict && d.providers.length === 0 && (
          <span style={{ ...muted, paddingLeft: 24, color: 'var(--warn)' }}>Marque pelo menos um agente.</span>
        )}
      </fieldset>

      {allowsClaude && managedAccounts.length > 0 && (
        <fieldset style={{ border: 0, padding: 0, margin: 0, display: 'flex', flexDirection: 'column', gap: 6 }}>
          <legend style={{ ...muted, marginBottom: 4 }}>Contas do Claude neste espaço (ordem de uso e fallback)</legend>
          {managedAccounts.map((acc) => {
            const idx = d.claudeAccounts.indexOf(acc)
            const checked = idx >= 0
            return (
              <div key={acc} style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 8, fontSize: 13.5 }}>
                <label style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
                  <input type="checkbox" checked={checked} onChange={() => toggleAccount(acc)} />
                  <span className="mono">{acc}</span>
                </label>
                {checked && <span className="badge">{idx === 0 ? 'principal' : `reserva ${idx + 1}`}</span>}
                {checked && d.claudeAccounts.length > 1 && (
                  <>
                    <button type="button" style={smallBtn} disabled={idx === 0} onClick={() => moveAccount(acc, -1)}>Subir</button>
                    <button type="button" style={smallBtn} disabled={idx === d.claudeAccounts.length - 1} onClick={() => moveAccount(acc, 1)}>Descer</button>
                  </>
                )}
              </div>
            )
          })}
          <span style={{ ...muted, fontSize: 12 }}>
            Para logar ou criar outra conta, acesse <Link to="/config#contas">Configuração › Contas</Link>.
          </span>
        </fieldset>
      )}

      <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
        <button type="submit" style={btnPrimary} disabled={!valid || busy}>{busy ? 'Salvando…' : submitLabel}</button>
        <button type="button" style={btn} onClick={onCancel}>Cancelar</button>
      </div>
      <ErrorLine error={error} />
    </form>
  )
}

function validParents(p: Project, all: Project[]): Project[] {
  const dir = p.path.replace(/\/+$/, '')
  return all.filter((cand) => {
    if (cand.id === p.id || cand.parent_id != null) return false
    if (isGroup(cand) && cand.path === '') return true
    if (cand.path === '') return false
    const root = cand.path.replace(/\/+$/, '')
    return dir.startsWith(root + '/')
  })
}

function Suggestions({ project }: { project: Project }) {
  const qc = useQueryClient()
  const q = useQuery({ queryKey: ['suggestions', project.id], queryFn: () => get<Suggestion[]>(`/api/projects/${project.id}/suggestions`) })
  const [off, setOff] = useState<string[]>([])
  const items = q.data ?? []
  const chosen = items.filter((s) => !off.includes(s.rel))
  const refresh = () => Promise.all([
    qc.invalidateQueries({ queryKey: ['projects'] }),
    qc.invalidateQueries({ queryKey: ['cards'] }),
    qc.invalidateQueries({ queryKey: ['suggestions', project.id] }),
  ])
  const addAll = useMutation({
    mutationFn: async () => {
      for (const s of chosen) await post('/api/projects', { name: s.name, path: s.path, parent_id: project.id })
    },
    onSuccess: refresh,
  })
  const dismiss = useMutation({
    mutationFn: () => post(`/api/projects/${project.id}/suggestions/dismiss`, { rels: chosen.map((s) => s.rel) }),
    onSuccess: refresh,
  })
  if (items.length === 0) return null
  return (
    <div style={{ ...subBox, marginTop: 6 }}>
      <strong style={{ fontSize: 13 }}>{items.length} {items.length === 1 ? 'sub-projeto sugerido' : 'sub-projetos sugeridos'}</strong>
      {items.map((s) => (
        <label key={s.rel} style={{ display: 'flex', alignItems: 'center', gap: 8, fontSize: 13 }}>
          <input type="checkbox" checked={!off.includes(s.rel)} onChange={(e) => setOff((o) => (e.target.checked ? o.filter((r) => r !== s.rel) : [...o, s.rel]))} />
          <span>{s.name} <span className="mono" style={{ ...muted, fontSize: 12 }}>{s.rel}</span></span>
        </label>
      ))}
      <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
        <button type="button" style={btnPrimary} disabled={chosen.length === 0 || addAll.isPending} onClick={() => addAll.mutate()}>Adicionar selecionados</button>
        <button type="button" style={btn} disabled={chosen.length === 0 || dismiss.isPending} onClick={() => dismiss.mutate()}>Não sugerir estes</button>
      </div>
      <ErrorLine error={addAll.error ?? dismiss.error} />
    </div>
  )
}

function notifiedText(n: number): string {
  return `${n} ${n === 1 ? 'sessão aberta vai' : 'sessões abertas vão'} receber o aviso no próximo passo.`
}

function ProjectItemRow({
  p,
  projects,
  companies,
  nCards,
  child,
  report,
  setReport,
  onRescan,
}: {
  p: Project
  projects: Project[]
  companies: Company[]
  nCards: number
  child: boolean
  report: string
  setReport: (id: number, text: string) => void
  onRescan?: (path: string) => void
}) {
  const qc = useQueryClient()
  const parent = p.parent_id == null ? undefined : projects.find((x) => x.id === p.parent_id)
  const kids = projects.filter((x) => x.parent_id === p.id)
  const loose = !child && kids.length === 0 && p.path !== '' && !isGroup(p)
  const parentOptions = loose ? validParents(p, projects) : []

  const [editing, setEditing] = useState(false)
  const [removing, setRemoving] = useState(false)
  const [deleteChildren, setDeleteChildren] = useState(false)
  const [name, setName] = useState(p.name)
  const [baseBranch, setBaseBranch] = useState(p.base_branch)
  const [companyId, setCompanyId] = useState<string>(p.company_id != null ? String(p.company_id) : '')
  const [parentTarget, setParentTarget] = useState<string>('')

  const refresh = () => Promise.all([
    qc.invalidateQueries({ queryKey: ['projects'] }),
    qc.invalidateQueries({ queryKey: ['cards'] }),
    qc.invalidateQueries({ queryKey: ['companies'] }),
    qc.invalidateQueries({ queryKey: ['accounts'] }),
    qc.invalidateQueries({ queryKey: ['overview'] }),
  ])

  const toggleCapture = useMutation({
    mutationFn: () => patch<{ notified_sessions?: number }>(`/api/projects/${p.id}`, { capture: !p.capture }),
    onSuccess: refresh,
  })

  const saveEdit = useMutation({
    mutationFn: () => {
      const body: Record<string, unknown> = { name: name.trim() }
      if (!child && !isGroup(p)) body.base_branch = baseBranch.trim()
      if (!child) body.company_id = companyId === '' ? null : Number(companyId)
      if (loose && parentTarget !== '') body.parent_id = Number(parentTarget)
      return patch<{ moved?: { sessions: number; cards: number } }>(`/api/projects/${p.id}`, body)
    },
    onSuccess: async (r) => {
      setEditing(false)
      if (parentTarget !== '' && r?.moved) {
        setReport(p.id, `${r.moved.sessions} ${r.moved.sessions === 1 ? 'sessão' : 'sessões'} e ${r.moved.cards} ${r.moved.cards === 1 ? 'card' : 'cards'} passaram para ${name.trim() || p.name}.`)
      }
      setParentTarget('')
      await refresh()
    },
  })

  const destParent = parentTarget === '' ? undefined : projects.find((x) => x.id === Number(parentTarget))

  const detachChild = useMutation({
    mutationFn: () => patch(`/api/projects/${p.id}`, { parent_id: null }),
    onSuccess: async () => {
      setEditing(false)
      await refresh()
    },
  })

  const removeProj = useMutation({
    mutationFn: () => {
      const qs = new URLSearchParams({ force: 'true' })
      if (kids.length > 0 && deleteChildren) qs.set('children', 'delete')
      return del(`/api/projects/${p.id}?${qs.toString()}`)
    },
    onSuccess: async () => {
      setRemoving(false)
      await refresh()
    },
  })

  const openEdit = () => {
    setName(p.name)
    setBaseBranch(p.base_branch)
    setCompanyId(p.company_id != null ? String(p.company_id) : '')
    setParentTarget('')
    saveEdit.reset()
    setRemoving(false)
    setEditing((v) => !v)
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 8, padding: '10px 0', paddingLeft: child ? 24 : 0, borderTop: '1px solid var(--border)' }}>
      <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 10 }}>
        <div style={{ flex: 1, minWidth: 200, display: 'flex', flexDirection: 'column', gap: 2 }}>
          <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 6 }}>
            <strong>{child ? '↳ ' : ''}{p.name}</strong>
            {isGroup(p) && <span className="badge">grupo</span>}
            {p.base_branch && !child && <span className="mono" style={{ ...muted, fontSize: 11.5 }}>{p.base_branch}</span>}
          </div>
          {p.path !== '' && <span className="mono" style={{ ...muted, fontSize: 12 }}>{p.path}</span>}
        </div>

        <span style={{ ...muted, fontSize: 12.5 }}>
          {child
            ? (parent?.capture ? `${nCards} ${nCards === 1 ? 'card' : 'cards'}` : 'captura desligada')
            : p.capture ? `${nCards} ${nCards === 1 ? 'card' : 'cards'}` : 'captura desligada'}
        </span>

        {!child && (
          <label style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 13 }}>
            <input
              type="checkbox"
              checked={p.capture}
              disabled={toggleCapture.isPending}
              onChange={() => toggleCapture.mutate()}
              aria-label={`Capturar sessões de ${p.name}`}
            />
            Capturar
          </label>
        )}

        <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
          {!child && p.path !== '' && onRescan && (
            <button type="button" style={smallBtn} aria-label={`Varrer de novo ${p.name}`} onClick={() => onRescan(p.path)}>
              Varrer
            </button>
          )}
          <button type="button" style={smallBtn} aria-label={`Editar projeto ${p.name}`} onClick={openEdit}>
            {editing ? 'Fechar' : 'Editar'}
          </button>
          <button
            type="button"
            style={dangerBtn}
            aria-label={`Remover projeto ${p.name}`}
            onClick={() => { removeProj.reset(); setEditing(false); setRemoving((v) => !v) }}
          >
            Remover
          </button>
        </div>
      </div>

      {editing && (
        <form
          aria-label={`Formulário de edição de ${p.name}`}
          style={subBox}
          onSubmit={(e) => {
            e.preventDefault()
            if (name.trim() === '' || saveEdit.isPending) return
            saveEdit.mutate()
          }}
        >
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: 12 }}>
            <label style={{ ...field, flex: 1, minWidth: 180 }}>
              Nome do projeto
              <input style={input} value={name} onChange={(e) => setName(e.target.value)} required />
            </label>
            {!child && !isGroup(p) && (
              <label style={{ ...field, width: 160 }}>
                Branch base
                <input style={{ ...input, fontFamily: 'var(--mono)' }} value={baseBranch} onChange={(e) => setBaseBranch(e.target.value)} placeholder="main" />
              </label>
            )}
            {!child && companies.length > 0 && (
              <label style={{ ...field, minWidth: 180 }}>
                Espaço
                <select aria-label={`Espaço de ${p.name}`} style={input} value={companyId} onChange={(e) => setCompanyId(e.target.value)}>
                  <option value="">Sem espaço</option>
                  {companies.map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
                </select>
              </label>
            )}
            {loose && parentOptions.length > 0 && (
              <label style={{ ...field, minWidth: 180 }}>
                Mover como sub-projeto de
                <select aria-label={`Mover ${p.name} para…`} style={input} value={parentTarget} onChange={(e) => setParentTarget(e.target.value)}>
                  <option value="">Manter como projeto raiz</option>
                  {parentOptions.map((o) => <option key={o.id} value={o.id}>{o.name}</option>)}
                </select>
              </label>
            )}
          </div>
          {destParent && destParent.capture !== p.capture && (
            <span style={{ ...muted, fontSize: 12.5 }}>
              A captura de {p.name} passa a seguir a de {destParent.name} ({destParent.capture ? 'ligada' : 'desligada'}).
            </span>
          )}
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }}>
            <button type="submit" style={btnPrimary} disabled={saveEdit.isPending || name.trim() === ''}>
              {saveEdit.isPending ? 'Salvando…' : 'Salvar alterações'}
            </button>
            <button type="button" style={btn} onClick={() => setEditing(false)}>Cancelar</button>
            {child && (
              <button type="button" style={btn} disabled={detachChild.isPending} onClick={() => detachChild.mutate()}>
                Desligar do projeto principal
              </button>
            )}
          </div>
          <ErrorLine error={saveEdit.error ?? detachChild.error} />
        </form>
      )}

      {removing && (
        <div role="alertdialog" aria-label={`Confirmar remoção de ${p.name}`} style={{ ...subBox, borderColor: 'rgba(229, 83, 75, 0.45)' }}>
          <strong style={{ fontSize: 13.5 }}>Remover projeto “{p.name}”?</strong>
          <p style={{ ...muted, margin: 0, fontSize: 13 }}>
            {nCards > 0
              ? `Este projeto tem ${nCards} ${nCards === 1 ? 'card' : 'cards'} que serão excluídos. `
              : ''}
            As sessões e o histórico de custos serão mantidos sem projeto; os arquivos no disco não são tocados.
          </p>
          {kids.length > 0 && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 6, fontSize: 13 }}>
              <label style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
                <input type="radio" name={`del-kids-${p.id}`} checked={!deleteChildren} onChange={() => setDeleteChildren(false)} />
                Desligar {kids.length} {kids.length === 1 ? 'sub-projeto' : 'sub-projetos'} (mantê-los cadastrados)
              </label>
              <label style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
                <input type="radio" name={`del-kids-${p.id}`} checked={deleteChildren} onChange={() => setDeleteChildren(true)} />
                Remover os {kids.length} {kids.length === 1 ? 'sub-projeto' : 'sub-projetos'} junto
              </label>
            </div>
          )}
          <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
            <button
              type="button"
              style={{ ...btnPrimary, background: 'var(--err)', borderColor: 'var(--err)' }}
              disabled={removeProj.isPending}
              onClick={() => removeProj.mutate()}
            >
              {removeProj.isPending ? 'Removendo…' : 'Confirmar remoção'}
            </button>
            <button type="button" style={btn} onClick={() => setRemoving(false)}>Cancelar</button>
          </div>
          <ErrorLine error={removeProj.error} />
        </div>
      )}

      {!child && toggleCapture.isSuccess && (toggleCapture.data?.notified_sessions ?? 0) > 0 && (
        <span role="status" style={{ ...muted, fontSize: 12.5 }}>{notifiedText(toggleCapture.data!.notified_sessions!)}</span>
      )}
      {report && <span role="status" style={{ ...muted, fontSize: 12.5, color: 'var(--ok)' }}>{report}</span>}
      <ErrorLine error={toggleCapture.error} />
      {!child && p.path !== '' && <Suggestions project={p} />}
    </div>
  )
}

function SpaceCard({
  space,
  allSpaces,
  projects,
  allProjects,
  cardsByProject,
  accounts,
  platformAccounts,
  switchOff,
  reports,
  setReport,
  onAddProject,
  onRescan,
}: {
  space: Company
  allSpaces: Company[]
  projects: Project[]
  allProjects: Project[]
  cardsByProject: Map<number, number>
  accounts?: AccountsResp
  platformAccounts: PlatformAccount[]
  switchOff: boolean
  reports: Record<number, string>
  setReport: (id: number, text: string) => void
  onAddProject: (spaceId: number) => void
  onRescan: (path: string) => void
}) {
  const qc = useQueryClient()
  const [editing, setEditing] = useState(false)
  const [removing, setRemoving] = useState(false)
  const [moveTarget, setMoveTarget] = useState<string>('')

  const refresh = () => Promise.all([
    qc.invalidateQueries({ queryKey: ['companies'] }),
    qc.invalidateQueries({ queryKey: ['projects'] }),
    qc.invalidateQueries({ queryKey: ['accounts'] }),
    qc.invalidateQueries({ queryKey: ['plan'] }),
    qc.invalidateQueries({ queryKey: ['overview'] }),
  ])

  const update = useMutation({
    mutationFn: (body: { name: string; color: string; allowed_providers: string[]; claude_accounts?: string[] }) =>
      patch<Company>(`/api/companies/${space.id}`, body),
    onSuccess: async () => {
      setEditing(false)
      await refresh()
    },
  })

  const remove = useMutation({
    mutationFn: () => {
      if (projects.length === 0) return del(`/api/companies/${space.id}`)
      if (moveTarget !== '') return del(`/api/companies/${space.id}?move_to=${encodeURIComponent(moveTarget)}`)
      return del(`/api/companies/${space.id}?detach=true`)
    },
    onSuccess: async () => {
      setRemoving(false)
      await refresh()
    },
  })

  const otherSpaces = allSpaces.filter((c) => c.id !== space.id)
  const linkedPlatforms = platformAccounts.filter((pa) => (pa.companies ?? []).includes(space.id))
  const accent = spaceColor(space) ?? '#4F8CFF'

  return (
    <article aria-label={`Espaço ${space.name}`} style={{ ...cardBox, borderLeft: `3px solid ${accent}` }}>
      <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'flex-start', justifyContent: 'space-between', gap: 12 }}>
        <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
          <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 8 }}>
            <span aria-hidden="true" style={{ width: 10, height: 10, borderRadius: '50%', background: accent, flexShrink: 0 }} />
            <strong style={{ fontSize: 15.5 }}>{space.name}</strong>
            <span className="badge">{projects.length} {projects.length === 1 ? 'projeto' : 'projetos'}</span>
            {space.allowed_providers.length === 0 ? (
              <span style={{ ...muted, fontSize: 12.5 }}>Todos os agentes</span>
            ) : (
              space.allowed_providers.map((id) => {
                const info = providerInfo(id)
                return (
                  <span key={id} className="badge" style={{ display: 'inline-flex', alignItems: 'center', gap: 5 }}>
                    <span aria-hidden="true" style={{ width: 7, height: 7, borderRadius: 2, background: info.color }} />
                    {info.name}
                  </span>
                )
              })
            )}
          </div>
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: '4px 14px', fontSize: 12.5, color: 'var(--text-2)' }}>
            <span>
              Claude:{' '}
              {space.claude_accounts?.length
                ? <span className="mono">{space.claude_accounts.join(', ')}</span>
                : 'conta padrão'}
              {space.active_claude_account && (
                <span className="badge" style={{ marginLeft: 6 }}>{space.active_claude_account} ativa</span>
              )}
            </span>
            {linkedPlatforms.length > 0 && (
              <span>
                Plataformas: {linkedPlatforms.map((pa) => `${pa.provider === 'github' ? 'GitHub' : 'Trello'} (${pa.name})`).join(', ')}
              </span>
            )}
          </div>
          {switchOff && (space.claude_accounts?.length ?? 0) > 1 && (
            <span style={{ fontSize: 12.5, color: 'var(--warn)' }}>{SWITCH_OFF_TEXT}</span>
          )}
        </div>

        <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
          <button type="button" style={smallBtn} onClick={() => onAddProject(space.id)}>+ Projeto</button>
          <button type="button" style={smallBtn} onClick={() => { update.reset(); setRemoving(false); setEditing((v) => !v) }}>
            {editing ? 'Fechar' : 'Editar espaço'}
          </button>
          <button type="button" style={dangerBtn} aria-label={`Remover espaço ${space.name}`} onClick={() => { remove.reset(); setEditing(false); setRemoving((v) => !v) }}>
            Remover
          </button>
        </div>
      </div>

      {editing && (
        <SpaceForm
          initial={space}
          accounts={accounts}
          submitLabel="Salvar espaço"
          busy={update.isPending}
          error={update.error}
          onSubmit={(body) => update.mutate(body)}
          onCancel={() => setEditing(false)}
        />
      )}

      {removing && (
        <div role="alertdialog" aria-label={`Confirmar remoção do espaço ${space.name}`} style={{ ...subBox, borderColor: 'rgba(229, 83, 75, 0.45)' }}>
          <strong style={{ fontSize: 13.5 }}>Remover o espaço “{space.name}”?</strong>
          {projects.length > 0 ? (
            <>
              <p style={{ ...muted, margin: 0, fontSize: 13 }}>
                Este espaço possui {projects.length} {projects.length === 1 ? 'projeto' : 'projetos'}. Escolha o destino deles:
              </p>
              <label style={{ ...field, maxWidth: 320 }}>
                Destino dos projetos
                <select aria-label="Destino dos projetos" style={input} value={moveTarget} onChange={(e) => setMoveTarget(e.target.value)}>
                  <option value="">Deixar sem espaço</option>
                  {otherSpaces.map((o) => <option key={o.id} value={o.id}>Mover para {o.name}</option>)}
                </select>
              </label>
            </>
          ) : (
            <p style={{ ...muted, margin: 0, fontSize: 13 }}>Nenhum projeto está vinculado a este espaço.</p>
          )}
          <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
            <button
              type="button"
              style={{ ...btnPrimary, background: 'var(--err)', borderColor: 'var(--err)' }}
              disabled={remove.isPending}
              onClick={() => remove.mutate()}
            >
              {remove.isPending ? 'Removendo…' : 'Confirmar remoção'}
            </button>
            <button type="button" style={btn} onClick={() => setRemoving(false)}>Cancelar</button>
          </div>
          <ErrorLine error={remove.error} />
        </div>
      )}

      {projects.length === 0 ? (
        <p style={{ ...muted, margin: 0, fontSize: 13, borderTop: '1px solid var(--border)', paddingTop: 10 }}>
          Nenhum projeto neste espaço ainda. Clique em <strong>+ Projeto</strong> para adicionar uma pasta.
        </p>
      ) : (
        <div>
          {projects.map((p) => (
            <div key={p.id}>
              <ProjectItemRow
                p={p}
                projects={allProjects}
                companies={allSpaces}
                nCards={cardsByProject.get(p.id) ?? 0}
                child={false}
                report={reports[p.id] ?? ''}
                setReport={setReport}
                onRescan={onRescan}
              />
              {allProjects.filter((k) => k.parent_id === p.id).map((k) => (
                <ProjectItemRow
                  key={k.id}
                  p={k}
                  projects={allProjects}
                  companies={allSpaces}
                  nCards={cardsByProject.get(k.id) ?? 0}
                  child
                  report={reports[k.id] ?? ''}
                  setReport={setReport}
                />
              ))}
            </div>
          ))}
        </div>
      )}
    </article>
  )
}

export function SpacesAndProjects({ companies, projects }: { companies: Company[]; projects: Project[] }) {
  const qc = useQueryClient()
  const cards = useCards().data ?? []
  const switchOff = useSettings().data?.account_switch_pct === 0
  const accounts = useAccounts().data
  const platformAccounts = usePlatformAccounts().data ?? []

  const [addingSpace, setAddingSpace] = useState(false)
  const [addingProject, setAddingProject] = useState<{ path?: string; companyId?: number | null; n: number } | null>(null)
  const [reports, setReports] = useState<Record<number, string>>({})
  const setReport = (id: number, text: string) => setReports((r) => ({ ...r, [id]: text }))
  const [groupOpen, setGroupOpen] = useState(false)
  const [groupName, setGroupName] = useState('')
  const defaultSpace = companies.find((c) => c.name.toLowerCase() === 'pessoal') ?? companies[0]
  const [groupSpace, setGroupSpace] = useState<string | null>(null)
  const effectiveGroupSpace = groupSpace ?? (defaultSpace ? String(defaultSpace.id) : '')

  const refresh = () => Promise.all([
    qc.invalidateQueries({ queryKey: ['companies'] }),
    qc.invalidateQueries({ queryKey: ['projects'] }),
    qc.invalidateQueries({ queryKey: ['accounts'] }),
    qc.invalidateQueries({ queryKey: ['overview'] }),
  ])

  const createSpace = useMutation({
    mutationFn: (body: { name: string; color: string; allowed_providers: string[]; claude_accounts?: string[] }) => post<Company>('/api/companies', body),
    onSuccess: async () => {
      setAddingSpace(false)
      await refresh()
    },
  })

  const createGroup = useMutation({
    mutationFn: () =>
      post('/api/projects', {
        name: groupName.trim(),
        ...(effectiveGroupSpace !== '' ? { company_id: Number(effectiveGroupSpace) } : {}),
      }),
    onSuccess: async () => {
      setGroupName('')
      setGroupSpace(null)
      setGroupOpen(false)
      await refresh()
    },
  })

  const cardsByProject = new Map<number, number>()
  for (const c of cards) cardsByProject.set(c.project_id, (cardsByProject.get(c.project_id) ?? 0) + 1)

  const roots = projects.filter((p) => p.parent_id == null)
  const looseRoots = roots.filter((p) => p.company_id == null || !companies.some((c) => c.id === p.company_id))

  return (
    <section id="espacos" aria-labelledby="espacos-t" style={panel}>
      <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'flex-start', justifyContent: 'space-between', gap: 12 }}>
        <div>
          <h2 id="espacos-t" style={h2}>Espaços e projetos</h2>
          <p style={{ ...muted, margin: '4px 0 0' }}>
            Organize seus repositórios em espaços neutros (ex.: Pessoal, Estudos, Labs), escolha agentes e contas de cada espaço e edite ou remova tudo aqui.
          </p>
        </div>
        <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
          <button
            type="button"
            style={btnPrimary}
            onClick={() => { setAddingSpace(false); setGroupOpen(false); setAddingProject({ n: Date.now() }) }}
          >
            + Adicionar projeto
          </button>
          <button
            type="button"
            style={btn}
            onClick={() => { createSpace.reset(); setAddingProject(null); setGroupOpen(false); setAddingSpace((v) => !v) }}
          >
            + Novo espaço
          </button>
          <button
            type="button"
            style={btn}
            onClick={() => { createGroup.reset(); setAddingProject(null); setAddingSpace(false); setGroupOpen((v) => !v) }}
          >
            Novo grupo
          </button>
        </div>
      </div>

      {addingSpace && (
        <SpaceForm
          accounts={accounts}
          submitLabel="Criar espaço"
          busy={createSpace.isPending}
          error={createSpace.error}
          onSubmit={(body) => createSpace.mutate(body)}
          onCancel={() => setAddingSpace(false)}
        />
      )}

      {groupOpen && (
        <form
          onSubmit={(e) => { e.preventDefault(); if (groupName.trim() !== '') createGroup.mutate() }}
          style={{ ...subBox, flexDirection: 'row', flexWrap: 'wrap', alignItems: 'flex-end' }}
        >
          <label style={field}>
            Nome do grupo
            <input style={input} value={groupName} onChange={(e) => setGroupName(e.target.value)} placeholder="Ex.: microserviços" />
          </label>
          {companies.length > 0 && (
            <label style={field}>
              Espaço
              <select style={input} value={effectiveGroupSpace} onChange={(e) => setGroupSpace(e.target.value)}>
                <option value="">Sem espaço</option>
                {companies.map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
              </select>
            </label>
          )}
          <button type="submit" style={btnPrimary} disabled={createGroup.isPending || groupName.trim() === ''}>Criar grupo</button>
          <button type="button" style={btn} onClick={() => setGroupOpen(false)}>Cancelar</button>
          <div style={{ flexBasis: '100%' }}><ErrorLine error={createGroup.error} /></div>
        </form>
      )}

      {addingProject && (
        <AddProject
          key={addingProject.n}
          initialPath={addingProject.path}
          defaultCompanyId={addingProject.companyId}
          companies={companies}
          onClose={() => setAddingProject(null)}
        />
      )}

      {companies.length === 0 && roots.length === 0 && (
        <p style={muted}>Nenhum espaço ou projeto cadastrado ainda. Clique em <strong>+ Adicionar projeto</strong> para começar.</p>
      )}

      {companies.map((space) => (
        <SpaceCard
          key={space.id}
          space={space}
          allSpaces={companies}
          projects={roots.filter((p) => p.company_id === space.id)}
          allProjects={projects}
          cardsByProject={cardsByProject}
          accounts={accounts}
          platformAccounts={platformAccounts}
          switchOff={switchOff}
          reports={reports}
          setReport={setReport}
          onAddProject={(spaceId) => { setAddingSpace(false); setGroupOpen(false); setAddingProject({ companyId: spaceId, n: Date.now() }) }}
          onRescan={(path) => { setAddingSpace(false); setGroupOpen(false); setAddingProject({ path, n: Date.now() }) }}
        />
      ))}

      {looseRoots.length > 0 && (
        <article aria-label="Sem espaço" style={cardBox}>
          <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
            <div>
              <strong style={{ fontSize: 15 }}>Sem espaço</strong>
              <p style={{ ...muted, margin: '2px 0 0', fontSize: 12.5 }}>Projetos sem espaço vinculado usam todos os agentes e a conta padrão.</p>
            </div>
            <button type="button" style={smallBtn} onClick={() => setAddingProject({ companyId: null, n: Date.now() })}>
              + Projeto
            </button>
          </div>
          <div>
            {looseRoots.map((p) => (
              <div key={p.id}>
                <ProjectItemRow
                  p={p}
                  projects={projects}
                  companies={companies}
                  nCards={cardsByProject.get(p.id) ?? 0}
                  child={false}
                  report={reports[p.id] ?? ''}
                  setReport={setReport}
                  onRescan={(path) => setAddingProject({ path, n: Date.now() })}
                />
                {projects.filter((k) => k.parent_id === p.id).map((k) => (
                  <ProjectItemRow
                    key={k.id}
                    p={k}
                    projects={projects}
                    companies={companies}
                    nCards={cardsByProject.get(k.id) ?? 0}
                    child
                    report={reports[k.id] ?? ''}
                    setReport={setReport}
                  />
                ))}
              </div>
            ))}
          </div>
        </article>
      )}
    </section>
  )
}
