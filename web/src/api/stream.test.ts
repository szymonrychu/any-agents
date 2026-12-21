import { QueryClient } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { StreamHandlers, StreamTransport } from './client'
import { keys } from './keys'
import { resetPrefsCache, setPrefs } from '@/theme/prefs'
import { StreamController, applyEvent } from './stream'
import type { Dashboard, ServerEvent, Session, TranscriptPage } from './types'

const actor = { kind: 'mcp', name: 'helper', at: '2026-12-16T12:00:00Z' }

function session(over: Partial<Session> = {}): Session {
  return {
    id: 's1', parentId: null, title: 'T', agent: 'implementor', state: 'working', startedBy: actor,
    createdAt: actor.at, updatedAt: actor.at, liveLine: null, queuePosition: null, waitingFor: null,
    childCount: 0, archived: false, failure: null, project: null, runId: null, subagents: [], ...over,
  }
}

function dashboard(): Dashboard {
  return {
    generatedAt: actor.at,
    counts: { working: 1, needs_you: 1 },
    queue: { waiting: 0, held: 0, running: 1, paused: false, limit: 2, oldestWaitSeconds: 0, reason: null, first: null },
    pools: [],
    quotas: [],
    last24h: { runsSucceeded: 0, runsFailed: 0, recovered: 0, quotaHits: 0, deliveriesAccepted: 0, deliveriesIgnored: 0 },
    health: [],
    attention: [
      { id: 'a1', kind: 'answer_question', sessionId: 's2', title: 'Q', agent: 'x', since: actor.at, expiresAt: null, approvalId: 'ap', question: 'Q?' },
    ],
    working: [session()],
    finished: { since: actor.at, sessions: [] },
  }
}

const page = (): TranscriptPage => ({
  items: [{ id: 'i1', at: actor.at, kind: 'agent_text', text: 'Hello', streaming: true }],
  olderCursor: null,
})

function text(id: number, append: string): ServerEvent {
  return { id, actor, type: 'transcript.text', sessionId: 's1', itemId: 'i1', append, streaming: true }
}

class FakeTransport implements StreamTransport {
  handlers: StreamHandlers | null = null
  connects: (string | null)[] = []
  sessionHandlers: StreamHandlers | null = null
  sessionConnects: (string | null)[] = []
  connect(after: string | null, h: StreamHandlers) {
    this.connects.push(after)
    this.handlers = h
    return { close() {} }
  }
  connectSession(_id: string, after: string | null, h: StreamHandlers) {
    this.sessionConnects.push(after)
    this.sessionHandlers = h
    return { close() {} }
  }
}

