import { useState, type CSSProperties } from 'react'
import { usePlatformAccounts, useTrelloBoards, useTrelloConnect, useTrelloDisconnect, useTrelloImport, useTrelloPreview, useTrelloSaveMap, useTrelloState } from '../../api/queries'
import type { Column, PlatformAccount, Project, TrelloConflictRule, TrelloImportResult, TrelloMapBody, TrelloPlan, TrelloState } from '../../api/types'
import { COLUMN_LABELS } from '../../ui/agents'
import { ErrorLine, btn, btnPrimary, h2, input, muted, panel, td, th, thead } from '../card/shared'
import { ConfirmRemove } from './ConfirmRemove'

const field: CSSProperties = { display: 'flex', flexDirection: 'column', gap: 6, fontSize: 13, color: 'var(--text-2)' }
const sel: CSSProperties = { ...input, minHeight: 36 }
const row: CSSProperties = { display: 'flex', flexWrap: 'wrap', alignItems: 'flex-end', gap: 16 }
const sub: CSSProperties = { fontSize: 13, fontWeight: 600, margin: 0 }
const COLUMNS = Object.keys(COLUMN_LABELS) as Column[]
const RULES: [TrelloConflictRule, string][] = [['cockpit', 'Cockpit'], ['trello', 'Trello'], ['recent', 'O mais recente']]

// A conta vale para o projeto se estiver atribuída a ele, ao projeto-pai ou à
// empresa deles (a mesma herança dos outros lugares).
function assignedTo(a: PlatformAccount, p: Project, all: Project[]): boolean {
  const chain = [p, ...all.filter((x) => x.id === p.parent_id)]
  return chain.some((x) => a.projects.includes(x.id) || (x.company_id != null && a.companies.includes(x.company_id)))
}

type Edit = { columns: Record<string, Column | ''>; primary: Record<string, boolean>; assignees: Record<string, string>; conflict: TrelloMapBody['conflict'] }

function fromState(s: TrelloState): Edit {
  const b = s.board
  return {
    columns: Object.fromEntries(s.lists.map((l) => [l.list_id, l.column ?? ''])),
    primary: Object.fromEntries(s.lists.map((l) => [l.list_id, l.primary])),
    assignees: Object.fromEntries(s.members.map((m) => [m.member_id, m.assignee])),
    conflict: { default: b?.conflict ?? 'cockpit', column: b?.conflict_column ?? '', text: b?.conflict_text ?? '', people: b?.conflict_people ?? '' },
  }
}

