import type { Member, Signal } from './types'

// Meses curtos sem ponto ("21 nov"); o Intl do pt-BR põe "de" e ponto.
export const MESES = ['jan', 'fev', 'mar', 'abr', 'mai', 'jun', 'jul', 'ago', 'set', 'out', 'nov', 'dez']

// "há X" a partir de uma duração: minutos abaixo de 1 h, horas abaixo de 48 h e dias a partir daí.
function ha(ms: number): string {
  const min = Math.floor(Math.max(0, ms) / 60_000)
  if (min < 60) return `há ${min} min`
  const h = Math.floor(min / 60)
  if (h < 48) return `há ${h} h`
  return `há ${Math.floor(h / 24)} dias`
}

export const ago = (since: string, now: Date) => ha(now.getTime() - new Date(since).getTime())

// Atraso do "sem notícia" do resumo, que o servidor manda em segundos.
export const staleText = (seconds: number) => ha(seconds * 1000)

// Dia e mês de uma hora UTC no fuso do time ("21 nov"); sem fuso, o do navegador.
export function diaMes(iso: string, tz?: string): string {
  const d = new Date(iso)
  try {
    const parts = new Intl.DateTimeFormat('en-US', { timeZone: tz || undefined, day: 'numeric', month: 'numeric' }).formatToParts(d)
    const dia = parts.find((p) => p.type === 'day')?.value
    const mes = Number(parts.find((p) => p.type === 'month')?.value)
    if (dia && mes >= 1 && mes <= 12) return `${dia} ${MESES[mes - 1]}`
  } catch { /* fuso inválido: cai no do navegador */ }
  return `${d.getDate()} ${MESES[d.getMonth()]}`
}

// Hora de um evento no fuso do time: "hoje, 10:15" no mesmo dia; senão "21 nov, 10:15".
export function horaCurta(iso: string, tz: string | undefined, now: Date): string {
  const d = new Date(iso)
  let hm: string
  try {
    hm = new Intl.DateTimeFormat('pt-BR', { timeZone: tz || undefined, hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).format(d)
  } catch {
    hm = `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
  }
  const dia = diaMes(iso, tz)
  return `${dia === diaMes(now.toISOString(), tz) && Math.abs(now.getTime() - d.getTime()) < 86_400_000 ? 'hoje' : dia}, ${hm}`
}

// Rótulo de origem que o servidor manda para a web (store.originWeb).
const ORIGEM_WEB = 'Web do time'

// signalText dá o texto da linha de sinal do cartão (Tela 1). Hora ou nome que
// não vieram somem do texto, sem deixar buraco.
export function signalText(s: Signal, members: Member[], now: Date, tz?: string): string {
  const nome = s.member_id == null ? '' : members.find((m) => m.id === s.member_id)?.name ?? ''
  const tempo = s.since ? ` ${ago(s.since, now)}` : ''
  switch (s.kind) {
    case 'aceito':
      return `aceito${nome ? ` por ${nome}` : ''}${s.since ? ` em ${diaMes(s.since, tz)}` : ''}`
    case 'ao_vivo':
      return s.local_key ? `ao vivo · ${s.local_key}` : 'ao vivo'
    case 'sem_noticia':
      return `sem notícia do nobred${tempo}`
    case 'aguardando_aceite':
      return `aguardando aceite${nome ? ` de ${nome}` : ''}${tempo}`
    case 'pausado':
      return `pausado${s.local_key ? ` · ${s.local_key}` : ''}: ${s.reason?.trim() || 'sessão encerrada'}`
    case 'atribuida':
      return `atribuída${nome ? ` a ${nome}` : ''}${tempo}`
    case 'aberto': {
      const por = s.origin === ORIGEM_WEB ? ' pela web' : s.origin ? ` via ${s.origin}` : ''
      return `aberto${nome ? ` por ${nome}` : ''}${por}`
    }
  }
  return ''
}
