// Cliente da API do servidor do time.
export class ApiError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

type Init = RequestInit & { noRedirect?: boolean }

// Telas públicas não redirecionam para o login em 401.
function isPublicPath() {
  const p = window.location.pathname
  return p === '/login' || p === '/setup' || p.startsWith('/convite/') || p.startsWith('/redefinir/')
}

// A aprovação de dispositivo volta à página (com o código) depois do login.
function loginUrl() {
  const { pathname, search } = window.location
  return pathname === '/dispositivo' ? `/login?volta=${encodeURIComponent(pathname + (search ?? ''))}` : '/login'
}

// teamFetch sempre manda X-Nobre-Team e o cookie da sessão; em 401 vai para /login.
export async function teamFetch(path: string, init: Init = {}): Promise<Response> {
  const { noRedirect, ...rest } = init
  const headers = new Headers(rest.headers)
  headers.set('X-Nobre-Team', '1')
  const res = await fetch(path, { ...rest, headers, credentials: 'same-origin' })
  if (res.status === 401 && !noRedirect && !isPublicPath()) window.location.assign(loginUrl())
  return res
}

// teamApi chama a API com JSON e devolve o corpo; erros viram ApiError com a
// mensagem do servidor.
export async function teamApi<T>(path: string, opts: { method?: string; body?: unknown; noRedirect?: boolean } = {}): Promise<T> {
  const headers: Record<string, string> = {}
  if (opts.body !== undefined) headers['Content-Type'] = 'application/json'
  let res: Response
  try {
    res = await teamFetch(path, {
      method: opts.method ?? 'GET',
      headers,
      body: opts.body === undefined ? undefined : JSON.stringify(opts.body),
      noRedirect: opts.noRedirect,
    })
  } catch {
    throw new ApiError(0, 'sem conexão com o servidor')
  }
  const text = await res.text()
  let data: unknown = null
  try {
    data = text ? JSON.parse(text) : null
  } catch {
    data = null
  }
  if (!res.ok) {
    const msg = (data as { error?: string } | null)?.error
    throw new ApiError(res.status, msg || 'erro inesperado')
  }
  return data as T
}

export const errText = (e: unknown) => (e instanceof Error ? e.message : 'erro inesperado')
