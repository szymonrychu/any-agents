import { afterEach, describe, expect, it, vi } from 'vitest'
import { setTenant } from './tenants'
import { upstreamCall } from './upstream'

afterEach(() => {
  vi.unstubAllGlobals()
  localStorage.clear()
})

function stubFetch() {
  const fetchMock = vi.fn(async () => new Response('[]'))
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

const headerOf = (fetchMock: ReturnType<typeof stubFetch>) => new Headers((fetchMock.mock.calls[0] as unknown as [string, RequestInit])[1].headers).get('X-Any-Skills-Tenant')

describe('tenant header', () => {
  it('sends the chosen tenant as the service header', async () => {
    const fetchMock = stubFetch()
    setTenant('skills', 'live-test')
    await upstreamCall('/api/skills/v1', 'skills', 'X-Any-Skills-Tenant').call('/skills')
    expect(headerOf(fetchMock)).toBe('live-test')
  })

  it('sends no header when none is chosen', async () => {
    const fetchMock = stubFetch()
    await upstreamCall('/api/skills/v1', 'skills', 'X-Any-Skills-Tenant').call('/skills')
    expect(headerOf(fetchMock)).toBeNull()
  })
})

describe('send', () => {
  const api = upstreamCall('/api/rag/v1', 'rag', 'X-Any-Rag-Tenant')
  const lastInit = (fetchMock: ReturnType<typeof stubFetch>) => (fetchMock.mock.calls.at(-1) as unknown as [string, RequestInit])[1]

  it('sends each method and body shape', async () => {
    const fetchMock = stubFetch()
    await api.patch('/skills/x', { description: 'd' })
    expect(lastInit(fetchMock).method).toBe('PATCH')
    expect(lastInit(fetchMock).body).toBe('{"description":"d"}')
    expect(new Headers(lastInit(fetchMock).headers).get('Content-Type')).toBe('application/json')

    const form = new FormData()
    form.append('file', new Blob(['a']), 'a.md')
    await api.form('/upload', form)
    expect(lastInit(fetchMock).method).toBe('POST')
    expect(lastInit(fetchMock).body).toBe(form)
    expect(new Headers(lastInit(fetchMock).headers).has('Content-Type')).toBe(false)

    await api.put('/docs/plan', { raw: '# plan', type: 'text/markdown' })
    expect(lastInit(fetchMock).method).toBe('PUT')
    expect(lastInit(fetchMock).body).toBe('# plan')
    expect(new Headers(lastInit(fetchMock).headers).get('Content-Type')).toBe('text/markdown')
  })

  it('resolves a 204 to undefined', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(null, { status: 204 })))
    await expect(api.del('/collections/x')).resolves.toBeUndefined()
  })

  it('maps a 403 error body to forbidden with its message', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{"error":"write group required"}', { status: 403 })))
    await expect(api.del('/collections/x')).rejects.toMatchObject({ code: 'forbidden', message: 'write group required' })
  })
})
