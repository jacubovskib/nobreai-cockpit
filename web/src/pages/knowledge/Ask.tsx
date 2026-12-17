import { useEffect, useState, type CSSProperties, type ReactNode } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ApiError, del, post, put } from '../../api/client'
import {
  hhmm, knowledgeOff, useKnowledgeAsk, useKnowledgeAsks, useKnowledgeStatus,
  type KnowledgeAsk, type KnowledgeAskDetail, type KnowledgeAskStarted, type KnowledgeBlock, type KnowledgeStatus,
} from '../../api/knowledge'
import { useProjectFilter, useWithProject } from '../../app/project'
import { ErrorLine, btn, btnPrimary, h2, input, muted, panel, srOnly } from '../card/shared'
import { highlightWords, splitCitations } from './answer'
import { ConfBadge, ConfluenceLink, canPack } from './BlockItem'
import { Pack } from './Pack'
import { addToPack, usePack } from './packStore'

const bar: CSSProperties = { display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }
const list: CSSProperties = { listStyle: 'none', margin: 0, padding: 0, display: 'flex', flexDirection: 'column', gap: 10 }
const h3: CSSProperties = { ...h2, fontSize: 14 }
const marker: CSSProperties = { border: 0, padding: '0 2px', background: 'transparent', color: 'var(--text)', font: 'inherit', fontWeight: 600, cursor: 'pointer', textDecoration: 'underline' }
const hit: CSSProperties = { background: 'rgba(250, 178, 25, 0.25)', color: 'inherit', borderRadius: 2 }

const MIN = 3
const MAX = 500
const RECENT = 5

const AGENT_NAME: Record<string, string> = { claude: 'Claude Code', kiro: 'Kiro' }
const agentName = (a: string) => AGENT_NAME[a] ?? a

// Os motivos do bloco Para revisar, como a spec os escreve.
const REVIEW_REASON: Record<string, string> = {
  fora_da_base: 'Veio de uma busca no Confluence, fora da sua base. Fica fora do pacote e dos agentes até você aprovar.',
  mudou_muito: 'A página mudou muito. Fica fora do pacote e dos agentes até você aceitar a versão nova.',
}

// costLine: quem respondeu e o custo. O Kiro sem medida diz isso; o Claude
// sem custo (a busca não achou bloco e o agente nem rodou) fica só o nome.
function costLine(a: KnowledgeAsk): string {
  if (a.cost) return `${agentName(a.agent)} · ${a.cost}`
  return a.agent === 'kiro' ? 'Kiro · créditos não medidos' : agentName(a.agent)
}

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`

// baseLine: "feita com 3 blocos verificados de 2 páginas, 1 para revisar",
// contada nos blocos citados.
function baseLine(cited: KnowledgeBlock[]): string {
  const ok = cited.filter(canPack)
  const review = cited.filter((b) => b.doc_status === 'para_revisar').length
  const pages = new Set(ok.map((b) => b.document_id)).size
  const s = `feita com ${plural(ok.length, 'bloco verificado', 'blocos verificados')} de ${plural(pages, 'página', 'páginas')}`
  return review > 0 ? `${s}, ${review} para revisar` : s
}

// packedText: o aviso do "Pôr os N citados no pacote".
function packedText(added: number, review: number, other: number): string {
  const parts = [`${plural(added, 'bloco', 'blocos')} no pacote.`]
  if (review > 0) parts.push(review === 1 ? '1 ficou de fora por estar Para revisar.' : `${review} ficaram de fora por estarem Para revisar.`)
  if (other > 0) parts.push(other === 1 ? '1 ficou de fora por não estar Verificado.' : `${other} ficaram de fora por não estarem Verificados.`)
  return parts.join(' ')
}

const blockDomId = (id: number) => `ka-b-${id}`

// whereText: "Espaço › Página › Seção".
const whereText = (b: KnowledgeBlock) => [b.space_key, b.doc_title, b.section_path].filter(Boolean).join(' › ')
const blockHref = (b: KnowledgeBlock) => (b.section_anchor ? `${b.url}#${b.section_anchor}` : b.url)

