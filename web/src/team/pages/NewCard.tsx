import { useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { errText, teamApi } from '../api'
import { ASSISTANT_PROMPT } from '../assistantPrompt'
import { copyText } from '../clipboard'
import { IconCopy } from '../icons'
import { PasteMarkdown, type Parsed } from '../PasteMarkdown'
import { useMe, useMembers, useProjects } from '../queries'
import { LIMITS, type Card, type CardType, type Sprint } from '../types'
import { Button, CORES, ClassFields, ErrorLine, Panel, Tabs, draftOf, parsePoints, pode, splitLabels, TYPE_LABEL, useEpics } from '../ui'
import '../styles/newcard.css'

function AssistantHelp() {
  const [open, setOpen] = useState(false)
  const [state, setState] = useState<'' | 'ok' | 'fail'>('')
  async function copy() { setState((await copyText(ASSISTANT_PROMPT)) ? 'ok' : 'fail') }
  return (
    <div className="team-newcard-help">
      <Button className="team-newcard-help-open" aria-expanded={open} onClick={() => setOpen(!open)}>
        Como pedir ao seu assistente
      </Button>
      {open && (
        <>
          <pre className="team-newcard-prompt">{ASSISTANT_PROMPT}</pre>
          <div className="team-row">
            <Button icon={<IconCopy size={14} />} onClick={copy}>Copiar prompt</Button>
            {state === 'ok' && <span role="status" className="team-newcard-copied">Copiado</span>}
            {state === 'fail' && <span role="status" className="team-newcard-copy-fail">Não foi possível copiar; selecione o texto acima.</span>}
          </div>
        </>
      )}
    </div>
  )
}

function EpicColor({ value, onChange }: { value: string; onChange: (c: string) => void }) {
  return (
    <fieldset className="team-newcard-colors">
      <legend className="team-field-label">Cor</legend>
      {CORES.map((c) => (
        <label key={c.nome} className="team-newcard-color" title={c.nome}>
          <input type="radio" name="epic-cor" value={c.nome} checked={value === c.nome} onChange={() => onChange(c.nome)} aria-label={c.nome} />
          {/* O tom é dado da paleta de épicos (CORES em ui.tsx), não cor do tema. */}
          <span aria-hidden="true" className="team-newcard-swatch" style={{ background: c.tom }} />
        </label>
      ))}
    </fieldset>
  )
}

export function NewCard() {
  const nav = useNavigate()
  const qc = useQueryClient()
  const [params] = useSearchParams()
  const me = useMe()
  const projects = useProjects()
  const members = useMembers()
  // Sprint planejado e ativo para o seletor; sem a rota (ou com erro) fica só o Backlog.
  const sprints = useQuery({ queryKey: ['sprints'], queryFn: () => teamApi<Sprint[]>('/api/sprints'), retry: false })
  const [chosen, setChosen] = useState('')
  const [assignee, setAssignee] = useState('')
  const [title, setTitle] = useState('')
  const [goal, setGoal] = useState('')
  const [criteria, setCriteria] = useState('')
  const [sprint, setSprint] = useState('')
  const [color, setColor] = useState('')
  const [target, setTarget] = useState('')
  const [via, setVia] = useState<string | null>(null) // null = não veio da colagem
  const [cls, setCls] = useState(() => ({ ...draftOf(), type: (params.get('tipo') === 'epico' ? 'epico' : 'historia') as CardType }))
  const [error, setError] = useState('')
  const [tab, setTab] = useState('form')
  const list = projects.data ?? []
  const isEpic = cls.type === 'epico'
  // Épico precisa de projeto (com um só, já vem escolhido); item pode ficar sem.
  const projectId = chosen !== '' ? chosen : isEpic && list.length === 1 ? String(list[0].id) : ''
  const epics = useEpics(projectId === '' ? undefined : Number(projectId))
  const points = parsePoints(cls.points)
  const pointsOk = isEpic || points === null || (Number.isFinite(points) && points >= 0)
  const targetNum = target.trim() === '' ? null : Number(target)
  const targetOk = !isEpic || targetNum === null || (Number.isInteger(targetNum) && targetNum >= 1)
  const open = (sprints.data ?? []).filter((s) => s.state === 'planejado' || s.state === 'ativo')
  const create = useMutation({
    mutationFn: () => teamApi<Card>('/api/cards', {
      method: 'POST',
      body: {
        type: cls.type, title, goal, origin: via === null ? 'web' : 'markdown',
        ...(via !== null && { created_via: via }),
        ...(projectId !== '' && { project_id: Number(projectId) }),
        // Responsável é opcional: sem escolha, o campo nem vai.
        ...(assignee !== '' && { assignee_id: Number(assignee) }),
        ...(isEpic ? {
          ...(color !== '' && { epic_color: color }),
          ...(targetNum !== null && { target_sprint: targetNum }),
        } : {
          criteria: criteria.split('\n').map((l) => l.trim()).filter(Boolean),
          priority: cls.priority, points, labels: splitLabels(cls.labels),
          ...(cls.epic !== '' && { parent_id: Number(cls.epic) }),
          ...(sprint !== '' && { sprint_id: Number(sprint) }),
        }),
      },
    }),
    onSuccess: (c) => { qc.invalidateQueries({ queryKey: ['cards'] }); nav(`/card/${c.key}`) },
    onError: (e) => setError(errText(e)),
  })
  const fill = (p: Parsed, assistente: string) => {
    const next = { ...cls }
    if (p.title) setTitle(p.title)
    if (p.goal) setGoal(p.goal)
    if (p.criteria?.length) setCriteria(p.criteria.join('\n'))
    if (p.points != null) next.points = String(p.points)
    if (p.type && p.type in TYPE_LABEL) next.type = p.type as CardType
    // O épico colado vem pelo nome; sem correspondência fica sem épico.
    if (p.epic) {
      const e = epics.find((o) => o.title.toLowerCase() === p.epic!.trim().toLowerCase())
      if (e) next.epic = String(e.id)
    }
    setCls(next)
    setVia(assistente)
    // Volta ao formulário para a pessoa conferir os campos antes de criar.
    setTab('form')
  }
  // Criar item pede editar_backlog; criar épico, editar_epico (P11).
  const podeCriar = pode(me.data, isEpic ? 'editar_epico' : 'editar_backlog')
  const ready = podeCriar && title.trim() !== '' && pointsOk && targetOk && (!isEpic || projectId !== '')
  const form = (
    <div className="team-newcard-form">
      <div className="team-newcard-group">
        <div className="team-newcard-field">
          <label className="team-field-label" htmlFor="n-titulo">{isEpic ? 'Nome' : 'Título'}</label>
          <input id="n-titulo" className="team-input" maxLength={LIMITS.title} value={title} onChange={(e) => setTitle(e.target.value)} />
        </div>
        <div className="team-newcard-grid">
          <ClassFields draft={cls} onChange={setCls} epics={epics} show={{ priority: !isEpic, points: !isEpic, labels: !isEpic, epic: !isEpic }}
            typesOff={pode(me.data, 'editar_epico') ? [] : ['epico']} />
        </div>
      </div>
      <div className="team-newcard-group">
        <h2 className="team-eyebrow team-newcard-group-title">{isEpic ? 'Sobre o épico' : 'O pedido'}</h2>
        <div className="team-newcard-field">
          <label className="team-field-label" htmlFor="n-objetivo">{isEpic ? 'Descrição' : 'Objetivo'}</label>
          <textarea id="n-objetivo" className="team-input" rows={4} maxLength={LIMITS.long} value={goal} onChange={(e) => setGoal(e.target.value)} />
        </div>
        {isEpic ? (
          <EpicColor value={color} onChange={setColor} />
        ) : (
          <div className="team-newcard-field">
            <label className="team-field-label" htmlFor="n-criterios">Critérios de aceite (um por linha)</label>
            <textarea id="n-criterios" className="team-input" rows={4} maxLength={LIMITS.long} value={criteria} onChange={(e) => setCriteria(e.target.value)} />
          </div>
        )}
      </div>
      <div className="team-newcard-group">
        <h2 className="team-eyebrow team-newcard-group-title">Destino</h2>
        <div className="team-newcard-grid">
          {isEpic ? (
            <div className="team-newcard-field">
              <label className="team-field-label" htmlFor="n-meta">Meta em sprint (opcional)</label>
              <input id="n-meta" className="team-input" type="number" min={1} step={1} value={target} onChange={(e) => setTarget(e.target.value)} />
            </div>
          ) : (
            <div className="team-newcard-field">
              <label className="team-field-label" htmlFor="n-sprint">Sprint</label>
              <select id="n-sprint" className="team-input" value={sprint} onChange={(e) => setSprint(e.target.value)}>
                <option value="">Backlog</option>
                {open.map((s) => <option key={s.id} value={s.id}>{s.name} ({s.state})</option>)}
              </select>
            </div>
          )}
          <div className="team-newcard-field">
            <label className="team-field-label" htmlFor="n-projeto">{isEpic ? 'Projeto' : 'Projeto (opcional)'}</label>
            <select id="n-projeto" className="team-input" value={projectId} onChange={(e) => setChosen(e.target.value)}>
              <option value="">{isEpic ? 'escolha um projeto' : 'sem projeto ainda'}</option>
              {list.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
            </select>
          </div>
          <div className="team-newcard-field">
            <label className="team-field-label" htmlFor="n-resp">Responsável (opcional)</label>
            <select id="n-resp" className="team-input" value={assignee} onChange={(e) => setAssignee(e.target.value)}>
              <option value="">sem responsável</option>
              {(members.data ?? []).map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
            </select>
          </div>
        </div>
        {isEpic && projects.isSuccess && list.length === 0 && <p className="team-newcard-note">Nenhum projeto cadastrado; peça a um administrador.</p>}
      </div>
      <div className="team-newcard-foot">
        {!pointsOk && <ErrorLine text="pontos precisa ser um número maior ou igual a zero" />}
        {!targetOk && <ErrorLine text="a meta precisa ser um número inteiro de sprint" />}
        <ErrorLine text={error} />
        <div className="team-newcard-foot-actions">
          <Button variant="primary" className="team-newcard-create" disabled={!ready || create.isPending}
            onClick={() => { setError(''); create.mutate() }}>Criar</Button>
        </div>
      </div>
    </div>
  )
  const markdown = (
    <div className="team-newcard-md">
      <p className="team-newcard-intro">
        Cole o markdown que o seu assistente escreveu. Preencher lê os campos e volta ao formulário, para você conferir antes de criar.
      </p>
      <PasteMarkdown inline onParsed={fill} />
      <AssistantHelp />
    </div>
  )
  return (
    <div className="team-page team-newcard">
      <header className="team-page-head">
        <div>
          <h1 className="team-page-title">{isEpic ? 'Novo épico' : 'Nova história'}</h1>
          <p className="team-page-sub">Preencha o formulário ou cole o markdown gerado pelo seu assistente.</p>
        </div>
      </header>
      <Panel className="team-newcard-panel" aria-label="Pedido">
        <Tabs keepMounted label="Forma de criar" value={tab} onChange={setTab}
          tabs={[{ id: 'form', label: 'Formulário', content: form }, { id: 'markdown', label: 'Colar Markdown', content: markdown }]} />
      </Panel>
    </div>
  )
}
