import type { QueryClient } from '@tanstack/react-query'
import type { StreamHandlers, StreamTransport } from './client'
import { keys } from './keys'
import type {
  AttentionItem,
  ConfigObject,
  ConfigObjectSummary,
  ConnectionState,
  Dashboard,
  Review,
  Schedule,
  ServerEvent,
  Session,
  TranscriptItem,
  TranscriptPage,
  TriggerRun,
  Webhook,
} from './types'

// ---------- cache writes (transport independent) ----------

function upsertBy<T>(list: T[], item: T, same: (a: T) => boolean): T[] {
  const i = list.findIndex(same)
  if (i === -1) return [...list, item]
  const next = list.slice()
  next[i] = item
  return next
}

function patchDashboardForSession(qc: QueryClient, prev: Session | undefined, next: Session | null, removedId?: string) {
  const dash = qc.getQueryData<Dashboard>(keys.dashboard)
  if (!dash) return
  const id = next?.id ?? removedId!
  const counts = { ...dash.counts }
  if (prev && !prev.archived) counts[prev.state] = Math.max(0, (counts[prev.state] ?? 0) - 1)
  if (next && !next.archived) counts[next.state] = (counts[next.state] ?? 0) + 1
  if (!prev && next) {
    // unknown before: counts may be off, let the server say
    void qc.invalidateQueries({ queryKey: keys.dashboard })
  }
  let working = dash.working.filter((s) => s.id !== id)
  if (next && next.state === 'working' && !next.archived) working = upsertBy(dash.working, next, (s) => s.id === id)
  let finished = dash.finished.sessions.filter((s) => s.id !== id)
  if (next && next.state === 'done' && !next.archived && next.updatedAt >= dash.finished.since) {
    finished = upsertBy(dash.finished.sessions, next, (s) => s.id === id)
  }
  qc.setQueryData<Dashboard>(keys.dashboard, { ...dash, counts, working, finished: { ...dash.finished, sessions: finished } })
}

function patchTranscript(qc: QueryClient, sessionId: string, fn: (items: TranscriptItem[]) => TranscriptItem[]) {
  qc.setQueryData<TranscriptPage>(keys.transcript(sessionId), (page) => (page ? { ...page, items: fn(page.items) } : page))
}

function toSummary(o: ConfigObject): ConfigObjectSummary {
  const { object: _o, yaml: _y, ...rest } = o
  void _o
  void _y
  return rest
}

function patchRuns(qc: QueryClient, run: TriggerRun) {
  const key = run.triggerKind === 'webhook' ? keys.webhookRuns(run.triggerId) : keys.scheduleRuns(run.triggerId)
  qc.setQueryData<TriggerRun[]>(key, (runs) => (runs ? upsertBy(runs, run, (r) => r.id === run.id).sort((a, b) => b.at.localeCompare(a.at)) : runs))
  if (run.triggerKind === 'webhook') {
    qc.setQueryData<Webhook[]>(keys.webhooks, (l) => l?.map((w) => (w.id === run.triggerId ? { ...w, lastRun: run } : w)))
    qc.setQueryData<Webhook>(keys.webhook(run.triggerId), (w) => (w ? { ...w, lastRun: run } : w))
  } else {
    qc.setQueryData<Schedule[]>(keys.schedules, (l) => l?.map((w) => (w.id === run.triggerId ? { ...w, lastRun: run } : w)))
    qc.setQueryData<Schedule>(keys.schedule(run.triggerId), (w) => (w ? { ...w, lastRun: run } : w))
  }
}