// stateOf: o estado no selo do bloco. Verificado, Para revisar e Sumiu da
// origem são da página, como na Curadoria; o arquivo é do bloco, e a página
// tirada é dita como página (a Revisar a lista em "Tiradas").
function stateOf(b: KnowledgeBlock): string {
  if (b.archived) return 'Bloco arquivado'
  switch (b.doc_status) {
    case 'verificado': return 'Verificado'
    case 'para_revisar': return 'Para revisar'
    case 'sumiu': return 'Sumiu da origem'
    case 'recusado': return 'Página tirada da curadoria'
    default: return b.doc_status
  }
}

// copyText copia e devolve se deu certo.
async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text)
    return true
  } catch {
    return false
  }
}

// useElapsed: os segundos desde o início, contados aqui enquanto a pergunta
// busca (a resposta chega pelo stream; isto só move o relógio da tela).
function useElapsed(startedAt: string, running: boolean): number {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (!running) return
    setNow(Date.now())
    const t = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(t)
  }, [running])
  return Math.max(0, Math.round((now - Date.parse(startedAt)) / 1000))
}

// usableAgents: os agentes que podem responder (instalados; o Kiro só
// quando ele pergunta nesta versão).
const usableAgents = (st: KnowledgeStatus) => st.installed.filter((a) => a === 'claude' || (a === 'kiro' && st.kiro_asks))

// AgentPicker: "Responde: Claude Code", com a troca pela Configuração
// (knowledge_agent). Só os que podem responder; com o escolhido fora do ar
// (agent ''), o select fica em "Escolha" até a troca.
function AgentPicker({ st }: { st: KnowledgeStatus }) {
  const qc = useQueryClient()
  const change = useMutation({
    mutationFn: (agent: string) => put('/api/settings', { knowledge_agent: agent }),
    onSettled: () => Promise.all([qc.invalidateQueries({ queryKey: ['knowledge'] }), qc.invalidateQueries({ queryKey: ['settings'] })]),
  })
  const options = usableAgents(st)
  if (st.agent !== '' && !options.includes(st.agent)) options.unshift(st.agent)
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
      <label style={{ ...bar, fontSize: 13, color: 'var(--text-2)' }}>Responde:
        <select style={{ ...input, minHeight: 36 }} value={st.agent} disabled={change.isPending} onChange={(e) => change.mutate(e.target.value)}>
          {st.agent === '' && <option value="" disabled>Escolha</option>}
          {options.map((a) => <option key={a} value={a}>{agentName(a)}</option>)}
        </select>
      </label>
      <ErrorLine error={change.error} />
    </div>
  )
}

// blockedText: por que o campo está desligado ('' quando funciona).
// Sem agente que possa responder, o motivo vem dos instalados; com um que
// possa, mas fora da configuração (agent ''), a troca resolve.
function blockedText(st: KnowledgeStatus): string {
  if (usableAgents(st).length === 0) {
    return st.installed.includes('kiro') && !st.kiro_asks
      ? 'A pergunta precisa do Claude Code nesta versão'
      : 'A pergunta precisa do Claude Code ou do Kiro instalado'
  }
  if (st.agent === '') return 'O agente escolhido não está disponível; escolha outro.'
  if (st.connection.state === 'sem_credencial' && st.pages === 0) {
    return 'A curadoria está vazia e o Confluence precisa de login. O comando está no pé do trilho.'
  }
  return ''
}

function FoundBlock({ block, cites, question }: { block: KnowledgeBlock; cites: number[]; question: string }) {
  const withProject = useWithProject()
  const inPack = usePack().ids.includes(block.id)
  const reason = block.doc_status === 'para_revisar' ? REVIEW_REASON[block.review_reason] : undefined
  return (
    <li id={blockDomId(block.id)} tabIndex={-1} style={{ display: 'flex', flexDirection: 'column', gap: 8, padding: 12, borderRadius: 8, border: '1px solid var(--border)' }}>
      <div style={bar}>
        <ConfBadge />
        <span style={{ fontWeight: 500 }}>{whereText(block)}</span>
        <span style={muted}>{`versão ${block.version}`}</span>
        {cites.length > 0 && <span style={muted}>{`citado ${cites.map((n) => `[${n}]`).join(' ')}`}</span>}
      </div>
      <p style={{ margin: 0, whiteSpace: 'pre-wrap' }}>
        {highlightWords(block.text, question).map((p, i) => (p.hit ? <mark key={i} style={hit}>{p.text}</mark> : <span key={i}>{p.text}</span>))}
      </p>
      {reason && <p style={{ ...muted, margin: 0, color: 'var(--warn)' }}>{reason}</p>}
      <div style={bar}>
        <span className="badge">{stateOf(block)}</span>
        {canPack(block) && (
          <button type="button" style={btn} disabled={inPack} onClick={() => addToPack([block.id])}>{inPack ? 'No pacote' : 'Pôr no pacote'}</button>
        )}
        {block.doc_status === 'para_revisar' && <Link to={withProject(`/conhecimento/revisar?doc=${block.document_id}`)} style={btn}>Revisar</Link>}
        <ConfluenceLink href={blockHref(block)} />
      </div>
    </li>
  )
}

