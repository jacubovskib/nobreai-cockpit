import { useState, type CSSProperties, type FormEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { del, post } from '../../api/client'
import { useProjects } from '../../api/queries'
import type { Project } from '../../api/types'
import {
  count, interestKind, interestName, interestText, pagesText, siteHost, sweepStatus,
  useKnowledgeInterests, useKnowledgePages, useKnowledgeSpaces, useKnowledgeStatus, useKnowledgeSweeps,
  type KnowledgeInterest, type KnowledgeSweep,
} from '../../api/knowledge'
import { displayName, useProjectFilter } from '../../app/project'
import { ErrorLine, btn, btnPrimary, h2, input, muted, panel } from '../card/shared'

const field: CSSProperties = { display: 'flex', flexDirection: 'column', gap: 6, fontSize: 13, color: 'var(--text-2)' }
const list: CSSProperties = { listStyle: 'none', margin: 0, padding: 0, display: 'flex', flexDirection: 'column', gap: 8 }
const row: CSSProperties = { display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 10, padding: 12, borderRadius: 8, border: '1px solid var(--border)' }
const bar: CSSProperties = { display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }

const plural = (n: number, one: string, many: string) => `${count(n)} ${n === 1 ? one : many}`

// leaveText: a confirmação de Tirar, com a contagem do dry_run.
function leaveText(n: number): string {
  if (n === 0) return 'Nenhuma página sai da curadoria'
  return n === 1 ? '1 página sai da curadoria' : `${count(n)} páginas saem da curadoria`
}

const when = (at: string) => new Date(at).toLocaleString('pt-BR', { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' })

// sweepLine: uma atualização numa linha, sem a palavra do código.
function sweepLine(sw: KnowledgeSweep, items: KnowledgeInterest[]): string {
  const it = items.find((i) => String(i.id) === sw.scope)
  // Sem o item na lista, ele já saiu da base.
  const scope = sw.scope === '' ? 'tudo' : it ? interestText(it) : 'algo que já saiu da base'
  const head = `${when(sw.finished_at ?? sw.started_at)} · ${sweepStatus(sw.status)} · ${scope}`
  if (sw.status === 'rodando') return head
  return [
    head, plural(sw.checked, 'conferida', 'conferidas'), plural(sw.fetched, 'lida', 'lidas'), plural(sw.added, 'nova', 'novas'),
    plural(sw.updated, 'atualizada', 'atualizadas'), `${count(sw.to_review)} para revisar`, plural(sw.removed, 'saiu', 'saíram'),
  ].join(' · ')
}

function scopeName(projectId: number | null, projects: Project[]): string {
  if (projectId == null) return 'todos os projetos'
  const p = projects.find((x) => x.id === projectId)
  return p ? displayName(p, projects) : `projeto ${projectId}`
}

// useRefresh relê o Second Brain depois de uma mudança da Base. Os espaços e
// a busca por título ficam de fora sozinhos (staleTime 'static' em
// api/knowledge.ts).
function useRefresh() {
  const qc = useQueryClient()
  return () => qc.invalidateQueries({ queryKey: ['knowledge'] })
}

// ---- Itens ----
function InterestRow({ it, projects, reading }: { it: KnowledgeInterest; projects: Project[]; reading: boolean }) {
  const refresh = useRefresh()
  const [leaving, setLeaving] = useState<number | null>(null)
  const dry = useMutation({
    mutationFn: () => del<{ pages: number }>(`/api/knowledge/interests/${it.id}?dry_run=1`),
    onSuccess: (r) => setLeaving(r.pages),
  })
  const remove = useMutation({ mutationFn: () => del<{ pages: number }>(`/api/knowledge/interests/${it.id}`), onSuccess: refresh })
  const name = interestName(it)
  return (
    <li style={row}>
      <div style={{ flex: 1, minWidth: 220, display: 'flex', flexDirection: 'column', gap: 4 }}>
        <div style={bar}>
          <span className="badge">{interestKind(it)}</span>
          <strong>{name}</strong>
        </div>
        <span style={muted}>{scopeName(it.project_id, projects)} · {pagesText(it.page_count)}</span>
        {it.over_limit > 0 && (
          <span style={{ ...muted, color: 'var(--warn)' }}>{`limite: ${count(it.page_count)} de ${count(it.page_count + it.over_limit)} páginas`}</span>
        )}
        {reading && <span role="status" style={muted}>lendo agora…</span>}
        {it.last_error && <span style={{ ...muted, color: 'var(--warn)' }}>{it.last_error}</span>}
      </div>
      {leaving === null ? (
        <button type="button" style={btn} aria-label={`Tirar ${name} da base`} disabled={dry.isPending} onClick={() => dry.mutate()}>Tirar</button>
      ) : (
        <div style={bar}>
          <span role="status">{leaveText(leaving)}</span>
          {/* O foco vai para a confirmação: o botão Tirar acabou de sumir. */}
          <button type="button" style={btnPrimary} autoFocus disabled={remove.isPending} onClick={() => remove.mutate()}>Tirar da base</button>
          <button type="button" style={btn} onClick={() => { setLeaving(null); remove.reset() }}>Cancelar</button>
        </div>
      )}
      <div style={{ flexBasis: '100%' }}><ErrorLine error={dry.error ?? remove.error} /></div>
    </li>
  )
}

// ---- Adicionar ----
type Form = 'espaco' | 'arvore' | 'label' | 'link'
const FORMS: [Form, string][] = [['espaco', 'Espaço'], ['arvore', 'Página com as filhas'], ['label', 'Label'], ['link', 'Colar link']]
const isLink = (s: string) => /^https?:\/\//i.test(s.trim())

interface AddBody { kind?: string; value?: string; title?: string; space_key?: string; link?: string; project_id: number | null }

function AddForm({ onDone }: { onDone: () => void }) {
  const refresh = useRefresh()
  const projects = useProjects().data ?? []
  const { projectId, project } = useProjectFilter()
  const [form, setForm] = useState<Form>('espaco')
  const [space, setSpace] = useState('')
  const [page, setPage] = useState('')
  const [searched, setSearched] = useState('')
  const [label, setLabel] = useState('')
  const [labelSpace, setLabelSpace] = useState('')
  const [link, setLink] = useState('')
  const spaces = useKnowledgeSpaces(form === 'espaco')
  const pages = useKnowledgePages(form === 'arvore' ? searched : '')
  const add = useMutation({
    mutationFn: (b: AddBody) => post('/api/knowledge/interests', b),
    onSuccess: async () => { await refresh(); onDone() },
  })
  const scoped = (b: Omit<AddBody, 'project_id'>): AddBody => ({ ...b, project_id: projectId })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    switch (form) {
      case 'espaco': {
        const s = spaces.data?.find((x) => x.key === space)
        if (s) add.mutate(scoped({ kind: 'espaco', value: s.key, title: s.name }))
        return
      }
      case 'arvore':
        if (isLink(page)) add.mutate(scoped({ kind: 'arvore', link: page.trim() }))
        // O mesmo título de novo busca de novo (a busca não se renova sozinha).
        else if (page.trim() === searched) void pages.refetch()
        else setSearched(page.trim())
        return
      case 'label':
        if (label.trim()) add.mutate(scoped({ kind: 'label', value: label.trim(), space_key: labelSpace.trim() }))
        return
      case 'link':
        if (link.trim()) add.mutate(scoped({ link: link.trim() }))
    }
  }
  const ready = form === 'espaco' ? space !== '' : form === 'arvore' ? page.trim() !== '' : form === 'label' ? label.trim() !== '' : link.trim() !== ''
  const searching = form === 'arvore' && !isLink(page)
  return (
    <form onSubmit={submit} aria-label="Adicionar à base" style={{ ...panel, background: 'var(--bg)', padding: 14 }}>
      <fieldset style={{ border: 0, margin: 0, padding: 0, display: 'flex', flexWrap: 'wrap', gap: 14 }}>
        <legend style={{ ...muted, marginBottom: 8 }}>O que entra</legend>
        {FORMS.map(([id, text]) => (
          <label key={id} style={{ display: 'inline-flex', alignItems: 'center', gap: 6, minHeight: 32 }}>
            <input type="radio" name="forma" checked={form === id} onChange={() => { setForm(id); add.reset() }} />
            {text}
          </label>
        ))}
      </fieldset>
      {form === 'espaco' && (
        <>
          <label style={field}>Espaço
            <select style={input} value={space} onChange={(e) => setSpace(e.target.value)} disabled={!spaces.data}>
              <option value="">{spaces.isPending ? 'Carregando os espaços…' : 'Escolha um espaço'}</option>
              {(spaces.data ?? []).map((s) => <option key={s.key} value={s.key}>{`${s.key} · ${s.name}`}</option>)}
            </select>
          </label>
          <ErrorLine error={spaces.error} />
        </>
      )}
      {form === 'arvore' && (
        <>
          <label style={field}>Link ou título da página
            <input style={input} value={page} onChange={(e) => setPage(e.target.value)} placeholder="https://… ou o título" />
          </label>
          {searching && searched !== '' && pages.isFetching && <p style={{ ...muted, margin: 0 }}>Buscando no Confluence…</p>}
          {searching && pages.data && pages.data.length === 0 && <p style={{ ...muted, margin: 0 }}>Nenhuma página com esse título.</p>}
          {searching && pages.data && pages.data.length > 0 && (
            <ul aria-label="Páginas encontradas" style={list}>
              {pages.data.map((p) => {
                const text = p.space_key ? `${p.title} (${p.space_key})` : p.title
                return (
                  <li key={p.id} style={{ ...bar, justifyContent: 'space-between' }}>
                    <span>{text}</span>
                    <button type="button" style={btn} aria-label={`Escolher ${text}`} disabled={add.isPending}
                      onClick={() => add.mutate(scoped({ kind: 'arvore', value: p.id, title: p.title }))}>Escolher</button>
                  </li>
                )
              })}
            </ul>
          )}
          <ErrorLine error={pages.error} />
        </>
      )}
      {form === 'label' && (
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 12 }}>
          <label style={field}>Label
            <input style={input} value={label} onChange={(e) => setLabel(e.target.value)} />
          </label>
          <label style={field}>Espaço (opcional)
            <input style={{ ...input, width: 140 }} value={labelSpace} onChange={(e) => setLabelSpace(e.target.value)} placeholder="ENG" />
          </label>
        </div>
      )}
      {form === 'link' && (
        <label style={field}>Link da página
          <input style={input} value={link} onChange={(e) => setLink(e.target.value)} placeholder="https://…/wiki/spaces/…/pages/…" />
        </label>
      )}
      <p style={{ ...muted, margin: 0 }}>{`Vale para ${project ? displayName(project, projects) : 'todos os projetos'}. O filtro de projeto do topo escolhe.`}</p>
      <div style={bar}>
        <button type="submit" style={btnPrimary} disabled={!ready || add.isPending}>{searching ? 'Buscar' : 'Adicionar à base'}</button>
        <button type="button" style={btn} onClick={onDone}>Cancelar</button>
      </div>
      <ErrorLine error={add.error} />
    </form>
  )
}

