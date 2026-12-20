import { useEffect, useState, type FormEvent } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { get } from '../../api/client'
import { providerLabel, type Check, type Plan } from '../../api/personas'
import { btn, btnPrimary, input, muted, panel } from '../card/shared'

const labels = {
  ready: 'Preparando', running: 'Em execução', waiting: 'Aguardando decisão',
  paused: 'Pausada', reconciling: 'Conferência necessária', completed: 'Aprovada', cancelled: 'Cancelada',
}
type Run = {
  tree: string
  evidence?: (Check & { tree: string; started: string; exit: number; millis: number })[]
  owner: string; trace: string; id: number; state: keyof typeof labels; version: number; digest: string; index: number
  plan: Plan; pending?: string[]; question: boolean; worktree: string; base: string
  budget: number; spent: number; reserved: number; failures: number
  history: { step: string; at: string; kind: string; actor: string; role: string; detail: string }[]
}
const money = (n: number) => (n / 1e6).toLocaleString('pt-BR', { style: 'currency', currency: 'USD', maximumFractionDigits: 6 })
const actions: Record<string, string> = {
  route: 'Rota', start: 'Iniciar execução', pause: 'Pausar após a etapa', resume: 'Retomar', cancel: 'Cancelar execução',
  answer: 'Responder', approve: 'Aprovar', adjust: 'Pedir ajuste', pass: 'Entrega', fix: 'Correção solicitada',
  question: 'Pergunta', reconcile: 'Conferência necessária',
}

