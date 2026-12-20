import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { post, put } from '../../api/client'
import { useProjects, useTeam } from '../../api/queries'
import { isGroup } from '../../app/project'
import { agoText } from '../worktreeUI'
import { ErrorLine, btn, btnPrimary, h2, input, muted, panel } from '../card/shared'

interface LoginResp {
  user_code: string
  verify_url: string
  state: string
  expires_at: string
}

interface LinkPreview {
  path: string
  project_name: string
  team_project: { id: number; name: string }
  open_cards: number
}

// Seção "Time" da Configuração: conexão (login/logout por código no navegador),
// vínculo de projetos, fila de envio e compartilhamento de custo.
export function Team() {
  const team = useTeam()
  const projects = useProjects()
  const qc = useQueryClient()
  const refresh = () => Promise.all([
    qc.invalidateQueries({ queryKey: ['team'] }),
    qc.invalidateQueries({ queryKey: ['cards'] }),
  ])

  const t = team.data
  const st = t?.status
  const links = t?.links ?? []
  const projectList = projects.data ?? []
  const projectById = (id: number) => projectList.find((p) => p.id === id)
  const name = (id: number) => projectById(id)?.name ?? `projeto ${id}`

  const [urlDraft, setUrlDraft] = useState<string | null>(null)
  const [loginOverride, setLoginOverride] = useState<LoginResp | null>(null)
  const [selectedPath, setSelectedPath] = useState('')
  const [preview, setPreview] = useState<LinkPreview | null>(null)
  const [uploadOpen, setUploadOpen] = useState(true)
  const [linkNotice, setLinkNotice] = useState('')

  const urlValue = urlDraft ?? (st?.url || 'http://127.0.0.1:7430')
  const activeLogin = st?.login ?? loginOverride

  const startLogin = useMutation({
    mutationFn: (url: string) => post<LoginResp>('/api/team/login', { url }),
    onSuccess: (res) => {
      setLoginOverride(res)
      void qc.invalidateQueries({ queryKey: ['team'] })
    },
  })

  const logout = useMutation({
    mutationFn: () => post<void>('/api/team/logout'),
    onSuccess: () => {
      setLoginOverride(null)
      setPreview(null)
      setLinkNotice('')
      void refresh()
    },
  })

  const previewLink = useMutation({
    mutationFn: async (path: string) => {
      const res = await post<Omit<LinkPreview, 'path'>>('/api/team/link', { path, confirm: false })
      return { ...res, path }
    },
    onSuccess: (res) => {
      setLinkNotice('')
      setPreview(res)
      setUploadOpen(res.open_cards > 0)
    },
  })

  const confirmLink = useMutation({
    mutationFn: (p: { path: string; upload_open: boolean }) =>
      post<{ queued: number }>('/api/team/link', { path: p.path, confirm: true, upload_open: p.upload_open }),
    onSuccess: (res) => {
      const teamName = preview?.team_project.name ?? 'time'
      setPreview(null)
      setSelectedPath('')
      setLinkNotice(res.queued > 0
        ? `Projeto ligado a ${teamName} (${res.queued} ${res.queued === 1 ? 'card entrou' : 'cards entraram'} na fila).`
        : `Projeto ligado a ${teamName}.`)
      void refresh()
    },
  })

  const unlink = useMutation({
    mutationFn: (path: string) => post<void>('/api/team/unlink', { path }),
    onSuccess: () => {
      setLinkNotice('')
      void refresh()
    },
  })

  const share = useMutation({
    mutationFn: (v: boolean) => put<void>('/api/team/share-cost', { share: v }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['team'] }),
  })

  const linkedIds = new Set(links.map((l) => l.project_id))
  const linkableProjects = projectList.filter((p) => p.parent_id == null && !isGroup(p) && !!p.path && !linkedIds.has(p.id))
  const effectivePath = selectedPath || linkableProjects[0]?.path || ''

  const connected = !!st?.connected && !st.revoked

  return (
    <section id="time" aria-labelledby="time-t" style={panel}>
      <div>
        <h2 id="time-t" style={h2}>Time</h2>
        <p style={{ ...muted, margin: '4px 0 0' }}>
          Os cards dos projetos ligados sincronizam nos dois sentidos com o servidor do time (subida do progresso e descida de cards atribuídos e respostas).
        </p>
      </div>
      {team.isError && <p role="alert" style={{ margin: 0, color: 'var(--err)' }}>Não foi possível carregar o time.</p>}
      {team.isPending && <p className="placeholder">Carregando…</p>}

      {st && !connected && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          {st.revoked ? (
            <p style={{ margin: 0, color: 'var(--warn)' }}>
              Dispositivo revogado. Conecte de novo abaixo ou rode <code>nobre team login</code> no terminal.
            </p>
          ) : (
            <p style={{ margin: 0 }}>
              Não conectado. Conecte abaixo ou no terminal: <code>nobre team login &lt;url do servidor do time&gt;</code>
            </p>
          )}
          <form
            onSubmit={(e) => {
              e.preventDefault()
              const trimmed = urlValue.trim()
              if (trimmed) startLogin.mutate(trimmed)
            }}
            style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }}
          >
            <input
              aria-label="URL do servidor do time"
              style={{ ...input, minWidth: 260, flex: '1 1 260px' }}
              placeholder="http://127.0.0.1:7430"
              value={urlValue}
              onChange={(e) => setUrlDraft(e.target.value)}
            />
            <button type="submit" style={btnPrimary} disabled={startLogin.isPending || urlValue.trim() === ''}>
              {startLogin.isPending ? 'Iniciando…' : 'Conectar'}
            </button>
          </form>
          <ErrorLine error={startLogin.error} />
          {activeLogin && (
            <div role="status" style={{ padding: 12, borderRadius: 8, border: '1px solid var(--border)', background: 'var(--bg)', display: 'flex', flexDirection: 'column', gap: 8 }}>
              {activeLogin.state === 'pendente' && (
                <>
                  <p style={{ margin: 0 }}>
                    Código do dispositivo: <strong className="mono" style={{ fontSize: 16 }}>{activeLogin.user_code}</strong>
                  </p>
                  <div style={{ display: 'flex', flexWrap: 'wrap', gap: 10, alignItems: 'center' }}>
                    <a href={activeLogin.verify_url} target="_blank" rel="noreferrer" style={{ ...btnPrimary, textDecoration: 'none' }}>
                      Abrir no navegador para aprovar
                    </a>
                    <span style={{ ...muted, fontSize: 12 }}>Aguardando aprovação no servidor do time…</span>
                  </div>
                </>
              )}
              {activeLogin.state === 'vencido' && (
                <p style={{ margin: 0, color: 'var(--warn)' }}>O código venceu. Clique em Conectar para gerar um novo.</p>
              )}
              {activeLogin.state === 'erro' && (
                <p style={{ margin: 0, color: 'var(--err)' }}>Não foi possível concluir o login. Tente conectar novamente.</p>
              )}
            </div>
          )}
        </div>
      )}

      {st && (st.rejected ?? 0) > 0 && (
        <p role="status" style={{ margin: 0, color: 'var(--warn)' }}>
          {`${st.rejected} ${st.rejected === 1 ? 'card recusado' : 'cards recusados'} pelo servidor do time: ${st.rejected_reason ?? ''}`}
        </p>
      )}
      {st?.pending_logout && (
        <p role="status" style={{ margin: 0, color: 'var(--warn)' }}>logout ainda não chegou ao servidor do time; tentando de novo</p>
      )}

      {connected && st && (
        <>
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: 12, alignItems: 'center', justifyContent: 'space-between' }}>
            <p style={{ margin: 0 }}>
              {`Conectado como ${st.member?.name ?? 'você'} em ${st.url}${st.last_contact ? ` · último contato há ${agoText(st.last_contact)}` : ''}`}
            </p>
            <button type="button" style={btn} disabled={logout.isPending} onClick={() => logout.mutate()}>
              {logout.isPending ? 'Saindo…' : 'Desconectar'}
            </button>
          </div>
          <ErrorLine error={logout.error} />
          <p style={{ ...muted, margin: 0 }}>
            {`${st.pending} ${st.pending === 1 ? 'card esperando' : 'cards esperando'} envio · ${st.failing} com erro`}
          </p>
          {st.last_error && <p style={{ ...muted, margin: 0, color: 'var(--warn)' }}>{st.last_error}</p>}

          {links.length > 0 && (
            <ul aria-label="Projetos ligados" style={{ margin: 0, paddingLeft: 18, display: 'flex', flexDirection: 'column', gap: 6 }}>
              {links.map((l) => {
                const proj = projectById(l.project_id)
                return (
                  <li key={l.project_id} style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }}>
                    <span>{name(l.project_id)}</span> <span aria-hidden="true">→</span> <span>{l.team_project_name}</span>
                    {proj?.path && (
                      <button
                        type="button"
                        style={{ ...btn, minHeight: 28, padding: '2px 8px', fontSize: 12 }}
                        aria-label={`Desligar ${name(l.project_id)}`}
                        disabled={unlink.isPending}
                        onClick={() => unlink.mutate(proj.path)}
                      >
                        Desligar
                      </button>
                    )}
                  </li>
                )
              })}
            </ul>
          )}

          {linkableProjects.length > 0 && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 8, paddingTop: 6, borderTop: '1px solid var(--border)' }}>
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }}>
                <select
                  aria-label="Projeto local para ligar ao time"
                  style={{ ...input, minHeight: 36 }}
                  value={effectivePath}
                  onChange={(e) => { setSelectedPath(e.target.value); setPreview(null) }}
                >
                  {linkableProjects.map((p) => (
                    <option key={p.id} value={p.path}>{p.name}</option>
                  ))}
                </select>
                <button
                  type="button"
                  style={btn}
                  disabled={!effectivePath || previewLink.isPending}
                  onClick={() => previewLink.mutate(effectivePath)}
                >
                  {previewLink.isPending ? 'Consultando…' : 'Ligar ao time'}
                </button>
              </div>
              {preview && (
                <div style={{ padding: 12, borderRadius: 8, border: '1px solid var(--border)', background: 'var(--bg)', display: 'flex', flexDirection: 'column', gap: 8 }}>
                  <p style={{ margin: 0 }}>
                    Ligar <strong>{preview.project_name}</strong> a <strong>{preview.team_project.name}</strong>?
                  </p>
                  {preview.open_cards > 0 && (
                    <label style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                      <input type="checkbox" checked={uploadOpen} onChange={(e) => setUploadOpen(e.target.checked)} />
                      <span>
                        Enviar os {preview.open_cards} {preview.open_cards === 1 ? 'card aberto' : 'cards abertos'} agora
                      </span>
                    </label>
                  )}
                  <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                    <button
                      type="button"
                      style={btnPrimary}
                      disabled={confirmLink.isPending}
                      onClick={() => confirmLink.mutate({ path: preview.path, upload_open: preview.open_cards > 0 && uploadOpen })}
                    >
                      {confirmLink.isPending ? 'Ligando…' : 'Confirmar vínculo'}
                    </button>
                    <button type="button" style={btn} onClick={() => setPreview(null)}>Cancelar</button>
                  </div>
                </div>
              )}
            </div>
          )}
          {linkNotice && <p role="status" style={{ ...muted, margin: 0, color: 'var(--ok)' }}>{linkNotice}</p>}
          <ErrorLine error={previewLink.error ?? confirmLink.error ?? unlink.error} />
        </>
      )}

      {t && (
        <label style={{ display: 'flex', alignItems: 'flex-start', gap: 10, minHeight: 40 }}>
          <input type="checkbox" aria-label="Compartilhar custo e tokens com o time" checked={t.share_cost} disabled={share.isPending} onChange={(e) => share.mutate(e.target.checked)} />
          <span>
            Compartilhar custo e tokens com o time
            <br /><span style={{ ...muted, fontSize: 12 }}>Desligado, o time vê só a duração das sessões.</span>
          </span>
        </label>
      )}
      <ErrorLine error={share.error} />
    </section>
  )
}
