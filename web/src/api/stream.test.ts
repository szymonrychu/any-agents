import { QueryClient } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { StreamHandlers, StreamTransport } from './client'
import { keys } from './keys'
import { StreamController } from './stream'
import type { Dashboard, ServerEvent, Session, TranscriptPage } from './types'

const actor = { kind: 'mcp', name: 'helper', at: '2026-12-16T12:00:00Z' }

function session(over: Partial<Session> = {}): Session {
  return {
    id: 's1', parentId: null, title: 'T', agent: 'implementor', state: 'working', startedBy: actor,
    createdAt: actor.at, updatedAt: actor.at, liveLine: null, queuePosition: null, waitingFor: null,
    childCount: 0, runningChildren: 0, archived: false, failure: null, repository: null, version: 1, ...over,
  }
}

function dashboard(): Dashboard {
  return {
    generatedAt: actor.at,
    counts: { working: 1, needs_you: 1 },
    queue: { waiting: 0, running: 1, limit: 2, reason: null, first: null },
    health: [],
    attention: [
      { id: 'a1', kind: 'answer_question', sessionId: 's2', title: 'Q', agent: 'x', since: actor.at, expiresAt: null, questionId: 'q', question: 'Q?' },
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
  connects: (number | null)[] = []
  closed = 0
  connect(last: number | null, h: StreamHandlers) {
    this.connects.push(last)
    this.handlers = h
    return { close: () => { this.closed++ } }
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
    ctl = new StreamController({ transport: tr, queryClient: qc, gapWaitMs: 200 })
  })
  afterEach(() => {
    ctl.stop()
    vi.useRealTimers()
  })
  const body = () => qc.getQueryData<TranscriptPage>(keys.transcript('s1'))!.items[0]

  it('applies events in order', () => {
    ctl.handleEvent(text(1, ' wor'))
    ctl.handleEvent(text(2, 'ld'))
    expect((body() as { text: string }).text).toBe('Hello world')
    expect(ctl.lastEventId).toBe(2)
  })

  it('ignores duplicates', () => {
    ctl.handleEvent(text(1, ' wor'))
    ctl.handleEvent(text(1, ' wor'))
    ctl.handleEvent(text(2, 'ld'))
    ctl.handleEvent(text(2, 'ld'))
    expect((body() as { text: string }).text).toBe('Hello world')
  })

  it('puts late arrivals back in order without a refetch', () => {
    const spy = vi.spyOn(qc, 'invalidateQueries')
    ctl.handleEvent(text(1, 'A'))
    ctl.handleEvent(text(3, 'C'))
    ctl.handleEvent(text(2, 'B'))
    expect((body() as { text: string }).text).toBe('HelloABC')
    vi.advanceTimersByTime(1000)
    expect(spy).not.toHaveBeenCalled()
  })

  it('refetches on a gap that does not close, and skips what the refetch covers', () => {
    const spy = vi.spyOn(qc, 'invalidateQueries')
    ctl.handleEvent(text(1, 'A'))
    ctl.handleEvent(text(5, 'E'))
    expect(spy).not.toHaveBeenCalled()
    vi.advanceTimersByTime(250)
    expect(spy).toHaveBeenCalledTimes(1)
    expect(ctl.lastEventId).toBe(5)
    ctl.handleEvent(text(3, 'C'))
    ctl.handleEvent(text(6, 'F'))
    expect((body() as { text: string }).text).toBe('HelloAF')
  })

  it('refetches on a resync event', () => {
    const spy = vi.spyOn(qc, 'invalidateQueries')
    ctl.handleEvent(text(1, 'A'))
    ctl.handleEvent({ id: 2, actor, type: 'resync', reason: 'too old' })
    expect(spy).toHaveBeenCalledTimes(1)
    expect(ctl.lastEventId).toBe(2)
  })

  it('removes a resolved attention item and says nothing for an unknown one', () => {
    ctl.handleEvent({ id: 1, actor, type: 'attention.resolved', itemId: 'a1' })
    ctl.handleEvent({ id: 2, actor, type: 'attention.resolved', itemId: 'nope' })
    expect(qc.getQueryData<Dashboard>(keys.dashboard)!.attention).toHaveLength(0)
  })

  it('keeps the dashboard counts in step with a session change', () => {
    qc.setQueryData(keys.sessions, [session()])
    ctl.handleEvent({ id: 1, actor, type: 'session.upsert', session: session({ state: 'needs_you', version: 2 }) })
    const d = qc.getQueryData<Dashboard>(keys.dashboard)!
    expect(d.counts.working).toBe(0)
    expect(d.counts.needs_you).toBe(2)
    expect(d.working).toHaveLength(0)
    expect(qc.getQueryData<Session>(keys.session('s1'))!.state).toBe('needs_you')
  })

  it('appends a new transcript item once and updates it by id', () => {
    const item = { id: 'i2', at: actor.at, kind: 'error' as const, message: 'x' }
    ctl.handleEvent({ id: 1, actor, type: 'transcript.append', sessionId: 's1', item })
    ctl.handleEvent({ id: 2, actor, type: 'transcript.update', sessionId: 's1', item: { ...item, message: 'y' } })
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

  it('try now connects at once and resumes from the last event id', () => {
    ctl.start()
    tr.handlers!.onOpen()
    ctl.handleEvent({ id: 7, actor, type: 'heartbeat' })
    tr.handlers!.onError('network')
    const before = tr.connects.length
    ctl.tryNow()
    expect(tr.connects.length).toBe(before + 1)
    expect(tr.connects[tr.connects.length - 1]).toBe(7)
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
