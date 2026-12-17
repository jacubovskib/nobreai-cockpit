import { useState, type CSSProperties } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from 'react-router-dom'
import { patch, post } from '../../api/client'
import { useAgents, useCompanies, useProjects } from '../../api/queries'
import type { AgentDetection, Company, InstallReport } from '../../api/types'
import { AGENTS, agentInfo } from '../../ui/agents'
import { AgentIcon } from '../../ui/AgentIcon'
import { ErrorLine, btn, btnPrimary, h2, input, muted, panel } from '../card/shared'
import { AddProject } from './AddProject'

export const ONBOARDING_DISMISSED_KEY = 'nobre.onboardingDismissed'

const PROVIDER_IDS = Object.keys(AGENTS)
const card: CSSProperties = {
  display: 'flex', flexDirection: 'column', gap: 10, padding: 14, borderRadius: 10,
  background: 'var(--bg)', border: '1px solid var(--border)',
}
const stepPill = (active: boolean, done: boolean): CSSProperties => ({
  display: 'inline-flex', alignItems: 'center', gap: 8, padding: '8px 14px', borderRadius: 999,
  border: `1px solid ${active ? 'var(--accent, #4f8cff)' : 'var(--border)'}`,
  background: active ? 'rgba(79, 140, 255, 0.14)' : 'var(--bg)',
  color: active ? 'var(--text)' : done ? 'var(--ok, #2FA36B)' : 'var(--text-2)',
  font: 'inherit', fontSize: 13, fontWeight: active ? 600 : 500, cursor: 'pointer',
})
const field: CSSProperties = { display: 'flex', flexDirection: 'column', gap: 6, fontSize: 13, color: 'var(--text-2)' }

export function markOnboardingDone() {
  try {
    if (typeof localStorage !== 'undefined') localStorage.setItem(ONBOARDING_DISMISSED_KEY, '1')
  } catch {
    // ignore
  }
}

export function isOnboardingDismissed(): boolean {
  try {
    return typeof localStorage !== 'undefined' && localStorage.getItem(ONBOARDING_DISMISSED_KEY) === '1'
  } catch {
    return false
  }
}

function isAgentReady(a: AgentDetection): boolean {
  if (!a.detection.found) return false
  const req = a.detection.checks.filter((c) => c.key !== 'statusline')
  return req.length > 0 && req.every((c) => c.ok)
}

