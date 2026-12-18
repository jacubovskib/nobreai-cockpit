import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { get, patch } from '../../api/client'
import {
  DOC_KIND_META, docKindMeta, useKnowledgeBriefing, useKnowledgeDocument, useKnowledgeGraph,
  type AgentVisibility, type KnowledgeDocumentDetail, type KnowledgeGraphEdge, type KnowledgeGraphNode,
} from '../../api/knowledge'
import { useProjectFilter, useWithProject } from '../../app/project'
import { ErrorLine, btn, btnPrimary, muted } from '../card/shared'
import { openCapture, openPackDrawer } from './captureStore'
import { addToPack } from './packStore'

type GraphMode = 'orbit' | 'flow'

interface OrbitTarget {
  x: number
  y: number
  ring: number
  parentId: string | null
  angle: number
  childrenCount: number
}

function nodeColor(n: KnowledgeGraphNode): string {
  if (n.node_type === 'project') return '#e2e8f0'
  if (n.node_type === 'card') return '#ec4899'
  return docKindMeta(n.kind).color
}

function orbitSectorRank(n: KnowledgeGraphNode): number {
  if (n.node_type === 'doc' && (n.kind === 'reuniao' || n.kind === 'spec' || n.kind === 'externo')) return 0
  if (n.node_type === 'doc' && (n.kind === 'adr' || n.kind === 'card' || n.kind === 'nota')) return 1
  if (n.node_type === 'memory' || n.kind === 'regra') return 2
  if (n.node_type === 'card') return 3
  return 4
}

function wrapText(ctx: CanvasRenderingContext2D, text: string, maxW: number, maxLines: number): string[] {
  const words = (text || '').split(/\s+/)
  const lines: string[] = []
  let cur = ''
  for (const w of words) {
    const test = cur ? `${cur} ${w}` : w
    if (ctx.measureText(test).width > maxW && cur) {
      lines.push(cur)
      cur = w
      if (lines.length === maxLines - 1) break
    } else cur = test
  }
  if (cur) lines.push(cur)
  if (lines.length > maxLines) lines.length = maxLines
  const last = lines[lines.length - 1] ?? ''
  if (ctx.measureText(last).width > maxW) {
    let s = last
    while (s.length > 3 && ctx.measureText(`${s}…`).width > maxW) s = s.slice(0, -1)
    lines[lines.length - 1] = `${s}…`
  }
  return lines
}

function computeOrbitLayout(
  nodes: KnowledgeGraphNode[],
  edges: KnowledgeGraphEdge[],
  centerId: string | null,
  depth: 1 | 2,
): { targets: Map<string, OrbitTarget>; distant: KnowledgeGraphNode[] } {
  const targets = new Map<string, OrbitTarget>()
  if (!centerId || !nodes.some((n) => n.id === centerId)) return { targets, distant: nodes }

  const adj = new Map<string, Set<string>>(nodes.map((n) => [n.id, new Set()]))
  for (const e of edges) {
    if (adj.has(e.source) && adj.has(e.target)) {
      adj.get(e.source)!.add(e.target)
      adj.get(e.target)!.add(e.source)
    }
  }

  const ringOf = new Map<string, number>([[centerId, 0]])
  const parentOf = new Map<string, string>()
  const queue = [centerId]
  while (queue.length > 0) {
    const cur = queue.shift()!
    const r = ringOf.get(cur)!
    if (r >= depth) continue
    for (const nb of adj.get(cur) ?? []) {
      if (!ringOf.has(nb)) {
        ringOf.set(nb, r + 1)
        parentOf.set(nb, cur)
        queue.push(nb)
      }
    }
  }

  const ring1 = nodes.filter((n) => ringOf.get(n.id) === 1).sort((a, b) => orbitSectorRank(a) - orbitSectorRank(b))
  const ring2ByParent = new Map<string, KnowledgeGraphNode[]>()
  for (const n of nodes) {
    if (ringOf.get(n.id) !== 2) continue
    const pid = parentOf.get(n.id)!
    ring2ByParent.set(pid, [...(ring2ByParent.get(pid) ?? []), n])
  }
  const distant = nodes.filter((n) => !ringOf.has(n.id))

  targets.set(centerId, { x: 0, y: 0, ring: 0, parentId: null, angle: 0, childrenCount: ring1.length })

  const rx1 = 264, ry1 = 192, rx2 = 432, ry2 = 316
  const step1 = (Math.PI * 2) / Math.max(1, ring1.length)
  ring1.forEach((n, i) => {
    const angle = i * step1 - Math.PI * 0.72
    const kids = ring2ByParent.get(n.id) ?? []
    targets.set(n.id, {
      x: Math.cos(angle) * rx1, y: Math.sin(angle) * ry1,
      ring: 1, parentId: centerId, angle, childrenCount: kids.length,
    })
    if (depth >= 2 && kids.length > 0) {
      const fan = Math.min(step1 * 0.78, Math.max(0.24, (kids.length - 1) * 0.24))
      kids.forEach((kn, ki) => {
        const off = kids.length === 1 ? 0 : -fan / 2 + (ki / (kids.length - 1)) * fan
        const ka = angle + off
        targets.set(kn.id, {
          x: Math.cos(ka) * rx2, y: Math.sin(ka) * ry2,
          ring: 2, parentId: n.id, angle: ka, childrenCount: 0,
        })
      })
    }
  })

  return { targets, distant }
}

const FLOW_LANES = [
  { col: 0, title: '01 · Fontes & Entradas', sub: 'Reuniões, Specs, Externos', x: 24 },
  { col: 1, title: '02 · Decisões & Notas', sub: 'ADRs, Decisões, Notas', x: 326 },
  { col: 2, title: '03 · Regras de Agente ⚡', sub: 'Memórias e diretrizes', x: 628 },
  { col: 3, title: '04 · Trabalho Ativo', sub: 'Cards do Cockpit', x: 930 },
]

function laneFor(n: KnowledgeGraphNode): number {
  if (n.node_type === 'card') return 3
  if (n.node_type === 'memory' || n.kind === 'regra') return 2
  if (n.kind === 'adr' || n.kind === 'card' || n.kind === 'nota') return 1
  return 0
}

