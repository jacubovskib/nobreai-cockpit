import { useEffect, useState, type CSSProperties, type FormEvent } from 'react'
import { ApiError } from '../../api/client'
import { useCheckPlatformAccount, useCreatePlatformAccount, useDeletePlatformAccount, usePlatformAccounts, useReplacePlatformSecret } from '../../api/queries'
import type { Company, PlatformAccount, PlatformProvider, PlatformSecret, Project } from '../../api/types'
import { ErrorLine, btn, btnPrimary, h2, input, muted, panel } from '../card/shared'
import { PlatformAssignDialog } from './AssignDialog'
import { ConfirmRemove } from './ConfirmRemove'

// Plataformas na tela de Contas: um cartão por conta do GitHub ou do Trello e
// o formulário de cadastro. O token só passa pelo campo (type=password) e
// pelo corpo da requisição: some do campo depois de salvar e depois de erro,
// e nunca entra em chave de cache, URL ou log.

export const providerLabel: Record<PlatformProvider, string> = { github: 'GitHub', trello: 'Trello' }
const TRELLO_KEYS = 'https://trello.com/power-ups/admin'

const pill: CSSProperties = { display: 'inline-block', fontSize: 12, padding: '1px 8px', borderRadius: 9, background: 'var(--border)', margin: '2px 4px 2px 0' }
const card: CSSProperties = { ...panel, background: 'var(--bg)', padding: 14, gap: 8 }
const field: CSSProperties = { display: 'flex', flexDirection: 'column', gap: 4, fontSize: 13 }
const secret = { type: 'password', autoComplete: 'off', spellCheck: false, style: input } as const

const missingKey = new Error('informe a chave da API do Trello')
const missingName = new Error('informe o nome da conta')

// checkedLabel: "hoje 09:12" ou "07/12/2026 18:03".
function checkedLabel(at: string): string {
  const d = new Date(at)
  const hm = d.toLocaleTimeString('pt-BR', { hour: '2-digit', minute: '2-digit' })
  return d.toDateString() === new Date().toDateString() ? `hoje ${hm}` : `${d.toLocaleDateString('pt-BR')} ${hm}`
}

function assigned(a: PlatformAccount, companies: Company[], projects: Project[]): string[] {
  const cs = new Map(companies.map((c) => [c.id, c.name]))
  const ps = new Map(projects.map((p) => [p.id, p.name]))
  return [
    ...(a.companies ?? []).map((id) => cs.get(id) ?? `empresa ${id}`),
    ...(a.projects ?? []).map((id) => `projeto ${ps.get(id) ?? id}`),
  ]
}

// SecretFields: token (e, no Trello, a chave da API), sempre type=password.
function SecretFields({ provider, tokenLabel, token, setToken, apiKey, setKey }: {
  provider: PlatformProvider; tokenLabel: string; token: string; setToken(v: string): void; apiKey: string; setKey(v: string): void
}) {
  return (
    <>
      {provider === 'trello' && (
        <label style={field}>
          Chave da API
          <input {...secret} value={apiKey} onChange={(e) => setKey(e.target.value)} />
        </label>
      )}
      <label style={field}>
        {tokenLabel}
        <input {...secret} value={token} onChange={(e) => setToken(e.target.value)} />
      </label>
      {provider === 'trello' && (
        <a href={TRELLO_KEYS} target="_blank" rel="noreferrer" style={{ fontSize: 13 }}>onde gerar a chave e o token</a>
      )}
    </>
  )
}

