import type { CSSProperties } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { patch } from '../../api/client'
import type { KnowledgeDocBlock } from '../../api/knowledge'
import { ErrorLine, btn, muted } from '../card/shared'
import { addToPack, usePack } from './packStore'

const bar: CSSProperties = { display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }

// O selo da fonte de uma página ou bloco.
export function ConfBadge() {
  return <span className="badge" title="Confluence">CONF</span>
}

// ConfluenceLink abre a página (ou a seção) numa aba nova, sem mandar o
// endereço do Cockpit como referência. Só vira link um endereço http ou
// https (o daemon já só guarda o do próprio site); fora disso, texto.
export function ConfluenceLink({ href }: { href: string }) {
  if (!/^https?:\/\//i.test(href)) return <span style={muted}>sem link do Confluence</span>
  return <a href={href} target="_blank" rel="noreferrer" style={btn}>Abrir no Confluence</a>
}

// blockHref: o link do bloco, com a âncora da seção quando há.
const blockHref = (b: KnowledgeDocBlock) => (b.section_anchor ? `${b.url}#${b.section_anchor}` : b.url)

// BlockItem é um Bloco na Curadoria: o texto e as ações. Pôr no pacote só
// com a página Verificada e o bloco fora do arquivo; o bloco arquivado pode
// voltar.
export function BlockItem({ block }: { block: KnowledgeDocBlock }) {
  const qc = useQueryClient()
  const inPack = usePack().ids.includes(block.id)
  const archive = useMutation({
    mutationFn: (archived: boolean) => patch(`/api/knowledge/blocks/${block.id}`, { archived }),
    onSettled: () => qc.invalidateQueries({ queryKey: ['knowledge'] }),
  })
  const packable = block.doc_status === 'verificado' && !block.archived
  return (
    <li style={{ display: 'flex', flexDirection: 'column', gap: 8, padding: 12, borderRadius: 8, border: '1px solid var(--border)' }}>
      <p style={{ margin: 0, whiteSpace: 'pre-wrap', color: block.archived ? 'var(--text-2)' : 'var(--text)' }}>{block.text}</p>
      <div style={bar}>
        {block.archived && <span className="badge">Arquivado</span>}
        {packable && (
          <button type="button" style={btn} disabled={inPack} onClick={() => addToPack([block.id])}>
            {inPack ? 'No pacote' : 'Pôr no pacote'}
          </button>
        )}
        <button type="button" style={btn} disabled={archive.isPending} onClick={() => archive.mutate(!block.archived)}>
          {block.archived ? 'Desarquivar' : 'Arquivar'}
        </button>
        <ConfluenceLink href={blockHref(block)} />
        <span style={muted}>{`bloco ${block.id}`}</span>
      </div>
      <ErrorLine error={archive.error} />
    </li>
  )
}