/** Writes one event into the query cache. Unknown event types are ignored. */
export function applyEvent(qc: QueryClient, ev: ServerEvent): void {
  switch (ev.type) {
    case 'session.upsert': {
      const prev =
        qc.getQueryData<Session>(keys.session(ev.session.id)) ??
        qc.getQueryData<Session[]>(keys.sessions)?.find((s) => s.id === ev.session.id)
      qc.setQueryData(keys.session(ev.session.id), ev.session)
      qc.setQueryData<Session[]>(keys.sessions, (l) => (l ? upsertBy(l, ev.session, (s) => s.id === ev.session.id) : l))
      patchDashboardForSession(qc, prev, ev.session)
      return
    }
    case 'session.removed': {
      const prev = qc.getQueryData<Session[]>(keys.sessions)?.find((s) => s.id === ev.sessionId)
      qc.setQueryData<Session[]>(keys.sessions, (l) => l?.filter((s) => s.id !== ev.sessionId))
      qc.removeQueries({ queryKey: keys.session(ev.sessionId) })
      patchDashboardForSession(qc, prev, null, ev.sessionId)
      return
    }
    case 'transcript.append':
      patchTranscript(qc, ev.sessionId, (items) => upsertBy(items, ev.item, (i) => i.id === ev.item.id))
      return
    case 'transcript.update':
      patchTranscript(qc, ev.sessionId, (items) => items.map((i) => (i.id === ev.item.id ? ev.item : i)))
      return
    case 'transcript.text':
      patchTranscript(qc, ev.sessionId, (items) =>
        items.map((i) => (i.id === ev.itemId && i.kind === 'agent_text' ? { ...i, text: i.text + ev.append, streaming: ev.streaming } : i)),
      )
      return
    case 'attention.upsert':
      qc.setQueryData<Dashboard>(keys.dashboard, (d) =>
        d ? { ...d, attention: upsertBy<AttentionItem>(d.attention, ev.item, (a) => a.id === ev.item.id).sort((a, b) => a.since.localeCompare(b.since)) } : d,
      )
      return
    case 'attention.resolved':
      qc.setQueryData<Dashboard>(keys.dashboard, (d) => (d ? { ...d, attention: d.attention.filter((a) => a.id !== ev.itemId) } : d))
      return
    case 'queue.update':
      qc.setQueryData<Dashboard>(keys.dashboard, (d) => (d ? { ...d, queue: ev.queue } : d))
      return
    case 'health.update':
      qc.setQueryData<Dashboard>(keys.dashboard, (d) => (d ? { ...d, health: ev.parts } : d))
      return
    case 'changeset.update':
      qc.setQueryData(keys.changeSet(ev.changeSet.sessionId), ev.changeSet)
      return
    case 'review.update':
      qc.setQueryData<Review>(keys.review(ev.review.sessionId), ev.review)
      return
    case 'config.upsert': {
      const o = ev.object
      qc.setQueryData(keys.configObject(o.kind, o.name), o)
      const list = qc.getQueryData<ConfigObjectSummary[]>(keys.configObjects(o.kind))
      if (list) {
        if (!list.some((x) => x.name === o.name)) void qc.invalidateQueries({ queryKey: keys.configKinds })
        qc.setQueryData(keys.configObjects(o.kind), upsertBy(list, toSummary(o), (x) => x.name === o.name))
      }
      return
    }
    case 'config.removed':
      qc.setQueryData<ConfigObjectSummary[]>(keys.configObjects(ev.kind), (l) => l?.filter((x) => x.name !== ev.name))
      qc.removeQueries({ queryKey: keys.configObject(ev.kind, ev.name) })
      void qc.invalidateQueries({ queryKey: keys.configKinds })
      return
    case 'webhook.upsert':
      qc.setQueryData(keys.webhook(ev.webhook.id), ev.webhook)
      qc.setQueryData<Webhook[]>(keys.webhooks, (l) => (l ? upsertBy(l, ev.webhook, (w) => w.id === ev.webhook.id) : l))
      return
    case 'webhook.removed':
      qc.setQueryData<Webhook[]>(keys.webhooks, (l) => l?.filter((w) => w.id !== ev.webhookId))
      qc.removeQueries({ queryKey: keys.webhook(ev.webhookId) })
      return
    case 'schedule.upsert':
      qc.setQueryData(keys.schedule(ev.schedule.id), ev.schedule)
      qc.setQueryData<Schedule[]>(keys.schedules, (l) => (l ? upsertBy(l, ev.schedule, (w) => w.id === ev.schedule.id) : l))
      return
    case 'schedule.removed':
      qc.setQueryData<Schedule[]>(keys.schedules, (l) => l?.filter((w) => w.id !== ev.scheduleId))
      qc.removeQueries({ queryKey: keys.schedule(ev.scheduleId) })
      return
    case 'run.append':
      patchRuns(qc, ev.run)
      return
    case 'resync':
    case 'heartbeat':
      return
    default:
      return
  }
}

// ---------- controller ----------

export interface StreamControllerOptions {
  transport: StreamTransport
  queryClient: QueryClient
  /** reconnect delay doubles from baseMs up to maxMs */
  backoff?: { baseMs: number; maxMs: number }
  /** how long a missing event id may be awaited before everything is refetched */
  gapWaitMs?: number
}

type Listener = () => void

/**
 * Merges the server events in order into the query cache, owns the connection
 * state and the reconnect loop. Transport independent.
 */
