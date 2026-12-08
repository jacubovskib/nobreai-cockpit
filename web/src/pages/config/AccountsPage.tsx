import { useCallback, useState, type ComponentType, type CSSProperties, type ReactNode } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ApiError, del, post, put } from '../../api/client'
import { usePlanLimits, usePlatformAccounts, useSettings } from '../../api/queries'
import type { AccountPlanLimits, AccountView, AccountsResp, Company, PlanWindowState, PlatformProvider, Project } from '../../api/types'
import { TerminalView } from '../../ui/TerminalView'
import { ErrorLine, btn, btnPrimary, h2, input, muted, panel } from '../card/shared'
import { ActiveIn, AddAccount, LoginBox, ShellHook, activeIn, statusText, useAccounts, type TermProps } from './Accounts'
import { AssignDialog } from './AssignDialog'
import { ConfirmRemove } from './ConfirmRemove'
import { PlatformAccounts } from './PlatformAccounts'
import { resetLabel, windowView } from './usage'

// Configuração › Contas, organizada por conta: o limite de troca no topo, um
// cartão por conta do Claude (uso, onde está atribuída e ações), o espaço das
// plataformas (GitHub e Trello), o "+ Adicionar conta" de todos os providers e
// o gancho do zsh.

export type Platform = PlatformProvider

const parseNum = (s: string) => (s.trim() === '' ? NaN : Number(s.trim()))
const pill: CSSProperties = { display: 'inline-block', fontSize: 12, padding: '1px 8px', borderRadius: 9, background: 'var(--border)', margin: '2px 4px 2px 0' }
const card: CSSProperties = { ...panel, background: 'var(--bg)', padding: 14, gap: 8 }

// SwitchLimit: o limite de troca automática, que salva só account_switch_pct
// (o PUT /api/settings mescla o resto).
function SwitchLimit() {
  const settings = useSettings()
  return (
    <section aria-labelledby="troca-t" style={panel}>
      <h2 id="troca-t" style={h2}>Troca de conta</h2>
      {settings.isError && <ErrorLine error={settings.error} />}
      {settings.data && <SwitchForm initial={settings.data.account_switch_pct ?? 90} />}
    </section>
  )
}

function SwitchForm({ initial }: { initial: number }) {
  const qc = useQueryClient()
  const [v, setV] = useState(String(initial))
  const [bad, setBad] = useState<Error | null>(null)
  const save = useMutation({
    mutationFn: (n: number) => put('/api/settings', { account_switch_pct: n }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['settings'] }),
  })
  const submit = () => {
    const n = parseNum(v)
    if (!(Number.isInteger(n) && (n === 0 || (n >= 50 && n <= 100)))) return setBad(new Error('O limite de troca de conta precisa ser 0 (desligado) ou um número de 50 a 100.'))
    setBad(null)
    save.mutate(n)
  }
  return (
    <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 12 }}>
      <span style={{ fontSize: 14 }}>
        Trocar de conta do Claude ao chegar em{' '}
        <input style={{ ...input, width: 70 }} inputMode="numeric" aria-label="Limite de troca de conta (%)" aria-describedby="switch-pct-hint" value={v} onChange={(e) => setV(e.target.value)} />
        {' '}% do limite (5h ou semanal)
      </span>
      <button type="button" style={btnPrimary} disabled={save.isPending} onClick={submit}>{save.isPending ? 'Salvando…' : 'Salvar'}</button>
      {save.isSuccess && !save.isPending && !bad && <span role="status" style={{ ...muted, color: 'var(--ok)' }}>Salvo.</span>}
      <span id="switch-pct-hint" style={{ ...muted, flexBasis: '100%' }}>Vale para empresas com mais de uma conta. 0 desliga.</span>
      <ErrorLine error={bad ?? save.error} />
    </div>
  )
}

function UsageBar({ title, w, weekly }: { title: string; w: PlanWindowState | null | undefined; weekly: boolean }) {
  const v = windowView(w)
  const reset = v.pct != null && w?.resets_at ? resetLabel(w.resets_at, weekly) : ''
  const width = v.pct == null ? 0 : Math.min(100, Math.max(0, v.pct))
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
      <div style={{ display: 'flex', gap: 6, fontSize: 13 }}>
        <span>{title}</span><span style={muted}>·</span><span style={muted}>{v.label}</span>
        {reset && <span style={muted}>· {reset}</span>}
      </div>
      <div aria-hidden="true" style={{ height: 6, borderRadius: 3, background: 'var(--border)', overflow: 'hidden' }}>
        <div style={{ height: '100%', width: `${width}%`, background: width >= 90 ? 'var(--warn)' : '#4f8cff' }} />
      </div>
    </div>
  )
}

