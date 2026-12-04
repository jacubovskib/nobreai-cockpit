import type { CSSProperties } from 'react'
import { useQuery } from '@tanstack/react-query'
import { teamApi } from './api'
import { useProjects } from './queries'
import type { Action, Card, CardType, Me, Priority } from './types'

export const CUSTO_RESTRITO = 'custo visível só ao dono e ao admin'
export const pode = (me: Me | undefined, a: Action) => !!me?.can?.includes(a)

// Estilos compartilhados das telas do time (mesmos tokens do Cockpit local).
export const panel: CSSProperties = {
  background: 'var(--surface)', border: '1px solid var(--border)', borderRadius: 10, padding: 16,
  display: 'flex', flexDirection: 'column', gap: 10,
}
export const input: CSSProperties = {
  background: 'var(--bg)', color: 'var(--text)', border: '1px solid var(--border)', borderRadius: 8,
  padding: '8px 10px', font: 'inherit', width: '100%',
}
export const btn: CSSProperties = {
  background: 'var(--nav-active)', color: '#fff', border: '1px solid var(--border)', borderRadius: 8,
  padding: '0 14px', minHeight: 36, font: 'inherit', cursor: 'pointer',
}
export const btnPrimary: CSSProperties = { ...btn, background: '#2a4a82', borderColor: '#3b63a8' }
export const label: CSSProperties = { fontSize: 12, color: 'var(--text-2)', fontWeight: 500 }

export function ErrorLine({ text }: { text: string }) {
  return text ? <p role="alert" style={{ margin: 0, color: 'var(--err)', fontSize: 13 }}>{text}</p> : null
}

// Aviso até a sincronização (plano 2): os cards ainda não chegam ao Cockpit do dev.
export function SyncNotice() {
  return (
    <p role="note" style={{ margin: 0, fontSize: 12, color: 'var(--text-2)' }}>
      O Cockpit do dev ainda não recebe os cards: a sincronização chega na próxima etapa.
    </p>
  )
}

export const when = (iso: string) => new Date(iso).toLocaleString('pt-BR', { dateStyle: 'short', timeStyle: 'short' })

// Texto das ações que só chegam com a descida (plano 2b); o servidor responde 409 com o mesmo texto.
export const SOON_2B = 'disponível quando a descida chegar (plano 2b)'

// Dinheiro no formato pt-BR: "US$ 1,23".
export const usd = (v: number) => `US$ ${v.toFixed(2).replace('.', ',')}`
// Valor de cartão e resumo: sem casas decimais acima de US$ 100 ("US$ 142").
export const usdCurto = (v: number) => (v > 100 ? `US$ ${Math.round(v).toLocaleString('pt-BR')}` : usd(v))

// Nome e cor do agente de uma sessão ("claude", "codex"…); vazio = nenhum.
export function agente(a: string): { nome: string; cor: string } | null {
  const s = a.toLowerCase()
  if (!s) return null
  if (s.includes('claude')) return { nome: 'Claude Code', cor: 'var(--claude)' }
  if (s.includes('codex')) return { nome: 'Codex', cor: 'var(--codex)' }
  if (s.includes('kiro')) return { nome: 'Kiro', cor: 'var(--kiro)' }
  if (s.includes('agy') || s.includes('antigravity')) return { nome: 'Antigravity', cor: 'var(--agy)' }
  return { nome: a, cor: 'var(--text-2)' }
}

// Agente da sessão mais recente do card (como lastAgent no servidor).
export function ultimoAgente(c: Card | undefined): string {
  let out = ''
  let last = ''
  for (const x of c?.dev?.sessions ?? []) {
    if (out === '' || x.started_at > last) { out = x.agent; last = x.started_at }
  }
  return out
}

// Duração curta: "45s", "10min", "1h02min".
export function duration(sec: number) {
  if (sec < 60) return `${Math.max(0, Math.round(sec))}s`
  const min = Math.floor(sec / 60)
  if (min < 60) return `${min}min`
  return `${Math.floor(min / 60)}h${String(min % 60).padStart(2, '0')}min`
}

// Destino depois do login: só caminhos do próprio site. Quem decide é o
// parser de URL do navegador (ele ignora tab e quebra de linha, trata \ como
// / e resolve . e ..), não uma conferência de prefixo.
export function voltaPara(params: URLSearchParams) {
  const v = params.get('volta') ?? ''
  if (v === '') return '/'
  try {
    const u = new URL(v, location.origin)
    if (u.origin !== location.origin) return '/'
    // "/.//evil.com" resolve para o pathname "//evil.com": o resultado também
    // tem de ser um caminho do próprio site quando lido de novo.
    const out = u.pathname + u.search + u.hash
    return !out.startsWith('//') && new URL(out, location.origin).origin === location.origin ? out : '/'
  } catch {
    return '/'
  }
}

// Classificação do card (NAC-88). Rótulos copiados do Cockpit local: a web do time não importa de fora de src/team.
export const TYPE_LABEL: Record<CardType, string> = { epico: 'Épico', historia: 'História', tarefa: 'Tarefa', bug: 'Bug' }
export const TYPE_ICON: Record<CardType, string> = { epico: '◆', historia: '■', tarefa: '●', bug: '▲' }
export const PRIORITY_LABEL: Record<Priority, string> = {
  mais_alta: 'Mais alta', alta: 'Alta', media: 'Média', baixa: 'Baixa', mais_baixa: 'Mais baixa',
}
export const VEM_DO_DEV = 'vem do dev; muda no Cockpit dele'