describe('StreamController event merge', () => {
  let qc: QueryClient
  let ctl: StreamController
  let tr: FakeTransport
  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-16T12:00:00Z'))
    qc = new QueryClient()
    qc.setQueryData(keys.transcript('s1'), page())
    qc.setQueryData(keys.dashboard, dashboard())
    tr = new FakeTransport()
    ctl = new StreamController({ transport: tr, queryClient: qc })
  })
  afterEach(() => {
    ctl.stop()
    vi.useRealTimers()
  })

  it('removes a resolved attention item and says nothing for an unknown one', () => {
    applyEvent(qc, { id: 1, actor, type: 'attention.resolved', itemId: 'a1' })
    applyEvent(qc, { id: 2, actor, type: 'attention.resolved', itemId: 'nope' })
    expect(qc.getQueryData<Dashboard>(keys.dashboard)!.attention).toHaveLength(0)
  })

  it('keeps the dashboard counts in step with a session change', () => {
    qc.setQueryData(keys.sessions, [session()])
    applyEvent(qc, { id: 1, actor, type: 'session.upsert', session: session({ state: 'needs_you' }) })
    const d = qc.getQueryData<Dashboard>(keys.dashboard)!
    expect(d.counts.working).toBe(0)
    expect(d.counts.needs_you).toBe(2)
    expect(d.working).toHaveLength(0)
    expect(qc.getQueryData<Session>(keys.session('s1'))!.state).toBe('needs_you')
  })

  it('keeps the trigger of an open session across an upsert that has none', () => {
    const trigger = { source: 'webhook', ref: 'github/review' }
    qc.setQueryData(keys.session('s1'), session({ trigger }))
    applyEvent(qc, { id: 1, actor, type: 'session.upsert', session: session({ state: 'needs_you' }) })
    expect(qc.getQueryData<Session>(keys.session('s1'))!.trigger).toEqual(trigger)
  })

  it('keeps the rooms of an open session across an upsert that has none', () => {
    const rooms = [{ name: 'spawn-s1-1', role: 'parent', state: 'open' }]
    qc.setQueryData(keys.session('s1'), session({ rooms }))
    applyEvent(qc, { id: 1, actor, type: 'session.upsert', session: session({ state: 'needs_you' }) })
    expect(qc.getQueryData<Session>(keys.session('s1'))!.rooms).toEqual(rooms)
  })

  it('drops a removed session from every page of the past cache', () => {
    const page = (ids: string[]) => ({ sessions: ids.map((id) => session({ id, state: 'done' })), nextCursor: '' })
    qc.setQueryData(keys.pastSessions(false), { pages: [page(['p1', 's1']), page(['p2'])], pageParams: [undefined, 'c'] })
    qc.setQueryData(keys.pastSessions(true), { pages: [page(['s1', 'p3'])], pageParams: [undefined] })
    applyEvent(qc, { id: 1, actor, type: 'session.removed', sessionId: 's1' })
    const ids = (archived: boolean) => qc.getQueryData<{ pages: { sessions: Session[] }[] }>(keys.pastSessions(archived))!.pages.map((p) => p.sessions.map((s) => s.id))
    expect(ids(false)).toEqual([['p1'], ['p2']])
    expect(ids(true)).toEqual([['p3']])
  })

  it('a root that finishes joins the first page of the past cache and a root that wakes leaves it', () => {
    const page = (ids: string[]) => ({ sessions: ids.map((id) => session({ id, state: 'done' })), nextCursor: 'c' })
    for (const archived of [false, true]) qc.setQueryData(keys.pastSessions(archived), { pages: [page(['p1']), page(['p2', 's9'])], pageParams: [undefined, 'c'] })
    const ids = (archived: boolean) => qc.getQueryData<{ pages: { sessions: Session[] }[] }>(keys.pastSessions(archived))!.pages.map((p) => p.sessions.map((s) => s.id))
    applyEvent(qc, { id: 1, actor, type: 'session.upsert', session: session({ id: 'new', state: 'done' }) })
    applyEvent(qc, { id: 2, actor, type: 'session.upsert', session: session({ id: 'arch', state: 'done', archived: true }) })
    applyEvent(qc, { id: 3, actor, type: 'session.upsert', session: session({ id: 'kid', state: 'done', parentId: 'new' }) })
    expect(ids(false)).toEqual([['new', 'p1'], ['p2', 's9']])
    expect(ids(true)).toEqual([['arch', 'new', 'p1'], ['p2', 's9']])
    applyEvent(qc, { id: 4, actor, type: 'session.upsert', session: session({ id: 's9', state: 'working' }) })
    expect(ids(false)).toEqual([['new', 'p1'], ['p2']])
  })

  it('appends a new transcript item once and updates it by id', () => {
    const item = { id: 'i2', at: actor.at, kind: 'error' as const, message: 'x' }
    applyEvent(qc, { id: 1, actor, type: 'transcript.append', sessionId: 's1', item })
    applyEvent(qc, { id: 2, actor, type: 'transcript.update', sessionId: 's1', item: { ...item, message: 'y' } })
    const items = qc.getQueryData<TranscriptPage>(keys.transcript('s1'))!.items
    expect(items).toHaveLength(2)
    expect((items[1] as { message: string }).message).toBe('y')
  })
})

