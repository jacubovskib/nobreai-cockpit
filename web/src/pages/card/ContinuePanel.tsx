import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, post } from '../../api/client'
import { useAgents, usePrompts, useSettings } from '../../api/queries'
import type { Company } from '../../api/types'
import { isProviderAllowed } from '../../app/companyPolicy'
import { agentInfo } from '../../ui/agents'
import { ErrorLine, btnPrimary, h2, input, muted, panel } from './shared'

const PLATFORM_MODE = 'platform'
const BACKGROUND_MODE = 'background'

const NO_PROMPT = 'nenhum'
const linkBtn: React.CSSProperties = { alignSelf: 'flex-start', background: 'none', border: 'none', padding: 0, color: 'var(--text)', textDecoration: 'underline', font: 'inherit', fontSize: 13, cursor: 'pointer', minHeight: 24 }

// Nomes dos modos como aparecem na Configuração.
const LAUNCH_MODE_NAMES: Record<string, string> = {
  terminal: 'Nova janela do terminal',
  tmux: 'Sessão tmux',
  background: 'Segundo plano, com saída na interface',
}

// `enabled` liga o botão. Os agentes vêm de /api/agents (instalados ficam
// escolhíveis); o padrão é `lastAgent` (agente da sessão mais recente do card),
// ou o primeiro instalado. Sessão viva no card volta 409; a mensagem aparece em
// linha com "Forçar mesmo assim", que reenvia com force.
export function ContinuePanel({ cardKey, enabled = false, onTerminal, lastAgent, company }: { cardKey: string; enabled?: boolean; onTerminal?: (id: string) => void; lastAgent?: string; company?: Company | null }) {
  const qc = useQueryClient()
  const prompts = usePrompts()
  const settings = useSettings().data
  const modeName = settings ? LAUNCH_MODE_NAMES[settings.launch_mode || 'terminal'] : undefined
  const platformLabel = `Padrão da plataforma (${modeName ?? 'definido em Configuração'})`
  const agents = useAgents().data ?? []
  const [picked, setPicked] = useState<string | null>(null)
  const found = (id?: string | null) => agents.some((a) => a.agent === id && a.detection.found && isProviderAllowed(a.agent, company))
  const agent = found(picked) ? picked! : found(lastAgent) ? lastAgent! : agents.find((a) => a.detection.found && isProviderAllowed(a.agent, company))?.agent ?? ''
  const [mode, setMode] = useState(PLATFORM_MODE)
  const [slug, setSlug] = useState<string | null>(null)
  const list = prompts.data ?? []
  const effectiveSlug = slug ?? list.find((p) => p.is_default_handoff)?.slug ?? ''
  const name = agent ? agentInfo(agent).name : 'agente'
  const [previewOpen, setPreviewOpen] = useState(false)
  // A mesma montagem do envio (POST .../continue/preview): o que aparece aqui
  // é o texto que o agente recebe.
  const preview = useQuery({
    queryKey: ['continue-preview', cardKey, effectiveSlug],
    // Com a lista de prompts falhando, vale o padrão do servidor ('').
    enabled: previewOpen && !prompts.isPending,
    retry: false,
    staleTime: 0,
    queryFn: () => post<{ text: string }>(`/api/cards/${cardKey}/continue/preview`, { prompt_slug: effectiveSlug }),
  })
  const start = useMutation({
    mutationFn: (force: boolean) =>
      post<{ terminal_id?: string }>(`/api/cards/${cardKey}/continue`, { agent, mode, prompt_slug: effectiveSlug, ...(force ? { force: true } : {}) }),
    onSuccess: (res) => {
      qc.invalidateQueries({ queryKey: ['card', cardKey] })
      if (res?.terminal_id) {
        qc.invalidateQueries({ queryKey: ['terminals'] })
        onTerminal?.(res.terminal_id)
      }
    },
  })
  const liveConflict = start.error instanceof ApiError && start.error.status === 409 && (start.error.body as { code?: string } | null)?.code === 'live_session'
  return (
    <section aria-labelledby="cont-t" style={panel}>
      <h2 id="cont-t" style={h2}>Continuar com outro agente</h2>
      <div role="radiogroup" aria-label="Agente" style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
        {agents.map((d) => {
          const allowed = isProviderAllowed(d.agent, company)
          const a = { id: d.agent, enabled: d.detection.found && allowed }
          const info = agentInfo(a.id)
          return (
            <button
              key={a.id}
              type="button"
              role="radio"
              aria-checked={agent === a.id}
              disabled={!a.enabled}
              onClick={() => setPicked(a.id)}
              style={{ display: 'flex', gap: 10, alignItems: 'center', minHeight: 44, padding: '0 12px', borderRadius: 8, textAlign: 'left', font: 'inherit', color: 'var(--text)', background: agent === a.id ? '#1F232C' : 'transparent', border: `1px solid ${agent === a.id ? info.color : '#3A3F4B'}`, cursor: a.enabled ? 'pointer' : 'not-allowed', opacity: a.enabled ? 1 : 0.6 }}
            >
              <span aria-hidden="true" style={{ width: 10, height: 10, borderRadius: 3, background: info.color }} />
              <span>{info.name}</span>
              {!d.detection.found && <span style={muted}>não instalado</span>}
              {d.detection.found && !allowed && company && <span style={muted}>não permitido em {company.name}</span>}
            </button>
          )
        })}
      </div>
      <label style={{ display: 'flex', flexDirection: 'column', gap: 4, ...muted }}>
        Prompt inicial
        <select style={input} value={effectiveSlug} onChange={(e) => setSlug(e.target.value)}>
          {!list.some((p) => p.is_default_handoff) && <option value="">Texto padrão do Cockpit</option>}
          {list.map((p) => <option key={p.slug} value={p.slug}>{p.name}{p.is_default_handoff ? ' (padrão)' : ''}</option>)}
          <option value={NO_PROMPT}>Nenhum: só o pacote de retomada</option>
        </select>
      </label>
      <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
        <button type="button" style={{ ...linkBtn }} aria-expanded={previewOpen} aria-controls={`cont-prev-${cardKey}`} onClick={() => setPreviewOpen((v) => !v)}>
          {previewOpen ? 'Ocultar o que será enviado' : 'Ver o que será enviado'}
        </button>
        {previewOpen && (
          <div id={`cont-prev-${cardKey}`} style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
            {preview.error ? <ErrorLine error={preview.error} /> : (
              <div aria-label="Texto que será enviado" style={{ whiteSpace: 'pre-wrap', fontSize: 13, padding: '10px 12px', borderRadius: 8, background: '#14171D', border: '1px solid #2A2F3A', maxHeight: 260, overflow: 'auto' }}>
                {preview.data ? preview.data.text : <span role="status" style={muted}>Montando…</span>}
              </div>
            )}
            <span style={{ ...muted, fontSize: 12 }}>O pacote de retomada não vai neste texto: ele chega no contexto da sessão nova (veja em “Ver o pacote de retomada”).</span>
          </div>
        )}
      </div>
      <label style={{ display: 'flex', flexDirection: 'column', gap: 4, ...muted }}>
        Abrir em
        <select style={input} value={mode} onChange={(e) => setMode(e.target.value)}>
          <option value={PLATFORM_MODE}>{platformLabel}</option>
          <option value="tmux" disabled>Sessão tmux (em breve)</option>
          <option value={BACKGROUND_MODE}>Em segundo plano, com saída aqui na interface</option>
        </select>
      </label>
      <div style={{ display: 'flex', gap: 10, alignItems: 'center', flexWrap: 'wrap' }}>
        <button type="button" style={{ ...btnPrimary, opacity: enabled ? 1 : 0.5 }} disabled={!enabled || !agent || start.isPending} onClick={() => start.mutate(false)}>
          Iniciar {name} neste card
        </button>
        {!enabled && <span style={muted}>disponível na próxima etapa</span>}
      </div>
      <ErrorLine error={start.error} />
      {liveConflict && (
        <div>
          <button type="button" style={btnPrimary} disabled={start.isPending} onClick={() => start.mutate(true)}>
            Forçar mesmo assim
          </button>
        </div>
      )}
      {start.isSuccess && <p role="status" style={{ ...muted, margin: 0 }}>{start.data?.terminal_id ? 'Agente iniciado em segundo plano — terminal abaixo.' : 'Terminal aberto.'}</p>}
      <p style={{ ...muted, margin: 0 }}>
        {mode === BACKGROUND_MODE
          ? 'Inicia o agente em segundo plano, no diretório do projeto, no branch do card, com o pacote de retomada como contexto. A saída aparece no painel Terminal deste card. A sessão atual, se houver, não é encerrada.'
          : 'Segue o modo padrão da Configuração: abre uma nova janela do terminal ou inicia em segundo plano, no diretório do projeto, no branch do card, com o pacote de retomada como contexto. A sessão atual, se houver, não é encerrada.'}
      </p>
    </section>
  )
}
