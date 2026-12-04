import { useEffect, useRef, useState, type CSSProperties } from 'react'
import { useSearchParams } from 'react-router-dom'
import {
  docLabel, goneReason, originLabel, siteHost, useKnowledgeDocument, useKnowledgeDocuments, useKnowledgeStatus,
  type KnowledgeDocBlock, type KnowledgeDocument,
} from '../../api/knowledge'
import { useProjectFilter } from '../../app/project'
import { ErrorLine, btn, h2, input, muted, panel, srOnly } from '../card/shared'
import { BlockItem, ConfBadge, ConfluenceLink } from './BlockItem'

const list: CSSProperties = { listStyle: 'none', margin: 0, padding: 0, display: 'flex', flexDirection: 'column', gap: 8 }
const bar: CSSProperties = { display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }
const chip = (on: boolean): CSSProperties => ({
  minHeight: 40, padding: '0 14px', borderRadius: 999, font: 'inherit', fontSize: 13, cursor: 'pointer',
  background: on ? '#2A2F3A' : 'transparent', color: on ? '#fff' : '#C3C8D2', border: `1px solid ${on ? '#4A505D' : '#2E333E'}`,
})
// Um botão com cara de link, para o nome da página e o caminho.
const linkBtn: CSSProperties = { background: 'none', border: 0, padding: 0, font: 'inherit', color: 'var(--text)', cursor: 'pointer', textAlign: 'left', minHeight: 32, textDecoration: 'underline', textUnderlineOffset: 3 }

const STATES: [string, string][] = [['verificado', 'Verificado'], ['para_revisar', 'Para revisar'], ['sumiu', 'Sumiu da origem']]
const DOC_PARAM = 'doc'

const day = (at: string) => new Date(at).toLocaleDateString('pt-BR', { day: '2-digit', month: '2-digit', year: 'numeric' })

// DocNotes: os avisos da página (sumiu da origem com o motivo, cortada).
function DocNotes({ d }: { d: KnowledgeDocument }) {
  const reason = goneReason(d.gone_reason)
  return (
    <>
      {d.status === 'sumiu' && (
        <span style={{ ...muted, color: 'var(--warn)' }}>{reason ? `Sumiu da origem: ${reason}` : 'Sumiu da origem'}</span>
      )}
      {d.truncated && <span style={{ ...muted, color: 'var(--warn)' }}>Página cortada em 300 KB de texto.</span>}
    </>
  )
}

// DocMeta: a origem, a versão e a data de modificação no Confluence.
function DocMeta({ d }: { d: KnowledgeDocument }) {
  const origins = d.origins.length > 0 ? d.origins.map(originLabel) : d.origin === 'busca' ? ['de uma busca no Confluence'] : []
  return <span style={muted}>{[...origins, `versão ${d.version}`, `modificada em ${day(d.modified_at)}`].join(' · ')}</span>
}

// ---- Documento ----
// focus: a página de onde o usuário acabou de voltar recebe o foco uma vez
// (o botão que ele usou sumiu com a página aberta).
function DocRow({ d, onOpen, focus, onFocused }: { d: KnowledgeDocument; onOpen: () => void; focus: boolean; onFocused: () => void }) {
  const take = (el: HTMLButtonElement | null) => {
    if (el && focus) { el.focus(); onFocused() }
  }
  return (
    <li style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 10, padding: 12, borderRadius: 8, border: '1px solid var(--border)' }}>
      <div style={{ flex: 1, minWidth: 220, display: 'flex', flexDirection: 'column', gap: 4 }}>
        <div style={bar}>
          <ConfBadge />
          <button ref={take} type="button" style={{ ...linkBtn, fontWeight: 600 }} onClick={onOpen}>{docLabel(d)}</button>
        </div>
        <DocMeta d={d} />
        <DocNotes d={d} />
      </div>
      <ConfluenceLink href={d.url} />
    </li>
  )
}

// sections agrupa os blocos pela Seção, na ordem da página.
function sections(blocks: KnowledgeDocBlock[]): { n: number; path: string; blocks: KnowledgeDocBlock[] }[] {
  const out: { n: number; path: string; blocks: KnowledgeDocBlock[] }[] = []
  for (const b of blocks) {
    const last = out[out.length - 1]
    if (last && last.n === b.section_n) last.blocks.push(b)
    else out.push({ n: b.section_n, path: b.section_path, blocks: [b] })
  }
  return out
}