describe('StreamController connection', () => {
  let qc: QueryClient
  let tr: FakeTransport
  let ctl: StreamController
  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-16T12:00:00Z'))
    qc = new QueryClient()
    tr = new FakeTransport()
    ctl = new StreamController({ transport: tr, queryClient: qc, backoff: { baseMs: 1000, maxMs: 8000 } })
  })
  afterEach(() => {
    ctl.stop()
    vi.useRealTimers()
  })

  it('goes live on open', () => {
    ctl.start()
    tr.handlers!.onOpen()
    expect(ctl.getConnection().state).toBe('live')
  })

  it('retries with capped backoff and reports the next try time', () => {
    ctl.start()
    tr.handlers!.onOpen()
    const delays: number[] = []
    for (let i = 0; i < 6; i++) {
      tr.handlers!.onError('network')
      const c = ctl.getConnection()
      expect(c.state).toBe('reconnecting')
      if (c.state === 'reconnecting') delays.push(Date.parse(c.nextTryAt) - Date.now())
      vi.advanceTimersByTime(delays[delays.length - 1] ?? 0)
    }
    expect(delays).toEqual([1000, 2000, 4000, 8000, 8000, 8000])
    expect(tr.connects.length).toBe(7)
  })

  it('keeps the first offline time across attempts and resets after a live open', () => {
    ctl.start()
    tr.handlers!.onOpen()
    tr.handlers!.onError('network')
    const first = ctl.getConnection()
    vi.advanceTimersByTime(1000)
    tr.handlers!.onError('network')
    const second = ctl.getConnection()
    if (first.state !== 'reconnecting' || second.state !== 'reconnecting') throw new Error('state')
    expect(second.offlineSince).toBe(first.offlineSince)
    expect(second.attempt).toBe(2)
    vi.advanceTimersByTime(2000)
    tr.handlers!.onOpen()
    expect(ctl.getConnection().state).toBe('live')
    tr.handlers!.onError('network')
    const third = ctl.getConnection()
    if (third.state !== 'reconnecting') throw new Error('state')
    expect(third.attempt).toBe(1)
  })

  it('try now connects at once and resumes from the last cursor, not from a delta', () => {
    ctl.start()
    tr.handlers!.onOpen()
    tr.handlers!.onEvent(text(7, 'a'), '7')
    tr.handlers!.onEvent(text(8, 'b'), null)
    tr.handlers!.onError('network')
    const before = tr.connects.length
    ctl.tryNow()
    expect(tr.connects.length).toBe(before + 1)
    expect(tr.connects[tr.connects.length - 1]).toBe('7')
  })

  it('a reset starts again from now and reloads every snapshot once the new connection is open', async () => {
    const spy = vi.spyOn(qc, 'invalidateQueries')
    ctl.start()
    tr.handlers!.onOpen()
    expect(spy).toHaveBeenCalledTimes(1)
    tr.handlers!.onEvent(text(7, 'a'), '7')
    tr.handlers!.onReset()
    expect(spy).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(0)
    expect(tr.connects).toEqual([null, null])
    tr.handlers!.onOpen()
    expect(spy).toHaveBeenCalledTimes(2)
  })

  it('resets in a row back off', async () => {
    ctl.start()
    tr.handlers!.onOpen()
    tr.handlers!.onReset()
    await vi.advanceTimersByTimeAsync(0)
    tr.handlers!.onReset()
    await vi.advanceTimersByTimeAsync(500)
    expect(tr.connects.length).toBe(2)
    await vi.advanceTimersByTimeAsync(500)
    expect(tr.connects.length).toBe(3)
  })

  it('a failed renew of the session stream is tried again like the main one', async () => {
    const renew = vi.fn(async () => {
      throw new Error('down')
    })
    const c = new StreamController({ transport: tr, queryClient: qc, renew, backoff: { baseMs: 1000, maxMs: 8000 } })
    c.start()
    tr.handlers!.onOpen()
    c.watchSession('s1')
    const n = tr.sessionConnects.length
    tr.sessionHandlers!.onClose('paused')
    await vi.advanceTimersByTimeAsync(0)
    await vi.advanceTimersByTimeAsync(1000)
    expect(tr.sessionConnects.length).toBeGreaterThan(n)
    c.stop()
  })

  it('a stream paused for want of a renewal renews the login and reconnects', async () => {
    const renew = vi.fn(async () => {})
    const c = new StreamController({ transport: tr, queryClient: qc, renew })
    c.start()
    tr.handlers!.onOpen()
    tr.handlers!.onEvent(text(3, 'a'), '3')
    tr.handlers!.onClose('paused')
    await vi.advanceTimersByTimeAsync(0)
    expect(renew).toHaveBeenCalledOnce()
    expect(tr.connects).toEqual([null, '3'])
    c.stop()
  })

  it('an ended login is signed out; the page is kept and a later focus tries again', () => {
    ctl.start()
    tr.handlers!.onOpen()
    tr.handlers!.onClose('ended')
    expect(ctl.getConnection().state).toBe('signed_out')
    expect(tr.connects.length).toBe(1)
    window.dispatchEvent(new Event('focus'))
    expect(tr.connects.length).toBe(2)
  })

  it('a 401 from any request signs out and stops the retries', () => {
    ctl.start()
    tr.handlers!.onOpen()
    ctl.signedOut()
    expect(ctl.getConnection().state).toBe('signed_out')
  })

  it('the open session has its own stream and cursor', () => {
    ctl.start()
    const stop = ctl.watchSession('s1')
    tr.sessionHandlers!.onEvent(text(1, 'a'), '12')
    tr.sessionHandlers!.onError('network')
    vi.advanceTimersByTime(1000)
    expect(tr.sessionConnects).toEqual([null, '12'])
    stop()
  })

  it('renews the login before it runs out, when the server announces it and the page is visible', () => {
    const renew = vi.fn(async () => {})
    const c = new StreamController({ transport: tr, queryClient: qc, renew })
    c.start()
    tr.handlers!.onOpen()
    tr.handlers!.onSession(600)
    vi.advanceTimersByTime(539_000)
    expect(renew).not.toHaveBeenCalled()
    vi.advanceTimersByTime(2_000)
    expect(renew).toHaveBeenCalledOnce()
    c.stop()
  })

  it('a 401 means signed out and no retry', () => {
    ctl.start()
    tr.handlers!.onError('unauthenticated')
    expect(ctl.getConnection().state).toBe('signed_out')
    vi.advanceTimersByTime(60000)
    expect(tr.connects.length).toBe(1)
  })

  it('tells subscribers about every state change', () => {
    const seen: string[] = []
    ctl.subscribe(() => seen.push(ctl.getConnection().state))
    ctl.start()
    tr.handlers!.onOpen()
    tr.handlers!.onError('network')
    expect(seen).toEqual(['live', 'reconnecting'])
  })
})

