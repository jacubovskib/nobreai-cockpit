import { useEffect, useRef, useState, type CSSProperties } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ApiError, post } from '../../api/client'
import {
  docLabel, originLabel, useKnowledgeDocument, useKnowledgeDocuments,
  type KnowledgeDocBlock, type KnowledgeDocument,
} from '../../api/knowledge'
import { useProjectFilter } from '../../app/project'
import { ErrorLine, btn, btnPrimary, h2, muted, panel, srOnly } from '../card/shared'
import { ConfBadge, ConfluenceLink } from './BlockItem'
import { blockDiff } from './blockDiff'

const list: CSSProperties = { listStyle: 'none', margin: 0, padding: 0, display: 'flex', flexDirection: 'column', gap: 12 }
const blockList: CSSProperties = { margin: 0, paddingLeft: 18, display: 'flex', flexDirection: 'column', gap: 6, fontSize: 13 }
const bar: CSSProperties = { display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }
const h4: CSSProperties = { ...h2, fontSize: 13, color: 'var(--text-2)' }

// Os blocos da versão pendente não têm id: a chave é a posição na página.
const blockKey = (b: KnowledgeDocBlock) => `${b.section_n}-${b.ordinal}`

function Blocks({ label, blocks }: { label: string; blocks: KnowledgeDocBlock[] }) {
  if (blocks.length === 0) return null
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
      <h4 style={h4}>{label}</h4>
      <ul aria-label={label} style={blockList}>
        {blocks.map((b) => <li key={blockKey(b)} style={{ whiteSpace: 'pre-wrap' }}>{b.text}</li>)}
      </ul>
    </div>
  )
}

// O que a tela anuncia depois de cada ação: o cartão ou a linha somem.
const DONE: Record<string, string> = {
  aceitar: 'Versão nova aceita; a página voltou a Verificado.',
  tirar: 'Página tirada da curadoria.',
  aprovar: 'Página aprovada: virou link colado e entrou Verificada.',
  recusar: 'Página recusada.',
}

// undoneText: depois de Desfazer, a linha some. A página que um item da base
// cobre volta na próxima atualização (o Desfazer pede a conferência completa
// do item); a que veio de uma busca, sem item, só volta se outra pergunta a
// achar.
const undoneText = (d: KnowledgeDocument) =>
  d.origin === 'busca' && d.origins.length === 0
    ? 'A página saiu das Tiradas; ela volta se uma pergunta a achar de novo no Confluence.'
    : 'A página volta na próxima atualização da curadoria.'

type Done = (text: string) => void

// O 409 do daemon manda abrir a página de novo (o texto serve à CLI); aqui a
// tela relê sozinha, então a linha diz isso.
const CHANGED = 'A página mudou enquanto você decidia; a tela já mostra a versão nova.'
const reviewError = (e: unknown) => (e instanceof ApiError && e.status === 409 ? new Error(CHANGED) : e)

// useReview manda a ação da Revisão, sempre com a versão que a tela mostrou,
// e relê o Second Brain mesmo no erro: o 409 (a página mudou de novo) traz a
// versão nova para a tela.
function useReview(id: number, onDone: (action: string) => void) {
  const qc = useQueryClient()
  const m = useMutation({
    mutationFn: (body: { action: string; expect_version: number }) => post(`/api/knowledge/documents/${id}/review`, body),
    onSuccess: (_r, body) => onDone(body.action),
    onSettled: () => qc.invalidateQueries({ queryKey: ['knowledge'] }),
  })
  return { ...m, error: reviewError(m.error) }
}

// changeText: o motivo de "mudou muito". Com 0% do texto, o que mudou foi o
// título.
function changeText(d: KnowledgeDocument): string {
  const versions = `desde a versão ${d.ref_version ?? '?'} (agora ${d.pending_version ?? d.version})`
  return d.change_pct === 0 ? `O título mudou ${versions}.` : `Mudou muito ${versions}: ${d.change_pct}% do texto mudou.`
}