// ---- Atualizações ----
function Updates({ items }: { items: KnowledgeInterest[] }) {
  const refresh = useRefresh()
  const sweeps = useKnowledgeSweeps()
  const status = useKnowledgeStatus()
  const now = useMutation({ mutationFn: () => post<KnowledgeSweep>('/api/knowledge/sweeps'), onSuccess: refresh })
  const log = sweeps.data ?? []
  const last = status.data?.last_sweep ?? log[0] ?? null
  return (
    <section aria-labelledby="kb-upd" style={panel}>
      <div style={{ ...bar, justifyContent: 'space-between', alignItems: 'flex-start' }}>
        <div>
          <h2 id="kb-upd" style={h2}>Atualizações</h2>
          <p style={{ ...muted, margin: '4px 0 0' }}>O Cockpit confere a base no Confluence de tempos em tempos; o intervalo fica em Configuração, Second Brain.</p>
        </div>
        <button type="button" style={btn} disabled={now.isPending} onClick={() => now.mutate()}>Atualizar agora</button>
      </div>
      <ErrorLine error={now.error} />
      {last ? (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
          <span>Última: {sweepLine(last, items)}</span>
          {last.error && <span style={{ ...muted, color: 'var(--warn)' }}>{last.error}</span>}
        </div>
      ) : (
        <p style={{ ...muted, margin: 0 }}>Nenhuma atualização ainda.</p>
      )}
      <ErrorLine error={sweeps.error} />
      {log.length > 0 && (
        <details>
          <summary style={{ cursor: 'pointer', minHeight: 32 }}>{`Registro das ${count(log.length)} últimas`}</summary>
          <ul aria-label="Registro das atualizações" style={{ ...list, gap: 4, marginTop: 8, fontSize: 13 }}>
            {log.map((sw) => (
              <li key={sw.id}>
                {sweepLine(sw, items)}
                {sw.error && <span style={{ color: 'var(--warn)' }}>{` · ${sw.error}`}</span>}
              </li>
            ))}
          </ul>
        </details>
      )}
    </section>
  )
}