// Seção "Trello" da Configuração (fatia 1): liga um projeto a um quadro,
// mapeia listas e membros e importa os cartões abertos como cards.
export function TrelloSettings({ projects }: { projects: Project[] }) {
  // Grupo sem pasta não recebe cards comuns (o servidor também recusa).
  const choices = projects.filter((p) => !(p.kind === 'group' && !p.path))
  const [projectId, setProjectId] = useState<number | null>(choices[0]?.id ?? null)
  const state = useTrelloState(projectId)
  const project = choices.find((p) => p.id === projectId)
  return (
    <section id="trello" aria-labelledby="trello-t" style={panel}>
      <div>
        <h2 id="trello-t" style={h2}>Trello</h2>
        <p style={{ ...muted, margin: '4px 0 0' }}>Um projeto liga a um quadro. Só os cartões abertos de listas mapeadas viram cards; nada é apagado no Trello nem aqui.</p>
      </div>
      <label style={{ ...field, width: 'fit-content' }}>Projeto
        <select style={{ ...sel, minHeight: 40 }} value={projectId ?? ''} onChange={(e) => setProjectId(Number(e.target.value))}>
          {choices.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
        </select>
      </label>
      {state.isError && <ErrorLine error={state.error} />}
      {project && state.data && (state.data.connected && state.data.board
        ? <Linked key={`${project.id}:${state.data.board.board_id}`} projectId={project.id} state={state.data} />
        : <Connect key={project.id} project={project} projects={projects} />)}
    </section>
  )
}

function Connect({ project, projects }: { project: Project; projects: Project[] }) {
  const accounts = usePlatformAccounts()
  const eligible = (accounts.data ?? []).filter((a) => a.provider === 'trello' && assignedTo(a, project, projects))
  const [picked, setPicked] = useState<number | null>(null)
  const accountId = picked ?? eligible[0]?.id ?? null
  const boards = useTrelloBoards(accountId)
  const [board, setBoard] = useState('')
  const connect = useTrelloConnect(project.id)
  if (accounts.isError) return <ErrorLine error={accounts.error} />
  if (!accounts.data) return null
  if (eligible.length === 0) {
    return (
      <p style={{ ...muted, margin: 0 }}>
        Nenhuma conta do Trello está atribuída a este projeto. Cadastre a conta e atribua-a ao projeto (ou à empresa dele) na tela de Contas. <a href="#contas">Abrir Contas</a>
      </p>
    )
  }
  return (
    <>
      <div style={row}>
        <label style={field}>Conta do Trello
          <select style={sel} value={accountId ?? ''} onChange={(e) => { setPicked(Number(e.target.value)); setBoard('') }}>
            {eligible.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}
          </select>
        </label>
        <label style={field}>Quadro
          <select style={sel} value={board} onChange={(e) => setBoard(e.target.value)}>
            <option value="">Escolha o quadro</option>
            {(boards.data ?? []).map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
          </select>
        </label>
        <button type="button" style={btnPrimary} disabled={!board || accountId == null || connect.isPending}
          onClick={() => accountId != null && connect.mutate({ account_id: accountId, board_id: board })}>
          {connect.isPending ? 'Conectando…' : 'Conectar'}
        </button>
      </div>
      <ErrorLine error={boards.error ?? connect.error} />
    </>
  )
}

function Linked({ projectId, state }: { projectId: number; state: TrelloState }) {
  const board = state.board!
  const [edit, setEdit] = useState<Edit>(() => fromState(state))
  const [dirty, setDirty] = useState(false)
  const [plan, setPlan] = useState<TrelloPlan | null>(null)
  const [result, setResult] = useState<TrelloImportResult | null>(null)
  const [confirming, setConfirming] = useState(false)
  const saveMap = useTrelloSaveMap(projectId)
  const preview = useTrelloPreview(projectId)
  const importCards = useTrelloImport(projectId)
  const disconnect = useTrelloDisconnect(projectId)
  const change = (fn: (e: Edit) => Edit) => { setEdit(fn); setDirty(true); setPlan(null); setResult(null) }

  // Trocar a coluna tira o "principal" da lista: ele só vale quando pedido na coluna nova.
  const setColumn = (id: string, c: Column | '') => change((e) => ({
    ...e, columns: { ...e.columns, [id]: c }, primary: { ...e.primary, [id]: false },
  }))
  // Uma principal por coluna: marcar uma desmarca as outras da mesma coluna.
  const setPrimary = (id: string) => change((e) => {
    const col = e.columns[id]
    const on = !e.primary[id]
    const next = { ...e.primary }
    for (const l of state.lists) if (e.columns[l.list_id] === col) next[l.list_id] = false
    next[id] = on
    return { ...e, primary: next }
  })
  const save = () => saveMap.mutate({
    lists: state.lists.map((l) => ({ list_id: l.list_id, column: edit.columns[l.list_id] || null, primary: edit.primary[l.list_id] ?? false })),
    members: state.members.map((m) => ({ member_id: m.member_id, assignee: edit.assignees[m.member_id] ?? '' })),
    conflict: edit.conflict,
  }, { onSuccess: () => setDirty(false) })
  const runPreview = () => { setResult(null); preview.mutate(undefined, { onSuccess: setPlan }) }
  const runImport = () => importCards.mutate(undefined, { onSuccess: (r) => { setResult(r); setPlan(null) } })
  const conflictSel = (label: string, key: keyof Edit['conflict'], withDefault: boolean) => (
    <label style={field}>{label}
      <select style={sel} value={edit.conflict[key]} onChange={(e) => change((x) => ({ ...x, conflict: { ...x.conflict, [key]: e.target.value as TrelloConflictRule } }))}>
        {withDefault && <option value="">Padrão do projeto</option>}
        {RULES.map(([v, l]) => <option key={v} value={v}>{l}</option>)}
      </select>
    </label>
  )

  return (
    <>
      <p style={{ margin: 0, fontSize: 14 }}>
        Quadro: <strong>{board.board_name}</strong> <span style={muted}>· {state.linked} {state.linked === 1 ? 'card ligado' : 'cards ligados'}</span>
      </p>

      <h3 style={sub}>Listas</h3>
      <table style={{ width: '100%', borderCollapse: 'collapse', fontSize: 14 }}>
        <thead><tr style={thead}><th style={th}>Lista do Trello</th><th style={th}>Coluna do Cockpit</th><th style={th}>Principal</th></tr></thead>
        <tbody>
          {state.lists.map((l) => (
            <tr key={l.list_id} aria-label={l.name} style={{ borderTop: '1px solid var(--border)' }}>
              <td style={td}>{l.name}{l.closed && <span style={muted}> (arquivada)</span>}</td>
              <td style={td}>
                <select style={sel} aria-label={`Coluna de ${l.name}`} value={edit.columns[l.list_id] ?? ''} onChange={(e) => setColumn(l.list_id, e.target.value as Column | '')}>
                  <option value="">Sem destino</option>
                  {COLUMNS.map((c) => <option key={c} value={c}>{COLUMN_LABELS[c]}</option>)}
                </select>
              </td>
              <td style={td}>
                <button type="button" style={edit.primary[l.list_id] ? btnPrimary : btn} aria-pressed={edit.primary[l.list_id] ?? false}
                  aria-label={`Principal de ${l.name}`} disabled={!edit.columns[l.list_id]} onClick={() => setPrimary(l.list_id)}>
                  {edit.primary[l.list_id] ? 'Principal' : 'Tornar principal'}
                </button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <p style={{ ...muted, margin: 0 }}>Lista sem destino fica pendente e os cartões dela não entram. A principal recebe os cards novos criados aqui. Remapear não move cards já ligados.</p>

      <h3 style={sub}>Membros</h3>
      {state.members.length === 0 ? <p style={{ ...muted, margin: 0 }}>O quadro não tem membros.</p> : (
        <table style={{ width: '100%', borderCollapse: 'collapse', fontSize: 14 }}>
          <thead><tr style={thead}><th style={th}>Membro do Trello</th><th style={th}>Responsável no Cockpit</th></tr></thead>
          <tbody>
            {state.members.map((m) => (
              <tr key={m.member_id} style={{ borderTop: '1px solid var(--border)' }}>
                <td style={td}>{m.full_name || m.username} <span style={muted}>@{m.username}</span></td>
                <td style={td}>
                  <input style={{ ...sel, width: 220 }} aria-label={`Responsável de ${m.full_name || m.username}`} value={edit.assignees[m.member_id] ?? ''}
                    onChange={(e) => change((x) => ({ ...x, assignees: { ...x.assignees, [m.member_id]: e.target.value } }))} />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}

      <h3 style={sub}>Quando os dois lados mudam</h3>
      <div style={row}>
        {conflictSel('Padrão do projeto', 'default', false)}
        {conflictSel('Coluna', 'column', true)}
        {conflictSel('Texto', 'text', true)}
        {conflictSel('Pessoas e prazo', 'people', true)}
      </div>
      <p style={{ ...muted, margin: 0 }}>A prioridade só passa a valer quando o Trello for lido de volta (fatia 3)</p>

      <div style={row}>
        <label style={{ ...field, flexDirection: 'row', alignItems: 'flex-start', gap: 10 }}>
          <input type="checkbox" aria-label="Envio ao Trello" checked={board.send_enabled} disabled onChange={() => undefined} />
          <span>Envio ao Trello<br /><span style={muted}>Chega na próxima fatia</span></span>
        </label>
        <label style={{ ...field, flexDirection: 'row', alignItems: 'flex-start', gap: 10 }}>
          <input type="checkbox" aria-label="Ensaio" checked={board.dry_run} disabled onChange={() => undefined} />
          <span>Ensaio<br /><span style={muted}>Chega na próxima fatia</span></span>
        </label>
      </div>

      <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 12 }}>
        <button type="button" style={btnPrimary} disabled={saveMap.isPending} onClick={save}>{saveMap.isPending ? 'Salvando…' : 'Salvar mapa'}</button>
        <button type="button" style={btn} disabled={preview.isPending || dirty} onClick={runPreview}>{preview.isPending ? 'Lendo o quadro…' : 'Pré-visualizar'}</button>
        <button type="button" style={btn} disabled={!plan || importCards.isPending} onClick={runImport}>{importCards.isPending ? 'Importando…' : 'Importar'}</button>
        {!confirming && <button type="button" style={btn} onClick={() => setConfirming(true)}>Desconectar</button>}
        {saveMap.isSuccess && !dirty && <span role="status" style={{ ...muted, color: 'var(--ok)' }}>Salvo.</span>}
      </div>
      {dirty && <p style={{ ...muted, margin: 0 }}>Salve o mapa para poder pré-visualizar.</p>}
      {confirming && (
        <ConfirmRemove label={board.board_name} question="Desconectar o quadro? Os cards já importados ficam; só o vínculo e o mapa somem."
          pending={disconnect.isPending} onConfirm={() => disconnect.mutate(undefined, { onSuccess: () => setConfirming(false) })} onCancel={() => setConfirming(false)} />
      )}
      <ErrorLine error={saveMap.error ?? preview.error ?? importCards.error ?? disconnect.error} />
      {result && (
        <p role="status" style={{ margin: 0, fontSize: 14, color: 'var(--ok)' }}>
          {result.created} {result.created === 1 ? 'card criado' : 'cards criados'}, {result.skipped} {result.skipped === 1 ? 'pulado' : 'pulados'}.
        </p>
      )}
      {plan && <Preview plan={plan} />}
    </>
  )
}

function Preview({ plan }: { plan: TrelloPlan }) {
  const warnings = plan.cards.flatMap((c) => c.warnings.map((w) => `${c.title}: ${w}`))
  return (
    <section aria-label="Pré-visualização" style={{ display: 'flex', flexDirection: 'column', gap: 8, padding: 12, border: '1px solid var(--border)', borderRadius: 8 }}>
      <p style={{ margin: 0, fontSize: 14 }}><strong>{plan.cards.length}</strong> {plan.cards.length === 1 ? 'cartão será importado' : 'cartões serão importados'}</p>
      <ul style={{ margin: 0, paddingLeft: 18, fontSize: 13 }}>
        {Object.entries(plan.by_column).map(([c, n]) => <li key={c}>{`${COLUMN_LABELS[c] ?? c}: ${n}`}</li>)}
      </ul>
      {plan.skipped.length > 0 && (
        <>
          <h3 style={sub}>Pulados</h3>
          <ul style={{ margin: 0, paddingLeft: 18, fontSize: 13 }}>
            {plan.skipped.map((s) => <li key={s.trello_card_id}>{s.title || '(sem nome)'} — {s.reason}</li>)}
          </ul>
        </>
      )}
      {warnings.length > 0 && (
        <>
          <h3 style={sub}>Avisos</h3>
          <ul style={{ margin: 0, paddingLeft: 18, fontSize: 13 }}>
            {warnings.map((w, i) => <li key={i}>{w}</li>)}
          </ul>
        </>
      )}
    </section>
  )
}