export class StreamController {
  private readonly opts: Required<Omit<StreamControllerOptions, 'transport' | 'queryClient'>>
  private readonly transport: StreamTransport
  private readonly qc: QueryClient
  private last: number | null = null
  private pending = new Map<number, ServerEvent>()
  private gapTimer: ReturnType<typeof setTimeout> | null = null
  private retryTimer: ReturnType<typeof setTimeout> | null = null
  private conn: { close(): void } | null = null
  private attempt = 0
  private offlineSince: string | null = null
  private state: ConnectionState
  private listeners = new Set<Listener>()
  private running = false

  constructor(o: StreamControllerOptions) {
    this.transport = o.transport
    this.qc = o.queryClient
    this.opts = { backoff: o.backoff ?? { baseMs: 1000, maxMs: 30000 }, gapWaitMs: o.gapWaitMs ?? 300 }
    this.state = { state: 'live', since: new Date().toISOString() }
  }

  get lastEventId(): number | null {
    return this.last
  }

  getConnection = (): ConnectionState => this.state

  subscribe = (fn: Listener): (() => void) => {
    this.listeners.add(fn)
    return () => this.listeners.delete(fn)
  }

  private set(next: ConnectionState) {
    this.state = next
    for (const l of this.listeners) l()
  }

  start(): void {
    if (this.running) return
    this.running = true
    this.open()
  }

  stop(): void {
    this.running = false
    this.conn?.close()
    this.conn = null
    if (this.gapTimer) clearTimeout(this.gapTimer)
    if (this.retryTimer) clearTimeout(this.retryTimer)
    this.gapTimer = this.retryTimer = null
  }

  /** "Try now": skip the wait and connect at once. */
  tryNow(): void {
    if (!this.running) return
    if (this.retryTimer) clearTimeout(this.retryTimer)
    this.retryTimer = null
    this.open()
  }

  private open() {
    this.conn?.close()
    const handlers: StreamHandlers = {
      onOpen: () => {
        const wasDown = this.offlineSince !== null
        this.attempt = 0
        this.offlineSince = null
        this.set({ state: 'live', since: new Date().toISOString() })
        if (wasDown) void this.qc.refetchQueries({ predicate: (q) => q.state.status === 'error' })
      },
      onEvent: (e) => this.handleEvent(e),
      onError: (reason) => this.failed(reason),
    }
    this.conn = this.transport.connect(this.last, handlers)
  }

  private failed(reason: 'network' | 'unauthenticated') {
    this.conn?.close()
    this.conn = null
    if (reason === 'unauthenticated') {
      this.set({ state: 'signed_out', since: new Date().toISOString() })
      return
    }
    this.attempt += 1
    this.offlineSince ??= new Date().toISOString()
    const { baseMs, maxMs } = this.opts.backoff
    const delay = Math.min(maxMs, baseMs * 2 ** (this.attempt - 1))
    this.set({
      state: 'reconnecting',
      offlineSince: this.offlineSince,
      nextTryAt: new Date(Date.now() + delay).toISOString(),
      attempt: this.attempt,
    })
    if (this.retryTimer) clearTimeout(this.retryTimer)
    if (this.running) {
      this.retryTimer = setTimeout(() => {
        this.retryTimer = null
        this.open()
      }, delay)
    }
  }

  /** Entry point for every server event. */
  handleEvent(ev: ServerEvent): void {
    if (ev.type === 'resync') {
      this.resync(ev.id)
      return
    }
    if (this.last !== null && ev.id <= this.last) return
    if (this.last !== null && ev.id > this.last + 1) {
      this.pending.set(ev.id, ev)
      this.gapTimer ??= setTimeout(() => this.gapExpired(), this.opts.gapWaitMs)
      return
    }
    this.apply(ev)
    this.drain()
  }

  private apply(ev: ServerEvent) {
    this.last = ev.id
    applyEvent(this.qc, ev)
  }

  private drain() {
    while (this.last !== null) {
      const next = this.pending.get(this.last + 1)
      if (!next) break
      this.pending.delete(next.id)
      this.apply(next)
    }
    for (const id of this.pending.keys()) if (this.last !== null && id <= this.last) this.pending.delete(id)
    if (this.pending.size === 0 && this.gapTimer) {
      clearTimeout(this.gapTimer)
      this.gapTimer = null
    }
  }

  private gapExpired() {
    this.gapTimer = null
    const top = Math.max(this.last ?? 0, ...this.pending.keys())
    this.resync(top)
  }

  private resync(upTo: number) {
    this.pending.clear()
    if (this.gapTimer) clearTimeout(this.gapTimer)
    this.gapTimer = null
    this.last = Math.max(this.last ?? 0, upTo)
    void this.qc.invalidateQueries()
  }
}
