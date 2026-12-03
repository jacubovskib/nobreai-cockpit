import { useRef, useState, type CSSProperties, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { errText, teamApi } from '../api'
import { origemTexto } from '../origin'
import { useProjects, useSprints, useStoryMutation } from '../queries'
import { diaMes } from '../signal'
import type { Card, Me, Member, Priority, ProductState, StoryView } from '../types'
import { CORES, ErrorLine, PRIORITY_LABEL, SOON_2B, TYPE_ICON, TYPE_LABEL, input, parsePoints, pode, useEpics } from '../ui'

export const ESTADO_LABEL: Record<ProductState, string> = { a_fazer: 'A fazer', em_andamento: 'Em andamento', revisao: 'Revisão', concluido: 'Concluído' }

const sub: CSSProperties = { fontSize: 12, color: 'var(--text-2)' }
const chip: CSSProperties = { fontSize: 12, border: '1px solid var(--border)', borderRadius: 12, padding: '2px 8px', listStyle: 'none' }
const campoBtn: CSSProperties = {
  background: 'transparent', color: 'var(--text)', border: 'none', borderBottom: '1px dashed var(--border)', padding: 0,
  font: 'inherit', cursor: 'pointer',
}
const editor: CSSProperties = { ...input, width: 'auto', padding: '2px 6px' }
const num = (n: number) => n.toLocaleString('pt-BR', { maximumFractionDigits: 2 })
export const nomeSprint = (s: { name: string; number: number }) => s.name || `Sprint ${s.number}`

// Campo da linha de metadados: texto; com permissão, um botão que abre o editor no lugar.
function Campo({ texto, editavel, titulo, children }: {
  texto: string; editavel: boolean; titulo?: string; children: (fechar: () => void) => ReactNode
}) {
  const [aberto, setAberto] = useState(false)
  if (!editavel) return <span title={titulo}>{texto}</span>
  if (aberto) return <span>{children(() => setAberto(false))}</span>
  return <button type="button" style={campoBtn} onClick={() => setAberto(true)}>{texto}</button>
}

// Seletor do editor no lugar: a escolha fica só aqui até confirmar com o botão
// ou Enter (setas no seletor focado não salvam); Esc ou sair do editor fecha sem salvar.
function Seletor({ rotulo, valor, opcoes, onSalvar, fechar, acao = 'Salvar' }: {
  rotulo: string; valor: string; opcoes: { v: string; t: string }[]; onSalvar: (v: string) => void; fechar: () => void; acao?: string
}) {
  const [escolha, setEscolha] = useState(valor)
  const confirmar = () => { if (escolha !== valor) onSalvar(escolha); fechar() }
  return (
    <span style={{ display: 'inline-flex', gap: 4 }}
      onBlur={(e) => { if (!e.currentTarget.contains(e.relatedTarget as Node | null)) fechar() }}
      onKeyDown={(e) => { if (e.key === 'Escape') fechar() }}>
      <select aria-label={rotulo} style={editor} value={escolha} autoFocus
        onKeyDown={(e) => { if (e.key === 'Enter') { e.preventDefault(); confirmar() } }}
        onChange={(e) => setEscolha(e.target.value)}>
        {opcoes.map((o) => <option key={o.v} value={o.v}>{o.t}</option>)}
      </select>
      {/* Sem roubar o foco no clique: o seletor não perde o foco antes do clique chegar. */}
      <button type="button" style={{ ...editor, cursor: 'pointer' }} onMouseDown={(e) => e.preventDefault()} onClick={confirmar}>{acao}</button>
    </span>
  )
}

// Pontos no lugar: Enter ou sair do campo salva; Esc fecha sem salvar.
function EditorPontos({ atual, onSalvar, onErro, fechar }: {
  atual: number | null; onSalvar: (p: number | null) => void; onErro: (m: string) => void; fechar: () => void
}) {
  const [txt, setTxt] = useState(atual == null ? '' : String(atual))
  const feito = useRef(false)
  function salvar() {
    if (feito.current) return
    feito.current = true
    const n = parsePoints(txt)
    if (n !== null && (!Number.isFinite(n) || n < 0)) onErro('pontos precisa ser um número maior ou igual a zero')
    else if (n !== atual) onSalvar(n)
    fechar()
  }
  return (
    <input aria-label="Pontos" type="number" step={0.5} min={0} style={{ ...editor, width: 80 }} value={txt} autoFocus
      onChange={(e) => setTxt(e.target.value)} onBlur={salvar}
      onKeyDown={(e) => {
        if (e.key === 'Enter') { e.preventDefault(); salvar() }
        if (e.key === 'Escape') { feito.current = true; fechar() }
      }} />
  )
}

// Cabeçalho da história: trilha, chips, título e a linha de metadados editável no lugar.
export function Header({ s, me, membros, poId, tz }: {
  s: StoryView; me: Me | undefined; membros: Member[]; poId: number | null | undefined; tz?: string
}) {
  const item = s.item
  const key = item.key
  const url = `/api/cards/${encodeURIComponent(key)}`
  const [erroLocal, setErroLocal] = useState('')
  const cancelado = !!item.canceled_at
  const podeBacklog = pode(me, 'editar_backlog') && !cancelado
  const podeSprint = podeBacklog && !item.accepted_at
  const projetos = useProjects()
  const sprints = useSprints(podeSprint)
  const epicos = useEpics(item.project_id, key)
  // Mesma consulta de useEpics: dá o título e a cor do épico atual, mesmo concluído.
  const todos = useQuery({ queryKey: ['cards', 'epics'], queryFn: () => teamApi<Card[]>('/api/cards') })
  const epico = item.parent_id == null ? undefined : todos.data?.find((c) => c.id === item.parent_id)
  const tituloEpico = epico?.title.value ?? item.parent_key
  const corEpico = CORES.find((c) => c.nome === epico?.epic_color)?.tom ?? 'var(--text-2)'

  const patch = useStoryMutation(key, (body: Record<string, unknown>) => teamApi(url, { method: 'PATCH', body }))
  const mover = useStoryMutation(key, async (alvo: number | null) => {
    const atual = s.sprint?.id ?? null
    if (alvo === atual) return
    const k = encodeURIComponent(key)
    if (atual != null) await teamApi(`/api/sprints/${atual}/items/${k}`, { method: 'DELETE' })
    if (alvo != null) await teamApi(`/api/sprints/${alvo}/items/${k}`, { method: 'PUT' })
  })
  const salvar = (body: Record<string, unknown>) => { setErroLocal(''); patch.mutate(body) }
  const erro = erroLocal || (patch.isError ? errText(patch.error) : '') || (mover.isError ? errText(mover.error) : '')

  const nomeDe = (id: number) => membros.find((m) => m.id === id)?.name ?? `membro ${id}`
  const noAtivo = s.sprint?.state === 'ativo'
  const trilha = s.sprint ? nomeSprint(s.sprint) : 'Backlog'

  // Seletor de sprint: o ativo, o planejado e "backlog"; o atual entra mesmo se a lista ainda não chegou.
  const opSprint = (sprints.data ?? []).filter((x) => x.state === 'ativo' || x.state === 'planejado')
  if (s.sprint && !opSprint.some((x) => x.id === s.sprint?.id)) opSprint.unshift(s.sprint)
  const opcoesSprint = [...opSprint.map((x) => ({ v: String(x.id), t: nomeSprint(x) })), { v: 'backlog', t: 'backlog' }]

  const membrosOp = [...membros]
  if (item.assignee_id != null && !membrosOp.some((m) => m.id === item.assignee_id)) membrosOp.push({ id: item.assignee_id, name: nomeDe(item.assignee_id) } as Member)
  const opEpicos = epicos.map((e) => ({ v: String(e.id), t: e.label }))
  if (item.parent_id != null && !opEpicos.some((o) => o.v === String(item.parent_id))) opEpicos.unshift({ v: String(item.parent_id), t: tituloEpico })
  const nomeProjeto = projetos.data?.find((p) => p.id === item.project_id)?.name
  // Item trazido de um dispositivo: "aberto pelo agente de {dono}".
  const dono = item.owner_member_id == null ? undefined : membros.find((m) => m.id === item.owner_member_id)?.name
  const origem = origemTexto({ ...item, owner_name: dono }, new Map(membros.map((m) => [m.id, m])))
  const criada = `${origem.charAt(0).toUpperCase()}${origem.slice(1)}, em ${diaMes(item.created_at, tz)}`

  const campos: ReactNode[] = [
    <Campo key="sprint" texto={trilha} editavel={podeSprint}>
      {(fechar) => <Seletor rotulo="Sprint" acao="Mover" valor={s.sprint ? String(s.sprint.id) : 'backlog'} opcoes={opcoesSprint} fechar={fechar}
        onSalvar={(v) => { setErroLocal(''); mover.mutate(v === 'backlog' ? null : Number(v)) }} />}
    </Campo>,
    <Campo key="pontos" texto={`Pontos ${item.points == null ? '?' : num(item.points)}`} editavel={pode(me, 'estimar') && !cancelado}>
      {(fechar) => <EditorPontos atual={item.points} fechar={fechar} onErro={setErroLocal} onSalvar={(points) => salvar({ points })} />}
    </Campo>,
    <Campo key="prioridade" texto={`Prioridade ${PRIORITY_LABEL[item.priority].toLowerCase()}`} editavel={podeBacklog}>
      {(fechar) => <Seletor rotulo="Prioridade" valor={item.priority} fechar={fechar}
        opcoes={(Object.keys(PRIORITY_LABEL) as Priority[]).map((p) => ({ v: p, t: PRIORITY_LABEL[p] }))}
        onSalvar={(priority) => salvar({ priority })} />}
    </Campo>,
    poId != null && <span key="po">{`PO ${nomeDe(poId)}`}</span>,
    <Campo key="resp" texto={item.assignee_id == null ? 'sem responsável' : `Responsável ${nomeDe(item.assignee_id)}`}
      editavel={podeBacklog && !item.synced} titulo={item.synced && podeBacklog ? SOON_2B : undefined}>
      {(fechar) => <Seletor rotulo="Responsável" valor={item.assignee_id == null ? '' : String(item.assignee_id)} fechar={fechar}
        opcoes={[{ v: '', t: 'sem responsável' }, ...membrosOp.map((m) => ({ v: String(m.id), t: m.name }))]}
        onSalvar={(v) => salvar({ assignee_id: v === '' ? null : Number(v) })} />}
    </Campo>,
    <Campo key="epico" texto={item.parent_id == null ? 'sem épico' : `Épico ${tituloEpico}`} editavel={podeBacklog}>
      {(fechar) => <Seletor rotulo="Épico" valor={item.parent_id == null ? '' : String(item.parent_id)} fechar={fechar}
        opcoes={[{ v: '', t: 'sem épico' }, ...opEpicos]} onSalvar={(v) => salvar({ parent_id: v === '' ? null : Number(v) })} />}
    </Campo>,
    <Campo key="projeto" texto={item.project_id == null ? 'sem projeto' : `Projeto ${nomeProjeto ?? item.project_id}`} editavel={podeBacklog}>
      {(fechar) => <Seletor rotulo="Projeto" valor={item.project_id == null ? '' : String(item.project_id)} fechar={fechar}
        opcoes={[{ v: '', t: 'sem projeto' }, ...(projetos.data ?? []).map((p) => ({ v: String(p.id), t: p.name }))]}
        onSalvar={(v) => salvar({ project_id: v === '' ? null : Number(v) })} />}
    </Campo>,
    <span key="criada">{criada}</span>,
  ].filter(Boolean)

  return (
    <header style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
      <nav aria-label="Trilha" style={sub}>
        <Link to={noAtivo ? '/sprint' : '/backlog'} style={{ color: 'var(--text-2)' }}>{trilha}</Link>
        {' / '}<span className="mono">{key}</span>
      </nav>
      <ul aria-label="Classificação" style={{ display: 'flex', flexWrap: 'wrap', gap: 6, margin: 0, padding: 0 }}>
        <li style={chip} className="mono">{key}</li>
        <li style={chip}><span aria-hidden="true">{TYPE_ICON[item.type]}</span> {TYPE_LABEL[item.type]}</li>
        <li style={chip}>{ESTADO_LABEL[s.state]}</li>
        {item.parent_id != null && <li style={{ ...chip, color: corEpico }}>{tituloEpico}</li>}
        {cancelado && <li style={{ ...chip, color: 'var(--warn)' }}>cancelado</li>}
      </ul>
      <h1 style={{ margin: 0, fontSize: 22 }}>{item.title.value}</h1>
      <div role="group" aria-label="Metadados" style={{ display: 'flex', flexWrap: 'wrap', gap: '4px 8px', alignItems: 'center', fontSize: 13 }}>
        {campos.map((c, i) => (
          <span key={i} style={{ display: 'inline-flex', gap: 8, alignItems: 'center' }}>
            {i > 0 && <span aria-hidden="true" style={sub}>·</span>}
            {c}
          </span>
        ))}
      </div>
      <ErrorLine text={erro} />
    </header>
  )
}