// Answer mostra a pergunta escolhida: a espera com Cancelar, o erro, ou a
// resposta com os marcadores, a base, quem respondeu e as ações.
function Answer({ ask, detail }: { ask: KnowledgeAsk; detail: KnowledgeAskDetail | undefined }) {
  const qc = useQueryClient()
  const running = ask.status === 'buscando'
  const secs = useElapsed(ask.started_at, running)
  const [notice, setNotice] = useState('')
  // ?cancel=1 só cancela: a pergunta que terminou junto do clique fica, e a
  // resposta chega na releitura (409, sem erro na tela).
  const cancel = useMutation({
    mutationFn: () => del(`/api/knowledge/asks/${ask.id}?cancel=1`),
    onError: (e) => { if (e instanceof ApiError && e.status === 409) setNotice('A pergunta terminou antes do cancelamento.') },
    onSettled: () => qc.invalidateQueries({ queryKey: ['knowledge'] }),
  })
  const cancelError = cancel.error instanceof ApiError && cancel.error.status === 409 ? null : cancel.error
  // Só a citação com bloco vira marcador; a de bloco que não existe mais fica texto.
  const cites = (detail?.citations ?? []).filter((c): c is { n: number; block: KnowledgeBlock } => c.block !== null)
  const blockOf = new Map(cites.map((c) => [c.n, c.block]))
  const cited = [...new Map(cites.map((c) => [c.block.id, c.block])).values()]
  const waiting = ask.went_to_source ? 'Buscando no Confluence…' : 'Montando a resposta…'

  const goTo = (n: number) => {
    const b = blockOf.get(n)
    const el = b ? document.getElementById(blockDomId(b.id)) : null
    el?.scrollIntoView?.({ block: 'center' })
    el?.focus()
  }
  const packCited = () => {
    const ok = cited.filter(canPack)
    addToPack(ok.map((b) => b.id))
    const review = cited.filter((b) => !canPack(b) && b.doc_status === 'para_revisar').length
    setNotice(packedText(ok.length, review, cited.length - ok.length - review))
  }
  const copy = async () => setNotice((await copyText(ask.answer)) ? 'Resposta copiada.' : 'Não foi possível copiar a resposta.')

  let body: ReactNode
  if (running) {
    body = (
      <div style={bar}>
        <p style={{ margin: 0 }}>{`${waiting} ${secs} s`}</p>
        <button type="button" style={btn} disabled={cancel.isPending} onClick={() => cancel.mutate()}>Cancelar</button>
      </div>
    )
  } else if (ask.status === 'erro') {
    body = <ErrorLine error={new Error(ask.error || 'erro na pergunta')} />
  } else if (ask.status === 'cancelada') {
    body = <p style={{ ...muted, margin: 0 }}>Pergunta cancelada.</p>
  } else {
    const parts = splitCitations(ask.answer, cites.map((c) => c.n))
    body = (
      <>
        {ask.answer === '' ? (
          <p style={{ ...muted, margin: 0 }}>A resposta veio sem citação e não é mostrada.</p>
        ) : (
          <section aria-label="Resposta">
            <p style={{ margin: 0, whiteSpace: 'pre-wrap', lineHeight: 1.6 }}>
              {parts.map((p, i) => ('n' in p
                ? <button key={i} type="button" style={marker} aria-label={`Citação ${p.n}`} onClick={() => goTo(p.n)}>{`[${p.n}]`}</button>
                : <span key={i}>{p.text}</span>))}
            </p>
          </section>
        )}
        {cited.length > 0 && <span style={muted}>{baseLine(cited)}</span>}
        {ask.agent && <span style={muted}>{costLine(ask)}</span>}
        <div style={bar}>
          {ask.answer !== '' && <button type="button" style={btn} onClick={copy}>Copiar resposta</button>}
          {cited.length > 0 && <button type="button" style={btn} onClick={packCited}>{`Pôr os ${cited.length} citados no pacote`}</button>}
        </div>
      </>
    )
  }
  return (
    <section aria-labelledby="ka-answer" style={panel}>
      <h3 id="ka-answer" style={h3}>{ask.question}</h3>
      {/* Anuncia a mudança de estado sem o relógio (que mudaria a cada segundo). */}
      <p role="status" style={srOnly}>{running ? waiting : ask.status === 'pronta' ? 'Resposta pronta.' : ''}</p>
      {body}
      <ErrorLine error={cancelError} />
      <p role="status" style={notice ? { ...muted, margin: 0, color: 'var(--ok)' } : srOnly}>{notice}</p>
    </section>
  )
}

