import { useState, type CSSProperties } from 'react'
import { Link } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { patch } from '../../api/client'
import type { KnowledgeDocBlock } from '../../api/knowledge'
import { useWithProject } from '../../app/project'
import { ErrorLine, btn, muted, srOnly } from '../card/shared'
import { addToPack, usePack } from './packStore'

const bar: CSSProperties = { display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }

// canPack: o bloco pode ir para o pacote (página Verificada, bloco fora do
// arquivo). É o portão do Pôr no pacote em toda tela.
export const canPack = (b: { doc_status: string; archived: boolean }) => b.doc_status === 'verificado' && !b.archived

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
// voltar. O pacote fica na coluna do Pergunte: depois de pôr, a linha diz
// isso, com o link.
export function BlockItem({ block }: { block: KnowledgeDocBlock }) {
  const qc = useQueryClient()
  const withProject = useWithProject()
  const inPack = usePack().ids.includes(block.id)
  const [added, setAdded] = useState(false)
  const archive = useMutation({
    mutationFn: (archived: boolean) => patch(`/api/knowledge/blocks/${block.id}`, { archived }),
    onSettled: () => qc.invalidateQueries({ queryKey: ['knowledge'] }),
  })
  const packable = canPack(block)
  return (
    <li style={{ display: 'flex', flexDirection: 'column', gap: 8, padding: 12, borderRadius: 8, border: '1px solid var(--border)' }}>
      <p style={{ margin: 0, whiteSpace: 'pre-wrap', color: block.archived ? 'var(--text-2)' : 'var(--text)' }}>{block.text}</p>
      <div style={bar}>
        {block.archived && <span className="badge">Arquivado</span>}
        {packable && (
          <button type="button" style={btn} disabled={inPack} onClick={() => { addToPack([block.id]); setAdded(true) }}>
            {inPack ? 'No pacote' : 'Pôr no pacote'}
          </button>
        )}
        <button type="button" style={btn} disabled={archive.isPending} onClick={() => archive.mutate(!block.archived)}>
          {block.archived ? 'Desarquivar' : 'Arquivar'}
        </button>
        <ConfluenceLink href={blockHref(block)} />
        <span style={muted}>{`bloco ${block.id}`}</span>
      </div>
      <p role="status" style={added && inPack ? { ...muted, margin: 0 } : srOnly}>
        {added && inPack && <>Bloco no pacote. O pacote fica no <Link to={withProject('/conhecimento')}>Pergunte</Link>.</>}
      </p>
      <ErrorLine error={archive.error} />
    </li>
  )
}