// ---- Apagar ----
function Wipe() {
  const refresh = useRefresh()
  const status = useKnowledgeStatus()
  const host = siteHost(status.data?.connection.site ?? '')
  const [typed, setTyped] = useState('')
  const wipe = useMutation({
    mutationFn: () => del(`/api/knowledge?confirm=${encodeURIComponent(typed.trim())}`),
    onSuccess: async () => { setTyped(''); await refresh() },
  })
  // Enquanto o estado não chega, ou com o estado em erro e sem site, não há o
  // que conferir: o botão fica desligado. Com o estado lido e sem site (depois
  // do logout), quem confere é o daemon: o 400 aparece na linha de erro.
  const unknown = status.isPending || (status.isError && host === '')
  const ok = !unknown && typed.trim() !== '' && (host === '' || siteHost(typed) === host)
  return (
    <section aria-labelledby="kb-wipe" style={panel}>
      <h2 id="kb-wipe" style={h2}>Apagar a curadoria</h2>
      <p style={{ ...muted, margin: 0 }}>
        Apaga desta máquina todas as páginas, os blocos, a base, o registro das atualizações e as perguntas. O login no Confluence fica; para sair, rode <code className="mono">nobre conhecimento logout</code> no terminal.
      </p>
      <div style={{ ...bar, alignItems: 'flex-end' }}>
        <label style={field}>Digite o site para confirmar
          <input style={{ ...input, width: 280 }} value={typed} placeholder={host || 'empresa.atlassian.net'} onChange={(e) => { setTyped(e.target.value); wipe.reset() }} />
        </label>
        <button type="button" style={btn} disabled={!ok || wipe.isPending} onClick={() => wipe.mutate()}>Apagar a curadoria</button>
      </div>
      {wipe.isSuccess && <span role="status" style={{ ...muted, color: 'var(--ok)' }}>Curadoria apagada.</span>}
      <ErrorLine error={wipe.error} />
    </section>
  )
}

