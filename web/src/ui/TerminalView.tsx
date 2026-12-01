import { forwardRef, useEffect, useImperativeHandle, useRef, useState } from 'react'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import { WebglAddon } from '@xterm/addon-webgl'
import '@xterm/xterm/css/xterm.css'
import { del } from '../api/client'
import { wsUrl } from '../api/terminals'

// TermLike é o mínimo do xterm que a view usa; testes injetam um falso
// (o xterm real precisa de canvas, que o jsdom não tem).
export interface TermLike {
  cols: number
  rows: number
  open(el: HTMLElement): void
  // cb roda depois que o xterm processou os dados (inclusive as respostas a
  // consultas que eles contêm, emitidas por onData).
  write(data: Uint8Array | string, cb?: () => void): void
  resize(cols: number, rows: number): void
  reset(): void
  fit(): void
  // fontSize muda o tamanho da fonte (o xterm recalcula a célula e redesenha).
  fontSize: number
  cursorBlink: boolean
  // renderer: 'webgl' com o addon ativo; 'dom' sem ele ou depois de perder o contexto.
  readonly renderer: 'dom' | 'webgl'
  focus(): void
  onData(cb: (d: string) => void): void
  onResize(cb: () => void): void
  dispose(): void
}

export interface WsLike {
  binaryType: string
  readyState: number
  send(data: string | ArrayBufferLike | Uint8Array): void
  close(): void
  onopen: ((e: unknown) => void) | null
  onmessage: ((e: { data: unknown }) => void) | null
  onclose: ((e: unknown) => void) | null
  onerror: ((e: unknown) => void) | null
}

export interface TermOptions { scrollback?: number; cursorBlink?: boolean; webgl?: boolean }
export type TermFactory = (o?: TermOptions) => TermLike
export type WsFactory = (url: string) => WsLike

export const BASE_FONT = 13
// MIN_FONT: abaixo disso o texto fica ilegível; um PTY ainda maior fica cortado.
export const MIN_FONT = 7

export const THEME = { background: '#0B0D11', foreground: '#E8EAEE', cursor: '#E8EAEE' }

export const xtermFactory: TermFactory = (o = {}) => {
  const t = new Terminal({
    fontFamily: "'Geist Mono', ui-monospace, monospace",
    fontSize: BASE_FONT,
    cursorBlink: o.cursorBlink ?? true,
    theme: THEME,
    scrollback: o.scrollback ?? 5000,
  })
  const fit = new FitAddon()
  t.loadAddon(fit)
  let renderer: 'dom' | 'webgl' = 'dom'
  // O WebGL só ativa com o xterm já aberto (antes disso a ativação fica para o
  // open, fora do try). Sem WebGL2, ou se o contexto se perde, o addon é
  // descartado e o xterm volta ao renderizador DOM.
  const loadWebgl = () => {
    let addon: WebglAddon | undefined
    try {
      addon = new WebglAddon()
      const a = addon
      a.onContextLoss(() => { renderer = 'dom'; a.dispose() })
      t.loadAddon(a)
      renderer = 'webgl'
    } catch {
      renderer = 'dom'
      try { addon?.dispose() } catch { /* já descartado */ }
    }
  }
  return {
    get cols() { return t.cols },
    get rows() { return t.rows },
    open: (el) => { t.open(el); if (o.webgl) loadWebgl() },
    write: (d, cb) => t.write(d, cb),
    resize: (c, r) => t.resize(c, r),
    reset: () => t.reset(),
    fit: () => { try { fit.fit() } catch { /* contêiner sem tamanho ainda */ } },
    get fontSize() { return t.options.fontSize ?? BASE_FONT },
    set fontSize(n: number) { if (t.options.fontSize !== n) t.options.fontSize = n },
    get cursorBlink() { return t.options.cursorBlink ?? true },
    set cursorBlink(b: boolean) { if (t.options.cursorBlink !== b) t.options.cursorBlink = b },
    get renderer() { return renderer },
    focus: () => t.focus(),
    onData: (cb) => { t.onData(cb) },
    onResize: (cb) => { t.onResize(cb) },
    dispose: () => t.dispose(),
  }
}

