import { useState } from 'react'
import { Link } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { errText, teamApi } from '../api'
import { useMe } from '../queries'
import type { ApprovalRole, Gate } from '../types'
import { Badge, Button, ErrorLine, Panel, when } from '../ui'

export const ROLE_LABEL: Record<ApprovalRole, string> = { negocio: 'Negócio', produto: 'Produto', tecnologia: 'Tecnologia' }
export const gatesQuery = { queryKey: ['gates'] as const, queryFn: () => teamApi<Gate[]>('/api/gates'), refetchInterval: 15_000 }

// Decisões que as execuções do orquestrador esperam. Cada pessoa decide só em
// nome dos papéis que tem; o servidor confere de novo o papel e a entrega.
export function Decisions() {
  const me = useMe()
  const gates = useQuery(gatesQuery)
  const mine = me.data?.approval_roles ?? []
  const list = gates.data ?? []
  const waitingMe = (g: Gate) => g.missing.some((r) => mine.includes(r))
  const forMe = list.filter(waitingMe)
  const others = list.filter((g) => !waitingMe(g))
  if (gates.isPending) return <p className="team-muted">Carregando…</p>
  return (
    <div className="team-stack">
      <h1 className="team-page-title">Decisões do orquestrador</h1>
      {mine.length === 0 && (
        <p className="team-muted">Você não tem papel de aprovação. Um administrador define isso em Time → Membros e convites → Aprova por.</p>
      )}
      <ErrorLine text={gates.isError ? errText(gates.error) : ''} />
      <Panel title={`Aguardando você (${forMe.length})`} aria-label="Aguardando você">
        {forMe.length === 0 ? <p className="team-muted">Nenhuma decisão aguardando você.</p> : forMe.map((g) => <GateCard key={g.id} gate={g} mine={mine} />)}
      </Panel>
      <Panel title={`Aguardando outras pessoas (${others.length})`} aria-label="Aguardando outras pessoas">
        {others.length === 0 ? <p className="team-muted">Nenhuma outra decisão pendente.</p> : others.map((g) => <GateCard key={g.id} gate={g} mine={mine} />)}
      </Panel>
    </div>
  )
}

function GateCard({ gate, mine }: { gate: Gate; mine: ApprovalRole[] }) {
  const qc = useQueryClient()
  const [adjusting, setAdjusting] = useState<ApprovalRole | null>(null)
  const [comment, setComment] = useState('')
  const decide = useMutation({
    mutationFn: (v: { role: ApprovalRole; action: 'approve' | 'adjust'; comment: string }) =>
      teamApi<Gate[]>(`/api/gates/${gate.id}/decisions`, { method: 'POST', body: { ...v, digest: gate.digest } }),
    onSuccess: (data) => { qc.setQueryData(gatesQuery.queryKey, data); setAdjusting(null); setComment('') },
    // Entrega mudou ou outra pessoa decidiu: a lista precisa ser recarregada.
    onError: () => qc.invalidateQueries({ queryKey: gatesQuery.queryKey }),
  })
  const can = gate.missing.filter((r) => mine.includes(r))
  return (
    <article className="team-gate" aria-label={`${gate.card_key} · ${gate.title}`}>
      <header className="team-gate-head">
        <Link to={`/card/${encodeURIComponent(gate.card_key)}`} className="team-mono">{gate.card_key}</Link>
        <strong>{gate.card_title}</strong>
        <Badge tone="brand">{gate.title || gate.step}</Badge>
        <span className="team-muted">desde {when(gate.created_at)}</span>
      </header>
      <p className="team-gate-summary">{gate.summary || 'Sem resumo da entrega.'}</p>
      <p className="team-muted">
        Entrega <code className="team-mono" title={gate.digest}>{gate.digest.slice(0, 10)}</code>
        {' · '}Abra o card para ver objetivo e critérios. O conteúdo completo fica no Cockpit de quem roda a execução.
      </p>
      <ul className="team-gate-roles">
        {gate.roles.map((r) => {
          const d = gate.decisions.find((x) => x.role === r)
          return (
            <li key={r}>
              <strong>{ROLE_LABEL[r]}</strong>{' '}
              {d ? (
                <span>
                  {d.action === 'approve' ? 'aprovou' : 'pediu ajuste'} · {d.member_name} · {when(d.decided_at)}
                  {d.comment && <> · “{d.comment}”</>}
                  {' · '}<span className="team-muted">{d.delivered ? (d.outcome === 'stale' ? 'chegou tarde, não foi aplicada' : 'aplicada') : 'a caminho do Cockpit'}</span>
                </span>
              ) : gate.pending.includes(r) ? <span className="team-muted">pendente</span> : <span className="team-muted">já aprovado no Cockpit</span>}
            </li>
          )
        })}
      </ul>
      {can.map((r) => (
        <div key={r} className="team-actions" role="group" aria-label={`Decidir por ${ROLE_LABEL[r]}`}>
          {adjusting === r ? (
            <>
              <label className="team-field-label" htmlFor={`aj-${gate.id}-${r}`}>O que precisa mudar ({ROLE_LABEL[r]})</label>
              <textarea id={`aj-${gate.id}-${r}`} className="team-input" rows={3} maxLength={4000} value={comment} onChange={(e) => setComment(e.target.value)} />
              <Button variant="primary" size="sm" disabled={decide.isPending || comment.trim() === ''} onClick={() => decide.mutate({ role: r, action: 'adjust', comment })}>Enviar pedido de ajuste</Button>
              <Button size="sm" disabled={decide.isPending} onClick={() => { setAdjusting(null); setComment('') }}>Voltar</Button>
            </>
          ) : (
            <>
              <Button variant="primary" size="sm" disabled={decide.isPending} onClick={() => decide.mutate({ role: r, action: 'approve', comment: '' })}>Aprovar por {ROLE_LABEL[r]}</Button>
              <Button size="sm" disabled={decide.isPending} onClick={() => { decide.reset(); setAdjusting(r); setComment('') }}>Pedir ajuste por {ROLE_LABEL[r]}</Button>
            </>
          )}
        </div>
      ))}
      <ErrorLine text={decide.isError ? errText(decide.error) : ''} />
    </article>
  )
}