// ---- Ajuda ----
function Help() {
  return (
    <section aria-labelledby="kb-help" style={panel}>
      <h2 id="kb-help" style={h2}>O que fica nesta máquina</h2>
      <ul style={{ margin: 0, paddingLeft: 18, display: 'flex', flexDirection: 'column', gap: 6, fontSize: 13, color: 'var(--text-2)' }}>
        <li>A curadoria (páginas, blocos, a base e as perguntas) fica no banco local do Cockpit, e o login fica num arquivo que só você lê. Nada disso vai para o servidor do time.</li>
        <li>O <code className="mono">make uninstall</code> não apaga o banco nem o <code className="mono">confluence.json</code>. Para tirar tudo: <strong>Apagar a curadoria</strong>, acima, e <code className="mono">nobre conhecimento logout</code>.</li>
        <li>O Cockpit não controla o MCP da Atlassian que o seu agente tenha por conta própria: o que o agente lê por ele não passa pela curadoria.</li>
      </ul>
    </section>
  )
}

// A tela Base do Second Brain: os itens da base e os links colados, o
// formulário de Adicionar, as atualizações, Apagar a curadoria e a ajuda.
export function Base() {
  const { ids } = useProjectFilter()
  const interests = useKnowledgeInterests()
  const sweeps = useKnowledgeSweeps()
  const projects = useProjects().data ?? []
  const [adding, setAdding] = useState(false)
  const items = (interests.data ?? []).filter(
    (it) => it.status === 'ativo' && (ids === null || it.project_id === null || ids.includes(it.project_id)),
  )
  const running = (sweeps.data ?? []).find((s) => s.status === 'rodando')
  const reading = (it: KnowledgeInterest) => !!running && (running.scope === '' || running.scope === String(it.id))
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      <section aria-labelledby="kb-base" style={panel}>
        <div style={{ ...bar, justifyContent: 'space-between', alignItems: 'flex-start' }}>
          <div>
            <h2 id="kb-base" style={h2}>Base</h2>
            <p style={{ ...muted, margin: '4px 0 0' }}>Espaços, páginas com as filhas, labels e links colados. O que entra por aqui já fica Verificado.</p>
          </div>
          {!adding && <button type="button" style={btnPrimary} onClick={() => setAdding(true)}>Adicionar</button>}
        </div>
        {adding && <AddForm onDone={() => setAdding(false)} />}
        <ErrorLine error={interests.error} />
        {interests.isPending && <p className="placeholder">Carregando…</p>}
        {interests.data && items.length === 0 && <p style={{ ...muted, margin: 0 }}>A base está vazia. Adicione um espaço, uma página ou um link.</p>}
        <ul aria-label="O que a curadoria lê" style={list}>
          {items.map((it) => <InterestRow key={it.id} it={it} projects={projects} reading={reading(it)} />)}
        </ul>
      </section>
      <Updates items={items} />
      <Wipe />
      <Help />
    </div>
  )
}
