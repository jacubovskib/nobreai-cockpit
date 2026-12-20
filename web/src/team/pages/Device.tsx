import { useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useMutation, useQuery } from '@tanstack/react-query'
import { errText, teamApi } from '../api'
import { Button, ErrorLine } from '../ui'
import { AuthCard } from './AuthFrame'

// Aprovação de um dispositivo: o dev roda `nobre team login`, abre esta página com o
// código e confirma que o Cockpit dele pode falar com o servidor do time.
export function Device() {
  const [params] = useSearchParams()
  const code = params.get('codigo') ?? ''
  const [done, setDone] = useState(false)
  const info = useQuery({
    queryKey: ['device-code', code],
    queryFn: () => teamApi<{ name: string }>(`/api/device/code/${encodeURIComponent(code)}`),
    enabled: code !== '',
    retry: false,
  })
  const approve = useMutation({
    mutationFn: () => teamApi('/api/device/approve', { method: 'POST', body: { user_code: code } }),
    onSuccess: () => setDone(true),
  })

  if (code !== '' && info.isPending) return <p className="team-auth-loading">Carregando…</p>
  const expired = code === '' || info.isError
  // Já está dentro da casca logada: só o cartão, sem a moldura de tela cheia.
  return (
    <AuthCard title="Ligar dispositivo" label="Ligar dispositivo" wide>
      {done ? (
        <p role="status" className="team-auth-ok">Pronto. Pode voltar ao terminal.</p>
      ) : expired ? (
        <p role="alert" className="team-auth-expired">Este código venceu. Rode <code className="team-mono">nobre team login</code> de novo.</p>
      ) : (
        <>
          <p className="team-auth-text team-auth-text-strong">Ligar o Cockpit de <strong>{info.data?.name}</strong> à sua conta?</p>
          <p className="team-auth-text">Código: <span className="team-mono team-auth-code">{code}</span></p>
          <p className="team-auth-warn">
            Só confirme se você acabou de rodar <code className="team-mono">nobre team login</code> e o código bate com o do terminal.
          </p>
          <ErrorLine text={approve.isError ? errText(approve.error) : ''} />
          <Button variant="primary" className="team-auth-submit" disabled={approve.isPending} onClick={() => approve.mutate()}>Ligar</Button>
        </>
      )}
    </AuthCard>
  )
}
