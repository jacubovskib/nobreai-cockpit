import { activityParts, doAgente, storyCreatedEvent } from '../activity'
import { horaCurta } from '../signal'
import type { ActivityEvent, Member, StoryView } from '../types'
import { Panel, agente } from '../ui'
import '../styles/story.css'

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
    <Panel aria-label="Atividade" title="Atividade">
      <ol className="team-activity">
        {linhas.map(({ e, quem, oque }, i) => {
          const cor = (doAgente(e.origin) && agente(e.agent)?.cor) || undefined
          return (
            <li key={i} className="team-activity-row">
              <span className="team-activity-time">{horaCurta(e.at, tz, now)}</span>
              {/* A cor do agente é dado: entra em linha. */}
              <span aria-hidden="true" className="team-dot" style={cor ? { background: cor } : undefined} />
              <span><strong>{quem}</strong> {oque}</span>
            </li>
          )
        })}
      </ol>
    </Panel>
  )
}
