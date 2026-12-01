import { useMutation, useQueryClient } from '@tanstack/react-query'
import { put } from '../../api/client'
import { useProjects, useTeam } from '../../api/queries'
import { agoText } from '../worktreeUI'
import { ErrorLine, h2, muted, panel } from '../card/shared'

// Seção "Time" da Configuração: a conexão com o servidor do time, a fila de
// envio, os projetos ligados e se o custo sobe junto.
export function Team() {
  const team = useTeam()
  const projects = useProjects()
  const qc = useQueryClient()
  const share = useMutation({
    mutationFn: (v: boolean) => put<void>('/api/team/share-cost', { share: v }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['team'] }),
  })
  const t = team.data
  const st = t?.status
  const links = t?.links ?? []
  const name = (id: number) => projects.data?.find((p) => p.id === id)?.name ?? `projeto ${id}`

  return (
    <section id="time" aria-labelledby="time-t" style={panel}>
      <div>
        <h2 id="time-t" style={h2}>Time</h2>
        <p style={{ ...muted, margin: '4px 0 0' }}>Os cards ligados sobem para o servidor do time.</p>
      </div>
      {team.isError && <p role="alert" style={{ margin: 0, color: 'var(--err)' }}>Não foi possível carregar o time.</p>}
      {team.isPending && <p className="placeholder">Carregando…</p>}
      {st && !st.connected && !st.revoked && (
        <p style={{ margin: 0 }}>Não conectado. No terminal: <code>nobre team login &lt;url do servidor do time&gt;</code></p>
      )}
      {st && (st.rejected ?? 0) > 0 && (
        <p role="status" style={{ margin: 0, color: 'var(--warn)' }}>
          {`${st.rejected} ${st.rejected === 1 ? 'card recusado' : 'cards recusados'} pelo servidor do time: ${st.rejected_reason ?? ''}`}
        </p>
      )}
      {st?.pending_logout && (
        <p role="status" style={{ margin: 0, color: 'var(--warn)' }}>logout ainda não chegou ao servidor do time; tentando de novo</p>
      )}
      {st?.revoked && <p style={{ margin: 0, color: 'var(--warn)' }}>Dispositivo revogado. Rode <code>nobre team login</code> de novo.</p>}
      {st?.connected && !st.revoked && (
        <>
          <p style={{ margin: 0 }}>
            {`Conectado como ${st.member?.name ?? 'você'} em ${st.url}${st.last_contact ? ` · último contato há ${agoText(st.last_contact)}` : ''}`}
          </p>
          <p style={{ ...muted, margin: 0 }}>
            {`${st.pending} ${st.pending === 1 ? 'card esperando' : 'cards esperando'} envio · ${st.failing} com erro`}
          </p>
          {st.last_error && <p style={{ ...muted, margin: 0, color: 'var(--warn)' }}>{st.last_error}</p>}
          {links.length > 0 && (
            <ul aria-label="Projetos ligados" style={{ margin: 0, paddingLeft: 18, display: 'flex', flexDirection: 'column', gap: 4 }}>
              {links.map((l) => (
                <li key={l.project_id}>
                  <span>{name(l.project_id)}</span> <span aria-hidden="true">→</span> <span>{l.team_project_name}</span>
                </li>
              ))}
            </ul>
          )}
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