// useSecretForm: o token e a chave do formulário, limpos depois de qualquer
// erro (local ou do servidor) e depois de salvar. A falta da chave do Trello
// barra antes de enviar.
function useSecretForm(provider: PlatformProvider) {
  const [token, setToken] = useState('')
  const [apiKey, setKey] = useState('')
  const [bad, setBad] = useState<Error | null>(null)
  const clear = () => { setToken(''); setKey('') }
  // body: o segredo a enviar, ou null se faltar algo (bad diz o quê).
  const body = (): PlatformSecret | null => {
    if (token.trim() === '') { setBad(new Error('informe o token')); clear(); return null }
    if (provider === 'trello' && apiKey.trim() === '') { setBad(missingKey); clear(); return null }
    setBad(null)
    return provider === 'trello' ? { token: token.trim(), key: apiKey.trim() } : { token: token.trim() }
  }
  return { token, setToken, apiKey, setKey, bad, clear, body }
}

function AddPlatformForm({ provider, onDone }: { provider: PlatformProvider; onDone(): void }) {
  const create = useCreatePlatformAccount()
  const [name, setName] = useState('')
  const [noName, setNoName] = useState(false)
  const f = useSecretForm(provider)
  const label = providerLabel[provider]
  const submit = (e: FormEvent) => {
    e.preventDefault()
    const n = name.trim()
    setNoName(n === '')
    if (n === '') return f.clear()
    const s = f.body()
    if (!s) return
    create.mutate({ provider, name: n, ...s }, { onSuccess: onDone, onSettled: f.clear })
  }
  return (
    <form aria-label={`Adicionar conta do ${label}`} onSubmit={submit} style={{ ...card, maxWidth: 520 }}>
      <strong style={{ fontSize: 14 }}>Nova conta do {label}</strong>
      <label style={field}>
        Nome da conta
        <input style={input} value={name} placeholder="ex.: nobretech" onChange={(e) => setName(e.target.value)} />
      </label>
      <SecretFields provider={provider} tokenLabel="Token" token={f.token} setToken={f.setToken} apiKey={f.apiKey} setKey={f.setKey} />
      <div style={{ display: 'flex', gap: 8 }}>
        <button type="submit" style={btnPrimary} disabled={create.isPending}>{create.isPending ? 'Salvando…' : 'Salvar'}</button>
        <button type="button" style={btn} onClick={onDone}>Cancelar</button>
      </div>
      <ErrorLine error={noName ? missingName : f.bad ?? create.error} />
    </form>
  )
}

function ReplaceSecretForm({ a, title, onDone }: { a: PlatformAccount; title: string; onDone(): void }) {
  const replace = useReplacePlatformSecret()
  const f = useSecretForm(a.provider)
  const submit = (e: FormEvent) => {
    e.preventDefault()
    const s = f.body()
    if (!s) return
    replace.mutate({ id: a.id, body: s }, { onSuccess: onDone, onSettled: f.clear })
  }
  return (
    <form aria-label={`Trocar token de ${title}`} onSubmit={submit} style={{ display: 'flex', flexDirection: 'column', gap: 8, maxWidth: 520 }}>
      <SecretFields provider={a.provider} tokenLabel="Novo token" token={f.token} setToken={f.setToken} apiKey={f.apiKey} setKey={f.setKey} />
      <div style={{ display: 'flex', gap: 8 }}>
        <button type="submit" style={btnPrimary} disabled={replace.isPending}>{replace.isPending ? 'Salvando…' : 'Salvar'}</button>
        <button type="button" style={btn} onClick={onDone}>Cancelar</button>
      </div>
      <ErrorLine error={f.bad ?? replace.error} />
    </form>
  )
}

