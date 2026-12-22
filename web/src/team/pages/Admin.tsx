import { useState, type ReactNode } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { errText, teamApi } from '../api'
import { copyText } from '../clipboard'
import { useMe, useMembers, useProjects, useSettings } from '../queries'
import type { TeamSettings } from '../queries'
import type { ApprovalRole, Device, Member, PendingInvite, Project } from '../types'
import { Avatar, Badge, Button, EmptyState, ErrorLine, Panel, Tabs, pode, when, type TabItem } from '../ui'
import { IconCopy, IconDevice, IconPlus } from '../icons'
import '../styles/admin.css'

function Field({ id, label, children, wide }: { id: string; label: string; children: ReactNode; wide?: boolean }) {
  return (
    <div className={wide ? 'team-admin-field team-admin-field-wide' : 'team-admin-field'}>
      <label className="team-field-label" htmlFor={id}>{label}</label>
      {children}
    </div>
  )
}

// Convites ainda não aceitos; o link só aparece na criação, aqui só dá para revogar.
function PendingInvites() {
  const qc = useQueryClient()
  const invites = useQuery({ queryKey: ['invites'], queryFn: () => teamApi<PendingInvite[]>('/api/invites') })
  const revoke = useMutation({
    mutationFn: (id: number) => teamApi(`/api/invites/${id}`, { method: 'DELETE' }),
    onSuccess: () => { qc.invalidateQueries({ queryKey: ['invites'] }) },
  })
  // Mesmo padrão dos dispositivos: erro da mutação, reset() ao trocar, nada troca com a revogação pendente.
  const [revoking, setRevoking] = useState<number | null>(null)
  const pick = (id: number | null) => { revoke.reset(); setRevoking(id) }
  const list = invites.data ?? []
  return (
    <div className="team-card team-admin-group" role="group" aria-label="Convites pendentes">
      <h3 className="team-section-title">Convites pendentes</h3>
      {invites.isError && <ErrorLine text={errText(invites.error)} />}
      {invites.isSuccess && list.length === 0 && <p className="team-admin-none">Nenhum convite pendente</p>}
      {list.length > 0 && (
        <ul className="team-admin-list">
          {list.map((i) => (
            <li key={i.id} className="team-admin-row">
              <div className="team-admin-who">
                <span className="team-admin-name">{i.email}</span>
                <span className="team-admin-sub">vale até {when(i.expires_at)}</span>
              </div>
              <Badge tone={i.role === 'admin' ? 'brand' : 'neutral'}>{i.role}</Badge>
              <Badge tone="warn">pendente</Badge>
              <div className="team-admin-act">
                {revoking === i.id ? (
                  <>
                    <span className="team-admin-confirm">Revogar convite de {i.email}?</span>
                    <Button variant="danger" size="sm" disabled={revoke.isPending} onClick={() => revoke.mutate(i.id, { onSuccess: () => setRevoking(null) })}>Confirmar revogação</Button>
                    <Button size="sm" disabled={revoke.isPending} onClick={() => pick(null)}>Voltar</Button>
                  </>
                ) : (
                  <Button size="sm" aria-label={`Revogar convite de ${i.email}`} disabled={revoke.isPending} onClick={() => pick(i.id)}>Revogar</Button>
                )}
              </div>
            </li>
          ))}
        </ul>
      )}
      <ErrorLine text={revoke.isError ? errText(revoke.error) : ''} />
    </div>
  )
}

const APPROVAL_ROLES: { id: ApprovalRole; label: string }[] = [
  { id: 'negocio', label: 'Negócio' }, { id: 'produto', label: 'Produto' }, { id: 'tecnologia', label: 'Tecnologia' },
]

