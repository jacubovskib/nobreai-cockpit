import { useState } from 'react'
import { Link } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { post } from '../../api/client'
import { DOC_KIND_META, useKnowledgeDocuments } from '../../api/knowledge'
import type { Card } from '../../api/types'
import { useWithProject } from '../../app/project'
import { ErrorLine, btn, btnPrimary, h2, input, muted, panel } from './shared'

export function CardBrainSection({ card }: { card: Card }) {
  const withP = useWithProject()
  const qc = useQueryClient()
  const docsQ = useKnowledgeDocuments({ status: 'verificado', project: card.project_id ?? null })
  const allDocs = docsQ.data ?? []
  const linked = allDocs.filter((d) => (d.cards ?? []).includes(card.key))
  const available = allDocs.filter((d) => !(d.cards ?? []).includes(card.key))

  const [selectedDocId, setSelectedDocId] = useState('')
  const [notice, setNotice] = useState('')

  const linkMut = useMutation({
    mutationFn: (docId: number) =>
      post('/api/knowledge/links', { from_doc_id: docId, to_card_key: card.key, kind: 'card' }),
    onSuccess: () => {
      setSelectedDocId('')
      setNotice('Documento conectado ao card.')
      qc.invalidateQueries({ queryKey: ['knowledge'] })
    },
  })

  const promoteMut = useMutation({
    mutationFn: () => post(`/api/cards/${encodeURIComponent(card.key)}/promote-brain`, {}),
    onSuccess: () => {
      setNotice('Card promovido para o Inbox do Second Brain.')
      qc.invalidateQueries({ queryKey: ['knowledge'] })
    },
  })

  return (
    <section aria-labelledby="card-brain-t" style={panel}>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
        <div>
          <h2 id="card-brain-t" style={h2}>✦ Second Brain</h2>
          <p style={{ ...muted, margin: '2px 0 0', fontSize: 12.5 }}>
            ADRs, reuniões e specs ligados a este card ou promovidos para a memória do time.
          </p>
        </div>
        <button
          type="button"
          style={{ ...btnPrimary, minHeight: 30, fontSize: 12 }}
          disabled={promoteMut.isPending}
          onClick={() => { setNotice(''); promoteMut.mutate() }}
        >
          {promoteMut.isPending ? 'Promovendo…' : '✦ Promover p/ Second Brain'}
        </button>
      </div>

      <ErrorLine error={linkMut.error ?? promoteMut.error} />
      {notice && (
        <div role="status" style={{ fontSize: 12.5, color: '#86efac', display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
          <span>{notice}</span>
          <Link to={withP('/conhecimento/inbox')} style={{ color: '#c4b5fd', textDecoration: 'underline' }}>Abrir Inbox</Link>
        </div>
      )}

      {linked.length === 0 ? (
        <p style={{ ...muted, margin: 0, fontSize: 13 }}>Nenhum documento do Second Brain ligado a {card.key} ainda.</p>
      ) : (
        <ul style={{ listStyle: 'none', margin: 0, padding: 0, display: 'flex', flexDirection: 'column', gap: 6 }}>
          {linked.map((d) => {
            const meta = DOC_KIND_META[d.doc_kind ?? 'nota'] ?? DOC_KIND_META.nota
            return (
              <li
                key={d.id}
                style={{
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'space-between',
                  gap: 8,
                  padding: '8px 10px',
                  borderRadius: 8,
                  background: '#0F1116',
                  border: '1px solid var(--border)',
                  fontSize: 13,
                }}
              >
                <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0 }}>
                  <span style={{ color: meta.color, fontSize: 12 }}>{meta.icon}</span>
                  <span style={{ fontWeight: 500, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{d.title}</span>
                  <span style={{ fontSize: 11, color: 'var(--text-2)' }}>{meta.label}</span>
                </div>
                <Link to={withP('/conhecimento/explorar')} style={{ ...btn, minHeight: 24, padding: '0 8px', fontSize: 11.5, textDecoration: 'none' }}>
                  Abrir
                </Link>
              </li>
            )
          })}
        </ul>
      )}

      {available.length > 0 && (
        <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
          <select
            aria-label="Vincular documento do Second Brain"
            value={selectedDocId}
            onChange={(e) => setSelectedDocId(e.target.value)}
            style={{ ...input, flex: 1, minWidth: 200, minHeight: 32, fontSize: 12.5 }}
          >
            <option value="">Conectar documento ativo a {card.key}…</option>
            {available.map((d) => (
              <option key={d.id} value={String(d.id)}>
                {d.title} ({DOC_KIND_META[d.doc_kind ?? 'nota']?.label ?? 'Nota'})
              </option>
            ))}
          </select>
          <button
            type="button"
            style={{ ...btn, minHeight: 32, fontSize: 12 }}
            disabled={!selectedDocId || linkMut.isPending}
            onClick={() => { if (selectedDocId) linkMut.mutate(Number(selectedDocId)) }}
          >
            + Conectar
          </button>
        </div>
      )}
    </section>
  )
}
