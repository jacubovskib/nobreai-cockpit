import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { errText, teamApi } from '../api'
import { copyText } from '../clipboard'
import { useMe, useMembers, useProjects, useSettings } from '../queries'
import type { TeamSettings } from '../queries'
import type { Device, Member, PendingInvite, Project } from '../types'
import { ErrorLine, btn, btnPrimary, input, label, panel, pode, when } from '../ui'

const row = { display: 'flex', gap: 10, alignItems: 'center', flexWrap: 'wrap' } as const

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
    <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }} role="group" aria-label="Convites pendentes">
      <h3 style={{ fontSize: 14, margin: 0 }}>Convites pendentes</h3>
      {invites.isError && <ErrorLine text={errText(invites.error)} />}
      {invites.isSuccess && list.length === 0 && <p style={{ margin: 0, color: 'var(--text-2)' }}>Nenhum convite pendente</p>}
      <ul style={{ margin: 0, padding: 0, display: 'flex', flexDirection: 'column', gap: 8 }}>
        {list.map((i) => (
          <li key={i.id} style={{ ...row, listStyle: 'none' }}>
            <span>{i.email}</span>
            <span className="badge">{i.role}</span>
            <span style={{ color: 'var(--text-2)' }}>vale até {when(i.expires_at)}</span>
            {revoking === i.id ? (
              <>
                <span>Revogar convite de {i.email}?</span>
                <button type="button" style={btnPrimary} disabled={revoke.isPending} onClick={() => revoke.mutate(i.id, { onSuccess: () => setRevoking(null) })}>Confirmar revogação</button>
                <button type="button" style={btn} disabled={revoke.isPending} onClick={() => pick(null)}>Voltar</button>
              </>
            ) : (
              <button type="button" style={btn} aria-label={`Revogar convite de ${i.email}`} disabled={revoke.isPending} onClick={() => pick(i.id)}>Revogar</button>
            )}
          </li>
        ))}
      </ul>
      <ErrorLine text={revoke.isError ? errText(revoke.error) : ''} />
    </div>
  )
}

