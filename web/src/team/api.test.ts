import { teamFetch, teamApi, ApiError } from './api'

afterEach(() => vi.unstubAllGlobals())

describe('teamFetch', () => {
  it('manda X-Nobre-Team e credenciais', async () => {
    const f = vi.fn(async () => new Response('{}'))
    vi.stubGlobal('fetch', f)
    await teamFetch('/api/me')
    const init = (f.mock.calls[0] as unknown as [string, RequestInit])[1]
    expect(new Headers(init.headers).get('X-Nobre-Team')).toBe('1')
    expect(init.credentials).toBe('same-origin')
  })
  it('em 401 redireciona para /login', async () => {
    const assign = vi.fn()
    vi.stubGlobal('location', { pathname: '/card/PRD-1', assign })
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 401 })))
    await teamFetch('/api/me')
    expect(assign).toHaveBeenCalledWith('/login')
  })
  it('em 401 em /dispositivo volta para a página depois do login', async () => {
    const assign = vi.fn()
    vi.stubGlobal('location', { pathname: '/dispositivo', search: '?codigo=AB-12', assign })
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 401 })))
    await teamFetch('/api/me')
    expect(assign).toHaveBeenCalledWith('/login?volta=%2Fdispositivo%3Fcodigo%3DAB-12')
  })
  it('em 401 na tela de login não redireciona', async () => {
    const assign = vi.fn()
    vi.stubGlobal('location', { pathname: '/login', assign })
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 401 })))
    await teamFetch('/api/me')
    expect(assign).not.toHaveBeenCalled()
  })
  it('em 401 na tela de convite não redireciona', async () => {
    const assign = vi.fn()
    vi.stubGlobal('location', { pathname: '/convite/abc', assign })
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 401 })))
    await teamFetch('/api/me')
    expect(assign).not.toHaveBeenCalled()
  })
  it('em 401 na tela de redefinir senha não redireciona', async () => {
    const assign = vi.fn()
    vi.stubGlobal('location', { pathname: '/redefinir/abc', assign })
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 401 })))
    await teamFetch('/api/me')
    expect(assign).not.toHaveBeenCalled()
  })
  it('teamApi traduz {"error"} em ApiError', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{"error":"título longo"}', { status: 400 })))
    await expect(teamApi('/api/x')).rejects.toMatchObject({ status: 400, message: 'título longo' })
    await expect(teamApi('/api/x')).rejects.toBeInstanceOf(ApiError)
  })
})