// O link do convite mora no Admin: trocar de aba não pode perdê-lo, ele só aparece na criação.
function Members({ meId, link, setLink }: { meId: number; link: string; setLink: (v: string) => void }) {
  const qc = useQueryClient()
  const members = useMembers()
  const [email, setEmail] = useState('')
  const [role, setRole] = useState<'membro' | 'admin'>('membro')
  const [copy, setCopy] = useState<'' | 'ok' | 'fail'>('')
  const [error, setError] = useState('')
  const [removing, setRemoving] = useState<number | null>(null)
  const invite = useMutation({
    mutationFn: () => teamApi<{ link: string }>('/api/invites', { method: 'POST', body: { email, role } }),
    onSuccess: (r) => { setLink(r.link); setCopy(''); setError(''); setEmail(''); qc.invalidateQueries({ queryKey: ['invites'] }) },
    onError: (e) => { setLink(''); setError(errText(e)) },
  })
  const remove = useMutation({
    mutationFn: (id: number) => teamApi(`/api/members/${id}`, { method: 'DELETE' }),
    // O membro removido deixa de ser responsável pelos cards: o board também muda.
    onSuccess: () => { qc.invalidateQueries({ queryKey: ['members'] }); qc.invalidateQueries({ queryKey: ['cards'] }) },
  })
  // Papel de aprovação é separado de admin/membro: o servidor recebe o conjunto inteiro.
  const approval = useMutation({
    mutationFn: ({ id, roles }: { id: number; roles: ApprovalRole[] }) =>
      teamApi<Member>(`/api/members/${id}/approval-roles`, { method: 'PUT', body: { roles } }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['members'] }),
  })
  // Trocar de confirmação dá reset() (o erro vem da mutação); com a remoção
  // pendente, Voltar e os outros Remover ficam desabilitados.
  const pick = (id: number | null) => { remove.reset(); setRemoving(id) }
  const active = (members.data ?? []).filter((m: Member) => !m.removed_at)
  return (
    <div className="team-stack team-admin-tab">
      <Panel title="Membros" aria-label="Membros">
        <ul className="team-admin-list">
          {active.map((m) => (
            <li key={m.id} className="team-admin-row">
              <Avatar id={m.id} name={m.name} />
              <div className="team-admin-who">
                <span className="team-admin-name">{m.name}</span>
                <span className="team-admin-sub">{m.email}</span>
              </div>
              <Badge tone={m.role === 'admin' ? 'brand' : 'neutral'}>{m.role}</Badge>
              <fieldset className="team-admin-roles" disabled={approval.isPending}>
                <legend>Aprova por</legend>
                {APPROVAL_ROLES.map((r) => {
                  const atuais = m.approval_roles ?? []
                  return (
                    <label key={r.id}>
                      <input type="checkbox" checked={atuais.includes(r.id)} aria-label={`${r.label}: ${m.name}`}
                        onChange={(e) => approval.mutate({ id: m.id, roles: e.target.checked ? [...atuais, r.id] : atuais.filter((x) => x !== r.id) })} />
                      {r.label}
                    </label>
                  )
                })}
              </fieldset>
              <div className="team-admin-act">
                {/* O próprio admin não se remove (o servidor também recusa): outro admin faz isso. */}
                {m.id === meId ? (
                  <span className="team-muted">(você)</span>
                ) : removing === m.id ? (
                  <>
                    <span className="team-admin-confirm">Remover {m.name}?</span>
                    <Button variant="danger" size="sm" disabled={remove.isPending} onClick={() => remove.mutate(m.id, { onSuccess: () => setRemoving(null) })}>Confirmar remoção</Button>
                    <Button size="sm" disabled={remove.isPending} onClick={() => pick(null)}>Voltar</Button>
                  </>
                ) : (
                  <Button size="sm" aria-label={`Remover ${m.name}`} disabled={remove.isPending} onClick={() => pick(m.id)}>Remover</Button>
                )}
              </div>
            </li>
          ))}
        </ul>
        <p className="team-muted">"Aprova por" define em nome de qual área a pessoa decide as etapas do orquestrador. Não muda o que ela pode fazer no restante do time.</p>
        <ErrorLine text={remove.isError ? errText(remove.error) : approval.isError ? errText(approval.error) : ''} />
      </Panel>
      <div className="team-card team-admin-group" role="group" aria-label="Convidar">
        <h3 className="team-section-title">Convidar</h3>
        <div className="team-admin-form">
          <Field id="c-email" label="E-mail do convidado" wide>
            <input id="c-email" type="email" className="team-input" value={email} onChange={(e) => setEmail(e.target.value)} />
          </Field>
          <Field id="c-papel" label="Papel">
            <select id="c-papel" className="team-input" value={role} onChange={(e) => setRole(e.target.value as 'membro' | 'admin')}>
              <option value="membro">membro</option>
              <option value="admin">admin</option>
            </select>
          </Field>
          <Button variant="primary" icon={<IconPlus size={14} />} disabled={invite.isPending || email.trim() === ''} onClick={() => invite.mutate()}>Convidar</Button>
        </div>
        <ErrorLine text={error} />
        {link && (
          <div className="team-admin-link">
            <label className="team-field-label" htmlFor="c-link">Link do convite (vale 7 dias, uso único)</label>
            <input id="c-link" readOnly className="team-input team-mono" value={link} onFocus={(e) => e.currentTarget.select()} />
            <div className="team-actions">
              <Button size="sm" icon={<IconCopy size={13} />} onClick={async () => setCopy((await copyText(link)) ? 'ok' : 'fail')}>Copiar link</Button>
              <Button size="sm" variant="ghost" onClick={() => { setLink(''); setCopy('') }}>Dispensar link</Button>
              {copy === 'ok' && <span role="status" className="team-admin-ok">Copiado</span>}
              {copy === 'fail' && <span role="status" className="team-admin-warn">Não foi possível copiar; selecione o link acima.</span>}
            </div>
          </div>
        )}
      </div>
      <PendingInvites />
    </div>
  )
}

