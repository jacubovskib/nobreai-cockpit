import { Flow } from './Flow'
import { useState, type CSSProperties } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { cliProviders, apiProviders, providerLabel, personas, roles, type Persona, type Profile, type Role, type Route } from '../../api/personas'
import { btn, btnPrimary, h2, input, muted, panel } from '../card/shared'

const row: CSSProperties = { display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }
const field: CSSProperties = { display: 'grid', gap: 5, flex: '1 1 160px', minWidth: 0 }
const blank = (): Route => ({ provider: 'codex', model: '', account_id: 0 })
const roleKeys = Object.keys(roles) as Role[]

function RouteEditor({ label, routes, update }: { label: string; routes: Route[]; update: (routes: Route[]) => void }) {
  return <fieldset style={{ ...panel, minWidth: 0 }}>
    <legend>{label}</legend>
    {routes.map((route, index) => {
      const isAPI = !!apiProviders[route.provider]
      const providers = isAPI ? apiProviders : cliProviders
      const replace = (next: Route) => update(routes.map((r, i) => i === index ? next : r))
      const reorder = (next: Route[]) => update(next.map((r, i) => i === 0 ? { ...r, allow_paid_fallback: false } : r))
      return <div key={index} style={{ display: 'grid', gap: 10, borderBottom: '1px solid var(--border)', paddingBottom: 14 }}>
        <div style={row}>
          <strong style={{ flex: 1 }}>{index === 0 ? 'Principal' : 'Alternativa ' + index}</strong>
          {index > 0 && <button type="button" style={btn} onClick={() => {
            const next = routes.slice()
            next.splice(index, 1)
            next.splice(index - 1, 0, route)
            reorder(next)
          }}>Subir prioridade</button>}
          <button type="button" style={btn} onClick={() => reorder(routes.filter((_, i) => i !== index))}>Remover</button>
        </div>
        <div style={row}>
          <label style={field}>Modalidade
            <select style={input} value={isAPI ? 'api' : 'cli'} onChange={e => replace({ ...blank(), provider: e.target.value === 'api' ? 'openai' : 'codex' })}>
              <option value="cli">CLI</option><option value="api">API</option>
            </select>
          </label>
          <label style={field}>Provedor
            <select style={input} value={route.provider} onChange={e => replace({ ...blank(), provider: e.target.value })}>
              {Object.entries(providers).map(([id, name]) => <option key={id} value={id}>{name}</option>)}
            </select>
          </label>
          <label style={field}>Modelo<input style={input} placeholder="Padrão" value={route.model}
            onChange={e => replace({ ...route, model: e.target.value, allow_paid_fallback: false })} /></label>
          <label style={field}>Conta (0 = padrão)<input style={input} type="number" min="0" value={route.account_id}
            onChange={e => replace({ ...route, account_id: Number(e.target.value), allow_paid_fallback: false })} /></label>
        </div>
        {index > 0 && isAPI && <label>
          <input type="checkbox" checked={route.allow_paid_fallback ?? false}
            onChange={e => replace({ ...route, allow_paid_fallback: e.target.checked })} /> Autorizar troca automática para {providers[route.provider]} com possível cobrança
          <div style={muted}>Exige teto em USD na execução. Mudar conta ou modelo revoga a autorização.</div>
        </label>}
      </div>
    })}
    <button type="button" style={{ ...btn, alignSelf: 'start' }} onClick={() => update([...routes, blank()])}>{routes.length ? 'Adicionar alternativa' : 'Definir rota'}</button>
  </fieldset>
}

