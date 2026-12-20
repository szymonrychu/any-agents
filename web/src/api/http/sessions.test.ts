import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { client } from '../generated/client.gen'
import { sessionsApi } from './sessions'

beforeAll(() => client.setConfig({ baseUrl: 'http://localhost' }))
afterEach(() => vi.unstubAllGlobals())

const node = (id: string, extra: Record<string, unknown> = {}) => ({
  id,
  agent: { namespace: 'ns', name: 'implementor' },
  state: 'idle',
  name: id,
  creator: { kind: 'user', name: 'me', subject: 'me', via: 'web' },
  archived: false,
  created_at: '2026-12-20T10:00:00Z',
  last_activity_at: '2026-12-20T10:05:00Z',
  child_count: 0,
  subagents: [],
  ...extra,
})

describe('listPastSessions', () => {
  it('brings the finished children of a past root, nested under it', async () => {
    const root = node('mx-111', { child_count: 1 })
    const child = node('mx-112', { parent_session_id: 'mx-111' })
    const other = node('other', { child_count: 0 })
    const fetchMock = vi.fn(async (req: Request) => {
      const url = new URL(req.url)
      if (url.pathname.endsWith('/session-tree')) {
        return Response.json({ groups: [{ key: 'ns/implementor', kind: 'agent', sessions: [{ ...root, children: [{ ...child, children: [] }] }, { ...other, children: [] }] }] })
      }
      return Response.json({ items: [root, other], next_cursor: '' })
    })
    vi.stubGlobal('fetch', fetchMock)
    const page = await sessionsApi.listPastSessions({ archived: false })
    expect(page.sessions.map((s) => [s.id, s.parentId])).toEqual([['mx-111', null], ['other', null], ['mx-112', 'mx-111']])
    expect(page.sessions[0]!.childCount).toBe(1)
  })
})