// Seed: o 202 do POST, com a pergunta e a hora, até a primeira leitura.
type Seed = KnowledgeAskStarted & { question: string; started_at: string }

const seedAsk = (s: Seed): KnowledgeAsk => ({
  id: s.id, project_id: null, question: s.question, only_verified: false, agent: '', went_to_source: false, status: 'buscando',
  answer: '', citations: [], block_ids: s.blocks.map((b) => b.id), error: '', cost: '', started_at: s.started_at, finished_at: null,
})

// Ask é a tela Pergunte do Second Brain: a pergunta à curadoria, a resposta
// com citações, os blocos encontrados e as perguntas recentes, com a coluna
// Pacote à direita. Abre na pergunta mais nova (inclusive a que ainda busca);
// a resposta chega pelo stream (knowledge), sem ler de tempos em tempos.
export function Ask() {
  const qc = useQueryClient()
  const { projectId } = useProjectFilter()
  const [params] = useSearchParams()
  const status = useKnowledgeStatus()
  const recent = useKnowledgeAsks(RECENT)
  const initialQ = params.get('q') ?? ''
  const [question, setQuestion] = useState(initialQ)
  useEffect(() => {
    if (initialQ) setQuestion(initialQ)
  }, [initialQ])
  const [onlyVerified, setOnlyVerified] = useState(false)
  const [picked, setPicked] = useState<number | null>(null)
  const [seed, setSeed] = useState<Seed | null>(null)

  // Ao abrir, adota a pergunta mais nova uma vez só: depois, a tela só troca
  // de pergunta por um clique ou por uma pergunta nova, nunca sozinha (a
  // pergunta apagada em outra aba não cede o lugar à anterior).
  useEffect(() => {
    if (picked === null && recent.data?.[0]) setPicked(recent.data[0].id)
  }, [picked, recent.data])
  const currentId = picked
  const detail = useKnowledgeAsk(currentId)
  const loaded = detail.data && detail.data.ask.id === currentId ? detail.data : undefined
  // Entre o 202 e a primeira leitura, a espera vem do próprio POST.
  const shown = loaded?.ask ?? (seed && seed.id === currentId ? seedAsk(seed) : undefined)
  const running = (shown ?? recent.data?.find((a) => a.id === currentId))?.status === 'buscando'

  const start = useMutation({
    mutationFn: (body: Record<string, unknown>) => post<KnowledgeAskStarted>('/api/knowledge/asks', body),
    onSuccess: (r, body) => {
      setSeed({ ...r, question: String(body.question), started_at: new Date().toISOString() })
      setPicked(r.id)
      qc.invalidateQueries({ queryKey: ['knowledge', 'asks'] })
    },
  })

  const st = status.data
  const off = knowledgeOff(status.error)
  const blocked = st ? blockedText(st) : ''
  const noCreds = st?.connection.state === 'sem_credencial'
  const disabled = !st || off || blocked !== ''
  const size = [...question.trim()].length
  const valid = size >= MIN && size <= MAX
  const canSend = !disabled && valid && !running && !start.isPending
  const canSource = canSend && !noCreds && !onlyVerified

  const send = (source: boolean) => {
    if (!(source ? canSource : canSend)) return
    const body: Record<string, unknown> = { question: question.trim(), project_id: projectId, only_verified: onlyVerified }
    if (source) body.source = true
    start.mutate(body)
  }

  const blocks = loaded?.blocks.length ? loaded.blocks : seed?.id === currentId ? seed.blocks : []
  const citesOf = new Map<number, number[]>()
  for (const c of loaded?.citations ?? []) {
    if (c.block) citesOf.set(c.block.id, [...(citesOf.get(c.block.id) ?? []), c.n])
  }

  return (
    <div style={{ display: 'flex', flexWrap: 'wrap', gap: 16, alignItems: 'flex-start' }}>
      <div style={{ flex: '999 1 420px', minWidth: 0, display: 'flex', flexDirection: 'column', gap: 16 }}>
        <section aria-labelledby="ka-title" style={panel}>
          <div style={{ ...bar, justifyContent: 'space-between' }}>
            <div>
              <h2 id="ka-title" style={h2}>Pergunte</h2>
              <p style={{ ...muted, margin: '4px 0 0' }}>A resposta sai só dos blocos da curadoria, com a página de cada um.</p>
            </div>
            {st && usableAgents(st).length > 0 && <AgentPicker st={st} />}
          </div>
          {/* O motivo exato (503, confluence.json aberto…) já está no pé do trilho. */}
          {status.error && (
            <p style={{ ...muted, margin: 0 }}>{off ? 'Sem o Second Brain neste daemon, não há como perguntar.' : 'Não consegui ler o estado do Second Brain; o motivo está no pé do trilho.'}</p>
          )}
          {blocked && <p style={{ margin: 0, color: 'var(--warn)' }}>{blocked}</p>}
          <label style={{ display: 'flex', flexDirection: 'column', gap: 6, fontSize: 13, color: 'var(--text-2)' }}>Pergunta
            <textarea
              style={{ ...input, minHeight: 80, padding: 10, resize: 'vertical' }}
              value={question}
              maxLength={MAX}
              disabled={disabled}
              placeholder="Por exemplo: como fazer o deploy da loja?"
              onChange={(e) => setQuestion(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) { e.preventDefault(); send(false) }
              }}
            />
          </label>
          <span style={muted}>{`De ${MIN} a ${MAX} caracteres; Ctrl+Enter também pergunta.`}</span>
          <label style={{ ...bar, minHeight: 32 }}>
            <input type="checkbox" checked={onlyVerified} disabled={disabled} onChange={(e) => setOnlyVerified(e.target.checked)} />
            Só blocos verificados entram na resposta
          </label>
          <div style={bar}>
            <button type="button" style={btnPrimary} disabled={!canSend} onClick={() => send(false)}>Perguntar</button>
            <button type="button" style={btn} disabled={!canSource} onClick={() => send(true)}>Buscar também no Confluence</button>
          </div>
          {st && noCreds && !blocked && <span style={muted}>Sem login no Confluence, a pergunta usa só a curadoria.</span>}
          <ErrorLine error={start.error} />
          {(recent.data?.length ?? 0) > 0 && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
              <h3 style={h3}>Perguntas recentes</h3>
              <ul aria-label="Perguntas recentes" style={{ ...list, gap: 4 }}>
                {recent.data!.map((a) => (
                  <li key={a.id} style={bar}>
                    <button
                      type="button" aria-current={a.id === currentId ? 'true' : undefined}
                      style={{ ...btn, minHeight: 32, fontWeight: a.id === currentId ? 600 : 400, textAlign: 'left' }}
                      onClick={() => setPicked(a.id)}
                    >{a.question}</button>
                    <span style={muted}>{hhmm(a.started_at)}{a.status === 'buscando' ? ' · em andamento' : a.status === 'erro' ? ' · erro' : a.status === 'cancelada' ? ' · cancelada' : ''}</span>
                  </li>
                ))}
              </ul>
            </div>
          )}
          <ErrorLine error={recent.error} />
        </section>

        {/* key: outra pergunta começa sem o aviso nem o erro do Cancelar da anterior. */}
        {shown && <Answer key={shown.id} ask={shown} detail={loaded} />}
        {!shown && currentId !== null && !detail.error && <p className="placeholder">Abrindo a pergunta…</p>}
        <ErrorLine error={detail.error} />

        {blocks.length > 0 && (
          <section aria-labelledby="ka-found" style={panel}>
            <h3 id="ka-found" style={h3}>Blocos encontrados</h3>
            <ul aria-label="Blocos encontrados" style={list}>
              {blocks.map((b) => <FoundBlock key={b.id} block={b} cites={citesOf.get(b.id) ?? []} question={shown?.question ?? question} />)}
            </ul>
          </section>
        )}
      </div>
      <div style={{ flex: '1 1 280px', minWidth: 0 }}><Pack /></div>
    </div>
  )
}