// Card do dispositivo: tem (ou teve) sincronização com o Cockpit de um dev.
export const doDispositivo = (c: Pick<Card, 'synced' | 'sync_stopped_at'>) => !!c.synced || c.sync_stopped_at != null

// Labels separadas por vírgula ou espaço.
export const splitLabels = (s: string) => s.split(/[,\s]+/).filter(Boolean)

// Rascunho dos campos de classificação, como texto dos controles.
export interface ClassDraft { type: CardType; priority: Priority; points: string; labels: string; epic: string }
export const draftOf = (c?: Card): ClassDraft => ({
  type: c?.type ?? 'tarefa', priority: c?.priority ?? 'media', points: c?.points == null ? '' : String(c.points),
  labels: (c?.labels ?? []).join(', '), epic: c?.parent_id == null ? '' : String(c.parent_id),
})

// Pontos do rascunho: null = sem pontos; NaN = texto inválido.
export const parsePoints = (s: string) => (s.trim() === '' ? null : Number(s.trim().replace(',', '.')))

// Opção do seletor de épico.
export interface EpicOption { id: number; label: string; title: string }

// Épicos da web onde um card da web pode entrar: de qualquer projeto do time,
// sem cancelados, sem concluídos e sem o próprio card. O de outro projeto leva
// o nome do projeto no rótulo.
export function useEpics(projectId: number | null | undefined, selfKey = ''): EpicOption[] {
  const q = useQuery({ queryKey: ['cards', 'epics'], queryFn: () => teamApi<Card[]>('/api/cards') })
  const projects = useProjects()
  const name = (id: number | null) => projects.data?.find((p) => p.id === id)?.name
  return (q.data ?? [])
    .filter((c) => c.type === 'epico' && c.key !== selfKey && !doDispositivo(c) && !c.canceled_at && c.column !== 'concluido')
    .map((c) => {
      const other = c.project_id !== projectId ? name(c.project_id) : undefined
      return { id: c.id, title: c.title.value, label: `${c.key} · ${c.title.value}${other ? ` (${other})` : ''}` }
    })
}

// Campos que ClassFields mostra; o que a pessoa não pode editar fica de fora (nada desabilitado).
export type ClassField = 'type' | 'priority' | 'points' | 'labels' | 'epic'
export const POINT_SUGGESTIONS = [1, 2, 3, 5, 8, 13]

// Controles de classificação de um card da web.
// typesOff: tipos que aparecem desabilitados (sem o can para criar).
export function ClassFields({ draft, onChange, epics, show = {}, typesOff = [] }: {
  draft: ClassDraft; onChange: (d: ClassDraft) => void; epics: EpicOption[]; show?: Partial<Record<ClassField, boolean>>; typesOff?: CardType[]
}) {
  const set = (o: Partial<ClassDraft>) => onChange({ ...draft, ...o })
  const col: CSSProperties = { display: 'flex', flexDirection: 'column', gap: 6 }
  const on = (f: ClassField) => show[f] !== false
  return (
    <>
      {on('type') && (
        <div style={col}>
          <label style={label} htmlFor="c-tipo">Tipo</label>
          <select id="c-tipo" style={input} value={draft.type} onChange={(e) => set({ type: e.target.value as CardType })}>
            {(Object.keys(TYPE_LABEL) as CardType[]).map((k) => <option key={k} value={k} disabled={typesOff.includes(k)}>{TYPE_LABEL[k]}</option>)}
          </select>
        </div>
      )}
      {on('priority') && (
        <div style={col}>
          <label style={label} htmlFor="c-prio">Prioridade</label>
          <select id="c-prio" style={input} value={draft.priority} onChange={(e) => set({ priority: e.target.value as Priority })}>
            {(Object.keys(PRIORITY_LABEL) as Priority[]).map((k) => <option key={k} value={k}>{PRIORITY_LABEL[k]}</option>)}
          </select>
        </div>
      )}
      {on('points') && (
        <div style={col}>
          <label style={label} htmlFor="c-pontos">Pontos</label>
          <input id="c-pontos" style={input} type="number" step={0.5} min={0} list="c-pontos-sugestoes" value={draft.points}
            onChange={(e) => set({ points: e.target.value })} />
          <datalist id="c-pontos-sugestoes">{POINT_SUGGESTIONS.map((n) => <option key={n} value={n} />)}</datalist>
        </div>
      )}
      {on('labels') && (
        <div style={col}>
          <label style={label} htmlFor="c-labels">Labels (separadas por vírgula ou espaço)</label>
          <input id="c-labels" style={input} value={draft.labels} onChange={(e) => set({ labels: e.target.value })} />
        </div>
      )}
      {on('epic') && draft.type !== 'epico' && (
        <div style={col}>
          <label style={label} htmlFor="c-epico">Épico</label>
          <select id="c-epico" style={input} value={draft.epic} onChange={(e) => set({ epic: e.target.value })}>
            <option value="">sem épico</option>
            {epics.map((o) => <option key={o.id} value={o.id}>{o.label}</option>)}
          </select>
        </div>
      )}
    </>
  )
}

// Paleta de cores dos épicos (nomes fixos; o servidor aceita só estes).
export const CORES: { nome: string; tom: string }[] = [
  { nome: 'azul', tom: '#4a7fd4' }, { nome: 'verde', tom: '#3fa66b' }, { nome: 'roxo', tom: '#8b62d1' }, { nome: 'laranja', tom: '#d98a3d' },
  { nome: 'rosa', tom: '#d1629b' }, { nome: 'ciano', tom: '#3aa7b8' }, { nome: 'amarelo', tom: '#c9b03a' }, { nome: 'cinza', tom: '#8a8f98' },
]
