import { useState, type ReactNode } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { errText, teamApi } from '../api'
import { IconAlert, IconBacklog, IconExternal, IconPlus, IconSearch } from '../icons'
import { origemTexto } from '../origin'
import { useMe, useMembers } from '../queries'
import type { BacklogRow, BacklogView, Member, ReadyState, Sprint } from '../types'
import { Avatar, Badge, Button, CORES, EmptyState, Panel, POINT_SUGGESTIONS, Progress, buttonClass, parsePoints, pode, TYPE_ICON, TYPE_LABEL, type Tone } from '../ui'
import '../styles/backlog.css'

const TOM_PRONTO: Record<ReadyState['tone'], Tone> = { verde: 'ok', amarela: 'warn', cinza: 'neutral' }
const num = (n: number) => n.toLocaleString('pt-BR')
const pts = (p: number | null) => (p == null ? '?' : `${num(p)} pts`)
const Erro = ({ text, campo }: { text: string; campo?: boolean }) =>
  (text ? <p role="alert" className={campo ? 'team-backlog-erro-campo' : 'team-backlog-erro'}>{text}</p> : null)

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
  const [busca, setBusca] = useState('')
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

  if (q.isPending || me.isPending) return <p className="team-loading" role="status">Carregando…</p>
  if (q.isError) {
    return (
      <div className="team-page" role="alert">
        <EmptyState icon={<IconAlert size={20} />} title="Não foi possível carregar o backlog"
          action={<Button size="sm" onClick={() => q.refetch()}>Tentar outra vez</Button>}>
          {errText(q.error)}
        </EmptyState>
      </div>
    )
  }
  const v = q.data
  const podeMover = pode(me.data, 'editar_backlog')
  const porId = new Map<number, Member>((membros.data ?? []).map((m) => [m.id, m]))
  const sprint = v.planned?.sprint
  const itensSprint = v.planned?.items ?? []
  const numero = sprint?.number ?? (v.active ? v.active.number + 1 : 1)
  // A busca e o "só prontas" valem só para o bloco do backlog; subir, descer e soltar usam os vizinhos visíveis.
  const termo = busca.trim().toLowerCase()
  const visiveis = v.backlog.filter((r) => (!soProntas || r.ready.ready)
    && (termo === '' || r.key.toLowerCase().includes(termo) || r.title.toLowerCase().includes(termo)))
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
    const cor = CORES.find((c) => c.nome === r.epic?.color)?.tom
    return (
      <div
        key={r.key} role="article" aria-label={r.key} draggable={podeMover} className="team-backlog-row"
        tabIndex={0} aria-current={sel === r.key ? 'true' : undefined}
        onKeyDown={(e) => { if (e.target === e.currentTarget && (e.key === 'Enter' || e.key === ' ')) { e.preventDefault(); setSel(r.key) } }}
        onDragStart={(e) => { setArrastando(r.key); if (e.dataTransfer) { e.dataTransfer.setData('text/plain', r.key); e.dataTransfer.effectAllowed = 'move' } }}
        onDragOver={(e) => { if (podeMover) e.preventDefault() }}
        onDrop={(e) => { e.preventDefault(); e.stopPropagation(); soltar(b, r.key) }}
        onClick={() => setSel(r.key)} onDoubleClick={() => nav(`/card/${r.key}`)}>
        <span className={`team-backlog-tipo team-backlog-tipo-${r.type}`} title={TYPE_LABEL[r.type]} aria-label={TYPE_LABEL[r.type]}>{TYPE_ICON[r.type]}</span>
        <div className="team-backlog-main">
          <div className="team-backlog-titulo">
            <Link to={`/card/${r.key}`} className="team-backlog-key team-mono" onClick={(e) => e.stopPropagation()}>{r.key}</Link>
            <span className="team-backlog-nome">{r.title}</span>
          </div>
          <div className="team-backlog-sub">
            <span>{origemTexto(r, porId)}</span>
            {r.epic && (
              <span className="team-backlog-epico">
                {/* A cor do épico é dado (paleta fixa do servidor): vai só no ponto, o texto fica no token. */}
                <span className="team-dot" aria-hidden="true" style={cor ? { background: cor } : undefined} />{r.epic.title}
              </span>
            )}
          </div>
        </div>
        <div className="team-backlog-info">
          <Badge tone={TOM_PRONTO[r.ready.tone] ?? 'neutral'}>{r.ready.text}</Badge>
          <Badge className="team-num">{pts(r.points)}</Badge>
          {dono ? <Avatar id={dono.id} name={dono.name} size="sm" label={dono.name} />
            : <span className="team-backlog-sem-dono" title="sem responsável" aria-label="sem responsável">–</span>}
        </div>
        {podeMover && (
          <div className="team-backlog-menu-wrap">
            <Button variant="ghost" size="xs" aria-label={`Ações de ${r.key}`} aria-haspopup="menu" aria-expanded={menu === r.key}
              onClick={(e) => { e.stopPropagation(); setMenu(menu === r.key ? '' : r.key) }}>⋯</Button>
            {menu === r.key && (
              <div role="menu" className="team-backlog-menu" onClick={(e) => e.stopPropagation()}>
                {acoes(r, b).map((a) => (
                  <button key={a.texto} type="button" role="menuitem" disabled={a.off} onClick={a.run}>{a.texto}</button>
                ))}
              </div>
            )}
          </div>
        )}
      </div>
    )
  }

  const capacidade = itensSprint.reduce((s, r) => s + (r.points ?? 0), 0)
  const acima = v.velocity != null && capacidade > v.velocity
  const podeNovo = podeMover || pode(me.data, 'editar_epico')
  const filtrando = soProntas || termo !== ''
  const noSprint = !!selecionada && itensSprint.some((r) => r.key === selecionada.key)
  // Atalho do painel: a mesma ação do menu da linha (vai para o fim do outro bloco).
  const moverSel = !selecionada || !podeMover ? null
    : noSprint ? acoes(selecionada, 'sprint').find((a) => a.texto === 'Voltar ao backlog')
    : sprint ? acoes(selecionada, 'backlog')[0] : null
  return (
    <div className="team-page">
      <header className="team-page-head">
        <div>
          <span className="team-eyebrow">Produto / Backlog</span>
          <h1 className="team-page-title">Backlog e planejamento</h1>
          <p className="team-page-sub">Arraste histórias para o Sprint {numero}. A estimativa do agente olha cards parecidos já entregues.</p>
        </div>
        {podeNovo && (
          <div className="team-actions">
            <Link to="/novo" className={buttonClass()}>Colar markdown</Link>
            <Link to="/novo?tipo=epico" className={buttonClass()}>Novo épico</Link>
            <Link to="/novo" className={buttonClass('primary')}><IconPlus size={14} />Nova história</Link>
          </div>
        )}
      </header>

      <dl className="team-backlog-resumo" aria-label="Resumo do backlog">
        <div className="team-backlog-stat"><dt>histórias no backlog</dt><dd>{num(v.summary.count)}</dd></div>
        <div className="team-backlog-stat"><dt>pontos estimados</dt><dd>{num(v.summary.points)}</dd></div>
        <div className="team-backlog-stat"><dt>prontas para sprint</dt><dd>{num(v.summary.ready)}</dd></div>
        {v.velocity != null && <div className="team-backlog-stat"><dt>velocidade média (3 sprints)</dt><dd>{num(v.velocity)} pts</dd></div>}
      </dl>
      <Erro text={erro} />

      <div className="team-backlog">
        <div className="team-backlog-col">
          <Panel aria-label={`Sprint ${numero} · próximo`}
            onDragOver={(e) => { if (podeMover && sprint) e.preventDefault() }} onDrop={(e) => { e.preventDefault(); soltar('sprint') }}>
            {sprint ? (
              <>
                <div className="team-backlog-head">
                  <div className="team-backlog-head-titulo">
                    <h2 className="team-backlog-h2">Sprint {sprint.number} · próximo</h2>
                    <span className="team-backlog-nota">
                      {v.velocity == null ? `${num(capacidade)} pts · sem velocidade medida ainda`
                        : `${num(capacidade)} de ${num(v.velocity)} pts · velocidade média das últimas 3 sprints`}
                    </span>
                  </div>
                  {pode(me.data, 'iniciar_sprint') && (
                    <div className="team-actions">
                      {v.active && <span className="team-backlog-nota">encerre o Sprint {v.active.number} antes</span>}
                      <Button variant="primary" size="sm" disabled={!!v.active || iniciar.isPending}
                        title={v.active ? `encerre o Sprint ${v.active.number} antes` : undefined} onClick={() => iniciar.mutate(sprint.id)}>Iniciar sprint</Button>
                    </div>
                  )}
                </div>
                {v.velocity != null && v.velocity > 0 && (
                  <Progress value={capacidade} max={v.velocity} tone={acima ? 'warn' : 'brand'} label="Capacidade do sprint" />
                )}
                <MetaSprint key={`${sprint.id}|${sprint.goal ?? ''}`} sprint={sprint} editavel={pode(me.data, 'editar_sprint')} onSaved={refresh} onError={falha} />
                <div className="team-backlog-lista">
                  {itensSprint.map((r) => linha(r, 'sprint'))}
                  {itensSprint.length === 0 && <p className="team-backlog-vazio-linha">Nenhuma história no sprint ainda.</p>}
                </div>
              </>
            ) : (
              <div className="team-backlog-head">
                <h2 className="team-backlog-h2">Sprint {numero} · próximo</h2>
                {pode(me.data, 'planejar_sprint') && (
                  <Button variant="primary" size="sm" disabled={planejar.isPending} onClick={() => planejar.mutate()}>Planejar o próximo sprint</Button>
                )}
              </div>
            )}
          </Panel>

          <Panel aria-label="Backlog"
            onDragOver={(e) => { if (podeMover) e.preventDefault() }} onDrop={(e) => { e.preventDefault(); soltar('backlog') }}>
            <div className="team-backlog-head">
              <div className="team-backlog-head-titulo">
                <h2 className="team-backlog-h2">Backlog</h2>
                <span className="team-backlog-nota">{v.summary.count} histórias · {num(v.summary.points)} pts estimados · {v.summary.ready} prontas</span>
              </div>
              <div className="team-backlog-filtros">
                <label className="team-backlog-busca">
                  <IconSearch size={14} />
                  <input type="search" className="team-input" aria-label="Buscar no backlog" placeholder="Buscar por chave ou título…"
                    value={busca} onChange={(e) => setBusca(e.target.value)} />
                </label>
                <Button size="sm" aria-pressed={soProntas} onClick={() => setSoProntas(!soProntas)}>Só prontas para sprint</Button>
              </div>
            </div>
            {v.backlog.length === 0 ? (
              <EmptyState icon={<IconBacklog size={20} />} title="Nenhuma história no backlog">
                As histórias criadas pelo time ou recebidas dos assistentes aparecem aqui, na ordem de prioridade.
              </EmptyState>
            ) : (
              <div className="team-backlog-lista">
                {visiveis.map((r) => linha(r, 'backlog'))}
                {visiveis.length === 0 && (
                  <div className="team-backlog-sem-resultado">
                    <p>Nenhuma história com esse filtro.</p>
                    {filtrando && <Button variant="ghost" size="xs" onClick={() => { setBusca(''); setSoProntas(false) }}>Limpar filtros</Button>}
                  </div>
                )}
              </div>
            )}
          </Panel>
        </div>

        <aside role="complementary" aria-label="Refinamento" className="team-card team-backlog-refino">
          <div className="team-backlog-refino-head">
            <h2 className="team-eyebrow">Refinamento</h2>
            {selecionada && <Link to={`/card/${selecionada.key}`} className={buttonClass('ghost', 'xs')}>Abrir completa<IconExternal size={12} /></Link>}
          </div>
          {selecionada ? (
            <Refino key={selecionada.key} r={selecionada} origem={origemTexto(selecionada, porId)} editavel={pode(me.data, 'estimar')}
              onSaved={() => { refresh(); qc.invalidateQueries({ queryKey: ['card', selecionada.key] }) }}
              rodape={moverSel && (
                <div className="team-backlog-rodape">
                  <Button size="sm" variant={noSprint ? 'default' : 'primary'} disabled={mover.isPending} onClick={moverSel.run}>{moverSel.texto}</Button>
                </div>
              )} />
          ) : <p className="team-backlog-meta-sprint">Clique numa história para refinar.</p>}
          <div className="team-backlog-origens">
            <h3 className="team-backlog-h3">De onde vêm as histórias</h3>
            <p>Produto escreve no assistente que preferir. O Cockpit recebe pelo conector MCP ou pelo markdown colado, e a história entra aqui com a origem anotada.</p>
            <div className="team-backlog-origens-lista">
              {v.origins.map((o) => <Badge key={o}>{o}</Badge>)}
            </div>
          </div>
        </aside>
      </div>
    </div>
  )
}

