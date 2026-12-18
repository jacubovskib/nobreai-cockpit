import { useEffect, useState, type ComponentType, type CSSProperties } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { del, get, post } from '../../api/client'
import type { AccountStatus, AccountsResp, Company } from '../../api/types'
import { ErrorLine, btn, btnPrimary, input, muted, panel } from '../card/shared'

// Peças das contas do Claude por projeto (NAC-101) usadas na tela de Contas:
// cadastrar outra conta (pasta de configuração própria), copiar o que quiser
// da outra, fazer o login sem passo a mais e o gancho do zsh, que leva a troca
// para o terminal.

export type { AccountStatus, AccountView, AccountsResp } from '../../api/types'
export interface Copyable { claude_md: boolean; settings: boolean; skills: string[] | null; agents: string[] | null; commands: string[] | null; plugins: string[] | null }
interface CreateResp { account: { name: string; config_dir: string }; login_terminal_id: string; login_error?: string; install_error?: string }

export const useAccounts = (fresh = false, poll = false) =>
  useQuery({
    queryKey: ['accounts', fresh],
    queryFn: () => get<AccountsResp>(`/api/accounts${fresh ? '?fresh=1' : ''}`),
    refetchInterval: poll ? 2000 : false,
  })
const useShellHook = () => useQuery({ queryKey: ['accounts', 'shell'], queryFn: () => get<{ installed: boolean; zshrc: string }>('/api/shell-hook') })

export const statusText = (s: AccountStatus | null) =>
  !s ? 'status desconhecido' : !s.logged_in ? 'não logada' : ['logada como ' + (s.email || '?'), s.org_name, s.subscription_type].filter(Boolean).join(' · ')

// activeIn: nomes das empresas (conhecidas) em que a conta é a ativa agora.
export const activeIn = (byCompany: Record<string, string> | undefined, companies: Company[], account: string) =>
  companies.filter((c) => account !== '' && byCompany?.[String(c.id)] === account).map((c) => c.name)

export function ActiveIn({ names }: { names: string[] }) {
  if (names.length === 0) return null
  return (
    <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6, marginLeft: 8 }}>
      <span className="badge">ativa</span>
      <span style={muted}>{names.join(', ')}</span>
    </span>
  )
}

export type TermProps = { id: string; fitOnOpen?: boolean; autoFocus?: boolean }

const label: CSSProperties = { display: 'flex', flexDirection: 'column', gap: 6, fontSize: 13, color: 'var(--text-2)' }
const GROUPS: { key: 'skills' | 'plugins' | 'agents' | 'commands'; label: string }[] = [
  { key: 'skills', label: 'Skills' }, { key: 'plugins', label: 'Plugins' }, { key: 'agents', label: 'Agents' }, { key: 'commands', label: 'Commands' },
]

export function AddAccount({ data, onCancel, onCreated }: { data: AccountsResp; onCancel(): void; onCreated(name: string, loginTerminalId: string): void }) {
  const [name, setName] = useState('')
  const [dir, setDir] = useState('')
  const [defaultName, setDefaultName] = useState('pessoal')
  const [mode, setMode] = useState<'vazia' | 'copiar'>('vazia')
  const [from, setFrom] = useState(data.accounts[0]?.name ?? '')
  const [sel, setSel] = useState<Copyable>({ claude_md: false, settings: false, skills: [], agents: [], commands: [], plugins: [] })
  const copyable = useQuery({
    queryKey: ['accounts', 'copyable', from || '-'],
    queryFn: () => get<Copyable>(`/api/accounts/${encodeURIComponent(from || 'atual')}/copyable`),
    enabled: mode === 'copiar',
  })
  const create = useMutation({
    mutationFn: () => post<CreateResp>('/api/accounts', {
      name: name.trim(), config_dir: dir.trim(), default_name: data.managed ? '' : defaultName.trim(),
      ...(mode === 'copiar' ? { copy_from: data.managed ? from : defaultName.trim(), selection: sel } : {}),
    }),
    onSuccess: (r) => onCreated(r.account.name, r.login_terminal_id),
  })
  const toggle = (k: (typeof GROUPS)[number]['key'], item: string) =>
    setSel((s) => ({ ...s, [k]: (s[k] ?? []).includes(item) ? (s[k] ?? []).filter((x) => x !== item) : [...(s[k] ?? []), item] }))
  const c = copyable.data
  return (
    <form aria-label="Adicionar conta" style={{ ...panel, background: 'var(--bg)' }} onSubmit={(e) => { e.preventDefault(); create.mutate() }}>
      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 12 }}>
        <label style={label}>Nome da conta
          <input style={input} value={name} onChange={(e) => setName(e.target.value)} placeholder="ex.: principal, extra" required />
        </label>
        <label style={{ ...label, flex: 1, minWidth: 260 }}>Pasta (opcional)
          <input style={input} value={dir} onChange={(e) => setDir(e.target.value)} placeholder={`~/.nobre/contas/${name || '<nome>'}`} />
        </label>
        {!data.managed && (
          <label style={label}>Como chamar a conta atual do ~/.claude?
            <input style={input} value={defaultName} onChange={(e) => setDefaultName(e.target.value)} required />
          </label>
        )}
      </div>
      <fieldset style={{ border: 0, padding: 0, margin: 0, display: 'flex', flexDirection: 'column', gap: 8 }}>
        <legend style={{ ...muted, marginBottom: 6 }}>Começar com</legend>
        <label><input type="radio" name="modo" checked={mode === 'vazia'} onChange={() => setMode('vazia')} /> Vazia: só o Cockpit integrado</label>
        <label>
          <input type="radio" name="modo" checked={mode === 'copiar'} onChange={() => setMode('copiar')} /> Copiar de{' '}
          {data.managed ? (
            <select aria-label="Copiar de" style={input} value={from} onChange={(e) => setFrom(e.target.value)} disabled={mode !== 'copiar'}>
              {data.accounts.map((a) => <option key={a.name} value={a.name}>{a.name}</option>)}
            </select>
          ) : <span>a conta atual (~/.claude)</span>}{' '}o que eu marcar
        </label>
        {mode === 'copiar' && c && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 6, paddingLeft: 24 }}>
            {c.claude_md && <label><input type="checkbox" checked={sel.claude_md} onChange={(e) => setSel({ ...sel, claude_md: e.target.checked })} /> CLAUDE.md global</label>}
            {c.settings && (
              <label><input type="checkbox" checked={sel.settings} onChange={(e) => setSel({ ...sel, settings: e.target.checked })} /> settings.json <span style={muted}>(leva permissões, modelo e env da outra conta; chaves e tokens ficam de fora)</span></label>
            )}
            {GROUPS.filter((g) => (c[g.key] ?? []).length > 0).map((g) => (
              <details key={g.key}>
                <summary>{g.label} ({(sel[g.key] ?? []).length} de {(c[g.key] ?? []).length})</summary>
                <div style={{ display: 'flex', flexDirection: 'column', gap: 4, padding: '6px 0 0 18px' }}>
                  {(c[g.key] ?? []).map((item) => (
                    <label key={item}><input type="checkbox" checked={(sel[g.key] ?? []).includes(item)} onChange={() => toggle(g.key, item)} /> {item}</label>
                  ))}
                </div>
              </details>
            ))}
            <p style={{ ...muted, margin: 0 }}>Nunca copiamos: login, histórico e memórias.</p>
          </div>
        )}
        {mode === 'copiar' && copyable.isError && <ErrorLine error={copyable.error} />}
      </fieldset>
      <div style={{ display: 'flex', gap: 8 }}>
        <button type="submit" style={btnPrimary} disabled={create.isPending}>{create.isPending ? 'Criando…' : 'Criar conta e fazer login'}</button>
        <button type="button" style={btn} onClick={onCancel}>Cancelar</button>
      </div>
      {create.isError && <ErrorLine error={create.error} />}
      {create.data?.login_error && <p role="alert" style={{ color: 'var(--err)', margin: 0 }}>A conta foi criada, mas o login não abriu: {create.data.login_error}</p>}
    </form>
  )
}

