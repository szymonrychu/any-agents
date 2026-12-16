import type { StreamHandlers, StreamTransport } from './client'
import type { ServerEvent } from './types'

/**
 * The real transport: one EventSource per page on /api/events, resumable by id.
 * EventSource cannot set Last-Event-ID on our own reconnect, so the id goes in the query.
 * The browser's own retry is switched off (we close on the first error); the StreamController owns the backoff.
 */
export function createEventSourceTransport(base = '/api'): StreamTransport {
  return {
    connect(lastEventId, handlers: StreamHandlers) {
      const url = `${base}/events${lastEventId === null ? '' : `?last_event_id=${lastEventId}`}`
      const es = new EventSource(url, { withCredentials: true })
      let closed = false
      es.onopen = () => {
        if (!closed) handlers.onOpen()
      }
      es.onmessage = (m: MessageEvent<string>) => {
        if (closed) return
        try {
          const ev = JSON.parse(m.data) as ServerEvent
          if (typeof ev.id === 'number') handlers.onEvent(ev)
        } catch {
          // a malformed frame is skipped; the id gap logic repairs the cache if it mattered
        }
      }
      es.onerror = () => {
        if (closed) return
        closed = true
        es.close()
        // EventSource does not say why. A 401 is JSON on /api/me, so ask.
        fetch(`${base}/me`, { credentials: 'same-origin' })
          .then((r) => handlers.onError(r.status === 401 ? 'unauthenticated' : 'network'))
          .catch(() => handlers.onError('network'))
      }
      return {
        close: () => {
          closed = true
          es.close()
        },
      }
    },
  }
}
