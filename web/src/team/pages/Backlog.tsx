import { useState, type CSSProperties } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { errText, teamApi } from '../api'
import { origemTexto } from '../origin'
import { useMe, useMembers } from '../queries'
import type { BacklogRow, BacklogView, Member, Sprint } from '../types'
import { CORES, ErrorLine, btn, btnPrimary, input, label, panel, parsePoints, pode, TYPE_ICON, TYPE_LABEL } from '../ui'

const TOM_PRONTO: Record<string, string> = { verde: 'var(--ok)', amarela: 'var(--warn)', cinza: 'var(--text-2)' }
const pts = (p: number | null) => (p == null ? '?' : `${p.toLocaleString('pt-BR')} pts`)
const sub: CSSProperties = { fontSize: 12, color: 'var(--text-2)' }

type Bloco = 'sprint' | 'backlog'
interface MoveBody { key: string; before_key?: string; after_key?: string; sprint_id?: number }

// Vizinhos do ponto de inserção: depois do de cima ou, sem ele, antes do primeiro; bloco vazio vai ao fim.
function vizinhos(keys: string[], idx: number): Pick<MoveBody, 'before_key' | 'after_key'> {
  if (idx > 0) return { after_key: keys[idx - 1] }
  return keys.length > 0 ? { before_key: keys[0] } : {}
}