function PlatformCard({ a, companies, projects, assignBlocked, onAssign }: {
  a: PlatformAccount; companies: Company[]; projects: Project[]; assignBlocked?: string; onAssign(): void
}) {
  const check = useCheckPlatformAccount()
  const remove = useDeletePlatformAccount()
  const [replacing, setReplacing] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const title = `${providerLabel[a.provider]} · ${a.name}`
  const pills = assigned(a, companies, projects)
  return (
    <article aria-label={title} style={card}>
      <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
        <strong>{title}</strong>
        {a.check_error
          ? <span style={{ ...muted, color: 'var(--err)' }}>erro: {a.check_error}</span>
          : <span style={muted}>conectada · ••••{a.hint}{a.login ? ` · ${a.login}` : ''}</span>}
      </div>
      <div style={muted}>
        <span>{a.storage === 'file' ? 'Guardada em arquivo protegido (chaveiro indisponível)' : 'Guardada no chaveiro do sistema'}</span>
        {a.checked_at && <> · <span>conferida {checkedLabel(a.checked_at)}</span></>}
      </div>
      <div style={{ fontSize: 13 }}>
        Atribuída a:{' '}
        {pills.length === 0 ? <span style={muted}>nenhuma empresa nem projeto</span> : pills.map((p) => <span key={p} style={pill}>{p}</span>)}
      </div>
      {replacing ? (
        <ReplaceSecretForm a={a} title={title} onDone={() => setReplacing(false)} />
      ) : confirming ? (
        <ConfirmRemove
          label={title} question="Remover a conta e apagar o token da área segura?" pending={remove.isPending}
          onConfirm={() => remove.mutate(a.id)} onCancel={() => setConfirming(false)}
        />
      ) : (
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8 }}>
          <button type="button" style={btn} disabled={assignBlocked !== undefined} title={assignBlocked} onClick={onAssign}>Atribuir…</button>
          <button type="button" style={btn} onClick={() => setReplacing(true)}>Trocar token</button>
          <button type="button" style={btn} disabled={check.isPending} onClick={() => check.mutate(a.id)}>{check.isPending ? 'Conferindo…' : 'Conferir'}</button>
          <button type="button" style={btn} onClick={() => setConfirming(true)}>Remover</button>
        </div>
      )}
      <ErrorLine error={check.error ?? remove.error} />
    </article>
  )
}

export function PlatformAccounts({ companies, projects, adding, onAdded, assignBlocked }: {
  companies: Company[]; projects: Project[]
  // assignBlocked: por que o Atribuir… está desligado (empresas ainda não
  // lidas); undefined = liberado.
  assignBlocked?: string
  // adding: o provider escolhido em "+ Adicionar conta"; onAdded fecha o
  // formulário (salvo ou cancelado).
  adding: PlatformProvider | null; onAdded(): void
}) {
  const list = usePlatformAccounts()
  const [assigning, setAssigning] = useState<number | null>(null)
  // 503: sem área segura (modo demo, por exemplo); nada a cadastrar.
  const off = list.error instanceof ApiError && list.error.status === 503
  useEffect(() => {
    if (off && adding) onAdded()
  }, [off, adding, onAdded])
  const accounts = list.data ?? []
  const target = accounts.find((a) => a.id === assigning)
  return (
    <section aria-labelledby="plataformas-t" style={panel}>
      <div>
        <h2 id="plataformas-t" style={h2}>Plataformas</h2>
        <p style={{ ...muted, margin: '4px 0 0' }}>Contas do GitHub e do Trello, atribuídas a empresas ou projetos. O token fica na área segura do sistema.</p>
      </div>
      {off ? (
        <p style={{ ...muted, margin: 0 }}>Área segura indisponível (no modo demo, por exemplo): as contas do GitHub e do Trello ficam desligadas.</p>
      ) : (
        <>
          {list.isError && <ErrorLine error={list.error} />}
          {list.data && accounts.length === 0 && !adding && <p style={{ ...muted, margin: 0 }}>Nenhuma conta do GitHub ou do Trello.</p>}
          {accounts.map((a) => (
            <PlatformCard key={a.id} a={a} companies={companies} projects={projects} assignBlocked={assignBlocked} onAssign={() => setAssigning(a.id)} />
          ))}
          {adding && <AddPlatformForm key={adding} provider={adding} onDone={onAdded} />}
        </>
      )}
      {target && assignBlocked === undefined && (
        <PlatformAssignDialog account={target} label={providerLabel[target.provider]} companies={companies} projects={projects} onClose={() => setAssigning(null)} />
      )}
    </section>
  )
}