describe('StreamController in e-paper', () => {
  let qc: QueryClient
  let tr: FakeTransport
  let ctl: StreamController
  const body = () => (qc.getQueryData<TranscriptPage>(keys.transcript('s1'))!.items[0] as { text: string }).text
  beforeEach(() => {
    vi.useFakeTimers()
    localStorage.clear()
    resetPrefsCache()
    qc = new QueryClient()
    qc.setQueryData(keys.transcript('s1'), page())
    tr = new FakeTransport()
    ctl = new StreamController({ transport: tr, queryClient: qc })
    ctl.start()
    tr.handlers!.onOpen()
  })
  afterEach(() => {
    ctl.stop()
    vi.useRealTimers()
    localStorage.clear()
    resetPrefsCache()
  })

  it('applies every event at once in the standard contrast', () => {
    tr.handlers!.onEvent(text(1, ' a'), null)
    expect(body()).toBe('Hello a')
  })

  it('holds ten events within 900 ms and applies them together after 1 s', () => {
    setPrefs({ contrast: 'epaper' })
    for (let i = 0; i < 10; i++) {
      tr.handlers!.onEvent(text(i + 1, '.'), null)
      vi.advanceTimersByTime(90)
    }
    expect(body()).toBe('Hello')
    vi.advanceTimersByTime(100)
    expect(body()).toBe('Hello..........')
  })
})