function StepAgents({ onNext }: { onNext: () => void }) {
  const qc = useQueryClient()
  const agentsQ = useAgents()
  const list = agentsQ.data ?? []
  const [results, setResults] = useState<Record<string, InstallReport>>({})
  const [busyAgent, setBusyAgent] = useState<string | null>(null)

  const found = list.filter((a) => a.detection.found && a.installable)
  const pending = found.filter((a) => !isAgentReady(a))
  const installedCount = found.filter((a) => isAgentReady(a)).length

  const installOne = useMutation({
    mutationFn: async (agent: string) => {
      setBusyAgent(agent)
      const rep = await post<InstallReport>(`/api/agents/${agent}/install`)
      return { agent, rep }
    },
    onSuccess: async ({ agent, rep }) => {
      setResults((r) => ({ ...r, [agent]: rep }))
      await qc.invalidateQueries({ queryKey: ['agents'] })
    },
    onSettled: () => setBusyAgent(null),
  })

  const installAll = useMutation({
    mutationFn: async (targets: AgentDetection[]) => {
      const out: Record<string, InstallReport> = {}
      for (const a of targets) {
        setBusyAgent(a.agent)
        out[a.agent] = await post<InstallReport>(`/api/agents/${a.agent}/install`)
      }
      return out
    },
    onSuccess: async (out) => {
      setResults((r) => ({ ...r, ...out }))
      await qc.invalidateQueries({ queryKey: ['agents'] })
    },
    onSettled: () => setBusyAgent(null),
  })

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
      <div>
        <h3 style={{ fontSize: 16, fontWeight: 600, margin: 0 }}>1. Conecte seus agentes</h3>
        <p style={{ ...muted, margin: '4px 0 0' }}>
          Detectamos os agentes instalados na sua máquina. Com um clique conectamos os hooks para acompanhar suas sessões automaticamente.
        </p>
      </div>

      {agentsQ.isPending && <p style={muted}>Procurando agentes instalados…</p>}
      <ErrorLine error={agentsQ.error} />

      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(220px, 1fr))', gap: 10 }}>
        {list.map((a) => {
          const info = agentInfo(a.agent)
          const d = a.detection
          const ready = isAgentReady(a)
          const rep = results[a.agent]
          return (
            <div key={a.agent} style={card}>
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
                <span style={{ display: 'inline-flex', alignItems: 'center', gap: 8, fontWeight: 600 }}>
                  <AgentIcon agent={a.agent} size={18} />
                  {info.name}
                </span>
                {ready ? (
                  <span className="badge" style={{ color: 'var(--ok, #2FA36B)' }}>Pronto</span>
                ) : d.found && a.installable ? (
                  <span className="badge" style={{ color: 'var(--warn)' }}>Falta configurar</span>
                ) : (
                  <span className="badge">Não encontrado</span>
                )}
              </div>
              {d.found && a.installable && !ready && (
                <button
                  type="button"
                  style={btn}
                  disabled={installOne.isPending || installAll.isPending}
                  onClick={() => installOne.mutate(a.agent)}
                >
                  {busyAgent === a.agent ? 'Configurando…' : `Configurar ${info.name}`}
                </button>
              )}
              {!d.found && (
                <span style={{ ...muted, fontSize: 12.5 }}>Instale este agente na máquina se quiser usá-lo aqui.</span>
              )}
              {rep && rep.messages.length > 0 && (
                <span style={{ fontSize: 12, color: 'var(--ok, #2FA36B)' }}>{rep.messages[0]}</span>
              )}
            </div>
          )
        })}
      </div>

      <ErrorLine error={installOne.error ?? installAll.error} />

      <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 10 }}>
        {pending.length > 0 && (
          <button
            type="button"
            style={btnPrimary}
            disabled={installAll.isPending || installOne.isPending}
            onClick={() => installAll.mutate(pending)}
          >
            {installAll.isPending
              ? 'Configurando agentes…'
              : `Configurar ${pending.length === 1 ? 'agente encontrado' : `todos os ${pending.length} agentes encontrados`}`}
          </button>
        )}
        <button type="button" style={pending.length === 0 ? btnPrimary : btn} onClick={onNext}>
          {installedCount > 0 ? 'Continuar para projetos →' : 'Pular para projetos →'}
        </button>
      </div>
    </div>
  )
}

function StepProjects({ onBack, onNext }: { onBack: () => void; onNext: () => void }) {
  const projects = useProjects().data ?? []
  const companies = useCompanies().data ?? []
  const roots = projects.filter((p) => p.parent_id == null)
  const [picking, setPicking] = useState(roots.length === 0)
  const [pickerKey, setPickerKey] = useState(1)

  const defaultSpace = companies.find((c) => c.name.toLowerCase() === 'pessoal') ?? companies[0]

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
      <div>
        <h3 style={{ fontSize: 16, fontWeight: 600, margin: 0 }}>2. Escolha as pastas dos seus projetos</h3>
        <p style={{ ...muted, margin: '4px 0 0' }}>
          Selecione um repositório, um monorepo ou a pasta onde ficam seus projetos (ex.: <span className="mono">~/workspace</span>). Detectamos tudo automaticamente.
        </p>
      </div>

      {roots.length > 0 && (
        <div style={card}>
          <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
            <strong style={{ fontSize: 14 }}>
              {roots.length} {roots.length === 1 ? 'projeto cadastrado' : 'projetos cadastrados'}
            </strong>
            {!picking && (
              <button type="button" style={btn} onClick={() => { setPickerKey((k) => k + 1); setPicking(true) }}>
                + Adicionar outra pasta
              </button>
            )}
          </div>
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>
            {roots.map((p) => (
              <span key={p.id} className="badge" title={p.path}>{p.name}</span>
            ))}
          </div>
        </div>
      )}

      {picking && (
        <AddProject
          key={pickerKey}
          companies={companies}
          defaultCompanyId={defaultSpace?.id}
          hideCompanySelect={companies.length <= 1}
          onClose={() => setPicking(false)}
        />
      )}

      {!picking && roots.length === 0 && (
        <div>
          <button type="button" style={btnPrimary} onClick={() => { setPickerKey((k) => k + 1); setPicking(true) }}>
            Escolher pasta do projeto
          </button>
        </div>
      )}

      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 10 }}>
        <button type="button" style={btn} onClick={onBack}>← Voltar</button>
        <button type="button" style={roots.length > 0 ? btnPrimary : btn} onClick={onNext}>
          {roots.length > 0 ? 'Continuar →' : 'Pular por agora →'}
        </button>
      </div>
    </div>
  )
}

