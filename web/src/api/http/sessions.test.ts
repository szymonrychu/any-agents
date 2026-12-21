import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { client } from '../generated/client.gen'
import { sessionsApi, sessionsEvents } from './sessions'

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

describe('listSessions', () => {
  const waiting = (run_id: string, position: number, extra: Record<string, unknown> = {}) => ({
    run_id,
    position,
    title: `Message to ${run_id}`,
    agent: { namespace: 'ns', name: 'implementor' },
    priority: 0,
    queued_at: '2026-12-20T10:06:00Z',
    ...extra,
  })

  it('folds a queued message into the session it continues', async () => {
    const tree = { groups: [{ key: 'k', kind: 'agent', sessions: [{ ...node('a'), children: [] }, { ...node('w', { state: 'working' }), children: [] }] }] }
    const queue = {
      counts: {},
      paused: false,
      waiting: [
        waiting('1', 2, { continue_session_id: 'a', wait_reason: { code: 'no_slot', message: 'No free slot', since: '2026-12-20T10:06:00Z' } }),
        waiting('2', 3, { continue_session_id: 'w' }),
        waiting('3', 4, { continue_session_id: 'past' }),
        waiting('4', 5, { title: 'Fresh work' }),
      ],
    }
    vi.stubGlobal(
      'fetch',
      vi.fn(async (req: Request) => {
        const path = new URL(req.url).pathname
        if (path.endsWith('/session-tree')) return Response.json(tree)
        if (path.endsWith('/queue')) return Response.json(queue)
        if (path.endsWith('/sessions/past')) return Response.json(node('past'))
        return new Response('{}', { status: 404 })
      }),
    )
    const list = await sessionsApi.listSessions()
    const by = new Map(list.map((s) => [s.id, s]))
    expect(by.get('a')).toMatchObject({ state: 'queued', queuePosition: 2, liveLine: 'No free slot' })
    expect(by.get('w')!.state).toBe('working')
    expect(by.get('past')!.state).toBe('queued')
    expect(list.filter((s) => s.id.startsWith('run:')).length).toBe(1)
    expect(list.some((s) => s.title.startsWith('Message to'))).toBe(false)
  })

  it('refetches the sessions when a run that continues one is created', () => {
    const run = { id: '9', continue_session_id: 'a' }
    expect(sessionsEvents['run.created']!(run, {})).toEqual([{ type: 'invalidate', key: ['sessions'] }])
  })
})

describe('getSession', () => {
  it('carries the source of the first run of the session, not the newest', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (req: Request) => {
        const path = new URL(req.url).pathname
        if (path.endsWith('/queue')) return Response.json({ counts: {}, paused: false, waiting: [] })
        if (path.endsWith('/sessions/s7')) return Response.json(node('s7', { run_id: '7' }))
        if (path.endsWith('/sessions/s0')) return Response.json(node('s0'))
        if (path.endsWith('/runs/7')) return Response.json({ run: { id: '7', source: 'webhook', source_ref: 'github/review' } })
        if (path.endsWith('/runs/9')) return Response.json({ run: { id: '9', source: 'manual', source_ref: '' } })
        if (path.endsWith('/sessions/s9')) return Response.json(node('s9', { run_id: '9' }))
        if (path.endsWith('/runs')) {
          const mine = new URL(req.url).searchParams.get('session_id')
          const webhook = { id: '7', source: 'webhook', source_ref: 'github/review' }
          const followUp = { id: '9', source: 'manual', source_ref: '' }
          return Response.json({ items: mine === 's9' ? [followUp, webhook] : [webhook], next_cursor: '' })
        }
        return new Response('{}', { status: 404 })
      }),
    )
    expect((await sessionsApi.getSession('s7')).trigger).toEqual({ source: 'webhook', ref: 'github/review' })
    expect((await sessionsApi.getSession('s9')).trigger).toEqual({ source: 'webhook', ref: 'github/review' })
    expect((await sessionsApi.getSession('s0')).trigger).toBeUndefined()
  })
})

describe('listQueuedMessages', () => {
  it('returns the waiting messages of a session as queued person messages', async () => {
    const run = (id: string, state: string, extra: Record<string, unknown> = {}) => ({
      id,
      state,
      prompt: 'hi',
      created_at: '2026-12-20T10:06:00Z',
      created_by: { kind: 'user', name: 'me', subject: 'me', via: 'web' },
      ...extra,
    })
    const seen: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn(async (req: Request) => {
        const url = new URL(req.url)
        seen.push(`${url.searchParams.get('continue_session_id')}:${url.searchParams.get('session_id')}:${url.searchParams.get('state')}`)
        const state = url.searchParams.get('state')
        const mine = url.searchParams.get('continue_session_id') === 'a'
        const items = state === 'queued' && mine ? [run('1', 'queued', { continue_session_id: 'a' })] : []
        return Response.json({ items, next_cursor: '' })
      }),
    )
    const out = await sessionsApi.listQueuedMessages('a')
    expect(seen.sort()).toEqual(['a:null:held', 'a:null:queued'])
    expect(out).toHaveLength(1)
    expect(out[0]).toMatchObject({ kind: 'person_message', id: 'queued-1', text: 'hi', delivery: 'queued' })
  })
})
