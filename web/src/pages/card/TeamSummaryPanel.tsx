import { useMutation, useQueryClient } from '@tanstack/react-query'
import { post } from '../../api/client'
import { useTeamNotifications } from '../../api/queries'
import type { CardDetail } from '../../api/types'
import { Markdown } from '../../ui/Markdown'
import { ErrorLine, btn, btnPrimary, h2, muted, panel } from './shared'

export function TeamSummaryPanel({ card }: { card: CardDetail }) {
  const qc = useQueryClient()
  const notifs = useTeamNotifications().data
  const notif = Array.isArray(notifs)
    ? notifs.find((n) => (!n.kind || n.kind === 'triage') && (n.card_key === card.team_key || n.card_key === card.key))
    : undefined

  const summarize = useMutation({
    mutationFn: () => post<{ summary: string; updated_at: string }>(`/api/cards/${encodeURIComponent(card.key)}/summarize`),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['card', card.key] })
      qc.invalidateQueries({ queryKey: ['team-notifications'] })
    },
  })

  const summary = card.pm_summary?.trim() || notif?.summary?.trim() || ''
  const isTeamCard = Boolean(card.team_key || notif || summary)
  if (!isTeamCard) return null

  const busy = summarize.isPending || notif?.status === 'summarizing'
  const errMsg = summarize.error instanceof Error ? summarize.error.message : notif?.status === 'error' ? notif.error : ''

  return (
    <section
      aria-labelledby="pm-summary-t"
      style={{
        ...panel,
        gap: 10,
        borderColor: '#2E3B59',
        background: 'linear-gradient(180deg, rgba(57,135,229,0.07) 0%, var(--surface) 100%)',
      }}
    >
      <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
          <h2 id="pm-summary-t" style={h2}>Resumo técnico (PM / Modo time)</h2>
          {notif?.requested_by && <span className="badge">Enviado por {notif.requested_by}</span>}
          {busy && <span className="badge" style={{ color: 'var(--claude)' }}>Agente analisando…</span>}
        </div>
        <button
          type="button"
          style={summary ? btn : btnPrimary}
          disabled={busy}
          onClick={() => summarize.mutate()}
        >
          {busy ? 'Gerando resumo…' : summary ? 'Regerar resumo com agente' : 'Gerar resumo com agente'}
        </button>
      </div>

      {errMsg && <ErrorLine error={new Error(errMsg)} />}

      {summary ? (
        <div
          style={{
            padding: '12px 14px', borderRadius: 8, background: '#0F1116', border: '1px solid #1E2433',
          }}
        >
          <Markdown text={summary} />
        </div>
      ) : !busy ? (
        <p style={{ ...muted, margin: 0, fontSize: 13 }}>
          Card adicionado via modo time/PM sem resumo técnico ainda. Clique em <strong>Gerar resumo com agente</strong> para o agente local ler o repositório (somente leitura) e resumir o impacto técnico.
        </p>
      ) : null}
    </section>
  )
}