// ReviewCard: uma página Para revisar, com o motivo, os blocos e as ações. A
// versão esperada é a que o cartão mostra (a pendente, quando há).
function ReviewCard({ doc, done }: { doc: KnowledgeDocument; done: Done }) {
  const detail = useKnowledgeDocument(doc.id)
  const review = useReview(doc.id, (action) => done(DONE[action] ?? ''))
  const d = detail.data?.document ?? doc
  const shown = d.pending_version ?? d.version
  const act = (action: string) => review.mutate({ action, expect_version: shown })
  const busy = review.isPending || !detail.data
  const titleId = `kr-doc-${doc.id}`
  const diff = detail.data ? blockDiff(detail.data.blocks, detail.data.pending) : null
  return (
    <li>
      <article aria-labelledby={titleId} style={{ display: 'flex', flexDirection: 'column', gap: 10, padding: 14, borderRadius: 10, border: '1px solid var(--border)' }}>
        <div style={bar}>
          <ConfBadge />
          <h3 id={titleId} tabIndex={-1} style={h2}>{docLabel(d)}</h3>
        </div>
        {d.origins.length > 0 && <span style={muted}>{d.origins.map(originLabel).join(' · ')}</span>}
        {d.review_reason === 'mudou_muito' && detail.data && (
          <p style={{ margin: 0 }}>{changeText(d)}</p>
        )}
        {d.review_reason === 'fora_da_base' && <p style={{ margin: 0 }}>Veio de uma busca no Confluence, fora da sua base.</p>}
        <ErrorLine error={detail.error} />
        {detail.isPending && <p style={{ ...muted, margin: 0 }}>Carregando…</p>}
        {diff && d.review_reason === 'mudou_muito' && (
          <>
            <Blocks label="Saíram" blocks={diff.out} />
            <Blocks label="Entraram" blocks={diff.in} />
          </>
        )}
        {detail.data && d.review_reason !== 'mudou_muito' && <Blocks label="Blocos" blocks={detail.data.blocks} />}
        <div style={bar}>
          {d.review_reason === 'fora_da_base' ? (
            <>
              <button type="button" style={btnPrimary} disabled={busy} onClick={() => act('aprovar')}>Aprovar</button>
              <button type="button" style={btn} disabled={busy} onClick={() => act('recusar')}>Recusar</button>
            </>
          ) : (
            <>
              {d.review_reason === 'mudou_muito' && (
                <button type="button" style={btnPrimary} disabled={busy} onClick={() => act('aceitar')}>Aceitar a versão nova</button>
              )}
              <button type="button" style={btn} disabled={busy} onClick={() => act('tirar')}>Tirar da curadoria</button>
            </>
          )}
          <ConfluenceLink href={d.url} />
        </div>
        <ErrorLine error={review.error} />
      </article>
    </li>
  )
}

function RemovedRow({ doc, done }: { doc: KnowledgeDocument; done: Done }) {
  const undo = useReview(doc.id, () => done(undoneText(doc)))
  return (
    <li style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 10 }}>
      <ConfBadge />
      <span style={{ flex: 1, minWidth: 180 }}>{docLabel(doc)}</span>
      <button type="button" style={btn} disabled={undo.isPending} onClick={() => undo.mutate({ action: 'desfazer', expect_version: doc.version })}>Desfazer</button>
      <div style={{ flexBasis: '100%' }}><ErrorLine error={undo.error} /></div>
    </li>
  )
}

// A tela Revisar do Second Brain: um cartão por página Para revisar e a lista
// das Tiradas, com Desfazer. Mostra todas as páginas, sem o filtro de
// projeto, como a contagem do trilho. Depois de cada ação, o resultado é
// anunciado e o foco vai para o título da tela. Com ?doc=<id> (o Revisar de
// um bloco no Pergunte), a tela rola até o cartão da página e põe o foco no
// título dele, uma vez só.
export function Review() {
  const { ids } = useProjectFilter()
  const toReview = useKnowledgeDocuments({ status: 'para_revisar' })
  const removed = useKnowledgeDocuments({ status: 'recusado' })
  const [notice, setNotice] = useState('')
  const title = useRef<HTMLHeadingElement>(null)
  const done: Done = (text) => { setNotice(text); title.current?.focus() }
  const inScope = (d: KnowledgeDocument) =>
    ids === null || d.global || d.project_ids.length === 0 || d.project_ids.some((pid) => ids.includes(pid))
  const cards = (toReview.data ?? []).filter(inScope)
  const [params] = useSearchParams()
  const target = Number(params.get('doc'))
  const focused = useRef(false)
  useEffect(() => {
    if (focused.current || !cards.some((d) => d.id === target)) return
    focused.current = true
    const el = document.getElementById(`kr-doc-${target}`)
    el?.scrollIntoView?.({ block: 'start' })
    el?.focus()
  }, [cards, target])
  const gone = (removed.data ?? []).filter(inScope)
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      <section aria-labelledby="kr-rev" style={panel}>
        <div>
          <h2 id="kr-rev" ref={title} tabIndex={-1} style={h2}>Revisar</h2>
          <p style={{ ...muted, margin: '4px 0 0' }}>Páginas que mudaram muito ou que vieram de fora da base. Nenhum bloco delas vai para os agentes até a decisão.</p>
        </div>
        {/* A região existe desde o início, para o leitor de tela anunciar; vazia, não ocupa espaço. */}
        <p role="status" style={notice ? { ...muted, margin: 0, color: 'var(--ok)' } : srOnly}>{notice}</p>
        <ErrorLine error={toReview.error} />
        {toReview.isPending && <p className="placeholder">Carregando…</p>}
        {toReview.data && cards.length === 0 && <p style={{ ...muted, margin: 0 }}>Nada para revisar.</p>}
        {cards.length > 0 && (
          <ul aria-label="Páginas para revisar" style={list}>
            {cards.map((d) => <ReviewCard key={d.id} doc={d} done={done} />)}
          </ul>
        )}
      </section>
      {(gone.length > 0 || removed.error) && (
        <section aria-labelledby="kr-out" style={panel}>
          <div>
            <h2 id="kr-out" style={h2}>Tiradas</h2>
            <p style={{ ...muted, margin: '4px 0 0' }}>Páginas tiradas da curadoria. Elas não voltam pela base até você desfazer.</p>
          </div>
          <ErrorLine error={removed.error} />
          {gone.length > 0 && (
            <ul aria-label="Tiradas" style={{ ...list, gap: 8 }}>
              {gone.map((d) => <RemovedRow key={d.id} doc={d} done={done} />)}
            </ul>
          )}
        </section>
      )}
    </div>
  )
}
