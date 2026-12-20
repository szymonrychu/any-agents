import type { StreamHandlers, StreamTransport } from '../client'
import type { ServerEvent, Actor } from '../types'
import { getProject } from './tenants'
import { errorFromResponse, handleUnauthorized, markSignedIn, wasSignedIn, type EventMappers } from './core'

export interface SseFrame {
  id: string | null
  event: string
  data: string
}

/** Splits a byte stream into frames. A comment line is a frame with the event "" and its text as data. */
export class SseParser {
  private buf = ''
  private frame: { id: string | null; event: string; data: string[] } = { id: null, event: 'message', data: [] }

  push(chunk: string): SseFrame[] {
    this.buf += chunk
    const out: SseFrame[] = []
    let at: number
    while ((at = this.buf.search(/\r\n|\r(?!$)|\n/)) !== -1) {
      const line = this.buf.slice(0, at)
      this.buf = this.buf.slice(at).replace(/^(\r\n|\r|\n)/, '')
      if (line === '') {
        if (this.frame.data.length) out.push({ id: this.frame.id, event: this.frame.event, data: this.frame.data.join('\n') })
        this.frame = { id: this.frame.id, event: 'message', data: [] }
      } else if (line.startsWith(':')) {
        out.push({ id: null, event: '', data: line.slice(1).trim() })
      } else {
        const c = line.indexOf(':')
        const field = c === -1 ? line : line.slice(0, c)
        const value = c === -1 ? '' : line.slice(c + 1).replace(/^ /, '')
        if (field === 'id') this.frame.id = value
        else if (field === 'event') this.frame.event = value
        else if (field === 'data') this.frame.data.push(value)
      }
    }
    return out
  }
}

/** The server sends a comment every 15 s; three missed ones mean the connection is dead. */
export const WATCHDOG_MS = 45_000

const SYSTEM: Actor = { kind: 'system', name: 'server', at: '' }

function open(url: string, after: string | null, handlers: StreamHandlers, mappers: EventMappers, ctx: { sessionId?: string }, watchdogMs: number) {
  const abort = new AbortController()
  let finished = false
  let seq = 0
  let dog: ReturnType<typeof setTimeout> | null = null
  const end = () => {
    finished = true
    if (dog) clearTimeout(dog)
    abort.abort()
  }
  const bark = () => {
    if (dog) clearTimeout(dog)
    dog = setTimeout(() => {
      if (finished) return
      end()
      handlers.onError('network')
    }, watchdogMs)
  }
  const fail = (reason: 'network' | 'unauthenticated' | 'unavailable', retryAfterMs?: number | null) => {
    if (finished) return
    end()
    handlers.onError(reason, retryAfterMs)
  }

  const dispatch = (f: SseFrame) => {
    if (f.event === '') return
    let data: unknown
    try {
      data = JSON.parse(f.data)
    } catch {
      return
    }
    switch (f.event) {
      case 'session':
        handlers.onSession(Number((data as { expires_in?: number }).expires_in ?? 0))
        return
      case 'reset':
        end()
        handlers.onReset()
        return
      case 'close': {
        const reason = (data as { reason?: string }).reason
        end()
        handlers.onClose(reason === 'ended' || reason === 'forbidden' ? reason : 'paused')
        return
      }
    }
    const map = mappers[f.event]
    if (map) {
      for (const input of map(data, ctx)) {
        handlers.onEvent({ ...input, id: ++seq, actor: { ...SYSTEM, at: new Date().toISOString() } } as ServerEvent, f.id)
      }
    }
    if (f.event === 'end') fail('network')
  }

  void (async () => {
    try {
      const headers: Record<string, string> = { Accept: 'text/event-stream' }
      if (after !== null) headers['Last-Event-ID'] = after
      const res = await fetch(url, { headers, credentials: 'same-origin', signal: abort.signal })
      if (res.ok) markSignedIn()
      if (!res.ok || !res.body) {
        const err = await errorFromResponse(res)
        if (res.status === 401 && (handleUnauthorized() || !wasSignedIn())) return
        fail(err.code === 'unauthenticated' ? 'unauthenticated' : err.code === 'unavailable' ? 'unavailable' : 'network', err.retryAfterMs)
        return
      }
      handlers.onOpen()
      bark()
      const reader = res.body.getReader()
      const text = new TextDecoder()
      const parser = new SseParser()
      for (;;) {
        const { value, done } = await reader.read()
        if (done) break
        bark()
        for (const f of parser.push(text.decode(value, { stream: true }))) {
          if (finished) return
          dispatch(f)
        }
      }
      fail('network')
    } catch {
      fail('network')
    }
  })()

  return { close: end }
}

/** The real transport: streaming fetch, so Last-Event-ID, 401 and 503 are seen as they are. */
export function createHttpTransport(events: EventMappers, sessionEvents: EventMappers, watchdogMs = WATCHDOG_MS): StreamTransport {
  return {
    connect: (after, h) => open(`/api/v1/events${getProject() ? `?project_id=${encodeURIComponent(getProject())}` : ''}`, after, h, events, {}, watchdogMs),
    connectSession: (id, after, h) => open(`/api/v1/sessions/${encodeURIComponent(id)}/stream`, after, h, sessionEvents, { sessionId: id }, watchdogMs),
  }
}
