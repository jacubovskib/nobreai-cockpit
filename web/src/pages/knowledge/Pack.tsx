import { useRef, useState, type CSSProperties } from 'react'
import { useNavigate } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { post } from '../../api/client'
import { useKnowledgeRender } from '../../api/knowledge'
import { customTitle, isLive, useTerminals, type TerminalInfo } from '../../api/terminals'
import { draftFor, saveText } from '../terminals/inputDrafts'
import { ErrorLine, btn, btnPrimary, h2, input, muted, panel } from '../card/shared'
import { tokensLabel } from './answer'
import { removeFromPack, setPackName, usePack } from './packStore'

const list: CSSProperties = { listStyle: 'none', margin: 0, padding: 0, display: 'flex', flexDirection: 'column', gap: 8 }
const item: CSSProperties = { display: 'flex', gap: 8, alignItems: 'flex-start', fontSize: 13 }
const bar: CSSProperties = { display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }
const hidden: CSSProperties = { position: 'absolute', width: 1, height: 1, overflow: 'hidden', clip: 'rect(0 0 0 0)', margin: 0 }
const h3: CSSProperties = { ...h2, fontSize: 13, color: 'var(--text-2)' }
const field: CSSProperties = { display: 'flex', flexDirection: 'column', gap: 6, fontSize: 13, color: 'var(--text-2)' }

// O nome do terminal na lista: o título dado, ou card e agente.
const terminalName = (t: TerminalInfo) => customTitle(t) || [t.card_key, t.agent].filter(Boolean).join(' · ') || t.id

// lineLabels: cada bloco do pacote é uma linha do texto montado (o daemon
// junta as linhas do bloco numa só), na ordem dos ids que entram, depois do
// cabeçalho. Se a conta não fecha, cada item fica "bloco N".
function lineLabels(text: string, included: number[]): Map<number, string> {
  const lines = text.split('\n').slice(1).filter((l) => l !== '')
  const out = new Map<number, string>()
  included.forEach((id, i) => out.set(id, lines.length === included.length ? lines[i].replace(/^- /, '') : `bloco ${id}`))
  return out
}