function MetaSprint({ sprint, editavel, onSaved, onError }: { sprint: Sprint; editavel: boolean; onSaved: () => void; onError: (e: unknown) => void }) {
  const [goal, setGoal] = useState(sprint.goal ?? '')
  const salvar = useMutation({
    mutationFn: () => teamApi(`/api/sprints/${sprint.id}`, { method: 'PATCH', body: { goal } }),
    onSuccess: onSaved, onError,
  })
  if (!editavel) return <p className="team-backlog-meta-sprint">{sprint.goal || 'Sem meta ainda.'}</p>
  return (
    <div className="team-backlog-bloco">
      <label className="team-field-label" htmlFor="meta-sprint">Meta do sprint</label>
      <input id="meta-sprint" className="team-input" value={goal} onChange={(e) => setGoal(e.target.value)}
        onBlur={() => { if (goal !== (sprint.goal ?? '')) salvar.mutate() }} />
    </div>
  )
}

function Refino({ r, origem, editavel, onSaved, rodape }: { r: BacklogRow; origem: string; editavel: boolean; onSaved: () => void; rodape?: ReactNode }) {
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
      <div>
        <div className="team-backlog-refino-id"><span className="team-mono">{r.key}</span><span>{origem}</span></div>
        <strong className="team-backlog-refino-titulo">{r.title}</strong>
      </div>
      {editavel && (
        <div className="team-backlog-bloco">
          <label className="team-field-label" htmlFor="ref-pontos">Pontos</label>
          {/* Os atalhos só preenchem o campo; quem grava é "Salvar pontos". */}
          <div className="team-backlog-fib" role="group" aria-label="Sugestões de pontos">
            {POINT_SUGGESTIONS.map((n) => (
              <button key={n} type="button" aria-pressed={parsePoints(txt) === n} onClick={() => setTxt(String(n))}>{n}</button>
            ))}
          </div>
          <div className="team-backlog-pontos">
            <input id="ref-pontos" className="team-input" inputMode="decimal" value={txt} onChange={(e) => setTxt(e.target.value)} />
            <Button disabled={salvar.isPending} onClick={envia}>Salvar pontos</Button>
          </div>
          <Erro text={erro} campo />
        </div>
      )}
      <Button className="team-backlog-largo" disabled title="disponível com a estimativa do agente">Pedir estimativa ao agente do responsável</Button>
      <div className="team-backlog-bloco">
        <div className="team-backlog-refino-head">
          <h3 className="team-backlog-h3">Pronta para sprint quando</h3>
          <Badge tone={TOM_PRONTO[r.ready.tone] ?? 'neutral'}>{r.ready.text}</Badge>
        </div>
        <ul className="team-backlog-checks">
          {r.ready.checks.map((c) => (
            <li key={c.label} className={c.ok ? 'ok' : undefined}><span aria-hidden>{c.ok ? '✓' : '!'}</span> {c.label}</li>
          ))}
        </ul>
      </div>
      {rodape}
    </>
  )
}