// assignedTo: as pílulas de "Atribuída a" (empresas com o papel na lista de
// troca, depois os projetos ligados à conta).
function assignedTo(account: string, data: AccountsResp, companies: Company[], projects: Project[]): string[] {
  if (account === '') return []
  const out: string[] = []
  for (const c of companies) {
    const i = (c.claude_accounts ?? []).indexOf(account)
    if (i >= 0) out.push(`${c.name} · ${i === 0 ? 'principal' : `reserva ${i + 1}`}`)
  }
  const byId = new Map(projects.map((p) => [p.id, p]))
  for (const [id, a] of Object.entries(data.projects ?? {})) {
    if (a === account) out.push(`projeto ${byId.get(Number(id))?.name ?? id}`)
  }
  return out
}

function ClaudeCard({ a, data, companies, projects, usage, assignBlocked, removing, onAssign, onRelogin, onRemove }: {
  a: AccountView; data: AccountsResp; companies: Company[]; projects: Project[]; usage?: AccountPlanLimits
  assignBlocked?: string; removing: boolean
  onAssign(): void; onRelogin(): void; onRemove(): void
}) {
  const [confirming, setConfirming] = useState(false)
  const label = a.name || 'atual'
  const pills = assignedTo(a.name, data, companies, projects)
  return (
    <article aria-label={`Conta ${label}`} style={card}>
      <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
        <span>
          <strong>{label}</strong>{a.default && <span style={muted}> (padrão)</span>}
          <ActiveIn names={activeIn(data.active_by_company, companies, a.name)} />
        </span>
        <span style={muted}>{statusText(a.status)}</span>
      </div>
      <UsageBar title="5h" w={usage?.five_hour} weekly={false} />
      <UsageBar title="Semanal" w={usage?.seven_day} weekly />
      {data.managed && (
        <div style={{ fontSize: 13 }}>
          Atribuída a:{' '}
          {pills.length === 0 ? <span style={muted}>nenhuma empresa nem projeto</span> : pills.map((p) => <span key={p} style={pill}>{p}</span>)}
        </div>
      )}
      {confirming ? (
        <ConfirmRemove
          label={a.name} question="Remover a conta do cadastro? A pasta fica no disco." pending={removing}
          onConfirm={onRemove} onCancel={() => setConfirming(false)}
        />
      ) : (
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8 }}>
          {data.managed && <button type="button" style={btn} disabled={assignBlocked !== undefined} title={assignBlocked} onClick={onAssign}>Atribuir…</button>}
          {data.managed && <button type="button" style={btn} onClick={onRelogin}>Entrar de novo</button>}
          {!a.default && <button type="button" style={btn} aria-label={`Remover ${a.name}`} onClick={() => setConfirming(true)}>Remover</button>}
        </div>
      )}
    </article>
  )
}