function BriefingModal({ projectId, onClose }: { projectId: number | null; onClose: () => void }) {
  const q = useKnowledgeBriefing(projectId, true)
  const [copied, setCopied] = useState(false)
  const copy = async () => {
    if (!q.data?.markdown) return
    try {
      await navigator.clipboard.writeText(q.data.markdown)
      setCopied(true)
      setTimeout(() => setCopied(false), 2000)
    } catch { /* ignore */ }
  }
  return (
    <div className="sb-backdrop center" role="presentation" onClick={(e) => { if (e.target === e.currentTarget) onClose() }}>
      <div className="sb-modal" role="dialog" aria-label="Briefing Executivo do Second Brain">
        <div className="sb-drawer-head">
          <strong>📋 Briefing Executivo{q.data ? ` · ${q.data.scope_name}` : ''}</strong>
          <button type="button" style={{ ...btn, minHeight: 30, padding: '0 10px' }} onClick={onClose}>✕</button>
        </div>
        <div className="sb-drawer-body">
          <ErrorLine error={q.error} />
          {q.isPending && <p style={muted}>Montando briefing ao vivo…</p>}
          {q.data && (
            <>
              <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                <span className="sb-badge auto">{q.data.total_items} itens ativos</span>
                <span className="sb-badge rag">{q.data.decisions.length} decisões/ADRs</span>
                <span className="sb-badge">{q.data.meetings.length} reuniões</span>
                <span className="sb-badge">{q.data.rules.length + q.data.doc_rules.length} regras de agente</span>
              </div>
              <pre className="mono" style={{ margin: 0, padding: 14, borderRadius: 10, background: 'var(--bg)', border: '1px solid var(--border)', whiteSpace: 'pre-wrap', fontSize: 12, lineHeight: 1.6, maxHeight: 420, overflow: 'auto' }}>
                {q.data.markdown}
              </pre>
              <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}>
                <button type="button" style={btn} onClick={copy}>{copied ? 'Copiado!' : 'Copiar Markdown'}</button>
                <button type="button" style={btnPrimary} onClick={onClose}>Fechar</button>
              </div>
            </>
          )}
        </div>
      </div>
    </div>
  )
}

function NodeInspector({
  node,
  nodes,
  edges,
  onSelect,
  onClose,
  onBriefing,
}: {
  node: KnowledgeGraphNode
  nodes: KnowledgeGraphNode[]
  edges: KnowledgeGraphEdge[]
  onSelect: (id: string) => void
  onClose: () => void
  onBriefing: (projectId: number | null) => void
}) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const withProject = useWithProject()
  const docDetail = useKnowledgeDocument(node.node_type === 'doc' && node.doc_id ? node.doc_id : null)

  const changeVis = useMutation({
    mutationFn: (vis: AgentVisibility) => patch(`/api/knowledge/documents/${node.doc_id}`, { agent_visibility: vis }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['knowledge'] }),
  })

  const byId = useMemo(() => new Map(nodes.map((x) => [x.id, x])), [nodes])
  const neighbors = useMemo(() => {
    const list: { node: KnowledgeGraphNode; rel: string }[] = []
    for (const e of edges) {
      if (e.source === node.id && byId.has(e.target)) list.push({ node: byId.get(e.target)!, rel: e.label })
      else if (e.target === node.id && byId.has(e.source)) list.push({ node: byId.get(e.source)!, rel: e.label })
    }
    return list
  }, [edges, node.id, byId])

  const pinBlocks = () => {
    const ids = (docDetail.data?.blocks ?? []).filter((b) => !b.archived).map((b) => b.id)
    if (ids.length > 0) {
      addToPack(ids)
      openPackDrawer()
    }
  }

  const m = docKindMeta(node.kind)

  return (
    <aside className="sb-graph-inspector sb-glass" aria-label="Inspetor do nó">
      <div className="sb-insp-head">
        <div style={{ minWidth: 0, display: 'flex', flexDirection: 'column', gap: 5 }}>
          <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', alignItems: 'center' }}>
            {node.node_type === 'project' && <span className="sb-badge auto">Projeto Hub</span>}
            {node.node_type === 'card' && <span className="sb-badge" style={{ color: '#f472b6', borderColor: '#ec489966' }}># Card</span>}
            {(node.node_type === 'doc' || node.node_type === 'memory') && (
              <span className="sb-badge" style={{ color: m.color, borderColor: `${m.color}66` }}>{m.icon} {m.label}</span>
            )}
            {node.project_name && <span className="sb-badge">{node.project_name}</span>}
          </div>
          <strong style={{ fontSize: 15, lineHeight: 1.3 }}>{node.title}</strong>
          {(node.origin_ref || node.origin) && (
            <span className="mono" style={{ fontSize: 11, color: 'var(--text-2)' }}>
              {node.origin_ref || node.origin}{node.tokens ? ` · ~${node.tokens} tokens` : ''}
            </span>
          )}
        </div>
        <button type="button" style={{ ...btn, minHeight: 28, padding: '0 8px' }} aria-label="Fechar inspetor" onClick={onClose}>✕</button>
      </div>

      <div className="sb-insp-body">
        {node.node_type === 'doc' && node.doc_id && (
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, flexWrap: 'wrap' }}>
            <span style={{ fontSize: 11.5, color: 'var(--text-2)' }}>Agentes:</span>
            <div className="sb-seg" role="group" aria-label="Visibilidade para agentes">
              {([['auto', '⚡ Sempre'], ['rag', '🔍 RAG'], ['human', '🔒 Privado']] as [AgentVisibility, string][]).map(([v, lbl]) => (
                <button key={v} type="button" className={`sb-seg-btn ${node.visibility === v ? `active is-${v}` : ''}`}
                  disabled={changeVis.isPending} onClick={() => changeVis.mutate(v)}>
                  {lbl}
                </button>
              ))}
            </div>
          </div>
        )}
        <ErrorLine error={changeVis.error} />

        {node.path_glob && (
          <div className="sb-callout warn">
            📂 <strong>Injeção condicional:</strong> dispara ao tocar em <code className="mono">{node.path_glob}</code>
          </div>
        )}
        {node.stale_note && (
          <div className="sb-callout warn">
            ⚠ <strong>Frescor Git:</strong> {node.stale_note}
          </div>
        )}

        {(node.used_sessions !== undefined && node.used_sessions > 0) && (
          <span style={{ fontSize: 11.5, color: 'var(--text-2)' }}>
            📊 Consultado em <strong>{node.used_sessions}</strong> sessões · <strong>{node.used_cards ?? 0}</strong> cards
          </span>
        )}

        {node.node_type === 'memory' && (
          <div className="sb-callout">
            <div><strong>Regra:</strong> {node.rule}</div>
            {node.do_text && <div style={{ marginTop: 6 }}><strong style={{ color: '#c4b5fd' }}>Faça assim:</strong> {node.do_text}</div>}
          </div>
        )}

        {node.node_type === 'doc' && (node.summary || docDetail.data?.blocks?.[0]?.text) && (
          <div className="sb-callout">
            {node.summary || docDetail.data?.blocks?.[0]?.text}
          </div>
        )}

        <div>
          <div style={{ fontSize: 11.5, fontWeight: 600, color: 'var(--text-2)', marginBottom: 6 }}>
            Conexões diretas ({neighbors.length})
          </div>
          {neighbors.length === 0 ? (
            <span style={{ ...muted, fontSize: 12 }}>Sem conexões diretas ainda.</span>
          ) : (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 5 }}>
              {neighbors.map((nb) => (
                <button key={`${nb.node.id}-${nb.rel}`} type="button" className="sb-neighbor-btn" onClick={() => onSelect(nb.node.id)}>
                  <span style={{ display: 'flex', alignItems: 'center', gap: 7, minWidth: 0 }}>
                    <span className="sb-dot" style={{ background: nodeColor(nb.node) }} />
                    <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{nb.node.title}</span>
                  </span>
                  <span className="sb-badge" style={{ fontSize: 10 }}>{nb.rel}</span>
                </button>
              ))}
            </div>
          )}
        </div>
      </div>

      <div className="sb-insp-foot">
        {node.node_type === 'doc' && node.doc_id && (
          <>
            <button type="button" style={btnPrimary} onClick={() => navigate(withProject(`/conhecimento/explorar?doc=${node.doc_id}`))}>Abrir no Explorar</button>
            <button type="button" style={btn} onClick={() => navigate(withProject(`/conhecimento/conversar?q=${encodeURIComponent(`Explique "${node.title}" e suas conexões`)}`))}>✦ Perguntar</button>
            {node.visibility !== 'human' && (
              <button type="button" style={btn} disabled={!docDetail.data?.blocks?.length} onClick={pinBlocks}>📦 Pinar</button>
            )}
          </>
        )}
        {node.node_type === 'memory' && (
          <button type="button" style={btnPrimary} onClick={() => navigate(withProject('/conhecimento/explorar?kind=regra'))}>Abrir Regras</button>
        )}
        {node.node_type === 'project' && (
          <>
            <button type="button" style={btnPrimary} onClick={() => onBriefing(node.project_id ?? null)}>📋 Briefing</button>
            <button type="button" style={btn} onClick={() => navigate(withProject('/conhecimento/explorar'))}>Ver biblioteca</button>
          </>
        )}
        {node.node_type === 'card' && node.card_key && (
          <button type="button" style={btnPrimary} onClick={() => navigate(`/cards/${encodeURIComponent(node.card_key!)}`)}>Abrir card {node.card_key}</button>
        )}
      </div>
    </aside>
  )
}