function StepSpaces({ onBack, onFinish }: { onBack: () => void; onFinish: () => void }) {
  const qc = useQueryClient()
  const companies = useCompanies().data ?? []
  const projects = useProjects().data ?? []
  const roots = projects.filter((p) => p.parent_id == null)

  const [creating, setCreating] = useState(false)
  const [name, setName] = useState('')
  const [restrict, setRestrict] = useState(false)
  const [providers, setProviders] = useState<string[]>(['claude'])
  const [selectedProjects, setSelectedProjects] = useState<number[]>([])

  const toggleProvider = (id: string) =>
    setProviders((cur) => (cur.includes(id) ? cur.filter((x) => x !== id) : [...cur, id]))
  const toggleProj = (id: number) =>
    setSelectedProjects((cur) => (cur.includes(id) ? cur.filter((x) => x !== id) : [...cur, id]))

  const createSpace = useMutation({
    mutationFn: async () => {
      const created = await post<Company>('/api/companies', {
        name: name.trim(),
        allowed_providers: restrict ? providers : [],
      })
      for (const pid of selectedProjects) {
        await patch(`/api/projects/${pid}`, { company_id: created.id })
      }
      return created
    },
    onSuccess: async () => {
      setName('')
      setRestrict(false)
      setProviders(['claude'])
      setSelectedProjects([])
      setCreating(false)
      await Promise.all([
        qc.invalidateQueries({ queryKey: ['companies'] }),
        qc.invalidateQueries({ queryKey: ['projects'] }),
        qc.invalidateQueries({ queryKey: ['overview'] }),
      ])
    },
  })

  const valid = name.trim() !== '' && (!restrict || providers.length > 0)

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
      <div>
        <h3 style={{ fontSize: 16, fontWeight: 600, margin: 0 }}>3. Espaços e contas (opcional)</h3>
        <p style={{ ...muted, margin: '4px 0 0' }}>
          Se quiser separar projetos por contexto (ex.: Pessoal, Estudos, Labs), limitar quais agentes rodam em cada espaço ou usar mais de uma conta do Claude, organize aqui. Senão, pode concluir agora mesmo.
        </p>
      </div>

      <div style={card}>
        <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
          <strong style={{ fontSize: 14 }}>Espaços atuais ({companies.length})</strong>
          {!creating && (
            <button type="button" style={btn} onClick={() => { createSpace.reset(); setCreating(true) }}>
              + Criar novo espaço
            </button>
          )}
        </div>
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8 }}>
          {companies.map((c) => {
            const count = roots.filter((p) => p.company_id === c.id).length
            return (
              <span key={c.id} className="badge">
                {c.name} · {count} {count === 1 ? 'projeto' : 'projetos'}
              </span>
            )
          })}
        </div>
      </div>

      {creating && (
        <form
          aria-label="Criar novo espaço no assistente"
          style={card}
          onSubmit={(e) => {
            e.preventDefault()
            if (!valid || createSpace.isPending) return
            createSpace.mutate()
          }}
        >
          <label style={{ ...field, maxWidth: 340 }}>
            Nome do espaço
            <input style={input} value={name} onChange={(e) => setName(e.target.value)} placeholder="Ex.: Estudos, Labs, Projeto X" required />
          </label>
          <fieldset style={{ border: 0, padding: 0, margin: 0, display: 'flex', flexDirection: 'column', gap: 6 }}>
            <legend style={{ ...muted, marginBottom: 2 }}>Agentes permitidos</legend>
            <label style={{ display: 'inline-flex', alignItems: 'center', gap: 8, fontSize: 13 }}>
              <input type="radio" name="wiz-prov" checked={!restrict} onChange={() => setRestrict(false)} />
              Todos os agentes
            </label>
            <label style={{ display: 'inline-flex', alignItems: 'center', gap: 8, fontSize: 13 }}>
              <input type="radio" name="wiz-prov" checked={restrict} onChange={() => setRestrict(true)} />
              Somente os marcados:
            </label>
            {restrict && (
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: 12, paddingLeft: 24 }}>
                {PROVIDER_IDS.map((id) => (
                  <label key={id} style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 13 }}>
                    <input type="checkbox" checked={providers.includes(id)} onChange={() => toggleProvider(id)} />
                    {agentInfo(id).name}
                  </label>
                ))}
              </div>
            )}
          </fieldset>
          {roots.length > 0 && (
            <fieldset style={{ border: 0, padding: 0, margin: 0, display: 'flex', flexDirection: 'column', gap: 6 }}>
              <legend style={{ ...muted, marginBottom: 2 }}>Mover projetos para este espaço (opcional)</legend>
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: 10 }}>
                {roots.map((p) => (
                  <label key={p.id} style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 13 }}>
                    <input type="checkbox" checked={selectedProjects.includes(p.id)} onChange={() => toggleProj(p.id)} />
                    {p.name}
                  </label>
                ))}
              </div>
            </fieldset>
          )}
          <div style={{ display: 'flex', gap: 8 }}>
            <button type="submit" style={btnPrimary} disabled={!valid || createSpace.isPending}>
              {createSpace.isPending ? 'Criando…' : 'Criar espaço'}
            </button>
            <button type="button" style={btn} onClick={() => setCreating(false)}>Cancelar</button>
          </div>
          <ErrorLine error={createSpace.error} />
        </form>
      )}

      <p style={{ ...muted, margin: 0, fontSize: 13 }}>
        Usa múltiplas contas do Claude, GitHub ou Trello? Você pode cadastrá-las a qualquer momento em{' '}
        <Link to="/config#contas">Configuração › Contas</Link> e editar tudo em{' '}
        <Link to="/config#espacos">Espaços e projetos</Link>.
      </p>

      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 10 }}>
        <button type="button" style={btn} onClick={onBack}>← Voltar</button>
        <button type="button" style={btnPrimary} onClick={onFinish}>Concluir configuração</button>
      </div>
    </div>
  )
}

