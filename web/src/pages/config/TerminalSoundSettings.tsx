import { useState, type CSSProperties } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { put } from '../../api/client'
import type { Activity } from '../../api/terminals'
import type { Settings } from '../../api/types'
import { soundEngine, useSoundUnlocked } from '../../sound/terminalSound'
import { ErrorLine, btnPrimary, h2, muted, panel } from '../card/shared'
import { ACTIVITY_TEXT } from '../terminals/activity'

type SoundFields = Required<Pick<Settings, 'terminal_sound' | 'terminal_sound_volume' | 'terminal_sound_working' | 'terminal_sound_waiting' | 'terminal_sound_done'>>

const STATES: { state: Activity; key: 'terminal_sound_working' | 'terminal_sound_waiting' | 'terminal_sound_done'; hint: string }[] = [
  { state: 'implementando', key: 'terminal_sound_working', hint: 'Toque curto e suave. É o mais frequente: por isso começa desligado.' },
  { state: 'aguardando', key: 'terminal_sound_waiting', hint: 'Dois tons de atenção: o agente parou esperando você.' },
  { state: 'concluido', key: 'terminal_sound_done', hint: 'Acorde ascendente curto: o agente terminou.' },
]

const row: CSSProperties = { display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap', minHeight: 40 }
const testBtn: CSSProperties = { minHeight: 32, padding: '0 12px', borderRadius: 6, border: '1px solid #3A3F4B', background: 'transparent', color: 'var(--text)', font: 'inherit', cursor: 'pointer' }

// Seção "Terminais e som" da Configuração. Os padrões valem quando o daemon
// ainda não manda os campos.
export function TerminalSoundSettings({ settings }: { settings: Settings }) {
  const qc = useQueryClient()
  const unlocked = useSoundUnlocked()
  const [on, setOn] = useState(settings.terminal_sound ?? true)
  const [volume, setVolume] = useState(settings.terminal_sound_volume ?? 60)
  const [states, setStates] = useState({
    terminal_sound_working: settings.terminal_sound_working ?? false,
    terminal_sound_waiting: settings.terminal_sound_waiting ?? true,
    terminal_sound_done: settings.terminal_sound_done ?? true,
  })
  // O PUT leva sempre o mapa completo de regras (o daemon recusa "rules": null).
  const save = useMutation({
    mutationFn: (p: SoundFields) => put<Settings>('/api/settings', { rules: settings.rules ?? {}, ...p }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['settings'] }),
  })
  const submit = () => save.mutate({ terminal_sound: on, terminal_sound_volume: volume, ...states })
  // O clique em Testar é o gesto que libera o áudio.
  const test = (s: Activity) => { soundEngine.unlock(); soundEngine.play(s, volume) }
  return (
    <section id="terminais" aria-labelledby="terminais-t" style={panel}>
      <div>
        <h2 id="terminais-t" style={h2}>Terminais e som</h2>
        <p style={{ ...muted, margin: '4px 0 0' }}>Cada mudança de estado de um terminal toca um som diferente. Só toca na mudança, nunca ao abrir a página.</p>
      </div>
      {!unlocked && <p role="status" style={{ ...muted, margin: 0, color: 'var(--warn)' }}>Clique na página para liberar o som (o navegador só libera o áudio depois de um clique).</p>}
      <label style={row}>
        <input type="checkbox" checked={on} onChange={(e) => setOn(e.target.checked)} />
        <span>Tocar som nos terminais</span>
      </label>
      <label style={{ ...row, color: 'var(--text-2)', fontSize: 13 }}>
        <span>Volume</span>
        <input type="range" min={0} max={100} step={5} value={volume} aria-valuetext={`${volume}%`} onChange={(e) => setVolume(Number(e.target.value))} />
        <span className="mono" aria-hidden="true">{volume}%</span>
      </label>
      {STATES.map(({ state, key, hint }) => (
        <div key={state} style={row}>
          <label style={{ ...row, minHeight: 0 }}>
            <input type="checkbox" checked={states[key]} onChange={(e) => setStates((s) => ({ ...s, [key]: e.target.checked }))} />
            <span>{ACTIVITY_TEXT[state]}</span>
          </label>
          <button type="button" style={testBtn} aria-label={`Testar o som de ${ACTIVITY_TEXT[state]}`} onClick={() => test(state)}>Testar</button>
          <span style={{ ...muted, fontSize: 13 }}>{hint}</span>
        </div>
      ))}
      <div style={{ display: 'flex', alignItems: 'center', gap: 12, flexWrap: 'wrap' }}>
        <button type="button" style={btnPrimary} disabled={save.isPending} onClick={submit}>{save.isPending ? 'Salvando…' : 'Salvar terminais e som'}</button>
        {save.isSuccess && !save.isPending && !save.error && <span role="status" style={{ ...muted, color: 'var(--ok)' }}>Salvo.</span>}
        <ErrorLine error={save.error} />
      </div>
    </section>
  )
}
