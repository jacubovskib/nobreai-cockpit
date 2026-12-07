import { useEffect, useState, type CSSProperties } from 'react'
import { Link } from 'react-router-dom'
import { usePromptHistory } from '../../api/queries'
import type { Prompt } from '../../api/types'
import { agentInfo } from '../../ui/agents'
import { AgentSwatch } from '../../ui/AgentSwatch'
import { btn, input, muted, panel } from '../card/shared'
import { Pagination } from './Pagination'
import { AGENT_IDS } from './PromptDrawer'

const chip = (on: boolean): CSSProperties => ({
  display: 'inline-flex',
  alignItems: 'center',
  gap: 6,
  minHeight: 34,
  padding: '0 12px',
  borderRadius: 999,
  font: 'inherit',
  fontSize: 12.5,
  cursor: 'pointer',
  background: on ? '#2A2F3A' : 'transparent',
  color: on ? '#fff' : '#C3C8D2',
  border: `1px solid ${on ? '#4A505D' : '#2E333E'}`,
})

function useDebounced<T>(v: T, ms = 250) {
  const [d, setD] = useState(v)
  useEffect(() => {
    const t = setTimeout(() => setD(v), ms)
    return () => clearTimeout(t)
  }, [v, ms])
  return d
}

export function PromptHistoryTab({
  savedPrompts,
  onSaveAsPrompt,
  onTotalChange,
}: {
  savedPrompts: Prompt[]
  onSaveAsPrompt: (text: string) => void
  onTotalChange?: (total: number) => void
}) {
  const [q, setQ] = useState('')
  const [agent, setAgent] = useState('')
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(20)
  const [copiedId, setCopiedId] = useState<number | null>(null)
  const debouncedQ = useDebounced(q, 250)

  const offset = (page - 1) * pageSize
  const history = usePromptHistory({ limit: pageSize, offset, q: debouncedQ, agent })
  const items = history.data?.items ?? []
  const total = history.data?.total ?? 0

  useEffect(() => {
    if (history.data && !debouncedQ && !agent) {
      onTotalChange?.(history.data.total)
    }
  }, [history.data, debouncedQ, agent, onTotalChange])

  const copyText = async (id: number, text: string) => {
    try {
      await navigator.clipboard?.writeText(text)
      setCopiedId(id)
      setTimeout(() => setCopiedId((cur) => (cur === id ? null : cur)), 1600)
    } catch {
      // clipboard indisponível
    }
  }

  return (
    <section aria-label="Histórico de prompts" style={{ ...panel, gap: 14 }}>
      <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 12 }}>
        <div>
          <h2 style={{ fontSize: 15, fontWeight: 600 }}>Histórico de prompts das sessões</h2>
          <p style={{ ...muted, margin: '2px 0 0', fontSize: 12.5 }}>
            Prompts capturados pelos hooks. Salve na biblioteca os que quiser reutilizar.
          </p>
        </div>

        <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
          <label htmlFor="busca-historico" style={{ position: 'absolute', width: 1, height: 1, overflow: 'hidden', clip: 'rect(0 0 0 0)' }}>
            Buscar no histórico
          </label>
          <input
            id="busca-historico"
            type="search"
            value={q}
            onChange={(e) => { setQ(e.target.value); setPage(1) }}
            placeholder="Buscar texto ou card…"
            style={{ ...input, minHeight: 38, minWidth: 230 }}
          />
        </div>
      </div>

      <div role="group" aria-label="Filtrar histórico por agente" style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>
        <button
          type="button"
          aria-pressed={agent === ''}
          style={chip(agent === '')}
          onClick={() => { setAgent(''); setPage(1) }}
        >
          Todos os agentes
        </button>
        {AGENT_IDS.map((id) => {
          const info = agentInfo(id)
          const active = agent === id
          return (
            <button
              key={id}
              type="button"
              aria-pressed={active}
              style={chip(active)}
              onClick={() => { setAgent(id); setPage(1) }}
            >
              <span aria-hidden="true" style={{ width: 8, height: 8, borderRadius: 2, background: info.color }} />
              {info.name}
            </button>
          )
        })}
      </div>

      {history.isError && (
        <p role="alert" style={{ margin: 0, color: 'var(--err)' }}>
          Não foi possível carregar o histórico de prompts.
        </p>
      )}

      <div className="scroll-list prompt-scroll-box" aria-label="Lista do histórico de prompts">
        {history.isPending && !history.isError && (
          <p className="placeholder" style={{ margin: 0 }}>Carregando histórico…</p>
        )}

        {history.data && items.length === 0 && (
          <p className="placeholder" style={{ margin: 0 }}>
            {debouncedQ || agent ? 'Nenhum prompt encontrado com esse filtro.' : 'Nenhum prompt capturado ainda.'}
          </p>
        )}

        <ul style={{ listStyle: 'none', margin: 0, padding: 0, display: 'flex', flexDirection: 'column', gap: 10 }}>
          {items.map((e) => {
            const text = (e.data as { text?: string } | null)?.text ?? ''
            if (!text) return null
            const saved = savedPrompts.some((p) => p.body === text)
            return (
              <li
                key={e.id}
                style={{
                  display: 'flex',
                  flexDirection: 'column',
                  gap: 10,
                  padding: '12px 14px',
                  borderRadius: 10,
                  background: '#111318',
                  border: '1px solid var(--border)',
                }}
              >
                <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
                  <div style={{ ...muted, display: 'inline-flex', flexWrap: 'wrap', gap: 8, alignItems: 'center', fontSize: 12.5 }}>
                    <span>
                      {new Date(e.at).toLocaleString('pt-BR', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })}
                    </span>
                    <span aria-hidden="true">·</span>
                    {e.agent ? <AgentSwatch agent={e.agent} /> : <span>agente</span>}
                    <span aria-hidden="true">·</span>
                    {e.card_key ? <Link to={`/cards/${e.card_key}`} className="mono">{e.card_key}</Link> : <span>sem card</span>}
                  </div>

                  <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                    <button
                      type="button"
                      style={{ ...btn, minHeight: 32, padding: '0 10px', fontSize: 12.5 }}
                      onClick={() => copyText(e.id, text)}
                    >
                      {copiedId === e.id ? 'Copiado!' : 'Copiar'}
                    </button>
                    {saved ? (
                      <span
                        className="badge"
                        style={{ color: 'var(--ok)', borderColor: '#214A29', background: '#132217' }}
                      >
                        ✓ Salvo na biblioteca
                      </span>
                    ) : (
                      <button
                        type="button"
                        style={{ ...btn, minHeight: 32, padding: '0 12px', fontSize: 12.5, background: '#222836', borderColor: '#4E6AA8', color: '#fff' }}
                        aria-label={`Salvar como prompt: ${text.slice(0, 40)}`}
                        onClick={() => onSaveAsPrompt(text)}
                      >
                        Salvar como prompt
                      </button>
                    )}
                  </div>
                </div>

                <div
                  className="scroll-list"
                  style={{
                    maxHeight: 150,
                    overflowY: 'auto',
                    padding: '10px 12px',
                    borderRadius: 8,
                    background: 'var(--bg)',
                    border: '1px solid #1E222C',
                    whiteSpace: 'pre-wrap',
                    fontSize: 13,
                    lineHeight: 1.5,
                    color: 'var(--text)',
                    overflowWrap: 'anywhere',
                  }}
                >
                  {text}
                </div>
              </li>
            )
          })}
        </ul>
      </div>

      <Pagination
        page={page}
        pageSize={pageSize}
        total={total}
        onPageChange={setPage}
        onPageSizeChange={(size) => { setPageSize(size); setPage(1) }}
        label="Paginação do histórico"
        itemLabel="prompts"
      />
    </section>
  )
}