// Tela principal do Second Brain 2.0 (/conhecimento): Grafo de Conhecimento
// com 2 modos complementares — Órbita Focal (padrão) e Fluxo & Linhagem.
export function Graph() {
  const navigate = useNavigate()
  const withProject = useWithProject()
  const { projectId } = useProjectFilter()
  const graphQ = useKnowledgeGraph(projectId)

  const [mode, setMode] = useState<GraphMode>('orbit')
  const [depth, setDepth] = useState<1 | 2>(2)
  const [search, setSearch] = useState('')
  const [kindFilter, setKindFilter] = useState<string>('all')
  const [showProjects, setShowProjects] = useState(true)
  const [showCards, setShowCards] = useState(true)
  const [showTags, setShowTags] = useState(true)
  const [showHuman, setShowHuman] = useState(true)
  const [centerId, setCenterId] = useState<string | null>(null)
  const [trail, setTrail] = useState<string[]>([])
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [hoveredId, setHoveredId] = useState<string | null>(null)
  const [teleportOpen, setTeleportOpen] = useState(false)
  const [briefingProj, setBriefingProj] = useState<number | null | undefined>(undefined)
  const [pinningOrbit, setPinningOrbit] = useState(false)
  const [zoomPct, setZoomPct] = useState(100)

  const stageRef = useRef<HTMLDivElement>(null)
  const canvasRef = useRef<HTMLCanvasElement>(null)
  const camRef = useRef({ x: 0, y: 0, zoom: 1 })
  const posRef = useRef(new Map<string, { x: number; y: number }>())
  const tickRef = useRef(0)
  const panRef = useRef<{ sx: number; sy: number; cx: number; cy: number; moved: boolean } | null>(null)

  // Filtra nós/arestas conforme HUD
  const { nodes, edges } = useMemo(() => {
    const rawNodes = graphQ.data?.nodes ?? []
    const rawEdges = graphQ.data?.edges ?? []
    const kept = rawNodes.filter((n) => {
      if (n.node_type === 'project' && (!showProjects || mode === 'flow')) return false
      if (n.node_type === 'card' && !showCards) return false
      if (n.visibility === 'human' && !showHuman) return false
      if (kindFilter !== 'all' && (n.node_type === 'doc' || n.node_type === 'memory') && n.kind !== kindFilter) return false
      return true
    })
    const idSet = new Set(kept.map((n) => n.id))
    const keptEdges = rawEdges.filter((e) => {
      if (e.kind === 'tag' && !showTags) return false
      return idSet.has(e.source) && idSet.has(e.target)
    })
    return { nodes: kept, edges: keptEdges }
  }, [graphQ.data, showProjects, showCards, showTags, showHuman, kindFilter, mode])

  // Escolhe centro inicial da Órbita Focal (prioriza o nó mais conectado)
  useEffect(() => {
    if (nodes.length === 0) {
      setCenterId(null)
      setTrail([])
      return
    }
    if (centerId && nodes.some((n) => n.id === centerId)) return
    const deg = new Map<string, number>()
    for (const e of edges) {
      deg.set(e.source, (deg.get(e.source) ?? 0) + 1)
      deg.set(e.target, (deg.get(e.target) ?? 0) + 1)
    }
    const best = [...nodes].sort((a, b) => {
      const aDoc = a.node_type === 'doc' ? 1 : 0
      const bDoc = b.node_type === 'doc' ? 1 : 0
      if (aDoc !== bDoc) return bDoc - aDoc
      return (deg.get(b.id) ?? 0) - (deg.get(a.id) ?? 0)
    })[0]
    setCenterId(best.id)
    setTrail([best.id])
  }, [nodes, edges, centerId])

  const { targets, distant } = useMemo(
    () => computeOrbitLayout(nodes, edges, centerId, depth),
    [nodes, edges, centerId, depth],
  )

  const focusNode = useCallback((id: string) => {
    setCenterId(id)
    setSelectedId(id)
    setTeleportOpen(false)
    setTrail((prev) => {
      const idx = prev.indexOf(id)
      if (idx >= 0) return prev.slice(0, idx + 1)
      return [...prev.slice(-5), id]
    })
  }, [])

  const goBack = () => {
    if (trail.length <= 1) return
    const next = trail.slice(0, -1)
    const prevId = next[next.length - 1]
    setTrail(next)
    setCenterId(prevId)
    setSelectedId(prevId)
  }

  const fitCanvas = useCallback(() => {
    const stage = stageRef.current
    if (!stage) return
    const r = stage.getBoundingClientRect()
    const availW = Math.max(340, r.width - (selectedId ? 360 : 40))
    const availH = Math.max(280, r.height - 150)
    const spanX = depth >= 2 ? 980 : 720
    const spanY = depth >= 2 ? 700 : 490
    const z = Math.max(0.58, Math.min(1.12, Math.min(availW / spanX, availH / spanY)))
    camRef.current = { x: selectedId ? -145 / z : 0, y: 20 / z, zoom: z }
    setZoomPct(Math.round(z * 100))
  }, [depth, selectedId])

  useEffect(() => {
    if (mode === 'orbit') fitCanvas()
  }, [mode, fitCanvas, nodes.length])

  // Render loop da Órbita Focal em Canvas HiDPI
  useEffect(() => {
    if (mode !== 'orbit' || nodes.length === 0) return
    const cv = canvasRef.current
    const stage = stageRef.current
    if (!cv || !stage) return

    const resize = () => {
      const r = stage.getBoundingClientRect()
      if (r.width === 0 || r.height === 0) return
      const dpr = Math.min(window.devicePixelRatio || 1, 2)
      cv.width = Math.round(r.width * dpr)
      cv.height = Math.round(r.height * dpr)
    }
    resize()
    window.addEventListener('resize', resize)

    // Inicializa posições novas suavemente
    for (const n of nodes) {
      const t = targets.get(n.id)
      if (t && !posRef.current.has(n.id)) {
        posRef.current.set(n.id, { x: t.x, y: t.y })
      }
    }

    let raf = 0
    const draw = () => {
      const ctx = cv.getContext('2d')
      if (!ctx) return
      if (cv.width === 0) {
        raf = requestAnimationFrame(draw)
        return
      }
      const dpr = Math.min(window.devicePixelRatio || 1, 2)
      const w = cv.width / dpr
      const h = cv.height / dpr
      tickRef.current += 0.015
      const tick = tickRef.current

      // Lerp para posições alvo
      for (const n of nodes) {
        const t = targets.get(n.id)
        if (!t) continue
        const p = posRef.current.get(n.id) ?? { x: t.x, y: t.y }
        p.x += (t.x - p.x) * 0.16
        p.y += (t.y - p.y) * 0.16
        posRef.current.set(n.id, p)
      }

      ctx.save()
      ctx.scale(dpr, dpr)
      ctx.clearRect(0, 0, w, h)
      ctx.translate(w / 2, h / 2)
      ctx.scale(camRef.current.zoom, camRef.current.zoom)
      ctx.translate(camRef.current.x, camRef.current.y)

      const visible = nodes.filter((n) => {
        const t = targets.get(n.id)
        return t && t.ring <= depth
      })
      const byId = new Map(visible.map((n) => [n.id, n]))
      const q = search.trim().toLowerCase()
      const matchSet = q
        ? new Set(visible.filter((n) => [n.title, n.project_name ?? '', n.card_key ?? '', ...(n.tags ?? [])].join(' ').toLowerCase().includes(q)).map((n) => n.id))
        : null

      let hovChain: Set<string> | null = null
      if (hoveredId && targets.has(hoveredId) && centerId) {
        hovChain = new Set([centerId, hoveredId])
        const ht = targets.get(hoveredId)!
        if (ht.ring === 1) {
          visible.forEach((n) => { if (targets.get(n.id)?.parentId === hoveredId) hovChain!.add(n.id) })
        } else if (ht.ring === 2 && ht.parentId) {
          hovChain.add(ht.parentId)
        }
      }

      // 1) Fundo radar e trilhas orbitais
      const rx1 = 264, ry1 = 192, rx2 = 432, ry2 = 316
      const cg = ctx.createRadialGradient(0, 0, 20, 0, 0, 280)
      cg.addColorStop(0, 'rgba(139, 92, 246, 0.14)')
      cg.addColorStop(0.55, 'rgba(57, 135, 229, 0.04)')
      cg.addColorStop(1, 'rgba(0, 0, 0, 0)')
      ctx.fillStyle = cg
      ctx.beginPath()
      ctx.arc(0, 0, 280, 0, Math.PI * 2)
      ctx.fill()

      ctx.beginPath()
      ctx.ellipse(0, 0, rx1, ry1, 0, 0, Math.PI * 2)
      ctx.strokeStyle = 'rgba(139, 92, 246, 0.28)'
      ctx.lineWidth = 1.25
      ctx.stroke()

      ctx.font = '600 9.5px ui-monospace, monospace'
      ctx.fillStyle = 'rgba(196, 181, 253, 0.58)'
      ctx.textAlign = 'center'
      ctx.fillText('ÓRBITA 1 · CONEXÕES DIRETAS', 0, -ry1 - 10)

      if (depth >= 2) {
        ctx.beginPath()
        ctx.ellipse(0, 0, rx2, ry2, 0, 0, Math.PI * 2)
        ctx.strokeStyle = 'rgba(57, 135, 229, 0.18)'
        ctx.lineWidth = 1.1
        ctx.setLineDash([5, 7])
        ctx.stroke()
        ctx.setLineDash([])
        ctx.fillStyle = 'rgba(147, 197, 253, 0.45)'
        ctx.fillText('ÓRBITA 2 · 2º GRAU', 0, -ry2 - 10)
      }

      // 2) Arcos pai -> filho
      const findEdge = (a: string, b: string) => edges.find((e) => (e.source === a && e.target === b) || (e.source === b && e.target === a))
      for (const n of visible) {
        const t = targets.get(n.id)!
        if (t.ring === 0 || !t.parentId || !byId.has(t.parentId)) continue
        const p1 = posRef.current.get(t.parentId)!
        const p2 = posRef.current.get(n.id)!
        const e = findEdge(n.id, t.parentId) ?? { kind: 'relates_to', label: 'elo' }
        const hot = hovChain ? hovChain.has(n.id) && hovChain.has(t.parentId) : t.ring === 1
        const dim = (!!hovChain && !hot) || (!!matchSet && !matchSet.has(n.id) && !matchSet.has(t.parentId))

        const mx = (p1.x + p2.x) / 2, my = (p1.y + p2.y) / 2
        const dx = p2.x - p1.x, dy = p2.y - p1.y
        const bend = t.ring === 1 ? 0.12 : 0.08
        const cpx = mx - dy * bend, cpy = my + dx * bend

        ctx.beginPath()
        ctx.moveTo(p1.x, p1.y)
        ctx.quadraticCurveTo(cpx, cpy, p2.x, p2.y)
        if (e.kind === 'tag') ctx.setLineDash([4, 4])
        const col = nodeColor(n)
        ctx.strokeStyle = dim ? 'rgba(148,163,184,0.09)' : hot ? (t.ring === 1 ? `${col}bb` : 'rgba(147,197,253,0.75)') : 'rgba(148,163,184,0.24)'
        ctx.lineWidth = dim ? 1 : hovChain && hot ? 2.2 : 1.4
        ctx.stroke()
        ctx.setLineDash([])

        if (hot && !dim) {
          const u = (tick * (t.ring === 1 ? 0.52 : 0.4)) % 1
          const inv = 1 - u
          const px = inv * inv * p1.x + 2 * inv * u * cpx + u * u * p2.x
          const py = inv * inv * p1.y + 2 * inv * u * cpy + u * u * p2.y
          ctx.beginPath()
          ctx.arc(px, py, t.ring === 1 ? 2.5 : 2, 0, Math.PI * 2)
          ctx.fillStyle = '#f3e8ff'
          ctx.fill()
        }
      }

      // 3) Satélites Órbita 2
      for (const n of visible) {
        const t = targets.get(n.id)!
        if (t.ring !== 2) continue
        const p = posRef.current.get(n.id)!
        const col = nodeColor(n)
        const isHov = n.id === hoveredId
        const dim = (!!hovChain && !hovChain.has(n.id)) || (!!matchSet && !matchSet.has(n.id))
        ctx.save()
        ctx.globalAlpha = dim ? 0.16 : 0.94
        const r = isHov ? 11 : 8.5
        ctx.beginPath()
        ctx.arc(p.x, p.y, r, 0, Math.PI * 2)
        ctx.fillStyle = n.node_type === 'project' ? '#191e2b' : col
        ctx.fill()
        ctx.lineWidth = isHov ? 2 : 1.4
        ctx.strokeStyle = isHov ? '#fff' : '#0e1014'
        ctx.stroke()

        const lbl = n.title.length > 24 ? `${n.title.slice(0, 22)}…` : n.title
        ctx.font = '500 10px system-ui, sans-serif'
        const tw = ctx.measureText(lbl).width
        const ly = p.y + r + 11
        ctx.fillStyle = 'rgba(14, 16, 20, 0.84)'
        ctx.beginPath()
        ctx.roundRect(p.x - tw / 2 - 5, ly - 7.5, tw + 10, 15, 5)
        ctx.fill()
        ctx.fillStyle = isHov ? '#fff' : '#cbd5e1'
        ctx.textAlign = 'center'
        ctx.textBaseline = 'middle'
        ctx.fillText(lbl, p.x, ly)
        ctx.restore()
      }

      // 4) Pill-cards Órbita 1
      for (const n of visible) {
        const t = targets.get(n.id)!
        if (t.ring !== 1) continue
        const p = posRef.current.get(n.id)!
        const col = nodeColor(n)
        const isHov = n.id === hoveredId
        const dim = (!!hovChain && !hovChain.has(n.id)) || (!!matchSet && !matchSet.has(n.id))
        const pw = 176, ph = 48
        const x0 = p.x - pw / 2, y0 = p.y - ph / 2

        ctx.save()
        ctx.globalAlpha = dim ? 0.18 : 1
        ctx.beginPath()
        ctx.roundRect(x0, y0, pw, ph, 10)
        ctx.fillStyle = isHov ? 'rgba(29, 34, 46, 0.98)' : 'rgba(20, 23, 30, 0.94)'
        ctx.fill()
        ctx.lineWidth = isHov ? 1.8 : 1.1
        ctx.strokeStyle = isHov ? col : 'rgba(66, 74, 92, 0.85)'
        ctx.stroke()

        ctx.beginPath()
        ctx.roundRect(x0 + 1, y0 + 6, 3.5, ph - 12, 2)
        ctx.fillStyle = col
        ctx.fill()

        const sub = n.node_type === 'project'
          ? `PROJETO · ${n.doc_count ?? 0} itens`
          : n.node_type === 'card'
            ? `CARD · ${n.project_name ?? ''}`
            : `${docKindMeta(n.kind).icon} ${docKindMeta(n.kind).label.toUpperCase()}${n.visibility === 'auto' ? ' · ⚡' : n.visibility === 'human' ? ' · 🔒' : ''}`
        ctx.font = '600 9px ui-monospace, monospace'
        ctx.fillStyle = col
        ctx.textAlign = 'left'
        ctx.textBaseline = 'top'
        ctx.fillText(sub.slice(0, 24), x0 + 12, y0 + 8)

        ctx.font = '600 11.5px system-ui, sans-serif'
        ctx.fillStyle = '#f1f5f9'
        const line = wrapText(ctx, n.title, pw - 26, 1)[0] ?? ''
        ctx.fillText(line, x0 + 12, y0 + 23)

        if (t.childrenCount > 0) {
          const badge = `+${t.childrenCount}`
          ctx.font = '600 9.5px ui-monospace, monospace'
          const bw = ctx.measureText(badge).width + 8
          ctx.fillStyle = 'rgba(139, 92, 246, 0.22)'
          ctx.beginPath()
          ctx.roundRect(x0 + pw - bw - 6, y0 + 6, bw, 15, 5)
          ctx.fill()
          ctx.fillStyle = '#d8b4fe'
          ctx.textAlign = 'center'
          ctx.textBaseline = 'middle'
          ctx.fillText(badge, x0 + pw - bw / 2 - 6, y0 + 13.5)
        }
        ctx.restore()
      }

      // 5) Card-Medalhão Central
      if (centerId && byId.has(centerId)) {
        const center = byId.get(centerId)!
        const p = posRef.current.get(centerId) ?? { x: 0, y: 0 }
        const col = nodeColor(center)
        const cw = 224, ch = 82
        const x0 = p.x - cw / 2, y0 = p.y - ch / 2

        ctx.save()
        ctx.translate(p.x, p.y)
        ctx.rotate(tick * 0.12)
        ctx.beginPath()
        ctx.ellipse(0, 0, cw * 0.62, ch * 0.88, 0, 0, Math.PI * 2)
        ctx.strokeStyle = `${col}55`
        ctx.lineWidth = 1.2
        ctx.setLineDash([8, 10])
        ctx.stroke()
        ctx.setLineDash([])
        ctx.restore()

        ctx.save()
        ctx.shadowColor = `${col}55`
        ctx.shadowBlur = 22
        ctx.beginPath()
        ctx.roundRect(x0, y0, cw, ch, 14)
        ctx.fillStyle = '#191e2b'
        ctx.fill()
        ctx.shadowBlur = 0
        ctx.lineWidth = 2
        ctx.strokeStyle = col
        ctx.stroke()

        const headTxt = center.node_type === 'project'
          ? `PROJETO HUB · ${center.doc_count ?? 0}`
          : center.node_type === 'card'
            ? `CARD · ${center.project_name ?? ''}`
            : `${docKindMeta(center.kind).icon} ${docKindMeta(center.kind).label.toUpperCase()}`
        ctx.font = '700 9.5px ui-monospace, monospace'
        ctx.fillStyle = col
        ctx.textAlign = 'left'
        ctx.textBaseline = 'top'
        ctx.fillText(headTxt, x0 + 14, y0 + 11)

        if (center.visibility) {
          const vt = center.visibility === 'auto' ? '⚡ SEMPRE' : center.visibility === 'rag' ? '🔍 RAG' : '🔒 PRIVADO'
          ctx.fillStyle = center.visibility === 'auto' ? '#fcd34d' : center.visibility === 'rag' ? '#93c5fd' : '#94a3b8'
          ctx.textAlign = 'right'
          ctx.fillText(vt, x0 + cw - 14, y0 + 11)
        }

        ctx.font = '700 13px system-ui, sans-serif'
        ctx.fillStyle = '#ffffff'
        ctx.textAlign = 'left'
        wrapText(ctx, center.title, cw - 28, 2).forEach((ln, idx) => ctx.fillText(ln, x0 + 14, y0 + 28 + idx * 17))

        ctx.font = '500 10px system-ui, sans-serif'
        ctx.fillStyle = '#94a3b8'
        const r1Count = targets.get(centerId)?.childrenCount ?? 0
        ctx.fillText(`${center.project_name ?? 'Global'} · ${r1Count} conexões diretas`, x0 + 14, y0 + ch - 17)
        ctx.restore()
      }

      ctx.restore()
      raf = requestAnimationFrame(draw)
    }

    raf = requestAnimationFrame(draw)
    return () => {
      cancelAnimationFrame(raf)
      window.removeEventListener('resize', resize)
    }
  }, [mode, nodes, edges, targets, depth, centerId, hoveredId, search])

  const hitTestOrbit = (clientX: number, clientY: number): KnowledgeGraphNode | null => {
    const cv = canvasRef.current
    if (!cv) return null
    const r = cv.getBoundingClientRect()
    const wx = (clientX - r.left - r.width / 2) / camRef.current.zoom - camRef.current.x
    const wy = (clientY - r.top - r.height / 2) / camRef.current.zoom - camRef.current.y
    for (let i = nodes.length - 1; i >= 0; i--) {
      const n = nodes[i]
      const t = targets.get(n.id)
      const p = posRef.current.get(n.id)
      if (!t || !p || t.ring > depth) continue
      if (t.ring === 0 && Math.abs(wx - p.x) <= 114 && Math.abs(wy - p.y) <= 42) return n
      if (t.ring === 1 && Math.abs(wx - p.x) <= 90 && Math.abs(wy - p.y) <= 25) return n
      if (t.ring === 2 && Math.hypot(wx - p.x, wy - p.y) <= 22) return n
    }
    return null
  }

  const zoom = (factor: number) => {
    camRef.current.zoom = Math.max(0.45, Math.min(2.2, camRef.current.zoom * factor))
    setZoomPct(Math.round(camRef.current.zoom * 100))
  }

  // Posições do modo Fluxo & Linhagem (4 raias da esquerda para a direita)
  const flowLayout = useMemo(() => {
    const pos = new Map<string, { col: number; x: number; y: number; w: number; h: number }>()
    const counts = [0, 0, 0, 0]
    for (const n of nodes) {
      const col = laneFor(n)
      const idx = counts[col]++
      const h = n.node_type === 'card' ? 78 : 104
      pos.set(n.id, { col, x: FLOW_LANES[col].x + 12, y: 112 + idx * 124, w: 236, h })
    }
    const maxY = Math.max(460, ...[...pos.values()].map((p) => p.y + p.h + 24))
    return { pos, maxY }
  }, [nodes])

  const selectedNode = selectedId ? nodes.find((n) => n.id === selectedId) ?? null : null
  const centerNode = centerId ? nodes.find((n) => n.id === centerId) ?? null : null

  const flowLineage = useMemo(() => {
    const root = hoveredId ?? selectedId
    if (!root) return null
    const nSet = new Set<string>([root])
    const eSet = new Set<number>()
    edges.forEach((e, i) => {
      if (e.source === root || e.target === root) {
        eSet.add(i)
        nSet.add(e.source)
        nSet.add(e.target)
      }
    })
    return { nSet, eSet }
  }, [hoveredId, selectedId, edges])

  if (graphQ.isPending) return <p className="placeholder">Montando o Grafo de Conhecimento…</p>

  const empty = (graphQ.data?.nodes.length ?? 0) === 0

  return (
    <div ref={stageRef} className="sb-graph-stage">
      <ErrorLine error={graphQ.error} />

      {empty ? (
        <div className="sb-empty-graph">
          <div style={{ fontSize: 32 }}>✦</div>
          <h2 style={{ fontSize: 18 }}>Seu Second Brain ainda está vazio</h2>
          <p style={{ ...muted, maxWidth: 460, textAlign: 'center', margin: 0 }}>
            Crie sua primeira nota ou ADR, importe uma transcrição de reunião (<code className="mono">.vtt/.srt/.md/.docx</code>) ou marque uma pasta de repositório para ver o grafo ganhar vida.
          </p>
          <div style={{ display: 'flex', gap: 10, flexWrap: 'wrap', justifyContent: 'center', marginTop: 6 }}>
            <button type="button" style={btnPrimary} onClick={() => openCapture({ tab: 'create', projectId })}>+ Criar primeira nota / ADR</button>
            <button type="button" style={btn} onClick={() => openCapture({ tab: 'drop', projectId })}>⬆ Importar arquivo</button>
            <button type="button" style={btn} onClick={() => navigate(withProject('/conhecimento/fontes'))}>📁 Monitorar pasta do repo</button>
          </div>
        </div>
      ) : (
        <>
          {mode === 'orbit' ? (
            <canvas
              ref={canvasRef}
              className={`sb-graph-canvas ${hoveredId ? 'pointer' : ''}`}
              onMouseDown={(e) => {
                panRef.current = { sx: e.clientX, sy: e.clientY, cx: camRef.current.x, cy: camRef.current.y, moved: false }
              }}
              onMouseMove={(e) => {
                if (panRef.current) {
                  const dx = e.clientX - panRef.current.sx
                  const dy = e.clientY - panRef.current.sy
                  if (Math.hypot(dx, dy) > 4) panRef.current.moved = true
                  camRef.current.x = panRef.current.cx + dx / camRef.current.zoom
                  camRef.current.y = panRef.current.cy + dy / camRef.current.zoom
                } else {
                  const hit = hitTestOrbit(e.clientX, e.clientY)
                  setHoveredId(hit?.id ?? null)
                }
              }}
              onMouseUp={(e) => {
                const moved = panRef.current?.moved ?? false
                panRef.current = null
                if (!moved) {
                  const hit = hitTestOrbit(e.clientX, e.clientY)
                  if (hit) focusNode(hit.id)
                  else setSelectedId(null)
                }
              }}
              onWheel={(e) => {
                e.preventDefault()
                zoom(e.deltaY < 0 ? 1.1 : 0.9)
              }}
            />
          ) : (
            <div className="sb-flow-viewport">
              <div style={{ position: 'relative', width: 1220, minHeight: flowLayout.maxY }}>
                <svg className="sb-flow-svg" width={1220} height={flowLayout.maxY}>
                  {edges.map((e, i) => {
                    const a = flowLayout.pos.get(e.source)
                    const b = flowLayout.pos.get(e.target)
                    if (!a || !b) return null
                    const [p1, p2] = a.x <= b.x ? [a, b] : [b, a]
                    const same = Math.abs(p1.x - p2.x) < 30
                    const d = same
                      ? `M ${p1.x + p1.w} ${p1.y + p1.h / 2} C ${p1.x + p1.w + 40} ${p1.y + p1.h / 2}, ${p2.x + p2.w + 40} ${p2.y + p2.h / 2}, ${p2.x + p2.w} ${p2.y + p2.h / 2}`
                      : `M ${p1.x + p1.w} ${p1.y + p1.h / 2} C ${p1.x + p1.w + Math.max(50, (p2.x - (p1.x + p1.w)) * 0.5)} ${p1.y + p1.h / 2}, ${p2.x - Math.max(50, (p2.x - (p1.x + p1.w)) * 0.5)} ${p2.y + p2.h / 2}, ${p2.x} ${p2.y + p2.h / 2}`
                    const hot = flowLineage?.eSet.has(i) ?? false
                    const dim = !!flowLineage && !hot
                    return (
                      <path
                        key={`${e.source}-${e.target}-${i}`}
                        d={d}
                        fill="none"
                        stroke={hot ? '#a78bfa' : 'rgba(148,163,184,0.28)'}
                        strokeWidth={hot ? 2.2 : 1.4}
                        strokeDasharray={e.kind === 'tag' && !hot ? '4 4' : undefined}
                        opacity={dim ? 0.1 : 1}
                      />
                    )
                  })}
                </svg>

                {FLOW_LANES.map((l) => (
                  <div key={l.col} className="sb-flow-lane" style={{ left: l.x, height: flowLayout.maxY - 40 }}>
                    <div style={{ fontSize: 10.5, fontWeight: 700, textTransform: 'uppercase', letterSpacing: '0.07em', color: 'var(--text-2)' }}>{l.title}</div>
                    <div style={{ fontSize: 11, color: '#6c7483', marginTop: 2 }}>{l.sub}</div>
                  </div>
                ))}

                {nodes.map((n) => {
                  const p = flowLayout.pos.get(n.id)
                  if (!p) return null
                  const col = nodeColor(n)
                  const isSel = n.id === selectedId
                  const isLin = flowLineage?.nSet.has(n.id) ?? false
                  const dim = !!flowLineage && !isLin
                  return (
                    <button
                      key={n.id}
                      type="button"
                      className={`sb-flow-card ${isSel ? 'selected' : ''} ${dim ? 'dim' : ''}`}
                      style={{ left: p.x, top: p.y, borderLeft: `3px solid ${col}` }}
                      onMouseEnter={() => setHoveredId(n.id)}
                      onMouseLeave={() => setHoveredId(null)}
                      onClick={() => setSelectedId(n.id)}
                    >
                      <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 11, color: col, fontWeight: 600 }}>
                        <span>{n.node_type === 'card' ? '# Card' : `${docKindMeta(n.kind).icon} ${docKindMeta(n.kind).label}`}</span>
                        {n.tokens ? <span className="mono" style={{ color: 'var(--text-2)', fontWeight: 400 }}>~{n.tokens} tok</span> : null}
                      </div>
                      <div style={{ fontSize: 12.5, fontWeight: 600, color: 'var(--text)', textAlign: 'left', lineHeight: 1.35 }}>
                        {n.title}
                      </div>
                      <div style={{ fontSize: 11, color: 'var(--text-2)', textAlign: 'left' }}>
                        {n.project_name ?? 'Global'}{n.origin ? ` · ${n.origin}` : ''}
                      </div>
                    </button>
                  )
                })}
              </div>
            </div>
          )}

          {/* Top Floating HUD */}
          <div className="sb-graph-hud-top">
            <div className="sb-graph-hud-group">
              <div className="sb-mode-switch" role="tablist" aria-label="Modos do grafo">
                <button type="button" role="tab" aria-selected={mode === 'orbit'} className={`sb-mode-btn ${mode === 'orbit' ? 'active' : ''}`} onClick={() => setMode('orbit')}>✦ Órbita Focal</button>
                <button type="button" role="tab" aria-selected={mode === 'flow'} className={`sb-mode-btn ${mode === 'flow' ? 'active' : ''}`} onClick={() => setMode('flow')}>Fluxo & Linhagem</button>
              </div>
              <div className="sb-glass sb-graph-search">
                <input
                  type="search"
                  aria-label="Localizar nó no grafo"
                  placeholder="Localizar nó, tag ou card…"
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' && search.trim()) {
                      const q = search.trim().toLowerCase()
                      const hit = nodes.find((n) => n.title.toLowerCase().includes(q))
                      if (hit) focusNode(hit.id)
                    }
                  }}
                />
                <span className="mono" style={{ fontSize: 10.5, color: 'var(--text-2)', whiteSpace: 'nowrap' }}>
                  {nodes.length} nós · {edges.length} elos
                </span>
              </div>
            </div>

            <div className="sb-graph-hud-group">
              {mode === 'orbit' && (
                <button type="button" className={`sb-chip-toggle ${showProjects ? 'on' : ''}`} onClick={() => setShowProjects((v) => !v)}>● Projetos</button>
              )}
              <button type="button" className={`sb-chip-toggle ${showCards ? 'on' : ''}`} onClick={() => setShowCards((v) => !v)}># Cards</button>
              <button type="button" className={`sb-chip-toggle ${showTags ? 'on' : ''}`} onClick={() => setShowTags((v) => !v)}>⋯ Tags</button>
              <button type="button" className={`sb-chip-toggle ${showHuman ? 'on' : ''}`} onClick={() => setShowHuman((v) => !v)}>🔒 Privados</button>
            </div>
          </div>

          {/* Orbital Navigation Bar */}
          {mode === 'orbit' && centerNode && (
            <div className="sb-orbit-bar">
              <div style={{ display: 'flex', alignItems: 'center', gap: 8, position: 'relative', pointerEvents: 'auto' }}>
                <div className="sb-glass sb-orbit-trail">
                  <button type="button" className="sb-crumb" disabled={trail.length <= 1} onClick={goBack} title="Voltar na trilha">←</button>
                  {trail.map((id, i) => {
                    const n = nodes.find((x) => x.id === id)
                    if (!n) return null
                    const cur = i === trail.length - 1
                    return (
                      <span key={id} style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
                        {i > 0 && <span style={{ opacity: 0.4 }}>›</span>}
                        <button type="button" className={`sb-crumb ${cur ? 'current' : ''}`} onClick={() => focusNode(id)}>
                          {n.title.length > 22 ? `${n.title.slice(0, 20)}…` : n.title}
                        </button>
                      </span>
                    )
                  })}
                </div>

                {distant.length > 0 && (
                  <div style={{ position: 'relative' }}>
                    <button type="button" className="sb-chip-toggle" onClick={() => setTeleportOpen((v) => !v)}>
                      ↗ +{distant.length} fora desta órbita
                    </button>
                    {teleportOpen && (
                      <div className="sb-glass sb-teleport-menu">
                        {distant.map((dn) => (
                          <button key={dn.id} type="button" className="sb-neighbor-btn" onClick={() => focusNode(dn.id)}>
                            <span style={{ display: 'flex', alignItems: 'center', gap: 6, minWidth: 0 }}>
                              <span className="sb-dot" style={{ background: nodeColor(dn) }} />
                              <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{dn.title}</span>
                            </span>
                          </button>
                        ))}
                      </div>
                    )}
                  </div>
                )}
              </div>

              <div className="sb-orbit-actions">
                <div className="sb-seg sb-glass" role="group" aria-label="Profundidade da órbita">
                  <button type="button" className={`sb-seg-btn ${depth === 1 ? 'active' : ''}`} onClick={() => setDepth(1)}>1 Órbita</button>
                  <button type="button" className={`sb-seg-btn ${depth === 2 ? 'active' : ''}`} onClick={() => setDepth(2)}>2 Órbitas</button>
                </div>
                <button
                  type="button"
                  style={{ ...btn, minHeight: 30, fontSize: 12 }}
                  onClick={() => openCapture({
                    tab: 'create',
                    projectId: centerNode.project_id ?? projectId,
                    linkToDocId: centerNode.node_type === 'doc' ? centerNode.doc_id ?? null : null,
                    linkToDocTitle: centerNode.node_type === 'doc' ? centerNode.title : '',
                  })}
                >+ Conectar aqui</button>
                <button type="button" style={{ ...btn, minHeight: 30, fontSize: 12 }} onClick={() => setBriefingProj(centerNode.project_id ?? projectId)}>📋 Briefing</button>
                <button
                  type="button"
                  style={{ ...btn, minHeight: 30, fontSize: 12 }}
                  disabled={pinningOrbit}
                  onClick={async () => {
                    const orbitDocIds = nodes
                      .filter((n) => {
                        const t = targets.get(n.id)
                        return t && t.ring <= 1 && n.node_type === 'doc' && n.doc_id != null && n.visibility !== 'human'
                      })
                      .map((n) => n.doc_id!)
                    if (orbitDocIds.length === 0) return
                    setPinningOrbit(true)
                    try {
                      const details = await Promise.all(
                        orbitDocIds.slice(0, 8).map((did) => get<KnowledgeDocumentDetail>(`/api/knowledge/documents/${did}`).catch(() => null)),
                      )
                      const ids: number[] = []
                      for (const det of details) {
                        if (!det) continue
                        for (const b of det.blocks ?? []) {
                          if (!b.archived) ids.push(b.id)
                        }
                      }
                      if (ids.length > 0) {
                        addToPack(ids)
                        openPackDrawer()
                      }
                    } finally {
                      setPinningOrbit(false)
                    }
                  }}
                >{pinningOrbit ? 'Pinando…' : '📦 Pinar órbita'}</button>
                <button
                  type="button"
                  style={{ ...btnPrimary, minHeight: 30, fontSize: 12 }}
                  onClick={() => {
                    const orbitDocIds = nodes
                      .filter((n) => {
                        const t = targets.get(n.id)
                        return t && t.ring <= 1 && n.node_type === 'doc' && n.doc_id != null && n.visibility !== 'human'
                      })
                      .map((n) => n.doc_id!)
                    const docParam = orbitDocIds.length > 0 ? `&doc=${orbitDocIds.join(',')}` : ''
                    navigate(withProject(`/conhecimento/conversar?q=${encodeURIComponent(`Explique "${centerNode.title}" e suas conexões diretas`)}${docParam}`))
                  }}
                >✦ Perguntar sobre esta órbita</button>
              </div>
            </div>
          )}

          {/* Inspector flutuante */}
          {selectedNode && (
            <NodeInspector
              node={selectedNode}
              nodes={nodes}
              edges={edges}
              onSelect={(id) => (mode === 'orbit' ? focusNode(id) : setSelectedId(id))}
              onClose={() => setSelectedId(null)}
              onBriefing={(pid) => setBriefingProj(pid)}
            />
          )}

          {/* Legenda e Zoom */}
          <div className="sb-graph-hud-bottom">
            <div className="sb-glass sb-graph-legend">
              <button type="button" className={`sb-legend-btn ${kindFilter === 'all' ? 'active' : ''}`} onClick={() => setKindFilter('all')}>Todos</button>
              {Object.entries(DOC_KIND_META).map(([k, meta]) => (
                <button key={k} type="button" className={`sb-legend-btn ${kindFilter === k ? 'active' : ''}`}
                  onClick={() => setKindFilter(kindFilter === k ? 'all' : k)}>
                  <span className="sb-dot" style={{ background: meta.color }} />
                  {meta.label}
                </button>
              ))}
            </div>
            {mode === 'orbit' && (
              <div className="sb-glass sb-zoom-box">
                <button type="button" aria-label="Diminuir zoom" onClick={() => zoom(0.84)}>−</button>
                <span className="mono" style={{ fontSize: 11, color: 'var(--text-2)', padding: '0 4px' }}>{zoomPct}%</span>
                <button type="button" aria-label="Aumentar zoom" onClick={() => zoom(1.18)}>+</button>
                <button type="button" onClick={fitCanvas} style={{ width: 'auto', padding: '0 8px', fontSize: 11.5 }}>⌖ Ajustar</button>
              </div>
            )}
          </div>
        </>
      )}

      {briefingProj !== undefined && (
        <BriefingModal projectId={briefingProj} onClose={() => setBriefingProj(undefined)} />
      )}
    </div>
  )
}