// Pack é a coluna Pacote do Pergunte: o nome, os blocos com Tirar, o tamanho
// e os três destinos (Agente, Prompt, Copiar). O texto é sempre o do render
// do daemon, só com os Verificados; o bloco que virou Para revisar ou foi
// arquivado depois de entrar aparece "fora do pacote" e não vai a destino
// nenhum.
export function Pack() {
  const { name, ids } = usePack()
  const render = useKnowledgeRender(name, ids)
  const navigate = useNavigate()
  const qc = useQueryClient()
  const terminals = useTerminals()
  const [show, setShow] = useState(false)
  const [term, setTerm] = useState('')
  const [notice, setNotice] = useState('')
  const title = useRef<HTMLHeadingElement>(null)

  // Enquanto o render novo chega, o anterior fica na tela. Os itens (linhas
  // e fora do pacote) servem se ele é dos mesmos ids; o texto que vai aos
  // destinos, só se é o deste pacote com este nome.
  const data = ids.length > 0 ? render.data : undefined
  const sameIds = !!data && data.block_ids.length === ids.length && data.block_ids.every((id, i) => id === ids[i])
  const excluded = sameIds ? ids.filter((id) => data.excluded.includes(id)) : []
  const included = ids.filter((id) => !excluded.includes(id))
  const labels = lineLabels(sameIds ? data.text : '', included)
  const text = data && !render.isPlaceholderData && included.length > 0 ? data.text : ''
  const live = (terminals.data ?? []).filter(isLive)
  const chosen = live.find((t) => t.id === term) ?? live[0]

  const save = useMutation({
    mutationFn: (body: { name: string; block_ids: number[] }) => post('/api/knowledge/prompts', body),
    onSuccess: (_r, body) => {
      setNotice(`Salvo em Prompts como ${body.name}.`)
      qc.invalidateQueries({ queryKey: ['prompts'] })
    },
  })

  const take = (id: number) => {
    removeFromPack(id)
    setNotice('Bloco tirado do pacote.')
    title.current?.focus()
  }
  const toTerminal = (id: string) => {
    const draft = draftFor(id).text
    saveText(id, draft + (draft === '' ? '' : '\n') + text)
    navigate(`/terminals?id=${encodeURIComponent(id)}`)
  }
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text)
      setNotice('Texto do pacote copiado.')
    } catch {
      setNotice('Não foi possível copiar; abra Ver o que o agente lê e copie de lá.')
    }
  }

  return (
    <section aria-labelledby="kp-title" style={panel}>
      <div>
        <h2 id="kp-title" ref={title} tabIndex={-1} style={h2}>Pacote</h2>
        <p style={{ ...muted, margin: '4px 0 0' }}>Os blocos que vão juntos para um agente, um prompt ou a área de transferência.</p>
      </div>
      <p role="status" style={notice ? { ...muted, margin: 0, color: 'var(--ok)' } : hidden}>{notice}</p>
      <label style={field}>Nome do pacote
        <input style={input} value={name} onChange={(e) => setPackName(e.target.value)} />
      </label>
      {ids.length === 0 ? (
        <p style={{ ...muted, margin: 0 }}>O pacote está vazio. Use Pôr no pacote num bloco Verificado.</p>
      ) : (
        <>
          {included.length > 0 && (
            <ul aria-label="Blocos do pacote" style={list}>
              {included.map((id) => (
                <li key={id} style={item}>
                  <span style={{ flex: 1, minWidth: 0, overflowWrap: 'anywhere' }}>{labels.get(id)}</span>
                  <button type="button" style={{ ...btn, minHeight: 32 }} onClick={() => take(id)}>Tirar</button>
                </li>
              ))}
            </ul>
          )}
          {excluded.length > 0 && (
            <>
              <ul aria-label="Fora do pacote" style={list}>
                {excluded.map((id) => (
                  <li key={id} style={item}>
                    <span style={{ flex: 1, color: 'var(--warn)' }}>{`fora do pacote: bloco ${id}`}</span>
                    <button type="button" style={{ ...btn, minHeight: 32 }} onClick={() => take(id)}>Tirar</button>
                  </li>
                ))}
              </ul>
              <p style={{ ...muted, margin: 0 }}>Ficou Para revisar ou foi arquivado depois de entrar; não vai a destino nenhum.</p>
            </>
          )}
          {data && <span style={muted}>{tokensLabel(included.length > 0 ? data.tokens : 0)}</span>}
          {render.isPending && <span style={muted}>Medindo o pacote…</span>}
          <ErrorLine error={render.error} />
        </>
      )}
      <div style={bar}>
        <button type="button" style={btn} disabled={!text} aria-expanded={show} onClick={() => setShow((v) => !v)}>Ver o que o agente lê</button>
      </div>
      {show && text && (
        <pre aria-label="O que o agente lê" className="mono" style={{ margin: 0, padding: 10, borderRadius: 8, border: '1px solid var(--border)', whiteSpace: 'pre-wrap', fontSize: 12, maxHeight: 320, overflow: 'auto' }}>{text}</pre>
      )}

      <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
        <h3 style={h3}>Agente</h3>
        {terminals.data && live.length === 0 ? (
          <div style={bar}>
            <span style={muted}>Nenhum terminal ao vivo.</span>
            <button type="button" style={btn} onClick={() => navigate('/terminals')}>Abrir terminais</button>
          </div>
        ) : (
          <>
            <label style={field}>Terminal
              <select style={input} value={chosen?.id ?? ''} onChange={(e) => setTerm(e.target.value)}>
                {live.map((t) => <option key={t.id} value={t.id}>{terminalName(t)}</option>)}
              </select>
            </label>
            <div style={bar}>
              <button type="button" style={btnPrimary} disabled={!text || !chosen} onClick={() => chosen && toTerminal(chosen.id)}>Pôr na barra do terminal</button>
            </div>
            <span style={muted}>O texto entra no fim do rascunho do terminal; nada é enviado sozinho.</span>
          </>
        )}
      </div>

      <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
        <h3 style={h3}>Prompt</h3>
        <div style={bar}>
          <button
            type="button" style={btn} disabled={!text || name.trim() === '' || save.isPending}
            onClick={() => save.mutate({ name, block_ids: included })}
          >Salvar em Prompts</button>
        </div>
        {name.trim() === '' && ids.length > 0 && <span style={muted}>Dê um nome ao pacote para salvar.</span>}
        <ErrorLine error={save.error} />
      </div>

      <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
        <h3 style={h3}>Copiar</h3>
        <div style={bar}>
          <button type="button" style={btn} disabled={!text} onClick={copy}>Copiar o texto</button>
        </div>
      </div>
    </section>
  )
}