// Projeto: nome e repositório em texto (o repositório nunca vira link); edição envia só o que mudou.
function ProjectItem({ p }: { p: Project }) {
  const qc = useQueryClient()
  const [editing, setEditing] = useState(false)
  const [name, setName] = useState(p.name)
  const [repo, setRepo] = useState(p.repo_url)
  // O erro vem do estado da mutação e fechar dá reset() nela. Com o PATCH
  // pendente, Cancelar fica desabilitado: o reset() nunca descarta uma
  // requisição em andamento, e não há como reabrir e salvar por cima.
  const save = useMutation({
    mutationFn: () => {
      const body: Record<string, string> = {}
      if (name !== p.name) body.name = name
      if (repo !== p.repo_url) body.repo_url = repo
      return teamApi(`/api/projects/${p.id}`, { method: 'PATCH', body })
    },
    onSuccess: () => { qc.invalidateQueries({ queryKey: ['projects'] }) },
  })
  const close = () => { save.reset(); setEditing(false) }
  if (!editing) {
    return (
      <li className="team-admin-row">
        <div className="team-admin-who">
          <strong className="team-admin-name">{p.name}</strong>
          <span className="team-mono team-admin-sub">{p.repo_url}</span>
        </div>
        <div className="team-admin-act">
          <Button size="sm" aria-label={`Editar ${p.name}`} onClick={() => { setName(p.name); setRepo(p.repo_url); setEditing(true) }}>Editar</Button>
        </div>
      </li>
    )
  }
  const changed = name !== p.name || repo !== p.repo_url
  return (
    <li className="team-admin-row team-admin-row-edit">
      <div className="team-admin-form">
        <Field id={`pn-${p.id}`} label="Nome do projeto">
          <input id={`pn-${p.id}`} className="team-input" maxLength={120} value={name} onChange={(e) => setName(e.target.value)} />
        </Field>
        <Field id={`pr-${p.id}`} label="Repositório" wide>
          <input id={`pr-${p.id}`} className="team-input team-mono" maxLength={500} value={repo} onChange={(e) => setRepo(e.target.value)} />
        </Field>
      </div>
      <div className="team-actions">
        <Button variant="primary" size="sm" disabled={!changed || save.isPending} onClick={() => save.mutate(undefined, { onSuccess: close })}>Salvar projeto</Button>
        <Button size="sm" disabled={save.isPending} onClick={close}>Cancelar</Button>
      </div>
      <ErrorLine text={save.isError ? errText(save.error) : ''} />
    </li>
  )
}

