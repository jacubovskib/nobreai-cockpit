import { ago, horaCurta, signalText, staleText } from './signal'
import type { Member, Signal } from './types'

const now = new Date('2026-11-24T15:00:00Z')
const m = (id: number, name: string): Member => ({ id, email: `${name}@x.com`, name, role: 'membro', created_at: '', removed_at: null })
const membros = [m(1, 'Ana'), m(3, 'Carla')]
const antes = (ms: number) => new Date(now.getTime() - ms).toISOString()
const MIN = 60_000
const H = 60 * MIN

describe('horaCurta', () => {
  it('hoje no fuso do time', () => expect(horaCurta('2026-11-24T13:15:00Z', 'America/Sao_Paulo', now)).toBe('hoje, 10:15'))
  it('outro dia leva dia e mês', () => expect(horaCurta('2026-11-21T13:15:00Z', 'America/Sao_Paulo', now)).toBe('21 nov, 10:15'))
  it('mesmo dia em UTC, mas véspera no fuso', () => expect(horaCurta('2026-11-24T01:00:00Z', 'America/Sao_Paulo', now)).toBe('23 nov, 22:00'))
})

describe('ago', () => {
  it('minutos abaixo de 1 h, horas abaixo de 48 h e dias a partir daí', () => {
    expect(ago(antes(59 * MIN), now)).toBe('há 59 min')
    expect(ago(antes(60 * MIN), now)).toBe('há 1 h')
    expect(ago(antes(47 * H + 59 * MIN), now)).toBe('há 47 h')
    expect(ago(antes(48 * H), now)).toBe('há 2 dias')
    expect(ago(antes(5 * 24 * H), now)).toBe('há 5 dias')
  })
  it('hora no futuro não vira tempo negativo', () => {
    expect(ago(new Date(now.getTime() + 10 * MIN).toISOString(), now)).toBe('há 0 min')
  })
  it('staleText usa a mesma regra a partir de segundos', () => {
    expect(staleText(10800)).toBe('há 3 h')
    expect(staleText(59 * 60)).toBe('há 59 min')
  })
})

describe('signalText', () => {
  const t = (s: Signal, tz?: string) => signalText(s, membros, now, tz)
  it('aceito', () => {
    expect(t({ kind: 'aceito', dot: 'cinza', member_id: 1, since: '2026-11-21T10:00:00Z' }, 'America/Sao_Paulo')).toBe('aceito por Ana em 21 nov')
  })
  it('aceito usa o fuso do time para o dia', () => {
    expect(t({ kind: 'aceito', dot: 'cinza', member_id: 1, since: '2026-12-01T01:00:00Z' }, 'America/Sao_Paulo')).toBe('aceito por Ana em 30 nov')
  })
  it('ao vivo', () => {
    expect(t({ kind: 'ao_vivo', dot: 'verde', local_key: 'NAC-61', since: antes(MIN) })).toBe('ao vivo · NAC-61')
  })
  it('sem notícia', () => {
    expect(t({ kind: 'sem_noticia', dot: 'amarela', local_key: 'NAC-61', since: antes(3 * H) })).toBe('sem notícia do nobred há 3 h')
  })
  it('sem notícia sem hora conhecida sai sem tempo', () => {
    expect(t({ kind: 'sem_noticia', dot: 'amarela', local_key: 'NAC-61' })).toBe('sem notícia do nobred')
  })
  it('aguardando aceite do PO', () => {
    expect(t({ kind: 'aguardando_aceite', dot: 'cinza', member_id: 1, since: antes(5 * H) })).toBe('aguardando aceite de Ana há 5 h')
  })
  it('aguardando aceite sem PO', () => {
    expect(t({ kind: 'aguardando_aceite', dot: 'cinza', since: antes(5 * H) })).toBe('aguardando aceite há 5 h')
  })
  it('aguardando aceite sem hora', () => {
    expect(t({ kind: 'aguardando_aceite', dot: 'cinza', member_id: 1 })).toBe('aguardando aceite de Ana')
  })
  it('pausado com motivo', () => {
    expect(t({ kind: 'pausado', dot: 'cinza', local_key: 'NAC-61', reason: 'esperando a API' })).toBe('pausado · NAC-61: esperando a API')
  })
  it('pausado sem motivo é sessão encerrada', () => {
    expect(t({ kind: 'pausado', dot: 'cinza', local_key: 'NAC-61' })).toBe('pausado · NAC-61: sessão encerrada')
  })
  it('atribuída', () => {
    expect(t({ kind: 'atribuida', dot: 'cinza', member_id: 3, since: antes(2 * H) })).toBe('atribuída a Carla há 2 h')
    expect(t({ kind: 'atribuida', dot: 'cinza', member_id: 3 })).toBe('atribuída a Carla')
  })
  it('aberto pela web', () => {
    expect(t({ kind: 'aberto', dot: 'cinza', member_id: 1, origin: 'Web do time' })).toBe('aberto por Ana pela web')
  })
  it('aberto por outra origem', () => {
    expect(t({ kind: 'aberto', dot: 'cinza', member_id: 1, origin: 'Claude · MCP' })).toBe('aberto por Ana via Claude · MCP')
  })
})