export function OnboardingWizard({ onComplete }: { onComplete?: () => void }) {
  const navigate = useNavigate()
  const agents = useAgents().data ?? []
  const projects = useProjects().data ?? []
  const [step, setStep] = useState<1 | 2 | 3>(1)

  const agentsReady = agents.some((a) => isAgentReady(a))
  const projectsReady = projects.length > 0

  const finish = () => {
    markOnboardingDone()
    if (onComplete) onComplete()
    else navigate('/')
  }

  return (
    <section id="inicio" aria-labelledby="inicio-t" style={panel}>
      <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'flex-start', justifyContent: 'space-between', gap: 12 }}>
        <div>
          <h2 id="inicio-t" style={h2}>Primeiros passos</h2>
          <p style={{ ...muted, margin: '4px 0 0' }}>
            Configure a plataforma em 3 passos rápidos. Você pode voltar aqui sempre que quiser adicionar novas pastas ou espaços.
          </p>
        </div>
      </div>

      <nav aria-label="Passos da configuração" style={{ display: 'flex', flexWrap: 'wrap', gap: 8 }}>
        <button type="button" style={stepPill(step === 1, agentsReady)} aria-current={step === 1 ? 'step' : undefined} onClick={() => setStep(1)}>
          {agentsReady ? '✓' : '1.'} Agentes
        </button>
        <button type="button" style={stepPill(step === 2, projectsReady)} aria-current={step === 2 ? 'step' : undefined} onClick={() => setStep(2)}>
          {projectsReady ? '✓' : '2.'} Projetos
        </button>
        <button type="button" style={stepPill(step === 3, false)} aria-current={step === 3 ? 'step' : undefined} onClick={() => setStep(3)}>
          3. Espaços e contas
        </button>
      </nav>

      {step === 1 && <StepAgents onNext={() => setStep(2)} />}
      {step === 2 && <StepProjects onBack={() => setStep(1)} onNext={() => setStep(3)} />}
      {step === 3 && <StepSpaces onBack={() => setStep(2)} onFinish={finish} />}
    </section>
  )
}
