// Ajudantes dos testes do Second Brain (página, Base, Configuração).

// reply é uma resposta com status, para erros (400, 409, 503…).
export const reply = (status: number, body: unknown) => ({ status, body })

const isReply = (r: unknown): r is { status: number; body: unknown } =>
  !!r && typeof r === 'object' && 'status' in r && 'body' in r

// mockApi troca o fetch: a rota é "MÉTODO url", ou só a url para GET. O que
// não tem rota dá 404.
export function mockApi(routes: Record<string, unknown>) {
  const fn = vi.fn(async (url: string, init?: { method?: string; body?: string }) => {
    const m = init?.method ?? 'GET'
    const r = routes[`${m} ${url}`] ?? (m === 'GET' ? routes[url] : undefined)
    if (r === undefined) return new Response('{}', { status: 404 })
    if (isReply(r)) return new Response(JSON.stringify(r.body), { status: r.status })
    return new Response(JSON.stringify(r), { status: 200 })
  })
  vi.stubGlobal('fetch', fn)
  return fn
}

export type ApiMock = ReturnType<typeof mockApi>

// bodies: os corpos (JSON) das chamadas MÉTODO url.
export const bodies = (fn: ApiMock, method: string, url: string) =>
  fn.mock.calls.filter(([u, i]) => u === url && (i?.method ?? 'GET') === method).map(([, i]) => JSON.parse(i?.body ?? '{}'))

// gets: quantas vezes a url foi lida.
export const gets = (fn: ApiMock, url: string) => fn.mock.calls.filter(([u, i]) => u === url && (i?.method ?? 'GET') === 'GET').length
