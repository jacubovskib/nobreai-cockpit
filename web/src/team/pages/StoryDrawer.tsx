import { useEffect } from 'react'
import { Link } from 'react-router-dom'
import { IconClose, IconExpand } from '../icons'
import { StoryDetail } from '../story/StoryDetail'
import { Button, Modal, buttonClass, temNaoSalvo } from '../ui'
import '../styles/story.css'

// Gaveta da história sobre o Sprint (?historia=KEY). É o Modal de ui.tsx encostado
// à direita: prende o foco, fecha com Esc ou clique fora e devolve o foco ao cartão.
// O cabeçalho fica fora do carregamento, para sempre haver como sair.
// Com texto em edição (data-unsaved, veja Modal), só o botão Fechar fecha; e Esc
// dentro de um campo de texto só tira o foco do campo.
const CAMPO_TEXTO = 'textarea, input:not([type]), input[type="text"]'
export function StoryDrawer({ storyKey, onClose }: { storyKey: string; onClose: () => void }) {
  // O Modal só ouve o teclado de dentro dele. Quando o elemento focado some (um botão
  // que vira campo, uma ação que recarrega a história), o foco cai no body: daqui,
  // Esc ainda fecha a gaveta e Tab volta para dentro dela.
  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      const gaveta = document.querySelector<HTMLElement>('.team-story-drawer')
      const at = document.activeElement
      if (!gaveta || gaveta.contains(at)) return
      // Foco em outro diálogo (a paleta de comandos): não é com a gaveta.
      if (at && at !== document.body && at.closest('[role="dialog"]')) return
      if (e.key === 'Escape') { if (!temNaoSalvo(gaveta)) onClose() }
      else if (e.key === 'Tab') { e.preventDefault(); gaveta.focus() }
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [onClose])
  return (
    <Modal label={`História ${storyKey}`} onClose={onClose} className="team-story-drawer">
      <div className="team-drawer-head">
        <span className="team-mono team-drawer-key">{storyKey}</span>
        <div className="team-actions">
          <Link to={`/historia/${encodeURIComponent(storyKey)}`} className={buttonClass('default', 'sm')}>
            <IconExpand size={14} />Tela cheia
          </Link>
          <Button variant="ghost" size="sm" aria-label="Fechar" onClick={onClose}><IconClose size={15} /></Button>
        </div>
      </div>
      <div className="team-drawer-body" onKeyDown={(e) => {
        if (e.key !== 'Escape' || !(e.target as HTMLElement).matches(CAMPO_TEXTO)) return
        e.stopPropagation()
        e.currentTarget.closest<HTMLElement>('[role="dialog"]')?.focus()
      }}>
        <StoryDetail storyKey={storyKey} naGaveta />
      </div>
    </Modal>
  )
}