export function Backlog() {
  const me = useMe()
  const nav = useNavigate()
  const qc = useQueryClient()
  const membros = useMembers()
  const q = useQuery({ queryKey: ['backlog'], queryFn: () => teamApi<BacklogView>('/api/backlog') })
  const [soProntas, setSoProntas] = useState(false)
  const [sel, setSel] = useState('')
  const [menu, setMenu] = useState('')
  const [arrastando, setArrastando] = useState('')
  const [erro, setErro] = useState('')
  const refresh = () => qc.invalidateQueries({ queryKey: ['backlog'] })
  const falha = (e: unknown) => setErro(errText(e))
  const mover = useMutation({
    mutationFn: (b: MoveBody) => teamApi('/api/backlog/move', { method: 'POST', body: b }),
    onSuccess: () => { setErro(''); return refresh() }, onError: falha,
  })
  const planejar = useMutation({
    mutationFn: () => teamApi('/api/sprints', { method: 'POST', body: {} }),
    onSuccess: () => { setErro(''); return refresh() }, onError: falha,
  })
  const iniciar = useMutation({
    mutationFn: (id: number) => teamApi(`/api/sprints/${id}/start`, { method: 'POST' }),
    onSuccess: () => { setErro(''); return refresh() }, onError: falha,
  })

  if (q.isPending || me.isPending) return <p className="placeholder">Carregando…</p>
  if (q.isError) return <ErrorLine text={errText(q.error)} />
  const v = q.data
  const podeMover = pode(me.data, 'editar_backlog')
  const porId = new Map<number, Member>((membros.data ?? []).map((m) => [m.id, m]))
  const sprint = v.planned?.sprint
  const itensSprint = v.planned?.items ?? []
  const numero = sprint?.number ?? (v.active ? v.active.number + 1 : 1)
  const visiveis = soProntas ? v.backlog.filter((r) => r.ready.ready) : v.backlog
  const todas = [...itensSprint, ...v.backlog]
  const selecionada = todas.find((r) => r.key === sel)
  const chaves = (b: Bloco, completo = true) => (b === 'sprint' ? itensSprint : completo ? v.backlog : visiveis).map((r) => r.key)
  const corpo = (key: string, b: Bloco, pos: Pick<MoveBody, 'before_key' | 'after_key'>): MoveBody =>
    ({ key, ...(b === 'sprint' && sprint && { sprint_id: sprint.id }), ...pos })
  const enviar = (b: MoveBody) => { setMenu(''); mover.mutate(b) }

  // Solta no bloco: antes da linha alvo, ou no fim quando solta na área.
  function soltar(b: Bloco, alvo?: string) {
    const key = arrastando
    setArrastando('')
    if (!key || key === alvo || !podeMover || (b === 'sprint' && !sprint)) return
    const lista = chaves(b, false).filter((k) => k !== key)
    const idx = alvo === undefined ? lista.length : lista.indexOf(alvo)
    if (idx < 0) return
    mover.mutate(corpo(key, b, vizinhos(lista, idx)))
  }

  function acoes(r: BacklogRow, b: Bloco) {
    const vis = chaves(b, false)
    const todos = chaves(b)
    const i = vis.indexOf(r.key)
    const it: { texto: string; off?: boolean; run: () => void }[] = []
    if (b === 'backlog' && sprint) it.push({ texto: `Mover para o Sprint ${sprint.number}`, run: () => enviar(corpo(r.key, 'sprint', vizinhos(itensSprint.map((x) => x.key), itensSprint.length))) })
    if (b === 'sprint') it.push({ texto: 'Voltar ao backlog', run: () => enviar(corpo(r.key, 'backlog', vizinhos(chaves('backlog'), v.backlog.length))) })
    it.push(
      { texto: 'Subir', off: i <= 0, run: () => enviar(corpo(r.key, b, { before_key: vis[i - 1] })) },
      { texto: 'Descer', off: i < 0 || i >= vis.length - 1, run: () => enviar(corpo(r.key, b, { after_key: vis[i + 1] })) },
      { texto: 'Para o topo', off: todos[0] === r.key, run: () => enviar(corpo(r.key, b, { before_key: todos[0] })) },
      { texto: 'Para o fim', off: todos[todos.length - 1] === r.key, run: () => enviar(corpo(r.key, b, { after_key: todos[todos.length - 1] })) },
    )
    return it
  }

  function linha(r: BacklogRow, b: Bloco) {
    const dono = r.assignee_id == null ? undefined : porId.get(r.assignee_id)
    const cor = CORES.find((c) => c.nome === r.epic?.color)?.tom ?? 'var(--text-2)'
    return (
      <div
        key={r.key} role="article" aria-label={r.key} draggable={podeMover}
        onDragStart={(e) => { setArrastando(r.key); if (e.dataTransfer) { e.dataTransfer.setData('text/plain', r.key); e.dataTransfer.effectAllowed = 'move' } }}
        onDragOver={(e) => { if (podeMover) e.preventDefault() }}
        onDrop={(e) => { e.preventDefault(); e.stopPropagation(); soltar(b, r.key) }}
        onClick={() => setSel(r.key)} onDoubleClick={() => nav(`/card/${r.key}`)}
        style={{
          display: 'grid', gridTemplateColumns: 'auto 1fr auto auto auto auto', gap: 12, alignItems: 'center', padding: '8px 10px',
          border: `1px solid ${sel === r.key ? 'var(--claude)' : 'var(--border)'}`, borderRadius: 8, background: 'var(--bg)', position: 'relative',
        }}>
        <span title={TYPE_LABEL[r.type]} aria-label={TYPE_LABEL[r.type]}>{TYPE_ICON[r.type]}</span>
        <div style={{ minWidth: 0 }}>
          <div><Link to={`/card/${r.key}`} onClick={(e) => e.stopPropagation()} style={{ color: 'var(--text-2)', marginRight: 8 }}>{r.key}</Link>{r.title}</div>
          <div style={sub}>{origemTexto(r, porId)}</div>
        </div>
        <span style={{ ...sub, color: r.epic ? cor : 'var(--text-2)' }}>{r.epic ? r.epic.title : ''}</span>
        <span style={{ fontSize: 12, whiteSpace: 'nowrap' }}>
          <span aria-hidden style={{ color: TOM_PRONTO[r.ready.tone] ?? 'var(--text-2)' }}>● </span>{r.ready.text}
        </span>
        <span style={{ fontSize: 13, whiteSpace: 'nowrap' }}>{pts(r.points)}</span>
        <span title={dono?.name} style={{ fontSize: 12, minWidth: 18, textAlign: 'center' }}>{dono ? dono.name.charAt(0).toUpperCase() : '–'}</span>
        {podeMover && (
          <>
            <button type="button" style={{ ...btn, minHeight: 28, padding: '0 8px', gridColumn: 7 }} aria-label={`Ações de ${r.key}`} aria-haspopup="menu" aria-expanded={menu === r.key}
              onClick={(e) => { e.stopPropagation(); setMenu(menu === r.key ? '' : r.key) }}>⋯</button>
            {menu === r.key && (
              <div role="menu" onClick={(e) => e.stopPropagation()}
                style={{ position: 'absolute', right: 8, top: '100%', zIndex: 5, background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 8, padding: 4, display: 'flex', flexDirection: 'column' }}>
                {acoes(r, b).map((a) => (
                  <button key={a.texto} type="button" role="menuitem" disabled={a.off} onClick={a.run}
                    style={{ ...btn, background: 'transparent', border: 'none', textAlign: 'left', opacity: a.off ? 0.5 : 1 }}>{a.texto}</button>
                ))}
              </div>
            )}
          </>
        )}
      </div>
    )
  }

  const capacidade = itensSprint.reduce((s, r) => s + (r.points ?? 0), 0)
  const podeNovo = podeMover || pode(me.data, 'editar_epico')
  return (
    <div style={{ display: 'grid', gridTemplateColumns: 'minmax(0, 1fr) 320px', gap: 16, alignItems: 'start' }}>
      <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
        <header style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
          <span style={sub}>Produto / Backlog</span>
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }}>
            <h1 style={{ margin: 0, fontSize: 22 }}>Backlog e planejamento</h1>
            {podeNovo && (
              <span style={{ marginLeft: 'auto', display: 'flex', gap: 8 }}>
                <Link to="/novo" style={{ ...btn, display: 'inline-flex', alignItems: 'center', textDecoration: 'none' }}>Colar markdown</Link>
                <Link to="/novo" style={{ ...btnPrimary, display: 'inline-flex', alignItems: 'center', textDecoration: 'none' }}>Nova história</Link>
                <Link to="/novo?tipo=epico" style={{ ...btn, display: 'inline-flex', alignItems: 'center', textDecoration: 'none' }}>Novo épico</Link>
              </span>
            )}
          </div>
          <p style={{ ...sub, margin: 0 }}>Arraste histórias para o Sprint {numero}. A estimativa do agente olha cards parecidos já entregues.</p>
        </header>
        <ErrorLine text={erro} />

        <section aria-label={`Sprint ${numero} · próximo`} style={panel}
          onDragOver={(e) => { if (podeMover && sprint) e.preventDefault() }} onDrop={(e) => { e.preventDefault(); soltar('sprint') }}>
          {sprint ? (
            <>
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: 12, alignItems: 'center' }}>
                <h2 style={{ margin: 0, fontSize: 16 }}>Sprint {sprint.number} · próximo</h2>
                <span style={sub}>
                  {v.velocity == null ? `${capacidade.toLocaleString('pt-BR')} pts · sem velocidade medida ainda`
                    : `${capacidade.toLocaleString('pt-BR')} de ${v.velocity.toLocaleString('pt-BR')} pts · velocidade média das últimas 3 sprints`}
                </span>
                {pode(me.data, 'iniciar_sprint') && (
                  <span style={{ marginLeft: 'auto', display: 'flex', gap: 8, alignItems: 'center' }}>
                    {v.active && <span style={sub}>encerre o Sprint {v.active.number} antes</span>}
                    <button type="button" style={btnPrimary} disabled={!!v.active || iniciar.isPending}
                      title={v.active ? `encerre o Sprint ${v.active.number} antes` : undefined} onClick={() => iniciar.mutate(sprint.id)}>Iniciar sprint</button>
                  </span>
                )}
              </div>
              <MetaSprint key={`${sprint.id}|${sprint.goal ?? ''}`} sprint={sprint} editavel={pode(me.data, 'editar_sprint')} onSaved={refresh} onError={falha} />
              {itensSprint.length === 0 && <p style={{ ...sub, margin: 0 }}>Nenhuma história no sprint ainda.</p>}
              {itensSprint.map((r) => linha(r, 'sprint'))}
            </>
          ) : (
            <>
              <h2 style={{ margin: 0, fontSize: 16 }}>Sprint {numero} · próximo</h2>
              {pode(me.data, 'planejar_sprint') && (
                <button type="button" style={{ ...btnPrimary, alignSelf: 'flex-start' }} disabled={planejar.isPending} onClick={() => planejar.mutate()}>Planejar o próximo sprint</button>
              )}
            </>
          )}
        </section>

        <section aria-label="Backlog" style={panel}
          onDragOver={(e) => { if (podeMover) e.preventDefault() }} onDrop={(e) => { e.preventDefault(); soltar('backlog') }}>
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: 12, alignItems: 'center' }}>
            <h2 style={{ margin: 0, fontSize: 16 }}>Backlog</h2>
            <span style={sub}>{v.summary.count} histórias · {v.summary.points.toLocaleString('pt-BR')} pts estimados · {v.summary.ready} prontas</span>
            <button type="button" style={{ ...btn, marginLeft: 'auto', background: soProntas ? '#2a4a82' : btn.background }} aria-pressed={soProntas} onClick={() => setSoProntas(!soProntas)}>Só prontas para sprint</button>
          </div>
          {visiveis.map((r) => linha(r, 'backlog'))}
          {visiveis.length === 0 && <p style={{ ...sub, margin: 0 }}>Nenhuma história no backlog.</p>}
        </section>
      </div>

      <aside role="complementary" aria-label="Refinamento" style={panel}>
        <h2 style={{ margin: 0, fontSize: 16 }}>Refinamento</h2>
        {selecionada ? (
          <Refino key={selecionada.key} r={selecionada} editavel={pode(me.data, 'estimar')} onSaved={() => { refresh(); qc.invalidateQueries({ queryKey: ['card', selecionada.key] }) }} />
        ) : <p style={{ ...sub, margin: 0 }}>Clique numa história para refinar.</p>}
        <h3 style={{ margin: '8px 0 0', fontSize: 13 }}>De onde vêm as histórias</h3>
        <p style={{ ...sub, margin: 0 }}>Produto escreve no assistente que preferir. O Cockpit recebe pelo conector MCP ou pelo markdown colado, e a história entra aqui com a origem anotada.</p>
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>
          {v.origins.map((o) => <span key={o} style={{ ...sub, border: '1px solid var(--border)', borderRadius: 12, padding: '2px 8px' }}>{o}</span>)}
        </div>
      </aside>
    </div>
  )
}

