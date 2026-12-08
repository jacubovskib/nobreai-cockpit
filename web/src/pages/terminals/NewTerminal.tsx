import { useEffect, useRef, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { ApiError } from '../../api/client'
import { useAgents, useCompanies } from '../../api/queries'
import type { Card, Project } from '../../api/types'
import { companyOfProject, isProviderAllowed } from '../../app/companyPolicy'
import { agentInfo } from '../../ui/agents'
import { FolderPicker } from '../config/FolderPicker'
import { EFFORT_OPTIONS, modelsForAgent, supportsEffort, type EffortLevel } from './agentModels'
import { OTHER, cardsForProject, createTerminal } from './newTerminalModel'

export interface NewTerminalProps {
  projects: Project[]
  cards: Card[]
  defaultProjectId: number | null // projeto da aba atual; null em "Todos"
  initialPreset?: 'cheapest'
  onCreated(terminalId: string): void
  onClose(): void
}

const overlay: React.CSSProperties = {
  position: 'fixed', inset: 0, zIndex: 50, background: 'rgba(0,0,0,.5)', display: 'flex', justifyContent: 'center', alignItems: 'flex-start', paddingTop: '12vh',
}
const box: React.CSSProperties = {
  width: 'min(480px, calc(100vw - 32px))', maxHeight: '76vh', overflowY: 'auto', background: 'var(--surface, #1B1F27)',
  border: '1px solid #3A404D', borderRadius: 12, padding: 16, display: 'flex', flexDirection: 'column', gap: 12, margin: 0,
}
const field: React.CSSProperties = { display: 'flex', flexDirection: 'column', gap: 4, color: 'var(--text-2)', fontSize: 13 }
const control: React.CSSProperties = { minHeight: 32, borderRadius: 8, border: '1px solid #3A404D', background: '#14171D', color: 'var(--text)', padding: '4px 8px', font: 'inherit' }
const btn: React.CSSProperties = { minHeight: 32, padding: '4px 14px', borderRadius: 8, border: '1px solid #3A404D', background: 'transparent', color: 'var(--text)', font: 'inherit', cursor: 'pointer' }
const primary: React.CSSProperties = { ...btn, background: 'var(--accent, #3987E5)', borderColor: 'transparent', color: '#fff' }
const note: React.CSSProperties = { margin: 0, fontSize: 13, color: 'var(--text-2)' }

// Mesmo seletor do TerminalPanel para prender o Tab.
const FOCUSABLE = 'a[href], button:not([disabled]), input:not([disabled]), textarea:not([disabled]), select:not([disabled]), [tabindex]'

// Projeto da aba atual, senão o primeiro; sem projetos, "Outra pasta…".
const defaultProject = (projects: Project[], id: number | null) =>
  id !== null && projects.some((p) => p.id === id) ? String(id) : projects.length > 0 ? String(projects[0].id) : OTHER

const CONTROL = /[\u0000-\u001f\u007f-\u009f]/g
const suggestTitle = (t: string) => Array.from(t.replace(CONTROL, ' ')).slice(0, 80).join('')

export function NewTerminal({ projects, cards, defaultProjectId, initialPreset, onCreated, onClose }: NewTerminalProps) {
  const agentsQ = useAgents()
  const companiesQ = useCompanies(projects.some((p) => p.company_id != null))
  const companies = Array.isArray(companiesQ.data) ? companiesQ.data : []
  // Erro ou formato inesperado em /api/agents vale como lista vazia.
  const agents = Array.isArray(agentsQ.data) ? agentsQ.data : []
  const installed = agents.filter((a) => a.detection.found)
  // Falha já na primeira tentativa: o aviso aparece sem esperar as novas.
  const agentsFailed = agentsQ.isError || agentsQ.failureCount > 0

  // Enquanto o usuário não mexe no seletor, o padrão acompanha os projetos
  // (podem chegar depois de o diálogo abrir).
  const [chosen, setChosen] = useState<string | null>(null)
  const project = chosen ?? defaultProject(projects, defaultProjectId)
  const [picked, setPicked] = useState('')
  const [cardKey, setCardKey] = useState('')
  const [path, setPath] = useState('')
  // Seletor de pastas aberto (em "Outra pasta…"); abre sozinho ao escolher
  // "Outra pasta…" sem pasta ainda.
  const [picking, setPicking] = useState(false)
  const [title, setTitle] = useState('')
  const [model, setModel] = useState(initialPreset === 'cheapest' ? 'cheapest' : '')
  const [effort, setEffort] = useState<EffortLevel>(initialPreset === 'cheapest' ? 'low' : '')
  // Último título aplicado pelo card: só ele (ou vazio) é trocado ao mudar o card.
  const [suggested, setSuggested] = useState('')

  const other = project === OTHER
  const proj = other ? undefined : projects.find((p) => String(p.id) === project)
  const company = companyOfProject(proj, companies)
  const allowed = installed.filter((a) => isProviderAllowed(a.agent, company))
  const agent = allowed.some((a) => a.agent === picked) ? picked : allowed[0]?.agent ?? ''
  const options = proj ? cardsForProject(cards, projects, proj.id) : []
  const dir = other ? path.trim() : proj?.path ?? ''
  const card = !other && options.some((c) => c.key === cardKey) ? cardKey : ''
  // Com card a rota Continuar decide a pasta: o projeto não precisa ter uma.
  const noDir = !other && !!proj && !proj.path && card === ''
  const valid = agent !== '' && (card !== '' || dir.startsWith('/'))

  const modelOptions = modelsForAgent(agent)
  const effectiveModel = modelOptions.some((o) => o.value === model) ? model : ''
  const effectiveEffort = supportsEffort(agent) ? effort : ''

  // sending: trava síncrona; isPending só chega no render seguinte e dois
  // envios no mesmo instante virariam dois terminais.
  const sending = useRef(false)
  const start = useMutation({
    mutationFn: (force: boolean) => createTerminal({
      agent, dir, cardKey: card, title, force, model: effectiveModel, effort: effectiveEffort,
    }),
    onSuccess: (id) => onCreated(id),
    onSettled: () => { sending.current = false },
  })
  // Card efetivo mudou (trocou o card ou o projeto): o título acompanha se
  // ainda for vazio ou a sugestão anterior.
  // A sugestão segue a regra do campo (maxLength não vale para valor posto
  // pelo código): sem controles, até 80 code points.
  const retitle = (key: string) => {
    const next = suggestTitle(cards.find((c) => c.key === key)?.title ?? '')
    if (title === '' || title === suggested) setTitle(next)
    setSuggested(next)
  }
  const busy = () => sending.current || start.isPending
  const submit = (force: boolean) => {
    if (busy() || !valid) return
    sending.current = true
    start.mutate(force)
  }
  // Mudar o pedido apaga o erro do anterior. Em voo não: reset soltaria a
  // requisição, que seguiria e abriria o terminal mesmo assim.
  const edited = () => { if (start.isError) start.reset() }
  // Com a requisição em voo o diálogo não fecha (o terminal pode estar nascendo).
  const close = () => { if (!busy()) onClose() }

  const err = start.error
  const body = err instanceof ApiError ? (err.body as { code?: string } | null) : null
  // Forçar só para a sessão viva do card, como no ContinuePanel.
  const conflict = err instanceof ApiError && err.status === 409 && body?.code === 'live_session' && card !== ''

  // Esc na janela, como na Palette: clicar no vazio manda o foco ao body e
  // a tecla segue valendo. O ref evita reassinar a cada render.
  const onKey = useRef<(e: KeyboardEvent) => void>(() => {})
  onKey.current = (e) => {
    if (e.isComposing || e.defaultPrevented) return
    // Com o seletor aberto, Esc só fecha o seletor.
    if (e.key === 'Escape') { e.preventDefault(); if (other && picking) setPicking(false); else close() }
  }
  useEffect(() => {
    const h = (e: KeyboardEvent) => onKey.current(e)
    window.addEventListener('keydown', h)
    return () => window.removeEventListener('keydown', h)
  }, [])

  // Foco: entra no Título e, ao fechar, volta para onde estava (o botão
  // "Novo terminal"), como no TerminalPanel.
  const titleRef = useRef<HTMLInputElement>(null)
  // Ao fechar o seletor, o foco volta ao botão que o abre (senão cairia no
  // body, fora da armadilha de Tab).
  const pickBtn = useRef<HTMLButtonElement>(null)
  const wasPicking = useRef(false)
  useEffect(() => {
    if (wasPicking.current && !picking) pickBtn.current?.focus()
    wasPicking.current = picking
  }, [picking])
  const before = useRef<Element | null>(typeof document === 'undefined' ? null : document.activeElement)
  useEffect(() => {
    titleRef.current?.focus()
    return () => {
      const el = before.current
      if (el instanceof HTMLElement && el.isConnected) el.focus()
    }
  }, [])
  const root = useRef<HTMLFormElement>(null)
  // aria-modal não prende o Tab sozinho: o foco volta ao outro extremo.
  const onTab = (e: React.KeyboardEvent) => {
    if (e.key !== 'Tab' || !root.current) return
    const items = Array.from(root.current.querySelectorAll<HTMLElement>(FOCUSABLE)).filter((el) => el.tabIndex >= 0)
    if (items.length === 0) return
    const first = items[0]
    const lastEl = items[items.length - 1]
    const cur = document.activeElement
    if (e.shiftKey && (cur === first || !root.current.contains(cur))) { e.preventDefault(); lastEl.focus() }
    else if (!e.shiftKey && (cur === lastEl || !root.current.contains(cur))) { e.preventDefault(); first.focus() }
  }

  return (
    <div style={overlay} onMouseDown={(e) => { if (e.target === e.currentTarget) close() }}>
      <form
        ref={root}
        role="dialog"
        aria-modal="true"
        aria-label="Novo terminal"
        style={box}
        noValidate
        onKeyDown={onTab}
        onSubmit={(e) => { e.preventDefault(); submit(false) }}
      >
        <h2 style={{ margin: 0, fontSize: 18, fontWeight: 600 }}>Novo terminal</h2>
        <label style={field}>
          Título
          <input ref={titleRef} style={control} value={title} maxLength={80} onChange={(e) => { setTitle(e.target.value); edited() }} />
        </label>
        <label style={field}>
          Projeto
          <select style={control} value={project} onChange={(e) => { setChosen(e.target.value); setCardKey(''); retitle(''); setPicking(e.target.value === OTHER && path === ''); edited() }}>
            {projects.map((p) => <option key={p.id} value={String(p.id)}>{p.name}</option>)}
            <option value={OTHER}>Outra pasta…</option>
          </select>
        </label>
        {other && picking && (
          <div role="group" aria-label="Escolher pasta" style={field}>
            Pasta
            <FolderPicker start={path || undefined} listMaxHeight="32vh" autoFocus onCancel={() => setPicking(false)} onUse={(p) => { setPath(p); setPicking(false); edited() }} />
          </div>
        )}
        {other && !picking && (
          <div style={field}>
            Pasta
            <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
              <span aria-label="Pasta escolhida" style={{ flex: 1, minWidth: 0, overflowWrap: 'anywhere', fontFamily: 'var(--mono)', color: path ? 'var(--text)' : 'var(--text-2)' }}>
                {path || 'Nenhuma pasta escolhida'}
              </span>
              <button ref={pickBtn} type="button" style={btn} onClick={() => setPicking(true)}>{path ? 'Trocar pasta…' : 'Escolher pasta…'}</button>
            </div>
          </div>
        )}
        <label style={field}>
          Agente
          <select style={control} value={agent} onChange={(e) => { setPicked(e.target.value); edited() }}>
            {agents.map((a) => {
              const ok = isProviderAllowed(a.agent, company)
              const suffix = !a.detection.found ? ' (não instalado)' : !ok && company ? ` (não permitido em ${company.name})` : ''
              return (
                <option key={a.agent} value={a.agent} disabled={!a.detection.found || !ok}>
                  {agentInfo(a.agent).name}{suffix}
                </option>
              )
            })}
          </select>
        </label>
        {(!agentsQ.isPending || agentsFailed) && installed.length === 0 && <p style={note}>Nenhum agente instalado.</p>}
        {installed.length > 0 && allowed.length === 0 && company && (
          <p style={note}>Nenhum agente instalado é permitido pela empresa {company.name}.</p>
        )}
        {agent === 'claude' && (company?.claude_accounts?.length ?? 0) > 0 && (
          <p style={note}>Contas do Claude: <span className="mono">{company!.claude_accounts.join(', ')}</span> · <Link to="/config#contas">editar em Contas</Link></p>
        )}
        {(modelOptions.length > 1 || supportsEffort(agent)) && (
          <div style={{ display: 'grid', gridTemplateColumns: supportsEffort(agent) ? '1fr 1fr' : '1fr', gap: 10 }}>
            <label style={field}>
              Modelo
              <select style={control} value={effectiveModel} onChange={(e) => { setModel(e.target.value); edited() }}>
                {modelOptions.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
              </select>
            </label>
            {supportsEffort(agent) && (
              <label style={field}>
                Esforço
                <select style={control} value={effectiveEffort} onChange={(e) => { setEffort(e.target.value as EffortLevel); edited() }}>
                  {EFFORT_OPTIONS.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
                </select>
              </label>
            )}
          </div>
        )}
        {!other && (
          <label style={field}>
            Card
            <select style={control} value={card} onChange={(e) => { setCardKey(e.target.value); retitle(e.target.value); edited() }}>
              <option value="">Nenhum</option>
              {options.map((c) => <option key={c.key} value={c.key}>{c.key} · {c.title}</option>)}
            </select>
          </label>
        )}
        {noDir && <p style={note}>Este projeto não tem pasta definida. Use Outra pasta…</p>}
        {err != null && (
          <p role="alert" style={{ margin: 0, fontSize: 13, color: 'var(--err)' }}>{err instanceof Error ? err.message : 'erro inesperado'}</p>
        )}
        {conflict && (
          <div>
            <button type="button" style={btn} disabled={start.isPending} onClick={() => submit(true)}>Forçar mesmo assim</button>
          </div>
        )}
        {/* Com o seletor aberto, os botões dele (Usar esta pasta, Cancelar) bastam. */}
        {!(other && picking) && (
          <div style={{ display: 'flex', gap: 10, justifyContent: 'flex-end' }}>
            <button type="button" style={btn} disabled={start.isPending} onClick={close}>Cancelar</button>
            <button type="submit" style={{ ...primary, opacity: valid && !start.isPending ? 1 : 0.5 }} disabled={!valid || start.isPending}>Criar terminal</button>
          </div>
        )}
      </form>
    </div>
  )
}