const wsFactory: WsFactory = (url) => new WebSocket(url) as unknown as WsLike

// fontToFit é o tamanho de fonte com que um terminal desenhado em
// naturalW×naturalH com a fonte current cabe em availW×availH: seguindo o
// PTY, o xterm tem as linhas e colunas do terminal de origem e pode ser maior
// que o contêiner (que corta o excesso, inclusive as linhas mais novas e o fim
// da barra de rolagem). Fica entre MIN_FONT e max (a base, por padrão); sem medidas, mantém.
export function fontToFit(current: number, availW: number, availH: number, naturalW: number, naturalH: number, max = BASE_FONT): number {
  if (availW <= 0 || availH <= 0 || naturalW <= 0 || naturalH <= 0) return current
  const ratio = Math.min(availW / naturalW, availH / naturalH)
  return Math.max(MIN_FONT, Math.min(max, Math.floor(current * ratio)))
}

const HOST_PADDING = 8

const OPEN = 1
// Na grade: histórico menor (até 9 terminais na tela ao mesmo tempo).
export const GRID_SCROLLBACK = 1000
const MAX_RETRIES = 3
const RESIZE_DEBOUNCE_MS = 100
export const BACKOFF_MS = (attempt: number) => 500 * 2 ** attempt

const btn: React.CSSProperties = { display: 'inline-flex', alignItems: 'center', minHeight: 36, padding: '0 12px', borderRadius: 8, border: '1px solid #3A3F4B', background: 'transparent', color: 'var(--text)', font: 'inherit', cursor: 'pointer' }
const btnDanger: React.CSSProperties = { ...btn, borderColor: '#6b2c2c', color: 'var(--err)' }

export type Status = 'conectando' | 'conectado' | 'reconectando' | 'desconectado'

// TerminalHandle é o que o tile da grade comanda pelo ref (menu ⋯ e fim do
// gesto de redimensionar).
export interface TerminalHandle {
  setReadonly(ro: boolean): void
  kill(): void
  fit(): void
  reconnect(): void
  // Durante o gesto de redimensionar o tile só o CSS muda: holdFit faz o
  // ResizeObserver ignorar as mudanças de tamanho e releaseFit ajusta uma
  // vez, ao soltar (interagindo, isso vira um único resize ao PTY).
  holdFit(): void
  releaseFit(): void
}

export interface TerminalViewProps {
  id: string
  readonly?: boolean
  autoFocus?: boolean
  termFactory?: TermFactory
  wsFactory?: WsFactory
  onEnded?: () => void
  // grid: modo grade — scrollback menor, WebGL, uma escrita por quadro,
  // batch=1 enquanto só assiste e sem a barra de botões própria (o tile a faz).
  grid?: boolean
  // active: na grade, o cursor só pisca no terminal ativo.
  active?: boolean
  // onMode avisa a troca entre assistir (true) e interagir (false).
  onMode?: (ro: boolean) => void
  // onStatus avisa o estado da conexão (na grade é o tile que o mostra).
  onStatus?: (s: Status) => void
  // fitOnOpen: a view já nasce engajada (com readonly falso): ao conectar faz
  // fit e manda o resize, sem esperar tecla (o painel grande é feito para digitar).
  fitOnOpen?: boolean
  // maxFont: teto da fonte enquanto segue o PTY (padrão BASE_FONT).
  maxFont?: number
  // restoreOnClose (com fitOnOpen): ao desmontar devolve ao PTY o tamanho do
  // primeiro info desta view, para o terminal de origem não ficar com as
  // medidas do painel. Nenhum resize sai antes desse info.
  restoreOnClose?: boolean
}

// Quem só assiste nunca muda o PTY: o xterm segue o tamanho dele (mensagem
// info) e nenhum resize é enviado até o usuário interagir (clicar em
// "Interagir" ou digitar no modo interativo). Assim abrir a aba não encolhe o
// terminal de quem está no `nobre run`. A entrada só vale depois que o
// snapshot foi escrito: as respostas do xterm a consultas antigas (DA, CPR,
// OSC) no histórico não viram teclas para o agente.