export function AccountsPage({ projects, companies, Term = TerminalView as ComponentType<TermProps>, platforms, onAddPlatform, platformsOff = false, platformAdding = false, assignBlocked }: {
  projects: Project[]; companies: Company[]; Term?: ComponentType<TermProps>
  // assignBlocked: por que o Atribuir… está desligado (empresas ainda não
  // lidas: salvar com a lista vazia tiraria a conta de todas); undefined = liberado.
  assignBlocked?: string
  // platforms: a seção das contas de plataforma (Tarefa 7), abaixo do Claude.
  platforms?: ReactNode
  onAddPlatform?: (provider: Platform) => void
  // platformsOff: sem área segura (503): GitHub e Trello ficam desligados no seletor.
  platformsOff?: boolean
  // platformAdding: o formulário de uma plataforma está aberto.
  platformAdding?: boolean
}) {
  const qc = useQueryClient()
  const list = useAccounts()
  const plan = usePlanLimits()
  const [picking, setPicking] = useState(false)
  const [adding, setAdding] = useState(false)
  const [assigning, setAssigning] = useState<string | null>(null)
  const [login, setLogin] = useState<{ name: string; id: string } | null>(null)
  const [err, setErr] = useState<unknown>(null)
  const refresh = () => qc.invalidateQueries({ queryKey: ['accounts'] })
  const remove = useMutation({ mutationFn: (name: string) => del<{ kept_dir: string }>(`/api/accounts/${encodeURIComponent(name)}`), onSuccess: refresh, onError: setErr })
  const relogin = useMutation({
    mutationFn: (name: string) => post<{ terminal_id: string }>(`/api/accounts/${encodeURIComponent(name)}/login`),
    onSuccess: (r, name) => setLogin({ name, id: r.terminal_id }),
    onError: setErr,
  })
  const data = list.data
  const usageOf = (a: AccountView) => {
    const all = plan.data?.accounts ?? []
    return all.find((p) => p.name === a.name) ?? (a.default ? all.find((p) => p.default) : undefined)
  }
  const platformTitle = platformsOff ? 'Área segura indisponível' : onAddPlatform ? undefined : 'Em breve'
  const choose = (p: 'claude' | Platform) => {
    setPicking(false)
    if (p === 'claude') setAdding(true)
    else onAddPlatform?.(p)
  }
  return (
    <>
      <SwitchLimit />
      <section id="contas" aria-labelledby="contas-t" style={panel}>
        <div style={{ display: 'flex', flexWrap: 'wrap', justifyContent: 'space-between', gap: 12 }}>
          <div>
            <h2 id="contas-t" style={h2}>Agentes · Claude</h2>
            <p style={{ ...muted, margin: '4px 0 0' }}>Cada conta tem a própria pasta e o próprio login. A empresa usa a principal e troca para a reserva no limite; o projeto atribuído a uma conta abre o Claude com ela, no Cockpit e no seu terminal.</p>
          </div>
        </div>
        {list.isError && <ErrorLine error={list.error} />}
        {data?.accounts.map((a) => (
          <ClaudeCard
            key={a.name || 'padrao'} a={a} data={data} companies={companies} projects={projects} usage={usageOf(a)}
            assignBlocked={assignBlocked} removing={remove.isPending && remove.variables === a.name}
            onAssign={() => setAssigning(a.name)} onRelogin={() => relogin.mutate(a.name)} onRemove={() => remove.mutate(a.name)}
          />
        ))}
        {remove.data && <p role="status" style={muted}>Conta removida do cadastro. A pasta ficou em {remove.data.kept_dir}.</p>}
        {err != null && <ErrorLine error={err} />}
        {login && <LoginBox name={login.name} id={login.id} Term={Term} onDone={() => { setLogin(null); refresh() }} />}
      </section>
      {platforms}
      {/* "+ Adicionar conta" no fim, depois das plataformas: vale para todos os providers. */}
      <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
        {!adding && !picking && !platformAdding && <div><button type="button" style={btnPrimary} onClick={() => setPicking(true)}>+ Adicionar conta</button></div>}
        {picking && (
          <div role="group" aria-label="Escolher o provider" style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 8 }}>
            <span style={muted}>Que conta?</span>
            <button type="button" style={btn} onClick={() => choose('claude')}>Claude</button>
            <button type="button" style={btn} disabled={!onAddPlatform || platformsOff} title={platformTitle} onClick={() => choose('github')}>GitHub</button>
            <button type="button" style={btn} disabled={!onAddPlatform || platformsOff} title={platformTitle} onClick={() => choose('trello')}>Trello</button>
            <button type="button" style={btn} onClick={() => setPicking(false)}>Cancelar</button>
          </div>
        )}
        {adding && data && (
          <div style={panel}>
            <AddAccount data={data} onCancel={() => setAdding(false)} onCreated={(name, id) => { setAdding(false); refresh(); if (id) setLogin({ name, id }) }} />
          </div>
        )}
      </div>
      {data && data.accounts.length > 1 && <div style={panel}><ShellHook /></div>}
      {assigning !== null && data && assignBlocked === undefined && (
        <AssignDialog account={assigning} data={data} companies={companies} projects={projects} onClose={() => setAssigning(null)} />
      )}
    </>
  )
}

// AccountsScreen: a tela de Contas completa, com a seção das plataformas
// encaixada e o "+ Adicionar conta" abrindo o formulário do GitHub ou do Trello.
export function AccountsScreen({ projects, companies, Term, assignBlocked }: {
  projects: Project[]; companies: Company[]; Term?: ComponentType<TermProps>; assignBlocked?: string
}) {
  const [adding, setAdding] = useState<Platform | null>(null)
  const done = useCallback(() => setAdding(null), [])
  const list = usePlatformAccounts()
  const off = list.error instanceof ApiError && list.error.status === 503
  return (
    <AccountsPage
      projects={projects} companies={companies} Term={Term} onAddPlatform={setAdding} platformsOff={off} platformAdding={adding !== null}
      assignBlocked={assignBlocked}
      platforms={<PlatformAccounts companies={companies} projects={projects} adding={adding} onAdded={done} assignBlocked={assignBlocked} />}
    />
  )
}