function Editor({ current, save, cancel, pending }: { current?: Persona; save: (p: Profile) => void; cancel: () => void; pending: boolean }) {
  const [draft, setDraft] = useState<Profile>(current ?? { name: '', role: 'lead', routes: { main: [blank()] } })
  const [budget, setBudget] = useState(draft.budget_cents ? String(draft.budget_cents / 100) : '')
  const [sources, setSources] = useState(draft.sources?.join('\n') ?? '')
  const areas = draft.role === 'engineer' ? { main: 'Padrão', back: 'Backend', front: 'Frontend', review: 'Revisão' } : { main: 'Padrão' }
  return <form style={panel} onSubmit={e => {
    e.preventDefault()
    save({ ...draft, budget_cents: Math.round(Number(budget) * 100), routes: draft.role === 'engineer' ? draft.routes : { main: draft.routes?.main ?? [] }, sources: sources.split('\n').map(s => s.trim()).filter(Boolean) })
  }}>
    <strong>{current ? 'Nova versão de ' + current.name : 'Nova persona'}</strong>
    <div style={row}>
      <label style={field}>Avatar (emoji)<input style={input} maxLength={12} placeholder="Opcional" value={draft.portrait ?? ""} onChange={e => setDraft({ ...draft, portrait: e.target.value })} /></label>
      <label style={field}>Nome<input style={input} required maxLength={100} value={draft.name} onChange={e => setDraft({ ...draft, name: e.target.value })} /></label>
      <label style={field}>Função<select disabled={!!current} style={input} value={draft.role} onChange={e => setDraft({ ...draft, role: e.target.value as Role })}>
        {roleKeys.map(k => <option key={k} value={k}>{roles[k]}</option>)}
      </select></label>
    </div>
    <label style={fieldStyle}>Missão<input style={input} value={draft.mission ?? ''} onChange={e => setDraft({ ...draft, mission: e.target.value })} /></label>
    <label style={fieldStyle}>Instruções<textarea style={input} rows={3} value={draft.instructions ?? ''} onChange={e => setDraft({ ...draft, instructions: e.target.value })} /></label>
    <label style={fieldStyle}>Fontes locais (um caminho relativo por linha)<textarea style={input} value={sources} onChange={e => setSources(e.target.value)} /></label>
    <label style={fieldStyle}>Teto da persona por execução (USD)
      <input type="number" min="0.01" step="0.01" max="1000000" placeholder="Usar apenas o teto do card" style={input}
        value={budget} onChange={e => setBudget(e.target.value)} />
    </label>
    <small style={muted}>O teto é compartilhado entre as etapas e contas desta persona. As credenciais ficam no daemon.</small>
    {Object.entries(areas).map(([key, label]) => <RouteEditor key={key} label={label} routes={draft.routes?.[key] ?? []}
      update={routes => setDraft({ ...draft, routes: { ...draft.routes, [key]: routes } })} />)}
    <div style={row}>
      <button style={btnPrimary} disabled={pending}>Salvar versão</button>
      <button type="button" style={btn} disabled={pending} onClick={cancel}>Cancelar</button>
      <span style={muted}>Ative a versão após salvar.</span>
    </div>
  </form>
}
const fieldStyle = { display: 'grid', gap: 5 }

export function TeamRoom({ project }: { project: number }) {
  const api = personas(project)
  const team = useQuery({ queryKey: ['personas', project], queryFn: api.list })
  const [editing, edit] = useState<Persona | 'new' | null>(null)
  const action = useMutation({
    mutationFn: (run: () => Promise<unknown>) => run(),
    onSuccess: async () => { edit(null); await team.refetch() },
    onError: () => { void team.refetch() },
  })
  const all = team.data ?? []
  const latest = all.filter((v, i) => all.findIndex(x => x.id === v.id) === i)
  const error = action.error ?? team.error
  return <section style={panel}>
    <div style={{ ...row, justifyContent: 'space-between' }}>
      <h2 style={h2}>Sala da equipe</h2>
      <button style={btn} disabled={!!editing || action.isPending} onClick={() => edit('new')}>Criar persona</button>
    </div>
    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit,minmax(155px,1fr))', gap: 10 }}>
      {roleKeys.map(role => {
        const active = all.find(v => v.active && v.role === role)
        return <div style={{ ...panel, padding: 12, gap: 6 }} key={role}>
          <span style={muted}>{roles[role]}</span>
          <strong style={{ overflowWrap: 'anywhere' }}>{active ? (active.portrait ? active.portrait + ' ' : '') + active.name + ' · v' + active.revision : 'Sem persona'}</strong>
          {active && <small>{active.mission || active.routes?.main?.[0]?.provider}</small>}
        </div>
      })}
    </div>
    {latest.map(v => {
      const active = all.find(x => x.id === v.id && x.active)
      return <div key={v.id} style={row}>
        <span style={{ flex: 1 }}>{v.name} · {roles[v.role]} · v{v.revision}{active && ' (ativa v' + active.revision + ')'}</span>
        {!editing && <>
          <button disabled={action.isPending} style={btn} onClick={() => edit(v)}>Editar</button>
          {active && !v.active && <details><summary>Comparar versões</summary>
            {[active, v].map(x => <div key={x.revision} style={panel}>
              <strong>v{x.revision} · {x.name}</strong>
              <span>{x.mission}</span><span>{x.instructions}</span>
              <span>{x.sources?.join(', ')}</span>
              {Object.entries(x.routes ?? {}).map(([area, routes]) => <small key={area}>{area} · {routes.map(r => [providerLabel(r.provider), r.model, r.account_id || 'padrão', r.allow_paid_fallback ? '· troca autorizada' : ''].join(' ')).join(' → ')}</small>)}
            </div>)}
          </details>}
          {!v.active && <button style={btn} disabled={action.isPending} onClick={() => action.mutate(() => api.activate(v, all.find(x => x.role === v.role && x.active)))}>Ativar v{v.revision}</button>}
          {!active && <button style={btn} disabled={action.isPending} onClick={() => action.mutate(() => api.archive(v))}>Arquivar</button>}
        </>}
      </div>
    })}
    {editing && <Editor current={editing === 'new' ? undefined : editing} cancel={() => { edit(null); action.reset() }} pending={action.isPending}
      save={profile => action.mutate(() => api.save(profile, editing === 'new' ? undefined : editing))} />}
    {error && <p role="alert">{error.message}</p>}
  </section>
}

