import { useParams } from 'react-router-dom'
import { StoryDetail } from '../story/StoryDetail'

// Página da história (/historia/:key): o mesmo detalhe da gaveta do Sprint, em tela cheia.
export function Story() {
  const { key = '' } = useParams()
  return (
    <div className="team-page">
      <StoryDetail storyKey={key} />
    </div>
  )
}
