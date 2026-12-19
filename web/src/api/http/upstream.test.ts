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
