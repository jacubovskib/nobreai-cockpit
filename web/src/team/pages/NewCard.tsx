import { useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { errText, teamApi } from '../api'
import { ASSISTANT_PROMPT } from '../assistantPrompt'
import { copyText } from '../clipboard'
import { PasteMarkdown, type Parsed } from '../PasteMarkdown'
import { useMembers, useProjects } from '../queries'
import { LIMITS, type Card, type CardType, type Sprint } from '../types'
import { ClassFields, ErrorLine, btn, btnPrimary, draftOf, input, label, panel, parsePoints, splitLabels, TYPE_LABEL, useEpics } from '../ui'

function AssistantHelp() {
  const [open, setOpen] = useState(false)
  const [state, setState] = useState<'' | 'ok' | 'fail'>('')
  async function copy() { setState((await copyText(ASSISTANT_PROMPT)) ? 'ok' : 'fail') }
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
      <button type="button" style={{ ...btn, alignSelf: 'flex-start' }} aria-expanded={open} onClick={() => setOpen(!open)}>
        Como pedir ao seu assistente
      </button>
      {open && (
        <>
          <pre style={{ ...input, margin: 0, whiteSpace: 'pre-wrap', fontFamily: 'var(--mono)', fontSize: 12.5 }}>{ASSISTANT_PROMPT}</pre>
          <div style={{ display: 'flex', gap: 10, alignItems: 'center' }}>
            <button type="button" style={btn} onClick={copy}>Copiar prompt</button>
            {state === 'ok' && <span role="status" style={{ color: 'var(--ok)' }}>Copiado</span>}
            {state === 'fail' && <span role="status" style={{ color: 'var(--warn)' }}>Não foi possível copiar; selecione o texto acima.</span>}
          </div>
        </>
      )}
    </div>
  )
}

// Paleta de cores dos épicos (nomes fixos; o servidor aceita só estes).
const CORES: { nome: string; tom: string }[] = [
  { nome: 'azul', tom: '#4a7fd4' }, { nome: 'verde', tom: '#3fa66b' }, { nome: 'roxo', tom: '#8b62d1' }, { nome: 'laranja', tom: '#d98a3d' },
  { nome: 'rosa', tom: '#d1629b' }, { nome: 'ciano', tom: '#3aa7b8' }, { nome: 'amarelo', tom: '#c9b03a' }, { nome: 'cinza', tom: '#8a8f98' },
]

function EpicColor({ value, onChange }: { value: string; onChange: (c: string) => void }) {
  return (
    <fieldset style={{ border: 'none', padding: 0, margin: 0, display: 'flex', gap: 12, flexWrap: 'wrap', alignItems: 'center' }}>
      <legend style={label}>Cor</legend>
      {CORES.map((c) => (
        <label key={c.nome} style={{ display: 'flex', gap: 4, alignItems: 'center', fontSize: 13 }}>
          <input type="radio" name="epic-cor" value={c.nome} checked={value === c.nome} onChange={() => onChange(c.nome)} aria-label={c.nome} />
          <span aria-hidden="true" style={{ width: 14, height: 14, borderRadius: 4, background: c.tom, display: 'inline-block' }} />
        </label>
      ))}
    </fieldset>
  )
}

export function NewCard() {
  const nav = useNavigate()
  const qc = useQueryClient()
  const [params] = useSearchParams()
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
  }
  const ready = title.trim() !== '' && pointsOk && targetOk && (!isEpic || projectId !== '')
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16, maxWidth: 820 }}>
      <h1 style={{ fontSize: 22 }}>{isEpic ? 'Novo épico' : 'Nova história'}</h1>
      <section style={panel} aria-label="Pedido">
        <PasteMarkdown onParsed={fill} />
        <AssistantHelp />
        <ClassFields draft={cls} onChange={setCls} epics={epics} show={{ priority: !isEpic, points: !isEpic, labels: !isEpic, epic: !isEpic }} />
        <label style={label} htmlFor="n-titulo">{isEpic ? 'Nome' : 'Título'}</label>
        <input id="n-titulo" style={input} maxLength={LIMITS.title} value={title} onChange={(e) => setTitle(e.target.value)} />
        <label style={label} htmlFor="n-objetivo">{isEpic ? 'Descrição' : 'Objetivo'}</label>
        <textarea id="n-objetivo" style={{ ...input, minHeight: 90 }} maxLength={LIMITS.long} value={goal} onChange={(e) => setGoal(e.target.value)} />
        {isEpic ? (
          <>
            <EpicColor value={color} onChange={setColor} />
            <label style={label} htmlFor="n-meta">Meta em sprint (opcional)</label>
            <input id="n-meta" style={input} type="number" min={1} step={1} value={target} onChange={(e) => setTarget(e.target.value)} />
          </>
        ) : (
          <>
            <label style={label} htmlFor="n-criterios">Critérios de aceite (um por linha)</label>
            <textarea id="n-criterios" style={{ ...input, minHeight: 90 }} maxLength={LIMITS.long} value={criteria} onChange={(e) => setCriteria(e.target.value)} />
            <label style={label} htmlFor="n-sprint">Sprint</label>
            <select id="n-sprint" style={input} value={sprint} onChange={(e) => setSprint(e.target.value)}>
              <option value="">Backlog</option>
              {open.map((s) => <option key={s.id} value={s.id}>{s.name} ({s.state})</option>)}
            </select>
          </>
        )}
        <label style={label} htmlFor="n-projeto">{isEpic ? 'Projeto' : 'Projeto (opcional)'}</label>
        <select id="n-projeto" style={input} value={projectId} onChange={(e) => setChosen(e.target.value)}>
          <option value="">{isEpic ? 'escolha um projeto' : 'sem projeto ainda'}</option>
          {list.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
        </select>
        {isEpic && projects.isSuccess && list.length === 0 && <p style={{ margin: 0, color: 'var(--text-2)' }}>Nenhum projeto cadastrado; peça a um administrador.</p>}
        <label style={label} htmlFor="n-resp">Responsável (opcional)</label>
        <select id="n-resp" style={input} value={assignee} onChange={(e) => setAssignee(e.target.value)}>
          <option value="">sem responsável</option>
          {(members.data ?? []).map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
        </select>
        {!pointsOk && <ErrorLine text="pontos precisa ser um número maior ou igual a zero" />}
        {!targetOk && <ErrorLine text="a meta precisa ser um número inteiro de sprint" />}
        <ErrorLine text={error} />
        <button type="button" style={{ ...btnPrimary, alignSelf: 'flex-start' }} disabled={!ready || create.isPending}
          onClick={() => { setError(''); create.mutate() }}>Criar</button>
      </section>
    </div>
  )
}
