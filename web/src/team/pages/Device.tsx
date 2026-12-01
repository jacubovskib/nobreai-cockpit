import { useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useMutation, useQuery } from '@tanstack/react-query'
import { errText, teamApi } from '../api'
import { ErrorLine, btnPrimary, panel } from '../ui'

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

  if (code !== '' && info.isPending) return <p style={{ color: 'var(--text-2)' }}>Carregando…</p>
  const expired = code === '' || info.isError
  return (
    <section style={{ ...panel, maxWidth: 520 }} aria-label="Ligar dispositivo">
      <h1 style={{ fontSize: 20 }}>Ligar dispositivo</h1>
      {done ? (
        <p role="status" style={{ margin: 0, color: 'var(--ok)' }}>Pronto. Pode voltar ao terminal.</p>
      ) : expired ? (
        <p role="alert" style={{ margin: 0 }}>Este código venceu. Rode <code className="mono">nobre team login</code> de novo.</p>
      ) : (
        <>
          <p style={{ margin: 0 }}>Ligar o Cockpit de <strong>{info.data?.name}</strong> à sua conta?</p>
          <p style={{ margin: 0, color: 'var(--text-2)' }}>Código: <span className="mono">{code}</span></p>
          <p style={{ margin: 0, color: 'var(--warn)' }}>
            Só confirme se você acabou de rodar <code className="mono">nobre team login</code> e o código bate com o do terminal.
          </p>
          <ErrorLine text={approve.isError ? errText(approve.error) : ''} />
          <button type="button" style={{ ...btnPrimary, alignSelf: 'flex-start' }} disabled={approve.isPending} onClick={() => approve.mutate()}>Ligar</button>
        </>
      )}
    </section>
  )
}
