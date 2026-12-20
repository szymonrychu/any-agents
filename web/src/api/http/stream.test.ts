import { afterEach, describe, expect, it, vi } from 'vitest'
import type { StreamHandlers } from '../client'
import type { EventMappers } from './core'
import { setProject } from './tenants'
import { SseParser, createHttpTransport } from './stream'

const enc = new TextEncoder()

function sse(chunks: string[], keepOpen = false) {
  return new Response(
    new ReadableStream({
      start(c) {
        for (const x of chunks) c.enqueue(enc.encode(x))
        if (!keepOpen) c.close()
      },
    }),
    { status: 200, headers: { 'Content-Type': 'text/event-stream' } },
  )
}

function handlers() {
  const log: string[] = []
  const h: StreamHandlers = {
    onOpen: () => log.push('open'),
    onEvent: (e, cursor) => log.push(`event ${e.type} ${cursor}`),
    onReset: () => log.push('reset'),
    onClose: (r) => log.push(`close ${r}`),
    onSession: (n) => log.push(`session ${n}`),
    onError: (r, ms) => log.push(`error ${r}${ms ? ` ${ms}` : ''}`),
  }
  return { h, log }
}

const mappers: EventMappers = { 'attention.resolved': (d) => [{ type: 'attention.resolved', itemId: (d as { id: string }).id }] }
const settle = () => new Promise((r) => setTimeout(r, 0))

afterEach(() => {
  vi.unstubAllGlobals()
  setProject('')
})

describe('the event stream over HTTP', () => {
  it('resumes with Last-Event-ID and hands out each event with its cursor', async () => {
    const fetchMock = vi.fn(async () =>
      sse(['event: session\ndata: {"expires_in":600}\n\n', ': heartbeat\n\nid: 42\nevent: attention.resolved\nda', 'ta: {"id":"a1"}\n\n', 'id: 43\nevent: unknown.kind\ndata: {}\n\n']),
    )
    vi.stubGlobal('fetch', fetchMock)
    const { h, log } = handlers()
    createHttpTransport(mappers, {}).connect('41', h)
    await settle()
    expect(new Headers((fetchMock.mock.calls[0] as unknown as [string, RequestInit])[1].headers).get('Last-Event-ID')).toBe('41')
    expect(log.slice(0, 3)).toEqual(['open', 'session 600', 'event attention.resolved 42'])
    expect(log.at(-1)).toBe('error network')
  })

  it('a reset ends the stream and asks for a reload; a close says why', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => sse(['event: reset\ndata: {"reason":"cursor_too_old"}\n\n', 'event: session\ndata: {"expires_in":1}\n\n'])))
    const a = handlers()
    createHttpTransport(mappers, {}).connect('1', a.h)
    await settle()
    expect(a.log).toEqual(['open', 'reset'])

    vi.stubGlobal('fetch', vi.fn(async () => sse(['event: close\ndata: {"reason":"paused"}\n\n'])))
    const b = handlers()
    createHttpTransport(mappers, {}).connect(null, b.h)
    await settle()
    expect(b.log).toEqual(['open', 'close paused'])
  })

  it('the main stream asks for the chosen project only', async () => {
    const fetchMock = vi.fn<(url: string) => Promise<Response>>(async () => sse([': heartbeat\n\n'], true))
    vi.stubGlobal('fetch', fetchMock)
    setProject('trading')
    const { h } = handlers()
    const conn = createHttpTransport(mappers, {}).connect(null, h)
    await settle()
    conn.close()
    expect(fetchMock.mock.calls[0]![0]).toBe('/api/v1/events?project_id=trading')
  })

  it('401 is signed out, 503 carries Retry-After', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{"error":{"code":"unauthenticated","message":"x","retryable":false}}', { status: 401 })))
    const a = handlers()
    createHttpTransport(mappers, {}).connect(null, a.h)
    await settle()
    expect(a.log).toEqual(['error unauthenticated'])
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 503, headers: { 'Retry-After': '3' } })))
    const b = handlers()
    createHttpTransport(mappers, {}).connect(null, b.h)
    await settle()
    expect(b.log).toEqual(['error unavailable 3000'])
  })

  it('a silent connection is dropped by the heartbeat watchdog', async () => {
    vi.useFakeTimers()
    vi.stubGlobal('fetch', vi.fn(async () => sse([': heartbeat\n\n'], true)))
    const { h, log } = handlers()
    createHttpTransport(mappers, {}, 45_000).connect(null, h)
    await vi.advanceTimersByTimeAsync(10)
    expect(log).toEqual(['open'])
    await vi.advanceTimersByTimeAsync(46_000)
    expect(log).toEqual(['open', 'error network'])
    vi.useRealTimers()
  })

  it('the frame parser handles CRLF and multi-line data', () => {
    const p = new SseParser()
    expect(p.push('id: 1\r\nevent: x\r\ndata: a\r\ndata: b\r\n\r\n')).toEqual([{ id: '1', event: 'x', data: 'a\nb' }])
  })
})
