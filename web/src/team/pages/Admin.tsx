import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { errText, teamApi } from '../api'
import { copyText } from '../clipboard'
import { useMe, useMembers, useProjects } from '../queries'
import type { Member, Project } from '../types'
import { ErrorLine, btn, btnPrimary, input, label, panel } from '../ui'

const row = { display: 'flex', gap: 10, alignItems: 'center', flexWrap: 'wrap' } as const

function Members() {
  const qc = useQueryClient()
  const members = useMembers()
  const [email, setEmail] = useState('')
  const [role, setRole] = useState<'membro' | 'admin'>('membro')
  const [link, setLink] = useState('')
  const [copy, setCopy] = useState<'' | 'ok' | 'fail'>('')
  const [error, setError] = useState('')
  const [removing, setRemoving] = useState<number | null>(null)
  const [removeError, setRemoveError] = useState('')
  const invite = useMutation({
    mutationFn: () => teamApi<{ link: string }>('/api/invites', { method: 'POST', body: { email, role } }),
    onSuccess: (r) => { setLink(r.link); setCopy(''); setError(''); setEmail('') },
    onError: (e) => { setLink(''); setError(errText(e)) },
  })
  const remove = useMutation({
    mutationFn: (id: number) => teamApi(`/api/members/${id}`, { method: 'DELETE' }),
    // O membro removido deixa de ser responsável pelos cards: o board também muda.
    onSuccess: () => { setRemoving(null); setRemoveError(''); qc.invalidateQueries({ queryKey: ['members'] }); qc.invalidateQueries({ queryKey: ['cards'] }) },
    onError: (e) => setRemoveError(errText(e)),
  })
  const active = (members.data ?? []).filter((m: Member) => !m.removed_at)
  return (
    <section style={panel} aria-label="Membros">
      <h2 style={{ fontSize: 15 }}>Membros</h2>
      <ul style={{ margin: 0, padding: 0, display: 'flex', flexDirection: 'column', gap: 8 }}>
        {active.map((m) => (
          <li key={m.id} style={{ ...row, listStyle: 'none' }}>
            <span>{m.name} <span style={{ color: 'var(--text-2)' }}>({m.email})</span></span>
            <span className="badge">{m.role}</span>
            {removing === m.id ? (
              <>
                <span>Remover {m.name}?</span>
                <button type="button" style={btnPrimary} disabled={remove.isPending} onClick={() => remove.mutate(m.id)}>Confirmar remoção</button>
                <button type="button" style={btn} onClick={() => { setRemoving(null); setRemoveError('') }}>Voltar</button>
              </>
            ) : (
              <button type="button" style={btn} aria-label={`Remover ${m.name}`} onClick={() => { setRemoving(m.id); setRemoveError('') }}>Remover</button>
            )}
          </li>
        ))}
      </ul>
      <ErrorLine text={removeError} />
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
            {copy === 'ok' && <span role="status" style={{ color: 'var(--ok)' }}>Copiado</span>}
            {copy === 'fail' && <span role="status" style={{ color: 'var(--warn)' }}>Não foi possível copiar; selecione o link acima.</span>}
          </div>
        </div>
      )}
    </section>
  )
}

// Projeto: nome e repositório em texto (o repositório nunca vira link); edição envia só o que mudou.
function ProjectItem({ p }: { p: Project }) {
  const qc = useQueryClient()
  const [editing, setEditing] = useState(false)
  const [name, setName] = useState(p.name)
  const [repo, setRepo] = useState(p.repo_url)
  const [error, setError] = useState('')
  const save = useMutation({
    mutationFn: () => {
      const body: Record<string, string> = {}
      if (name !== p.name) body.name = name
      if (repo !== p.repo_url) body.repo_url = repo
      return teamApi(`/api/projects/${p.id}`, { method: 'PATCH', body })
    },
    onSuccess: () => { setEditing(false); setError(''); qc.invalidateQueries({ queryKey: ['projects'] }) },
    onError: (e) => setError(errText(e)),
  })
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
        <button type="button" style={btnPrimary} disabled={!changed || save.isPending} onClick={() => save.mutate()}>Salvar projeto</button>
        <button type="button" style={btn} onClick={() => { setEditing(false); setError('') }}>Cancelar</button>
      </div>
      <ErrorLine text={error} />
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

function SettingsForm({ initial }: { initial: { name: string; key_prefix: string } }) {
  const qc = useQueryClient()
  const [name, setName] = useState(initial.name)
  const [prefix, setPrefix] = useState(initial.key_prefix)
  const [error, setError] = useState('')
  const [saved, setSaved] = useState(false)
  const save = useMutation({
    mutationFn: () => teamApi('/api/settings', { method: 'PUT', body: { name, key_prefix: prefix } }),
    onSuccess: () => { setError(''); setSaved(true); qc.invalidateQueries({ queryKey: ['settings'] }) },
    onError: (e) => { setSaved(false); setError(errText(e)) },
  })
  return (
    <section style={panel} aria-label="Configurações do time">
      <h2 style={{ fontSize: 15 }}>Configurações do time</h2>
      <label style={label} htmlFor="s-nome">Nome do time</label>
      <input id="s-nome" style={input} value={name} onChange={(e) => { setName(e.target.value); setSaved(false) }} />
      <label style={label} htmlFor="s-prefixo">Prefixo das chaves</label>
      <input id="s-prefixo" style={input} maxLength={6} value={prefix} onChange={(e) => { setPrefix(e.target.value); setSaved(false) }} />
      <ErrorLine text={error} />
      <div style={row}>
        <button type="button" style={{ ...btnPrimary, alignSelf: 'flex-start' }} disabled={save.isPending} onClick={() => save.mutate()}>Salvar configurações</button>
        {saved && <span role="status" style={{ color: 'var(--ok)' }}>Salvo</span>}
      </div>
    </section>
  )
}

function Settings() {
  const q = useQuery({ queryKey: ['settings'], queryFn: () => teamApi<{ name: string; key_prefix: string }>('/api/settings') })
  if (q.isPending) return <p style={{ color: 'var(--text-2)' }}>Carregando…</p>
  if (q.isError) return <ErrorLine text={errText(q.error)} />
  return <SettingsForm initial={q.data} />
}

export function Admin() {
  const me = useMe()
  if (me.isPending) return <p style={{ color: 'var(--text-2)' }}>Carregando…</p>
  if (me.data?.role !== 'admin') return <ErrorLine text="Só administradores acessam esta página." />
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16, maxWidth: 820 }}>
      <h1 style={{ fontSize: 22 }}>Time</h1>
      <Settings />
      <Members />
      <Projects />
    </div>
  )
}