// DocView: a página aberta, com os Blocos agrupados por Seção. O foco vai
// para o título quando a página chega: o botão que a abriu sumiu com a lista.
function DocView({ id }: { id: number }) {
  const detail = useKnowledgeDocument(id)
  const d = detail.data?.document
  const blocks = detail.data?.blocks ?? []
  const title = useRef<HTMLHeadingElement>(null)
  const loaded = d?.id
  useEffect(() => { if (loaded !== undefined) title.current?.focus() }, [loaded])
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
      <ErrorLine error={detail.error} />
      {detail.isPending && <p className="placeholder">Carregando…</p>}
      {d && (
        <>
          <div style={{ ...bar, justifyContent: 'space-between' }}>
            <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
              <div style={bar}>
                <ConfBadge />
                <h3 ref={title} tabIndex={-1} style={h2}>{docLabel(d)}</h3>
              </div>
              <DocMeta d={d} />
              <DocNotes d={d} />
            </div>
            <ConfluenceLink href={d.url} />
          </div>
          {blocks.length === 0 && <p style={{ ...muted, margin: 0 }}>A página não tem blocos.</p>}
          {sections(blocks).map((s) => (
            <section key={s.n} aria-labelledby={`kc-sec-${s.n}`} style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
              <h4 id={`kc-sec-${s.n}`} style={{ ...h2, fontSize: 14, color: 'var(--text-2)' }}>{s.path}</h4>
              <ul style={list}>
                {s.blocks.map((b) => <BlockItem key={b.id} block={b} />)}
              </ul>
            </section>
          ))}
        </>
      )}
    </div>
  )
}

// ---- Lista ----
interface ListFilter { status: string; q: string }

interface DocListProps {
  filter: ListFilter
  setFilter: (f: ListFilter) => void
  onOpen: (id: number) => void
  back: number | null // a página de onde o usuário voltou
  onFocused: () => void
}

function DocList({ filter, setFilter, onOpen, back, onFocused }: DocListProps) {
  const { projectId, ids } = useProjectFilter()
  const { status, q } = filter
  const docs = useKnowledgeDocuments({ status, q: q.trim(), project: projectId })
  const items = (docs.data ?? []).filter((d) =>
    projectId !== null || ids === null || d.global || d.project_ids.length === 0 || d.project_ids.some((pid) => ids.includes(pid)),
  )
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
      <div style={{ ...bar, justifyContent: 'space-between' }}>
        <div role="group" aria-label="Estado" style={bar}>
          {STATES.map(([id, text]) => (
            <button key={id} type="button" aria-pressed={status === id} style={chip(status === id)} onClick={() => setFilter({ ...filter, status: id })}>{text}</button>
          ))}
        </div>
        <label htmlFor="kc-busca" style={srOnly}>Buscar página</label>
        <input id="kc-busca" type="search" style={{ ...input, minWidth: 220 }} value={q} onChange={(e) => setFilter({ ...filter, q: e.target.value })} placeholder="Buscar pelo título…" />
      </div>
      <ErrorLine error={docs.error} />
      {docs.isPending && <p className="placeholder">Carregando…</p>}
      {docs.data && items.length === 0 && <p style={{ ...muted, margin: 0 }}>Nenhuma página aqui.</p>}
      {docs.data && items.length > 0 && (
        <ul aria-label="Documentos" style={list}>
          {items.map((d) => <DocRow key={d.id} d={d} onOpen={() => onOpen(d.id)} focus={d.id === back} onFocused={onFocused} />)}
        </ul>
      )}
    </div>
  )
}

// A tela Curadoria do Second Brain: a Fonte (o Confluence), os Documentos com
// o filtro de estado e a busca, e o Documento aberto com as Seções e os
// Blocos. A página aberta fica no endereço (?doc=), ao lado do filtro de
// projeto; o filtro e a busca ficam ao voltar da página.
export function Curation() {
  const [params, setParams] = useSearchParams()
  const raw = params.get(DOC_PARAM)
  const open = raw !== null && /^\d+$/.test(raw) ? Number(raw) : null
  const [filter, setFilter] = useState<ListFilter>({ status: 'verificado', q: '' })
  const [back, setBack] = useState<number | null>(null)
  const openDoc = useKnowledgeDocument(open).data?.document
  const site = useKnowledgeStatus().data?.connection.site ?? ''
  const source = site ? `Confluence · ${siteHost(site)}` : 'Confluence'
  const go = (id: number | null) =>
    setParams((prev) => {
      const next = new URLSearchParams(prev)
      if (id === null) next.delete(DOC_PARAM)
      else next.set(DOC_PARAM, String(id))
      return next
    })
  const close = () => { setBack(open); go(null) }
  return (
    <section aria-labelledby="kc-cur" style={panel}>
      <div>
        <h2 id="kc-cur" style={h2}>Curadoria</h2>
        <p style={{ ...muted, margin: '4px 0 0' }}>As páginas que a curadoria leu, com as seções e os blocos de cada uma.</p>
      </div>
      <nav aria-label="Caminho na curadoria" style={{ ...bar, fontSize: 13 }}>
        <span style={muted}>Fonte:</span>
        {open === null ? <span>{source}</span> : <button type="button" style={linkBtn} onClick={close}>{source}</button>}
        {open !== null && <span aria-hidden="true" style={muted}>›</span>}
        {open !== null && <span>{openDoc ? docLabel(openDoc) : '…'}</span>}
      </nav>
      {open === null
        ? <DocList filter={filter} setFilter={setFilter} onOpen={go} back={back} onFocused={() => setBack(null)} />
        : <DocView id={open} />}
      {open !== null && (
        <div><button type="button" style={btn} onClick={close}>Voltar às páginas</button></div>
      )}
    </section>
  )
}