export function Flow({ card, plan, options, onStart }: {
  card: string; plan?: Plan; options?: object; onStart: () => void
}) {
  const path = '/api/cards/' + encodeURIComponent(card) + '/runs'
  const qc = useQueryClient()
  const query = useQuery({ queryKey: [path], queryFn: () => get<Run | null>(path), retry: false })
  const run = query.data
  const active = run && run.state !== 'completed' && run.state !== 'cancelled'
  const runId = active ? run.id : undefined
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => {
    if (!runId) return
    if (typeof EventSource === 'undefined') return
    const source = new EventSource('/api/runs/' + runId + '/events')
    source.onmessage = e => {
      const next = JSON.parse(e.data) as Run
      qc.setQueryData<Run>([path], current => current && (current.id !== next.id || current.version > next.version) ? current : next)
    }
    return () => source.close()
  }, [runId, path, qc])

  const choices: string[] = []
  if (active) {
    if (run.state === 'waiting') choices.push(...(run.question ? ['answer'] : ['approve', 'adjust']))
    if (run.state === 'running' || run.state === 'ready') choices.push('pause')
    if (run.state === 'paused') choices.push('resume')
    choices.push('cancel')
  } else if (plan?.executable && query.isSuccess) choices.push('start')

  // A credencial só existe no formulário e no cabeçalho da requisição.
  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    const form = e.currentTarget
    const action = ((e.nativeEvent as SubmitEvent).submitter as HTMLButtonElement | null)?.value
    if (!action || busy || !choices.includes(action)) return
    const data = new FormData(form)
    const decision = ['approve', 'adjust', 'answer'].includes(action)
    const comment = String(data.get('comment') ?? '').trim()
    if (['adjust', 'answer'].includes(action) && !comment) { setError('Informe a resposta ou o motivo do ajuste.'); return }
    if (action === 'cancel' && !window.confirm('Cancelar a execução e preservar o worktree?')) return
    const url = action === 'start' ? path : '/api/runs/' + run?.id + (decision ? '/decisions' : '/actions')
    const body = action === 'start' ? { ...options, hash: plan?.hash, request_id: crypto.randomUUID() } :
      { version: run?.version, action, digest: run?.digest, comment }
    setBusy(true)
    setError('')
    form.reset()
    try {
      const res = await fetch(url, { method: 'POST', headers: {
        'Content-Type': 'application/json', Authorization: 'Bearer ' + data.get('key'),
      }, body: JSON.stringify(body), redirect: 'error' })
      if (!res.ok) throw new Error((await res.json()).error || 'Ação recusada')
      if (action === 'start') onStart()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Falha ao enviar a decisão')
    } finally {
      await query.refetch()
      setBusy(false)
    }
  }
  if (query.error) return <p role="alert">{query.error.message}</p>
  if (!run && !choices.length) return plan && query.isSuccess ? <p style={muted}>Somente simulação. O piloto exige configuração local para este projeto, rotas compatíveis, cenário normal e teto em USD.</p> : null
  const current = run?.plan.steps[run.index]
  const evidence = run?.history?.slice().reverse().find(item => item.detail && item.kind !== 'approve' && item.kind !== 'route')
  return <section style={{ ...panel, marginBlock: 12 }} aria-label="Execução do card">
    {run && <>
      <strong aria-live="polite">Execução #{run.id} · {labels[run.state]}</strong>
      <span>{current?.title} · {current?.name} · {providerLabel(current?.provider ?? '')} {current?.model}</span>
      <span style={muted}>Gasto {money(run.spent)} · Reservado {money(run.reserved)} · Teto {money(run.budget)}</span>
      <code style={{ overflowWrap: 'anywhere' }}>{run.worktree}</code>
      {run.pending?.length ? <strong>{run.question ? 'Resposta' : 'Aprovação'} de {run.pending.join(' e ')}</strong> : null}
      {evidence && <div style={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{evidence.detail}</div>}
      {!!run.evidence?.length && <section aria-label="Resultados dos testes" style={{ ...panel, padding: 12 }}>
        <strong>QA isolado</strong>
        {run.evidence.map((item, i) => <div key={i} style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'baseline', gap: 8 }}>
          <strong>{item.exit === 0 ? 'Passou' : item.exit === 1 ? 'Falhou' : 'Inconclusivo'}</strong>
          <code style={{ overflowWrap: 'anywhere' }}>{item.file}</code>
          <span style={muted}>{item.millis} ms · {item.target === 'back' ? 'Backend' : 'Frontend'} · {new Date(item.started).toLocaleTimeString()}</span>
          <code title={item.tree}>{item.tree.slice(0, 10)}</code>
          {run.tree !== item.tree && <span style={muted}>Versão anterior</span>}
        </div>)}
      </section>}
      <details><summary>Histórico e evidências</summary>
        <p style={muted}>Iniciada por {run.owner} · Revisões recusadas {run.failures}</p>
        <code style={{ overflowWrap: 'anywhere' }}>Base {run.base} · Trace {run.trace}</code>
        <ol>{run.history?.map((item, i) => <li key={i} style={{ marginBlock: 8, overflowWrap: 'anywhere' }}>
          <strong>{run.plan.steps.find(x => x.id === item.step)?.title} · {item.kind === 'start' ? 'Etapa iniciada' : actions[item.kind] ?? item.kind}</strong>
          <small> {new Date(item.at).toLocaleString()} {item.actor} {item.role}</small>
          <div style={{ whiteSpace: 'pre-wrap' }}>{item.detail}</div>
        </li>)}</ol>
      </details>
    </>}
    {choices.includes('start') && <div>
      <strong>Execução real · Rotas da equipe</strong>
      <p>Os provedores selecionados poderão receber a demanda e os arquivos abaixo. A execução pode consumir créditos e alterar arquivos em um worktree separado.</p>
      {plan?.checks?.length ? <div>
        <strong>Testes em cópia isolada</strong>
        <ul>{plan.checks.map(check => <li key={check.file}>{check.file} · até {check.seconds} s · {check.target === 'back' ? 'Backend' : 'Frontend'}</li>)}</ul>
      </div> : <p style={muted}>QA por análise estática. Nenhum teste executável configurado.</p>}
      <ul>{Object.entries(plan?.paths ?? {}).map(([name, area]) => <li key={name}><code>{name}</code> · {area === 'read' ? 'leitura' : area}</li>)}</ul>
    </div>}
    {!!choices.length && <form key={run?.version ?? plan?.hash} style={{ display: 'grid', gap: 10 }} onSubmit={submit} autoComplete="off">
      {run?.state === 'waiting' && <label>Resposta ou justificativa<textarea name="comment" maxLength={4000} style={{ ...input, width: '100%' }} /></label>}
      <label>Chave pessoal de autorização <input name="key" type="password" required minLength={32} autoComplete="off" style={input} /></label>
      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8 }}>
        {choices.map((action, i) => <button key={action} disabled={busy} style={i === 0 ? btnPrimary : btn} value={action}>{actions[action]}</button>)}
      </div>
    </form>}
    {error && <p role="alert">{error}</p>}
  </section>
}
