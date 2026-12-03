import { useState, type CSSProperties } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { put } from '../../api/client'
import type { Settings } from '../../api/types'
import { ErrorLine, btnPrimary, h2, input, muted, panel } from '../card/shared'

const field: CSSProperties = { display: 'flex', flexDirection: 'column', gap: 6, fontSize: 13, color: 'var(--text-2)' }
const small: CSSProperties = { ...input, minHeight: 36, width: 110 }

// Números em pt-BR: aceita ponto de milhar e vírgula decimal. Vazio vira NaN.
const parseInt10 = (s: string) => (s.trim() === '' ? NaN : Number(s.trim().replace(/\./g, '')))
const parseDec = (s: string) => (s.trim() === '' ? NaN : Number(s.trim().replace(',', '.')))
const showDec = (n: number) => String(n).replace('.', ',')

// O salvar manda sempre os seis.
type KnowledgeFields = Required<Pick<Settings, 'knowledge_agent' | 'knowledge_sweep_minutes' | 'knowledge_max_pages' | 'knowledge_go_to_source' | 'knowledge_model' | 'knowledge_max_usd'>>

// Seção "Second Brain" da Configuração. Os limites são conferidos pelo
// daemon (validateKnowledgeSettings): o 400 aparece na linha de erro. Os
// padrões valem quando o daemon ainda não manda os campos.
export function KnowledgeSettings({ settings }: { settings: Settings }) {
  const qc = useQueryClient()
  const [agent, setAgent] = useState(settings.knowledge_agent || 'auto')
  const [minutes, setMinutes] = useState(String(settings.knowledge_sweep_minutes ?? 60))
  const [pages, setPages] = useState(String(settings.knowledge_max_pages ?? 2000))
  const [source, setSource] = useState(settings.knowledge_go_to_source ?? true)
  const [model, setModel] = useState(settings.knowledge_model ?? '')
  const [usd, setUsd] = useState(showDec(settings.knowledge_max_usd ?? 0.5))
  const [bad, setBad] = useState<Error | null>(null)
  // O PUT leva sempre o mapa completo de regras (o daemon recusa "rules": null).
  const save = useMutation({
    mutationFn: (p: KnowledgeFields) => put<Settings>('/api/settings', { rules: settings.rules ?? {}, ...p }),
    onSuccess: () => Promise.all([qc.invalidateQueries({ queryKey: ['settings'] }), qc.invalidateQueries({ queryKey: ['knowledge'] })]),
  })
  const submit = () => {
    const m = parseInt10(minutes)
    const p = parseInt10(pages)
    const u = parseDec(usd)
    if (!Number.isInteger(m)) return setBad(new Error('Informe o intervalo em minutos (um número inteiro).'))
    if (!Number.isInteger(p)) return setBad(new Error('Informe o máximo de páginas (um número inteiro).'))
    if (!Number.isFinite(u)) return setBad(new Error('Informe o limite por pergunta em dólares (por exemplo 0,50).'))
    setBad(null)
    save.mutate({
      knowledge_agent: agent, knowledge_sweep_minutes: m, knowledge_max_pages: p,
      knowledge_go_to_source: source, knowledge_model: model.trim(), knowledge_max_usd: u,
    })
  }
  const error = bad ?? save.error
  return (
    <section id="conhecimento" aria-labelledby="conhecimento-t" style={panel}>
      <div>
        <h2 id="conhecimento-t" style={h2}>Second Brain</h2>
        <p style={{ ...muted, margin: '4px 0 0' }}>A curadoria do Confluence e as perguntas a ela. O login é pelo terminal: <code className="mono">nobre conhecimento login</code>.</p>
      </div>
      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 16, alignItems: 'flex-end' }}>
        <label style={field}>Quem responde as perguntas
          <select style={{ ...input, minHeight: 40 }} value={agent} onChange={(e) => setAgent(e.target.value)}>
            <option value="auto">Automático</option>
            <option value="claude">Claude Code</option>
            <option value="kiro">Kiro</option>
          </select>
        </label>
        <label style={field}>Atualizar a curadoria a cada (minutos)
          <input style={small} inputMode="numeric" value={minutes} onChange={(e) => setMinutes(e.target.value)} />
        </label>
        <label style={field}>Máximo de páginas na curadoria
          <input style={small} inputMode="numeric" value={pages} onChange={(e) => setPages(e.target.value)} />
        </label>
      </div>
      <p style={{ ...muted, margin: 0 }}>Automático usa o Claude Code quando instalado; senão, o Kiro. O intervalo vai de 15 a 1.440 minutos; o máximo, até 20.000 páginas.</p>
      <label style={{ display: 'flex', alignItems: 'flex-start', gap: 10, minHeight: 40 }}>
        <input type="checkbox" checked={source} onChange={(e) => setSource(e.target.checked)} />
        <span>Ir ao Confluence quando a curadoria tiver pouco sobre a pergunta<br /><span style={muted}>Lê até 5 páginas na hora, com o seu login. As palavras da pergunta vão na busca.</span></span>
      </label>
      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 16, alignItems: 'flex-end' }}>
        <label style={field}>Modelo nas perguntas
          <input style={{ ...input, minHeight: 40, width: 220 }} className="mono" value={model} placeholder="padrão do agente" onChange={(e) => setModel(e.target.value)} />
        </label>
        <label style={field}>Limite por pergunta (US$, só no Claude Code)
          <input style={small} inputMode="decimal" value={usd} onChange={(e) => setUsd(e.target.value)} />
        </label>
      </div>
      <p style={{ ...muted, margin: 0 }}>Modelo vazio usa o padrão do agente (no Claude Code, sonnet). O Kiro mede o custo em créditos.</p>
      <div style={{ display: 'flex', alignItems: 'center', gap: 12, flexWrap: 'wrap' }}>
        <button type="button" style={btnPrimary} disabled={save.isPending} onClick={submit}>{save.isPending ? 'Salvando…' : 'Salvar Second Brain'}</button>
        {save.isSuccess && !save.isPending && !error && <span role="status" style={{ ...muted, color: 'var(--ok)' }}>Salvo.</span>}
        <ErrorLine error={error} />
      </div>
    </section>
  )
}