function Members({ meId }: { meId: number }) {
  const qc = useQueryClient()
  const members = useMembers()
  const [email, setEmail] = useState('')
  const [role, setRole] = useState<'membro' | 'admin'>('membro')
  const [link, setLink] = useState('')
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
  // Trocar de confirmação dá reset() (o erro vem da mutação); com a remoção
  // pendente, Voltar e os outros Remover ficam desabilitados.
  const pick = (id: number | null) => { remove.reset(); setRemoving(id) }
  const active = (members.data ?? []).filter((m: Member) => !m.removed_at)
  return (
    <section style={panel} aria-label="Membros">
      <h2 style={{ fontSize: 15 }}>Membros</h2>
      <ul style={{ margin: 0, padding: 0, display: 'flex', flexDirection: 'column', gap: 8 }}>
        {active.map((m) => (
          <li key={m.id} style={{ ...row, listStyle: 'none' }}>
            <span>{m.name} <span style={{ color: 'var(--text-2)' }}>({m.email})</span></span>
            <span className="badge">{m.role}</span>
            {/* O próprio admin não se remove (o servidor também recusa): outro admin faz isso. */}
            {m.id === meId ? (
              <span style={{ color: 'var(--text-2)' }}>(você)</span>
            ) : removing === m.id ? (
              <>
                <span>Remover {m.name}?</span>
                <button type="button" style={btnPrimary} disabled={remove.isPending} onClick={() => remove.mutate(m.id, { onSuccess: () => setRemoving(null) })}>Confirmar remoção</button>
                <button type="button" style={btn} disabled={remove.isPending} onClick={() => pick(null)}>Voltar</button>
              </>
            ) : (
              <button type="button" style={btn} aria-label={`Remover ${m.name}`} disabled={remove.isPending} onClick={() => pick(m.id)}>Remover</button>
            )}
          </li>
        ))}
      </ul>
      <ErrorLine text={remove.isError ? errText(remove.error) : ''} />
      <label style={label} htmlFor="c-email">E-mail do convidado</label>
      <input id="c-email" type="email" style={input} value={email} onChange={(e) => setEmail(e.target.value)} />
      <label style={label} htmlFor="c-papel">Papel</label>
      <select id="c-papel" style={input} value={role} onChange={(e) => setRole(e.target.value as 'membro' | 'admin')}>
        <option value="membro">membro</option>
        <option value="admin">admin</option>
      </select>
      <button type="button" style={{ ...btnPrimary, alignSelf: 'flex-start' }} disabled={invite.isPending || email.trim() === ''} onClick={() => invite.mutate()}>Convidar</button>
      <ErrorLine text={error} />
      {link && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
          <label style={label} htmlFor="c-link">Link do convite (vale 7 dias, uso único)</label>
          <input id="c-link" readOnly style={input} value={link} onFocus={(e) => e.currentTarget.select()} />
          <div style={row}>
            <button type="button" style={btn} onClick={async () => setCopy((await copyText(link)) ? 'ok' : 'fail')}>Copiar link</button>
            <button type="button" style={btn} onClick={() => { setLink(''); setCopy('') }}>Dispensar link</button>
            {copy === 'ok' && <span role="status" style={{ color: 'var(--ok)' }}>Copiado</span>}
            {copy === 'fail' && <span role="status" style={{ color: 'var(--warn)' }}>Não foi possível copiar; selecione o link acima.</span>}
          </div>
        </div>
      )}
      <PendingInvites />
    </section>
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
      <li style={{ ...row, listStyle: 'none' }}>
        <strong>{p.name}</strong>
        <span className="mono" style={{ color: 'var(--text-2)' }}>{p.repo_url}</span>
        <button type="button" style={btn} aria-label={`Editar ${p.name}`} onClick={() => { setName(p.name); setRepo(p.repo_url); setEditing(true) }}>Editar</button>
      </li>
    )
  }
  const changed = name !== p.name || repo !== p.repo_url
  return (
    <li style={{ listStyle: 'none', display: 'flex', flexDirection: 'column', gap: 6 }}>
      <label style={label} htmlFor={`pn-${p.id}`}>Nome do projeto</label>
      <input id={`pn-${p.id}`} style={input} maxLength={120} value={name} onChange={(e) => setName(e.target.value)} />
      <label style={label} htmlFor={`pr-${p.id}`}>Repositório</label>
      <input id={`pr-${p.id}`} style={input} maxLength={500} value={repo} onChange={(e) => setRepo(e.target.value)} />
      <div style={row}>
        <button type="button" style={btnPrimary} disabled={!changed || save.isPending} onClick={() => save.mutate(undefined, { onSuccess: close })}>Salvar projeto</button>
        <button type="button" style={btn} disabled={save.isPending} onClick={close}>Cancelar</button>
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
    <section style={panel} aria-label="Projetos">
      <h2 style={{ fontSize: 15 }}>Projetos</h2>
      {projects.isSuccess && projects.data.length === 0 && <p style={{ margin: 0, color: 'var(--text-2)' }}>Nenhum projeto ainda.</p>}
      <ul style={{ margin: 0, padding: 0, display: 'flex', flexDirection: 'column', gap: 10 }}>
        {(projects.data ?? []).map((p) => <ProjectItem key={`${p.id}-${p.name}-${p.repo_url}`} p={p} />)}
      </ul>
      <label style={label} htmlFor="p-nome">Nome do novo projeto</label>
      <input id="p-nome" style={input} maxLength={120} value={name} onChange={(e) => setName(e.target.value)} />
      <label style={label} htmlFor="p-repo">URL do repositório</label>
      <input id="p-repo" style={input} maxLength={500} value={repo} onChange={(e) => setRepo(e.target.value)} />
      <ErrorLine text={error} />
      <button type="button" style={{ ...btnPrimary, alignSelf: 'flex-start' }} disabled={create.isPending || name.trim() === '' || repo.trim() === ''} onClick={() => create.mutate()}>
        Cadastrar projeto
      </button>
    </section>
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
    <section style={panel} aria-label="Dispositivos">
      <h2 style={{ fontSize: 15 }}>Dispositivos</h2>
      {devices.isError && <ErrorLine text={errText(devices.error)} />}
      {devices.isSuccess && list.length === 0 && <p style={{ margin: 0, color: 'var(--text-2)' }}>Nenhum dispositivo ligado.</p>}
      <ul style={{ margin: 0, padding: 0, display: 'flex', flexDirection: 'column', gap: 8 }}>
        {list.map((d) => (
          <li key={d.id} style={{ ...row, listStyle: 'none' }}>
            <span>{d.member_name}</span>
            <strong>{d.name}</strong>
            <span style={{ color: 'var(--text-2)' }}>ligado em {when(d.created_at)}</span>
            <span style={{ color: 'var(--text-2)' }}>{d.last_seen_at ? `última notícia em ${when(d.last_seen_at)}` : 'sem notícia ainda'}</span>
            <span className="badge">{d.revoked_at ? 'revogado' : 'ativo'}</span>
            {!d.revoked_at && (revoking === d.id ? (
              <>
                <span>Revogar {d.name}?</span>
                <button type="button" style={btnPrimary} disabled={revoke.isPending} onClick={() => revoke.mutate(d.id, { onSuccess: () => setRevoking(null) })}>Confirmar revogação</button>
                <button type="button" style={btn} disabled={revoke.isPending} onClick={() => pick(null)}>Voltar</button>
              </>
            ) : (
              <button type="button" style={btn} aria-label={`Revogar ${d.name}`} disabled={revoke.isPending} onClick={() => pick(d.id)}>Revogar</button>
            ))}
          </li>
        ))}
      </ul>
      <ErrorLine text={revoke.isError ? errText(revoke.error) : ''} />
    </section>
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
    <section style={panel} aria-label="Configuração do time">
      <h2 style={{ fontSize: 15 }}>Configuração do time</h2>
      <label style={label} htmlFor="s-nome">Nome do time</label>
      <input id="s-nome" style={input} value={name} onChange={(e) => edit(setName)(e.target.value)} />
      <label style={label} htmlFor="s-prefixo">Prefixo das chaves</label>
      <input id="s-prefixo" style={input} maxLength={6} value={prefix} onChange={(e) => edit(setPrefix)(e.target.value)} />
      <label style={label} htmlFor="s-po">PO</label>
      <select id="s-po" style={input} value={poAtivo ?? ''} onChange={(e) => edit(setPo)(e.target.value === '' ? null : Number(e.target.value))}>
        <option value="">sem PO</option>
        {ativos.map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
      </select>
      <label style={label} htmlFor="s-fuso">Fuso do time</label>
      <input id="s-fuso" style={input} value={tz} onChange={(e) => edit(setTz)(e.target.value)} />
      <label style={label} htmlFor="s-dias">Duração do sprint (dias)</label>
      <input id="s-dias" type="number" min={1} max={60} style={input} value={days} onChange={(e) => edit(setDays)(e.target.value)} />
      <ErrorLine text={error} />
      <div style={row}>
        <button type="button" style={{ ...btnPrimary, alignSelf: 'flex-start' }} disabled={save.isPending} onClick={() => save.mutate()}>Salvar configurações</button>
        {saved && <span role="status" style={{ color: 'var(--ok)' }}>Salvo</span>}
      </div>
    </section>
  )
}

function Settings() {
  const q = useSettings()
  if (q.isPending) return <p style={{ color: 'var(--text-2)' }}>Carregando…</p>
  if (q.isError) return <ErrorLine text={errText(q.error)} />
  return <SettingsForm initial={q.data} />
}

export function Admin() {
  const me = useMe()
  if (me.isPending) return <p style={{ color: 'var(--text-2)' }}>Carregando…</p>
  const admin = me.data?.role === 'admin'
  const config = pode(me.data, 'configurar_time')
  if (!me.data || (!admin && !config)) return <ErrorLine text="Só administradores acessam esta página." />
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16, maxWidth: 820 }}>
      <h1 style={{ fontSize: 22 }}>Time</h1>
      {config && <Settings />}
      {admin && (
        <>
          <Members meId={me.data.id} />
          <Projects />
          <Devices />
        </>
      )}
    </div>
  )
}
