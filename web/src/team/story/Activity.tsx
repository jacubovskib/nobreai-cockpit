import type { CSSProperties } from 'react'
import { activityParts, doAgente, storyCreatedEvent } from '../activity'
import { horaCurta } from '../signal'
import type { ActivityEvent, Member, StoryView } from '../types'
import { agente, panel } from '../ui'

const sub: CSSProperties = { fontSize: 12, color: 'var(--text-2)' }

// Linhas da atividade: a criação da história (montada do item) e os eventos do servidor,
// em ordem de hora. Devolver vários cards de uma vez gera linhas iguais na mesma hora:
// fica uma só.
export function linhasAtividade(s: StoryView, membros: Member[]) {
  const evs: ActivityEvent[] = [storyCreatedEvent(s.item), ...s.activity]
  evs.sort((a, b) => new Date(a.at).getTime() - new Date(b.at).getTime())
  const out: { e: ActivityEvent; quem: string; oque: string }[] = []
  for (const e of evs) {
    const [quem, oque] = activityParts(e, membros)
    const ant = out[out.length - 1]
    if (ant && ant.e.at === e.at && ant.quem === quem && ant.oque === oque) continue
    out.push({ e, quem, oque })
  }
  return out
}

// Atividade da história (Tela 3, R7): hora, bolinha da pessoa ou do agente e "quem o quê".
export function Activity({ s, membros, tz, now = new Date() }: { s: StoryView; membros: Member[]; tz?: string; now?: Date }) {
  const linhas = linhasAtividade(s, membros)
  return (
    <section aria-label="Atividade" style={panel}>
      <h2 style={{ margin: 0, fontSize: 15 }}>Atividade</h2>
      <ol style={{ margin: 0, padding: 0, display: 'flex', flexDirection: 'column', gap: 6 }}>
        {linhas.map(({ e, quem, oque }, i) => {
          const cor = (doAgente(e.origin) && agente(e.agent)?.cor) || 'var(--text-2)'
          return (
            <li key={i} style={{ listStyle: 'none', display: 'flex', gap: 8, alignItems: 'baseline', fontSize: 13 }}>
              <span style={{ ...sub, minWidth: 92 }}>{horaCurta(e.at, tz, now)}</span>
              <span aria-hidden="true" style={{ width: 8, height: 8, borderRadius: 4, background: cor, flex: 'none', alignSelf: 'center' }} />
              <span><strong>{quem}</strong> {oque}</span>
            </li>
          )
        })}
      </ol>
    </section>
  )
}