export const TerminalView = forwardRef<TerminalHandle, TerminalViewProps>(function TerminalView({
  id, readonly = false, autoFocus = false, termFactory = xtermFactory, wsFactory: makeWs = wsFactory, onEnded,
  grid = false, active = false, onMode, onStatus, fitOnOpen = false, maxFont = BASE_FONT, restoreOnClose = false,
}, ref) {
  const host = useRef<HTMLDivElement>(null)
  const screenRef = useRef<HTMLDivElement>(null)
  const [ro, setRo] = useState(readonly)
  const [status, setStatus] = useState<Status>('conectando')
  const [exitCode, setExitCode] = useState<number | null>(null)
  const [confirming, setConfirming] = useState(false)
  const [killError, setKillError] = useState('')
  const [killing, setKilling] = useState(false)
  const endedCb = useRef(onEnded)
  endedCb.current = onEnded
  const modeCb = useRef(onMode)
  modeCb.current = onMode
  const statusCb = useRef(onStatus)
  statusCb.current = onStatus
  const activeRef = useRef(active)
  activeRef.current = active
  const restoreRef = useRef(restoreOnClose)
  restoreRef.current = restoreOnClose
  const maxFontRef = useRef(maxFont)
  maxFontRef.current = maxFont
  // engaged: o usuário interagiu; só então o PTY segue o tamanho desta view.
  const engaged = useRef(false)
  const termRef = useRef<TermLike | null>(null)
  // Ações que dependem da conexão viva, preenchidas pelo efeito principal.
  const live = useRef<{ fit(): void; reconnect(): void } | null>(null)
  // held: gesto de redimensionar em curso; o ResizeObserver não ajusta. Fica
  // fora do efeito para valer entre reconexões e morrer com a view.
  const held = useRef(false)

  useEffect(() => { setRo(readonly) }, [readonly, id])
  useEffect(() => { setExitCode(null); setConfirming(false); setKillError(''); engaged.current = false }, [id])

  // onMode só na troca, não no modo inicial.
  const lastRo = useRef(ro)
  useEffect(() => {
    if (lastRo.current === ro) return
    lastRo.current = ro
    modeCb.current?.(ro)
  }, [ro])
  useEffect(() => { statusCb.current?.(status) }, [status])

  useEffect(() => {
    const el = host.current
    const scr = screenRef.current
    if (!el || !scr) return
    const term = grid ? termFactory({ scrollback: GRID_SCROLLBACK, webgl: true, cursorBlink: activeRef.current }) : termFactory()
    termRef.current = term
    // O efeito de [id] que zera engaged já rodou; aqui a view nasce engajada.
    if (fitOnOpen && !ro) engaged.current = true
    term.open(scr)
    let ws: WsLike | null = null
    let disposed = false
    let exited = false
    let attempt = 0
    let retryTimer: ReturnType<typeof setTimeout> | undefined
    let resizeTimer: ReturnType<typeof setTimeout> | undefined
    let ready = false // snapshot desta conexão já escrito
    let gotSnapshot = false
    // Tamanho do PTY no primeiro info desta view (antes de qualquer resize
    // dela): é o que restoreOnClose devolve. Reconexões não o trocam (o info
    // delas já traz as medidas desta view).
    let origin: { cols: number; rows: number } | null = null
    const waitOrigin = () => fitOnOpen && restoreRef.current && origin === null

    const followPty = () => ro || !engaged.current
    let RO: ResizeObserver | null = null
    // Com teto acima da base, a tela do xterm (.xterm-screen) também é
    // observada: ela só muda de tamanho depois de redesenhar, e uma fonte que
    // cresceu com a medida velha é corrigida quando a nova chega. Na grade
    // (teto 13) fica como antes.
    const above = () => maxFontRef.current > BASE_FONT
    let watched: Element | null = null
    const watchScreen = () => {
      if (!above()) return
      const xs = scr.querySelector('.xterm-screen')
      if (xs && xs !== watched && RO) { if (watched) RO.unobserve(watched); RO.observe(xs); watched = xs }
    }
    // Trava contra o vaivém com medidas atrasadas: depois de crescer e
    // encolher, não cresce de novo até o contêiner mudar ou chegar outro info.
    let lastAvail = ''
    let lastDir = 0
    let noGrow = false
    const unlockFont = () => { lastDir = 0; noGrow = false }
    // Seguindo o PTY o xterm não é ajustado ao contêiner: diminui a fonte para
    // as linhas e colunas do PTY caberem inteiras (sem transform, o mouse e a
    // seleção continuam alinhados). Fora disso a fonte volta à base.
    const applyFont = () => {
      if (!followPty()) { term.fontSize = BASE_FONT; return }
      watchScreen()
      const natural = scr.querySelector<HTMLElement>('.xterm-screen') ?? scr
      const availW = el.clientWidth - 2 * HOST_PADDING
      const availH = el.clientHeight - 2 * HOST_PADDING
      const avail = `${availW}x${availH}`
      if (avail !== lastAvail) { lastAvail = avail; unlockFont() }
      let next = fontToFit(term.fontSize, availW, availH, natural.offsetWidth, natural.offsetHeight, maxFontRef.current)
      if (noGrow && next > term.fontSize) next = term.fontSize
      if (next === term.fontSize) return
      const dir = next > term.fontSize ? 1 : -1
      if (dir < 0 && lastDir > 0 && above()) noGrow = true
      lastDir = dir
      term.fontSize = next
    }
    let raf = 0
    const refont = () => {
      applyFont()
      // a célula muda depois do redesenho: confere de novo no próximo quadro
      if (typeof requestAnimationFrame === 'function') {
        cancelAnimationFrame(raf)
        raf = requestAnimationFrame(() => { if (!disposed) applyFont() })
      }
    }
    const sendResize = () => {
      if (followPty() || waitOrigin() || !ws || ws.readyState !== OPEN) return
      ws.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }))
    }
    // Captura: roda antes do xterm transformar a tecla em onData, então o
    // resize chega ao PTY antes da primeira tecla.
    const engage = () => {
      if (ro || engaged.current) return
      engaged.current = true
      applyFont()
      term.fit()
      sendResize()
    }
    el.addEventListener('keydown', engage, true)
    el.addEventListener('paste', engage, true)
    term.onData((d) => {
      if (ro || !ready || !ws || ws.readyState !== OPEN) return
      ws.send(new TextEncoder().encode(d))
    })
    term.onResize(() => {
      clearTimeout(resizeTimer)
      resizeTimer = setTimeout(sendResize, RESIZE_DEBOUNCE_MS)
    })
    // Na grade a saída que chega entre dois quadros vira um único write: com
    // vários terminais na tela, um write por mensagem trava o desenho.
    let pending: Uint8Array[] = []
    let outFrame = 0
    const flushOut = () => {
      outFrame = 0
      const chunks = pending
      pending = []
      if (chunks.length === 0) return
      if (chunks.length === 1) { term.write(chunks[0]); return }
      const all = new Uint8Array(chunks.reduce((n, c) => n + c.byteLength, 0))
      let off = 0
      for (const c of chunks) { all.set(c, off); off += c.byteLength }
      term.write(all)
    }
    const cancelOutFrame = () => {
      if (outFrame && typeof cancelAnimationFrame === 'function') cancelAnimationFrame(outFrame)
      outFrame = 0
    }
    const dropOut = () => { pending = []; cancelOutFrame() }
    // flushNow escreve na hora o que esperava o quadro (fim da sessão, aba
    // que muda de visibilidade): nenhuma saída recebida se perde.
    const flushNow = () => { cancelOutFrame(); flushOut() }
    const queueOut = (bytes: Uint8Array) => {
      // Com a aba escondida não há quadros: escreve direto (o xterm guarda e
      // interpreta sem desenhar), sem acumular aqui.
      if (!grid || typeof requestAnimationFrame !== 'function' || document.hidden) {
        if (pending.length) flushNow()
        term.write(bytes)
        return
      }
      pending.push(bytes)
      if (!outFrame) outFrame = requestAnimationFrame(flushOut)
    }
    // O snapshot nunca espera o quadro: a entrada só vale depois dele escrito.
    const writeOut = (bytes: Uint8Array, sock: WsLike) => {
      if (gotSnapshot) { queueOut(bytes); return }
      gotSnapshot = true // a primeira mensagem binária é o snapshot (pode ser vazio)
      if (bytes.byteLength === 0) { ready = true; return }
      term.write(bytes, () => { if (ws === sock) ready = true })
    }

    const connect = () => {
      const sock = makeWs(wsUrl(id, ro, undefined, grid && ro))
      ws = sock
      sock.binaryType = 'arraybuffer'
      sock.onopen = () => {
        attempt = 0
        ready = false
        gotSnapshot = false
        dropOut() // a saída pendente era da conexão anterior
        setStatus('conectado')
        term.reset() // o servidor reenvia o snapshot a cada conexão
        applyFont() // ao alternar o modo a fonte volta à base (ou encolhe)
        if (!followPty()) {
          term.fit()
          sendResize()
        }
        if (!ro && autoFocus) term.focus()
      }
      sock.onmessage = (e) => {
        const d = e.data
        if (typeof d === 'string') {
          try {
            const m = JSON.parse(d) as { type?: string; code?: number; cols?: number; rows?: number }
            if (m.type === 'info' && m.cols && m.rows) {
              const waited = waitOrigin()
              if (origin === null) origin = { cols: m.cols, rows: m.rows }
              if (followPty()) {
                term.resize(m.cols, m.rows)
                unlockFont() // PTY de outro tamanho: a fonte pode crescer de novo
                refont()
              } else if (waited) {
                // o resize esperava este info (ver waitOrigin)
                term.fit()
                sendResize()
              }
            }
            if (m.type === 'exit') {
              flushNow() // a saída anterior ao exit vai para o xterm antes do aviso
              exited = true
              setExitCode(typeof m.code === 'number' ? m.code : 0)
              endedCb.current?.()
            }
          } catch { /* texto desconhecido */ }
          return
        }
        if (Object.prototype.toString.call(d) === '[object ArrayBuffer]') writeOut(new Uint8Array(d as ArrayBuffer), sock)
        else if (ArrayBuffer.isView(d)) writeOut(new Uint8Array(d.buffer, d.byteOffset, d.byteLength), sock)
      }
      sock.onclose = () => {
        if (disposed || ws !== sock) return
        flushNow()
        if (exited) { setStatus('desconectado'); return }
        if (attempt >= MAX_RETRIES) { setStatus('desconectado'); return }
        setStatus('reconectando')
        retryTimer = setTimeout(connect, BACKOFF_MS(attempt))
        attempt++
      }
    }
    setStatus('conectando')
    connect()

    // reconnect abre uma conexão nova (o tile oferece "Tentar de novo").
    const reconnect = () => {
      clearTimeout(retryTimer)
      if (ws) { ws.onclose = null; ws.onmessage = null; ws.onopen = null; ws.close() }
      dropOut()
      attempt = 0
      setStatus('conectando')
      connect()
    }

    const onWinResize = () => { if (followPty()) applyFont(); else term.fit() }
    live.current = { fit: onWinResize, reconnect }
    window.addEventListener('resize', onWinResize)
    if (grid) document.addEventListener('visibilitychange', flushNow)
    RO = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver((entries?: ResizeObserverEntry[]) => {
      if (held.current) return
      // Só a tela do xterm mudou: confere a fonte, sem fit (o contêiner é o mesmo).
      if (watched && entries?.length && entries.every((e) => e.target === watched)) {
        if (followPty()) applyFont()
        return
      }
      onWinResize()
    })
    RO?.observe(el)
    RO?.observe(scr)
    watchScreen()

    return () => {
      disposed = true
      clearTimeout(retryTimer)
      clearTimeout(resizeTimer)
      window.removeEventListener('resize', onWinResize)
      document.removeEventListener('visibilitychange', flushNow)
      el.removeEventListener('keydown', engage, true)
      el.removeEventListener('paste', engage, true)
      RO?.disconnect()
      if (typeof cancelAnimationFrame === 'function') cancelAnimationFrame(raf)
      dropOut()
      // Devolve o tamanho de origem antes de fechar (depois o PTY ficaria com
      // as medidas deste painel); só vale se ainda há quem o redimensione.
      if (fitOnOpen && restoreRef.current && !ro && !exited && origin && ws && ws.readyState === OPEN) {
        ws.send(JSON.stringify({ type: 'resize', cols: origin.cols, rows: origin.rows }))
      }
      if (ws) { ws.onclose = null; ws.onmessage = null; ws.onopen = null; ws.close() }
      live.current = null
      termRef.current = null
      term.dispose()
    }
  }, [id, ro, autoFocus, termFactory, makeWs, grid, fitOnOpen])

  // Depois do efeito principal: no primeiro render o terminal já existe.
  useEffect(() => { if (grid && termRef.current) termRef.current.cursorBlink = active }, [grid, active])

  const kill = async () => {
    setKilling(true); setKillError('')
    try {
      await del(`/api/terminals/${encodeURIComponent(id)}`)
      setConfirming(false)
    } catch (e) {
      setKillError(e instanceof Error ? e.message : 'não consegui encerrar o agente')
    } finally {
      setKilling(false)
    }
  }

  // setReadonly(false) vale como "Interagir": o PTY passa a seguir esta view.
  const toggleMode = (next: boolean) => { engaged.current = !next; setRo(next) }
  useImperativeHandle(ref, () => ({
    setReadonly: (next) => { if (next !== ro) toggleMode(next) },
    kill: () => { void kill() },
    fit: () => live.current?.fit(),
    reconnect: () => live.current?.reconnect(),
    holdFit: () => { held.current = true },
    releaseFit: () => {
      if (!held.current) return
      held.current = false
      live.current?.fit()
    },
  }))

  const ended = exitCode !== null
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 8, height: '100%', minHeight: 0 }}>
      {!grid && <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }}>
        <span role="status" style={{ fontSize: 13, color: ended ? 'var(--warn)' : 'var(--text-2)', flex: '1 1 auto' }}>
          {ended ? `encerrado (código ${exitCode})` : status}
        </span>
        {!ended && (
          <button type="button" style={btn} aria-pressed={ro} onClick={() => toggleMode(!ro)}>
            {ro ? 'Interagir' : 'Somente assistir'}
          </button>
        )}
        {!ended && !confirming && (
          <button type="button" style={btnDanger} onClick={() => setConfirming(true)}>Encerrar agente</button>
        )}
        {!ended && confirming && (
          <span role="group" aria-label="Confirmar encerramento" style={{ display: 'inline-flex', gap: 8, alignItems: 'center' }}>
            <span style={{ fontSize: 13 }}>Encerrar o agente e o terminal?</span>
            <button type="button" style={btnDanger} disabled={killing} onClick={kill}>Sim, encerrar</button>
            <button type="button" style={btn} disabled={killing} onClick={() => setConfirming(false)}>Cancelar</button>
          </span>
        )}
      </div>}
      {killError && <p role="alert" style={{ margin: 0, fontSize: 13, color: 'var(--err)' }}>{killError}</p>}
      <div
        ref={host}
        role="group"
        aria-label="Terminal do agente"
        style={{ flex: '1 1 auto', minHeight: grid ? 0 : 240, padding: HOST_PADDING, borderRadius: 8, background: THEME.background, border: '1px solid var(--border)', overflow: 'hidden' }}
      >
        {/* Ocupa o contêiner: o FitAddon mede o pai do xterm (este div). */}
        <div ref={screenRef} data-testid="terminal-screen" style={{ width: '100%', height: '100%' }} />
      </div>
    </div>
  )
})
