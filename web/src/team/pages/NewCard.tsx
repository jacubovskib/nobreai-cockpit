import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { errText, teamApi } from '../api'
import { ASSISTANT_PROMPT } from '../assistantPrompt'
import { copyText } from '../clipboard'
import { PasteMarkdown, type Parsed } from '../PasteMarkdown'
import { useMembers, useProjects } from '../queries'
import { LIMITS, type Card } from '../types'
import { ClassFields, ErrorLine, btn, btnPrimary, draftOf, input, label, panel, parsePoints, splitLabels, useEpics } from '../ui'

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

export function NewCard() {
  const nav = useNavigate()
  const qc = useQueryClient()
  const projects = useProjects()
  const members = useMembers()
  const [chosen, setChosen] = useState('')
  const [assignee, setAssignee] = useState('')
  const [title, setTitle] = useState('')
  const [goal, setGoal] = useState('')
  const [doneWhen, setDoneWhen] = useState('')
  const [cls, setCls] = useState(draftOf())
  const [error, setError] = useState('')
  const list = projects.data ?? []
  // Com um único projeto, ele já vem escolhido.
  const projectId = chosen !== '' ? chosen : list.length === 1 ? String(list[0].id) : ''
  const epics = useEpics(projectId === '' ? undefined : Number(projectId))
  const points = parsePoints(cls.points)
  const pointsOk = points === null || (Number.isFinite(points) && points >= 0)
  const create = useMutation({
    mutationFn: () => teamApi<Card>('/api/cards', {
      method: 'POST',
      // Responsável é opcional: sem escolha, o campo nem vai.
      body: { project_id: Number(projectId), title, goal, done_when: doneWhen,
        type: cls.type, priority: cls.priority, points, labels: splitLabels(cls.labels),
        ...(cls.type !== 'epico' && cls.epic !== '' && { parent_id: Number(cls.epic) }),
        ...(assignee !== '' && { assignee_id: Number(assignee) }) },
    }),
    onSuccess: (c) => { qc.invalidateQueries({ queryKey: ['cards'] }); nav(`/card/${c.key}`) },
    onError: (e) => setError(errText(e)),
  })
  const fill = (p: Parsed) => {
    if (p.title) setTitle(p.title)
    if (p.goal) setGoal(p.goal)
    if (p.done_when) setDoneWhen(p.done_when)
  }
  const ready = projectId !== '' && title.trim() !== '' && pointsOk
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16, maxWidth: 820 }}>
      <h1 style={{ fontSize: 22 }}>Novo card</h1>
      <section style={panel} aria-label="Pedido">
        <PasteMarkdown onParsed={fill} />
        <AssistantHelp />
        <label style={label} htmlFor="n-projeto">Projeto</label>
        <select id="n-projeto" style={input} value={projectId} onChange={(e) => setChosen(e.target.value)}>
          <option value="">escolha um projeto</option>
          {list.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
        </select>
        {projects.isSuccess && list.length === 0 && <p style={{ margin: 0, color: 'var(--text-2)' }}>Nenhum projeto cadastrado; peça a um administrador.</p>}
        <label style={label} htmlFor="n-titulo">Título</label>
        <input id="n-titulo" style={input} maxLength={LIMITS.title} value={title} onChange={(e) => setTitle(e.target.value)} />
        <label style={label} htmlFor="n-objetivo">Objetivo</label>
        <textarea id="n-objetivo" style={{ ...input, minHeight: 90 }} maxLength={LIMITS.long} value={goal} onChange={(e) => setGoal(e.target.value)} />
        <label style={label} htmlFor="n-pronto">Pronto quando</label>
        <textarea id="n-pronto" style={{ ...input, minHeight: 90 }} maxLength={LIMITS.long} value={doneWhen} onChange={(e) => setDoneWhen(e.target.value)} />
        <label style={label} htmlFor="n-resp">Responsável (opcional)</label>
        <select id="n-resp" style={input} value={assignee} onChange={(e) => setAssignee(e.target.value)}>
          <option value="">sem responsável</option>
          {(members.data ?? []).map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
        </select>
        <ClassFields draft={cls} onChange={setCls} epics={epics} />
        {!pointsOk && <ErrorLine text="pontos precisa ser um número maior ou igual a zero" />}
        <ErrorLine text={error} />
        <button type="button" style={{ ...btnPrimary, alignSelf: 'flex-start' }} disabled={!ready || create.isPending}
          onClick={() => { setError(''); create.mutate() }}>Criar</button>
      </section>
    </div>
  )
}