export function Preview({ card, project }: { card: string; project: number }) {
  const preview = useMutation({ mutationFn: (options: object) => personas(project).preview(card, options) })
  return <details style={panel}>
    <summary style={{ cursor: 'pointer' }}>Orquestrar · Simulação e execução</summary>
    <p style={muted}>Simular não inicia agentes. Estimativa por etapa com 1.000 tokens de entrada e 500 de saída. A prévia usa as cotas locais disponíveis da conta padrão. Não consulta os provedores.</p>
    <form onChange={() => preview.reset()} onSubmit={e => {
      e.preventDefault()
      const data = new FormData(e.currentTarget)
      preview.mutate({ scope: data.get('scope'), level: data.get('level'), scenario: data.get('scenario'), budget_cents: Math.round(Number(data.get('budget')) * 100) })
    }}>
      <fieldset disabled={preview.isPending} style={{ ...row, border: 0, padding: 0 }}>
        <label style={field}>Escopo<select name="scope" style={input}>
          <option value="both">Backend e frontend</option><option value="back">Backend</option><option value="front">Frontend</option>
        </select></label>
        <label style={field}>Autonomia<select name="level" defaultValue="N2" style={input}>
          <option value="N1">N1 · Supervisionado</option><option value="N2">N2 · Guiado</option><option value="N3">N3 · Autônomo</option>
        </select></label>
        <label style={field}>Teto em USD<input style={input} name="budget" type="number" min="0.01" step="0.01" placeholder="Sem teto" /></label>
        <label style={field}>Cenário<select style={input} name="scenario">
          <option value="">Normal</option><option value="quota">Engenharia sem cota</option><option value="agy">Antigravity indisponível</option><option value="qa">QA pede ajuste</option>
        </select></label>
        <button style={btnPrimary}>Simular</button>
      </fieldset>
    </form>
    {preview.error && <p role="alert">{preview.error.message}</p>}
    {preview.data && <p aria-live="polite">{preview.data.total == null ? 'Estimativa total indisponível' : 'Total estimado de US$ ' + preview.data.total.toFixed(5)}
      {preview.data.over_budget && <strong> · Acima do teto informado</strong>}
    </p>}
    {preview.data && <ol aria-label="Etapas simuladas">
      {preview.data.steps.map(step => <li key={step.id} style={{ marginBlock: 12 }}>
        <strong>{step.title} · {step.name || 'Sem persona'}</strong> — {providerLabel(step.provider)} {step.model} {step.account_id ? "· conta " + step.account_id : ""}
        <div style={muted}>{step.estimate == null ? 'Custo desconhecido' : 'US$ ' + step.estimate.toFixed(5)}
          {!!step.budget_cents && ' · Teto da persona US$ ' + (step.budget_cents / 100).toFixed(2)}
          {step.candidates?.slice(1).map((route, i) => <div key={i}>Alternativa {i + 1} · {providerLabel(route.provider)} {route.model} · conta {route.account_id || 'padrão'} {route.allow_paid_fallback && '· troca autorizada'}</div>)}
          {!!step.gates?.length && ' · Aprovação de ' + step.gates.join(' e ')}
        </div>
        {step.issues?.map((issue, i) => <div key={i}>{issue}</div>)}
      </li>)}
    </ol>}
    <Flow card={card} plan={preview.data} options={preview.variables} onStart={() => preview.reset()} />
  </details>
}