function Projects() {
  const qc = useQueryClient()
  const projects = useProjects()
  const [name, setName] = useState('')
  const [repo, setRepo] = useState('')
  const [error, setError] = useState('')
  const create = useMutation({
    mutationFn: () => teamApi('/api/projects', { method: 'POST', body: { name, repo_url: repo } }),
    onSuccess: () => { setName(''); setRepo(''); setError(''); qc.invalidateQueries({ queryKey: ['projects'] }) },
    onError: (e) => setError(errText(e)),
  })
  return (
    <Panel title="Projetos" aria-label="Projetos" className="team-admin-tab">
      {projects.isSuccess && projects.data.length === 0 && <p className="team-admin-none">Nenhum projeto ainda.</p>}
      <ul className="team-admin-list">
        {(projects.data ?? []).map((p) => <ProjectItem key={`${p.id}-${p.name}-${p.repo_url}`} p={p} />)}
      </ul>
      <div className="team-admin-new">
        <h3 className="team-section-title">Novo projeto</h3>
        <div className="team-admin-form">
          <Field id="p-nome" label="Nome do novo projeto">
            <input id="p-nome" className="team-input" maxLength={120} value={name} onChange={(e) => setName(e.target.value)} />
          </Field>
          <Field id="p-repo" label="URL do repositório" wide>
            <input id="p-repo" className="team-input team-mono" maxLength={500} value={repo} onChange={(e) => setRepo(e.target.value)} />
          </Field>
          <Button variant="primary" icon={<IconPlus size={14} />} disabled={create.isPending || name.trim() === '' || repo.trim() === ''} onClick={() => create.mutate()}>
            Cadastrar projeto
          </Button>
        </div>
        <ErrorLine text={error} />
      </div>
    </Panel>
  )
}

// Dispositivos ligados ao servidor do time; revogar corta o acesso do Cockpit daquele membro.
function Devices() {
  const qc = useQueryClient()
  const devices = useQuery({ queryKey: ['devices'], queryFn: () => teamApi<Device[]>('/api/devices') })
  const [revoking, setRevoking] = useState<number | null>(null)
  const revoke = useMutation({
    mutationFn: (id: number) => teamApi(`/api/devices/${id}/revoke`, { method: 'POST' }),
    onSuccess: () => { qc.invalidateQueries({ queryKey: ['devices'] }) },
  })
  // Mesmo padrão dos membros: erro da mutação, reset() ao trocar, nada troca com a revogação pendente.
  const pick = (id: number | null) => { revoke.reset(); setRevoking(id) }
  const list = devices.data ?? []
  return (
    <Panel title="Dispositivos" aria-label="Dispositivos" className="team-admin-tab">
      {devices.isError && <ErrorLine text={errText(devices.error)} />}
      {devices.isSuccess && list.length === 0 && (
        <EmptyState icon={<IconDevice size={18} />} title="Nenhum dispositivo ligado.">O Cockpit de cada membro aparece aqui depois de ligado ao servidor do time.</EmptyState>
      )}
      <ul className="team-admin-list">
        {list.map((d) => (
          <li key={d.id} className={d.revoked_at ? 'team-admin-row team-admin-row-off' : 'team-admin-row'}>
            <Avatar id={d.member_id} name={d.member_name} />
            <div className="team-admin-who">
              <strong className="team-mono team-admin-name">{d.name}</strong>
              <span className="team-admin-sub">{d.member_name}</span>
            </div>
            <div className="team-admin-dates">
              <span>ligado em {when(d.created_at)}</span>
              <span>{d.last_seen_at ? `última notícia em ${when(d.last_seen_at)}` : 'sem notícia ainda'}</span>
            </div>
            <Badge tone={d.revoked_at ? 'err' : 'ok'}>{d.revoked_at ? 'revogado' : 'ativo'}</Badge>
            {!d.revoked_at && (
              <div className="team-admin-act">
                {revoking === d.id ? (
                  <>
                    <span className="team-admin-confirm">Revogar {d.name}?</span>
                    <Button variant="danger" size="sm" disabled={revoke.isPending} onClick={() => revoke.mutate(d.id, { onSuccess: () => setRevoking(null) })}>Confirmar revogação</Button>
                    <Button size="sm" disabled={revoke.isPending} onClick={() => pick(null)}>Voltar</Button>
                  </>
                ) : (
                  <Button size="sm" aria-label={`Revogar ${d.name}`} disabled={revoke.isPending} onClick={() => pick(d.id)}>Revogar</Button>
                )}
              </div>
            )}
          </li>
        ))}
      </ul>
      <ErrorLine text={revoke.isError ? errText(revoke.error) : ''} />
    </Panel>
  )
}

