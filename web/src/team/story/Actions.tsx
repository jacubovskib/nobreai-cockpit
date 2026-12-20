import { useState, type ReactNode } from 'react'
import { errText, teamApi } from '../api'
import { useStoryMutation } from '../queries'
import { LIMITS, type Me, type StoryView } from '../types'
import { Button, ErrorLine, Modal, SOON_2B, pode } from '../ui'
import '../styles/story.css'

export const AVISO_SEM_REVISAO = 'nenhum card de implementação chegou a Revisão; aceitar mesmo assim?'
const MOTIVO_VAZIO = 'explique por que está devolvendo'

// Diálogo da história sobre o Modal: foco no primeiro campo ou botão (ou no marcado
// com data-autofocus). Esc e clique fora fecham, menos com o pedido pendente ou com
// texto em edição dentro dele (data-unsaved, veja Modal).
export function Dialogo({ titulo, ocupado, onFechar, children, largo = false }: {
  titulo: string; ocupado: boolean; onFechar: () => void; children: ReactNode; largo?: boolean
}) {
  return (
    <Modal label={titulo} onClose={onFechar} canClose={!ocupado} className={largo ? 'team-dialog team-dialog-wide' : 'team-dialog'}>
      <h2 className="team-dialog-title">{titulo}</h2>
      {children}
    </Modal>
  )
}

type Aberta = '' | 'aceitar' | 'devolver' | 'cancelar'

// Ações de produto no item, cada uma só com a ação em me.can (R9).
export function Actions({ s, me }: { s: StoryView; me: Me | undefined }) {
  const item = s.item
  const key = item.key
  const url = `/api/cards/${encodeURIComponent(key)}`
  const [aberta, setAberta] = useState<Aberta>('')
  const [motivo, setMotivo] = useState('')
  const [erroMotivo, setErroMotivo] = useState('')
  const aceitar = useStoryMutation(key, () => teamApi(`${url}/accept`, { method: 'POST' }))
  const devolver = useStoryMutation(key, (reason: string) => teamApi(`${url}/return`, { method: 'POST', body: { reason } }))
  const reabrir = useStoryMutation(key, () => teamApi(`${url}/reopen`, { method: 'POST' }))
  const cancelar = useStoryMutation(key, () => teamApi(`${url}/cancel`, { method: 'POST' }))

  if (item.canceled_at) return null
  const podeAceitar = pode(me, 'aceitar') && s.state !== 'concluido'
  // Devolver só com card de implementação em revisão: depois de reabrir, os cards ficam concluídos.
  const podeDevolver = pode(me, 'devolver') && s.state === 'revisao' && s.impl.some((c) => c.status === 'revisao')
  // Reabrir só vale no item aceito do sprint ativo, como no servidor; o 409 continua aparecendo.
  const podeReabrir = pode(me, 'reabrir') && s.state === 'concluido' && s.sprint?.state === 'ativo'
  const podeCancelar = pode(me, 'cancelar')
  if (!podeAceitar && !podeDevolver && !podeReabrir && !podeCancelar) return null

  const abrir = (a: Aberta) => {
    aceitar.reset(); devolver.reset(); cancelar.reset()
    setMotivo(''); setErroMotivo('')
    setAberta(a)
  }
  const fechar = () => abrir('')
  function enviarDevolucao() {
    if (motivo.trim() === '') { setErroMotivo(MOTIVO_VAZIO); return }
    setErroMotivo('')
    devolver.mutate(motivo, { onSuccess: fechar })
  }
  const ocupado = aceitar.isPending || devolver.isPending || cancelar.isPending || reabrir.isPending

  return (
    <section aria-label="Ações do item" className="team-story-actions">
      <div className="team-actions">
        {podeAceitar && <Button variant="primary" disabled={ocupado} onClick={() => abrir('aceitar')}>Aceitar</Button>}
        {podeDevolver && <Button disabled={ocupado} onClick={() => abrir('devolver')}>Devolver</Button>}
        {podeReabrir && <Button disabled={ocupado} onClick={() => reabrir.mutate()}>Reabrir</Button>}
        {podeCancelar && (
          <>
            <Button disabled={ocupado || item.synced} aria-describedby={item.synced ? 'cancelar-aviso' : undefined}
              onClick={() => abrir('cancelar')}>Cancelar item</Button>
            {item.synced && <span id="cancelar-aviso" className="team-note">{SOON_2B}</span>}
          </>
        )}
      </div>
      <ErrorLine text={reabrir.isError ? errText(reabrir.error) : ''} />

      {aberta === 'aceitar' && (
        // Em Revisão, a confirmação simples; fora dela, o aviso é a própria pergunta (D12).
        <Dialogo titulo={s.state === 'revisao' ? `Aceitar ${key} e mover para Concluído?` : AVISO_SEM_REVISAO} ocupado={aceitar.isPending} onFechar={fechar}>
          <ErrorLine text={aceitar.isError ? errText(aceitar.error) : ''} />
          <div className="team-dialog-foot">
            <Button disabled={aceitar.isPending} onClick={fechar}>Voltar</Button>
            <Button variant="primary" disabled={aceitar.isPending} onClick={() => aceitar.mutate(undefined, { onSuccess: fechar })}>Aceitar</Button>
          </div>
        </Dialogo>
      )}

      {aberta === 'devolver' && (
        <Dialogo titulo={`Devolver ${key} ao dev`} ocupado={devolver.isPending} onFechar={fechar}>
          <p className="team-note">O motivo vira uma pergunta para o dev no card de implementação em revisão.</p>
          <label className="team-field-label" htmlFor="devolver-motivo">Motivo</label>
          <textarea id="devolver-motivo" data-autofocus className="team-input" maxLength={LIMITS.question} value={motivo} data-unsaved={motivo !== '' || undefined}
            onChange={(e) => setMotivo(e.target.value)} />
          <ErrorLine text={erroMotivo || (devolver.isError ? errText(devolver.error) : '')} />
          <div className="team-dialog-foot">
            <Button disabled={devolver.isPending} onClick={fechar}>Voltar</Button>
            <Button variant="primary" disabled={devolver.isPending} onClick={enviarDevolucao}>Devolver</Button>
          </div>
        </Dialogo>
      )}

      {aberta === 'cancelar' && (
        <Dialogo titulo={`Cancelar ${key}?`} ocupado={cancelar.isPending} onFechar={fechar}>
          <p className="team-note">O item sai do sprint e do backlog.</p>
          <ErrorLine text={cancelar.isError ? errText(cancelar.error) : ''} />
          <div className="team-dialog-foot">
            <Button disabled={cancelar.isPending} onClick={fechar}>Voltar</Button>
            <Button variant="primary" disabled={cancelar.isPending} onClick={() => cancelar.mutate(undefined, { onSuccess: fechar })}>Cancelar item</Button>
          </div>
        </Dialogo>
      )}
    </section>
  )
}
