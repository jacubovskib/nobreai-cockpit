import { useEffect, useId, useRef, useState, type ReactNode } from 'react'
import { errText, teamApi } from '../api'
import { useStoryMutation } from '../queries'
import { LIMITS, type Me, type StoryView } from '../types'
import { ErrorLine, SOON_2B, btn, btnPrimary, input, label, panel, pode } from '../ui'

export const AVISO_SEM_REVISAO = 'nenhum card de implementação chegou a Revisão; aceitar mesmo assim?'
const MOTIVO_VAZIO = 'explique por que está devolvendo'
const texto = { margin: 0, fontSize: 13, color: 'var(--text-2)' } as const

// Diálogo da história: título ligado ao diálogo e foco no primeiro campo ou botão
// (ou no marcado com data-autofocus). Esc fecha, menos com o pedido pendente.
export function Dialogo({ titulo, ocupado, onFechar, children }: { titulo: string; ocupado: boolean; onFechar: () => void; children: ReactNode }) {
  const id = useId()
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const el = ref.current
    ;(el?.querySelector<HTMLElement>('[data-autofocus]') ?? el?.querySelector<HTMLElement>('textarea, button'))?.focus()
  }, [])
  return (
    <div className="team-overlay" onKeyDown={(e) => { if (e.key === 'Escape' && !ocupado) onFechar() }}>
      <div ref={ref} role="dialog" aria-modal="true" aria-labelledby={id} style={{ ...panel, width: 'min(480px, 92vw)' }}>
        <h2 id={id} style={{ margin: 0, fontSize: 16 }}>{titulo}</h2>
        {children}
      </div>
    </div>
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
    <section aria-label="Ações do item" style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }}>
        {podeAceitar && <button type="button" style={btnPrimary} disabled={ocupado} onClick={() => abrir('aceitar')}>Aceitar</button>}
        {podeDevolver && <button type="button" style={btn} disabled={ocupado} onClick={() => abrir('devolver')}>Devolver</button>}
        {podeReabrir && <button type="button" style={btn} disabled={ocupado} onClick={() => reabrir.mutate()}>Reabrir</button>}
        {podeCancelar && (
          <>
            <button type="button" style={btn} disabled={ocupado || item.synced} aria-describedby={item.synced ? 'cancelar-aviso' : undefined}
              onClick={() => abrir('cancelar')}>Cancelar item</button>
            {item.synced && <span id="cancelar-aviso" style={texto}>{SOON_2B}</span>}
          </>
        )}
      </div>
      <ErrorLine text={reabrir.isError ? errText(reabrir.error) : ''} />

      {aberta === 'aceitar' && (
        // Em Revisão, a confirmação simples; fora dela, o aviso é a própria pergunta (D12).
        <Dialogo titulo={s.state === 'revisao' ? `Aceitar ${key} e mover para Concluído?` : AVISO_SEM_REVISAO} ocupado={aceitar.isPending} onFechar={fechar}>
          <ErrorLine text={aceitar.isError ? errText(aceitar.error) : ''} />
          <div style={{ display: 'flex', gap: 8, justifyContent: 'flex-end' }}>
            <button type="button" style={btn} disabled={aceitar.isPending} onClick={fechar}>Voltar</button>
            <button type="button" style={btnPrimary} disabled={aceitar.isPending} onClick={() => aceitar.mutate(undefined, { onSuccess: fechar })}>Aceitar</button>
          </div>
        </Dialogo>
      )}

      {aberta === 'devolver' && (
        <Dialogo titulo={`Devolver ${key} ao dev`} ocupado={devolver.isPending} onFechar={fechar}>
          <p style={texto}>O motivo vira uma pergunta para o dev no card de implementação em revisão.</p>
          <label style={label} htmlFor="devolver-motivo">Motivo</label>
          <textarea id="devolver-motivo" data-autofocus style={{ ...input, minHeight: 80 }} maxLength={LIMITS.question} value={motivo}
            onChange={(e) => setMotivo(e.target.value)} />
          <ErrorLine text={erroMotivo || (devolver.isError ? errText(devolver.error) : '')} />
          <div style={{ display: 'flex', gap: 8, justifyContent: 'flex-end' }}>
            <button type="button" style={btn} disabled={devolver.isPending} onClick={fechar}>Voltar</button>
            <button type="button" style={btnPrimary} disabled={devolver.isPending} onClick={enviarDevolucao}>Devolver</button>
          </div>
        </Dialogo>
      )}

      {aberta === 'cancelar' && (
        <Dialogo titulo={`Cancelar ${key}?`} ocupado={cancelar.isPending} onFechar={fechar}>
          <p style={texto}>O item sai do sprint e do backlog.</p>
          <ErrorLine text={cancelar.isError ? errText(cancelar.error) : ''} />
          <div style={{ display: 'flex', gap: 8, justifyContent: 'flex-end' }}>
            <button type="button" style={btn} disabled={cancelar.isPending} onClick={fechar}>Voltar</button>
            <button type="button" style={btnPrimary} disabled={cancelar.isPending} onClick={() => cancelar.mutate(undefined, { onSuccess: fechar })}>Cancelar item</button>
          </div>
        </Dialogo>
      )}
    </section>
  )
}