function SettingsForm({ initial }: { initial: TeamSettings }) {
  const qc = useQueryClient()
  const members = useMembers()
  const [name, setName] = useState(initial.name)
  const [prefix, setPrefix] = useState(initial.key_prefix)
  const [po, setPo] = useState(initial.po_member_id ?? null)
  const ativos = (members.data ?? []).filter((m) => !m.removed_at)
  // PO gravado que saiu do time vale "sem PO", como o select já mostra.
  const poAtivo = members.data && !ativos.some((m) => m.id === po) ? null : po
  const [tz, setTz] = useState(initial.timezone ?? 'America/Sao_Paulo')
  const [days, setDays] = useState(String(initial.sprint_days ?? 14))
  const [error, setError] = useState('')
  const [saved, setSaved] = useState(false)
  const edit = <T,>(set: (v: T) => void) => (v: T) => { set(v); setSaved(false) }
  const save = useMutation({
    mutationFn: () => teamApi('/api/settings', {
      method: 'PUT',
      body: { name, key_prefix: prefix, po_member_id: poAtivo, timezone: tz, sprint_days: Number(days) },
    }),
    onSuccess: () => { setError(''); setSaved(true); qc.invalidateQueries({ queryKey: ['settings'] }) },
    onError: (e) => { setSaved(false); setError(errText(e)) },
  })
  return (
    <Panel title="Configuração do time" aria-label="Configuração do time" className="team-admin-tab">
      <div className="team-admin-grid">
        <Field id="s-nome" label="Nome do time">
          <input id="s-nome" className="team-input" value={name} onChange={(e) => edit(setName)(e.target.value)} />
        </Field>
        <Field id="s-prefixo" label="Prefixo das chaves">
          <input id="s-prefixo" className="team-input team-mono" maxLength={6} value={prefix} onChange={(e) => edit(setPrefix)(e.target.value)} />
        </Field>
        <Field id="s-po" label="PO">
          <select id="s-po" className="team-input" value={poAtivo ?? ''} onChange={(e) => edit(setPo)(e.target.value === '' ? null : Number(e.target.value))}>
            <option value="">sem PO</option>
            {ativos.map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
          </select>
        </Field>
        <Field id="s-fuso" label="Fuso do time">
          <input id="s-fuso" className="team-input" value={tz} onChange={(e) => edit(setTz)(e.target.value)} />
        </Field>
        <Field id="s-dias" label="Duração do sprint (dias)">
          <input id="s-dias" type="number" min={1} max={60} className="team-input" value={days} onChange={(e) => edit(setDays)(e.target.value)} />
        </Field>
      </div>
      <ErrorLine text={error} />
      <div className="team-actions">
        <Button variant="primary" disabled={save.isPending} onClick={() => save.mutate()}>Salvar configurações</Button>
        {saved && <span role="status" className="team-admin-ok">Salvo</span>}
      </div>
    </Panel>
  )
}

function Settings() {
  const q = useSettings()
  if (q.isPending) return <p className="team-muted">Carregando…</p>
  if (q.isError) return <ErrorLine text={errText(q.error)} />
  return <SettingsForm initial={q.data} />
}

export function Admin() {
  const me = useMe()
  const [params, setParams] = useSearchParams()
  const [link, setLink] = useState('')
  if (me.isPending) return <p className="team-muted">Carregando…</p>
  const admin = me.data?.role === 'admin'
  const config = pode(me.data, 'configurar_time')
  if (!me.data || (!admin && !config)) return <ErrorLine text="Só administradores acessam esta página." />
  // Cada aba só existe para quem pode usá-la; ?aba= desconhecida ou sem permissão cai na primeira.
  const tabs: TabItem[] = []
  if (config) tabs.push({ id: 'geral', label: 'Geral', content: <Settings /> })
  if (admin) {
    tabs.push(
      { id: 'membros', label: 'Membros e convites', content: <Members meId={me.data.id} link={link} setLink={setLink} /> },
      { id: 'projetos', label: 'Projetos', content: <Projects /> },
      { id: 'dispositivos', label: 'Dispositivos', content: <Devices /> },
    )
  }
  const aba = tabs.find((t) => t.id === params.get('aba'))?.id ?? tabs[0].id
  function setAba(id: string) {
    const next = new URLSearchParams(params)
    if (id === tabs[0].id) next.delete('aba')
    else next.set('aba', id)
    setParams(next, { replace: true })
  }
  return (
    <div className="team-page team-admin">
      <div className="team-page-head">
        <div>
          <h1 className="team-page-title">Time</h1>
          <p className="team-page-sub">Configuração, pessoas, projetos e dispositivos do time.</p>
        </div>
      </div>
      <Tabs keepMounted label="Seções do time" tabs={tabs} value={aba} onChange={setAba} />
    </div>
  )
}