function MetaSprint({ sprint, editavel, onSaved, onError }: { sprint: Sprint; editavel: boolean; onSaved: () => void; onError: (e: unknown) => void }) {
  const [goal, setGoal] = useState(sprint.goal ?? '')
  const salvar = useMutation({
    mutationFn: () => teamApi(`/api/sprints/${sprint.id}`, { method: 'PATCH', body: { goal } }),
    onSuccess: onSaved, onError,
  })
  if (!editavel) return <p style={{ margin: 0 }}>{sprint.goal || 'Sem meta ainda.'}</p>
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
      <label style={label} htmlFor="meta-sprint">Meta do sprint</label>
      <input id="meta-sprint" style={input} value={goal} onChange={(e) => setGoal(e.target.value)}
        onBlur={() => { if (goal !== (sprint.goal ?? '')) salvar.mutate() }} />
    </div>
  )
}

function Refino({ r, editavel, onSaved }: { r: BacklogRow; editavel: boolean; onSaved: () => void }) {
  const [txt, setTxt] = useState(r.points == null ? '' : String(r.points))
  const [erro, setErro] = useState('')
  const salvar = useMutation({
    mutationFn: (points: number | null) => teamApi(`/api/cards/${r.key}`, { method: 'PATCH', body: { points } }),
    onSuccess: () => { setErro(''); onSaved() }, onError: (e) => setErro(errText(e)),
  })
  function envia() {
    const n = parsePoints(txt)
    if (n !== null && (!Number.isFinite(n) || n < 0)) { setErro('Pontos: use um número.'); return }
    salvar.mutate(n)
  }
  return (
    <>
      <div style={sub}>{r.key}</div>
      <strong>{r.title}</strong>
      {editavel && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
          <label style={label} htmlFor="ref-pontos">Pontos</label>
          <input id="ref-pontos" style={input} inputMode="decimal" value={txt} onChange={(e) => setTxt(e.target.value)} />
          <button type="button" style={btn} disabled={salvar.isPending} onClick={envia}>Salvar pontos</button>
          <ErrorLine text={erro} />
        </div>
      )}
      <button type="button" style={btn} disabled title="disponível com a estimativa do agente">Pedir estimativa ao agente do responsável</button>
      <h3 style={{ margin: '8px 0 0', fontSize: 13 }}>Pronta para sprint quando</h3>
      <ul style={{ margin: 0, paddingLeft: 0, listStyle: 'none', display: 'flex', flexDirection: 'column', gap: 4, fontSize: 13 }}>
        {r.ready.checks.map((c) => (
          <li key={c.label} style={{ color: c.ok ? 'var(--ok)' : 'var(--warn)' }}><span aria-hidden>{c.ok ? '✓' : '!'}</span> {c.label}</li>
        ))}
      </ul>
    </>
  )
}