// LoginBox mostra o terminal do `claude auth login` e fecha sozinho quando a
// conta aparece logada.
export function LoginBox({ name, id, Term, onDone }: { name: string; id: string; Term: ComponentType<TermProps>; onDone(): void }) {
  const list = useAccounts(true, true)
  const acc = list.data?.accounts.find((a) => a.name === name)
  const done = !!acc?.status?.logged_in
  useEffect(() => {
    if (done) del(`/api/terminals/${encodeURIComponent(id)}?remove=1`).catch(() => {})
  }, [done, id])
  return (
    <div aria-label={`Login da conta ${name}`} style={{ ...panel, background: 'var(--bg)' }}>
      {done ? (
        <>
          <p role="status" style={{ margin: 0 }}>Conta {name} logada ✓ {acc?.status?.email}</p>
          <div><button type="button" style={btnPrimary} onClick={onDone}>Concluir</button></div>
        </>
      ) : (
        <>
          <p style={{ margin: 0 }}>Faça o login da conta <strong>{name}</strong> no navegador que abriu. Se ele não abrir, use o link do terminal abaixo.</p>
          <div style={{ height: 320 }}><Term id={id} fitOnOpen autoFocus /></div>
          <p role="status" style={{ ...muted, margin: 0 }}>Aguardando o login…</p>
        </>
      )}
    </div>
  )
}

export function ShellHook() {
  const qc = useQueryClient()
  const hook = useShellHook()
  const [confirming, setConfirming] = useState(false)
  const change = useMutation({
    mutationFn: (on: boolean) => (on ? post('/api/shell-hook') : del('/api/shell-hook')),
    onSuccess: () => { setConfirming(false); qc.invalidateQueries({ queryKey: ['accounts', 'shell'] }) },
  })
  const on = !!hook.data?.installed
  return (
    <article aria-label="Gancho do zsh" style={{ ...panel, background: 'var(--bg)', padding: 14 }}>
      <strong>Gancho do zsh {on ? 'ativo' : 'desligado'}</strong>
      {!on && <p role="alert" style={{ ...muted, margin: 0 }}>Sem o gancho, o claude digitado no seu terminal usa sempre a conta padrão.</p>}
      {confirming ? (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
          <p style={{ margin: 0 }}>{on
            ? `Vou tirar o bloco do nobre do ${hook.data?.zshrc} (com backup).`
            : `Vou acrescentar um bloco marcado ao seu ${hook.data?.zshrc ?? '~/.zshrc'} (com backup). Ele só vale para terminais abertos depois disso.`}</p>
          <div style={{ display: 'flex', gap: 8 }}>
            <button type="button" style={btnPrimary} onClick={() => change.mutate(!on)}>Confirmar</button>
            <button type="button" style={btn} onClick={() => setConfirming(false)}>Cancelar</button>
          </div>
        </div>
      ) : (
        <div><button type="button" style={btn} onClick={() => setConfirming(true)}>{on ? 'Remover do zsh' : 'Ativar no zsh'}</button></div>
      )}
      {change.isError && <ErrorLine error={change.error} />}
    </article>
  )
}
