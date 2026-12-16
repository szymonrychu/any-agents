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
import { isApiError } from './types'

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
      const next = ev.session.subagents.length || !prev ? ev.session : { ...ev.session, subagents: prev.subagents }
      qc.setQueryData(keys.session(next.id), next)
      qc.setQueryData<Session[]>(keys.sessions, (l) => (l ? upsertBy(l, next, (s) => s.id === next.id) : l))
      patchDashboardForSession(qc, prev, next)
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
      patchTranscript(qc, ev.sessionId, (items) => {
        const it = ev.item
        // the line the person just sent is replaced by the one the server stored
        const rest = it.kind === 'person_message' ? items.filter((i) => !(i.kind === 'person_message' && i.id.startsWith('pending-') && i.text === it.text)) : items
        return upsertBy(rest, it, (i) => i.id === it.id)
      })
      return
    case 'transcript.update':
      patchTranscript(qc, ev.sessionId, (items) => items.map((i) => (i.id === ev.item.id ? ev.item : i)))
      return
    case 'transcript.text':
      patchTranscript(qc, ev.sessionId, (items) =>
        items.some((i) => i.id === ev.itemId)
          ? items.map((i) => (i.id === ev.itemId && i.kind === 'agent_text' ? { ...i, text: i.text + ev.append, streaming: ev.streaming } : i))
          : [...items, { id: ev.itemId, at: new Date().toISOString(), kind: 'agent_text', text: ev.append, streaming: ev.streaming }],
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
    case 'health.part':
      qc.setQueryData<Dashboard>(keys.dashboard, (d) => (d ? { ...d, health: upsertBy(d.health, ev.part, (h) => h.name === ev.part.name) } : d))
      return
    case 'refresh':
      void qc.invalidateQueries({ queryKey: keys.dashboard })
      return
    case 'transcript.tool_result':
      patchTranscript(qc, ev.sessionId, (items) =>
        items.map((i) => (i.kind === 'tool_call' && i.callId === ev.callId ? { ...i, output: ev.output, state: ev.failed ? 'failed' : 'done', endedAt: ev.at } : i)),
      )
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
  /** renews the login (GET /auth/session); called while the page is visible, before the login runs out */
  renew?: () => Promise<unknown>
}

type Listener = () => void
type FailReason = 'network' | 'unauthenticated' | 'unavailable'

const RENEW_LEAD_MS = 60_000

/** One resumable connection: cursor, backoff and the retry timer. The controller owns two. */
class Channel {
  private cursor: string | null = null
  private conn: { close(): void } | null = null
  private retryTimer: ReturnType<typeof setTimeout> | null = null
  attempt = 0
  running = false

  constructor(
    private readonly connect: (after: string | null, h: StreamHandlers) => { close(): void },
    private readonly backoff: { baseMs: number; maxMs: number },
    private readonly handlers: Omit<StreamHandlers, 'onEvent' | 'onReset' | 'onError'> & {
      onEvent(ev: ServerEvent): void
      onFailed(reason: FailReason, delayMs: number): void
      onReset(): void
    },
  ) {}

  get position(): string | null {
    return this.cursor
  }

  start() {
    this.running = true
    this.open()
  }

  stop() {
    this.running = false
    this.halt()
  }

  private shut() {
    this.conn?.close()
    this.conn = null
  }

  /** Drops the connection and the pending retry but stays startable by open(). */
  halt() {
    this.shut()
    if (this.retryTimer) clearTimeout(this.retryTimer)
    this.retryTimer = null
  }

  open() {
    if (!this.running) return
    if (this.retryTimer) clearTimeout(this.retryTimer)
    this.retryTimer = null
    this.shut()
    this.conn = this.connect(this.cursor, {
      onOpen: () => {
        this.attempt = 0
        this.handlers.onOpen()
      },
      onEvent: (ev, cursor) => {
        if (cursor !== null) this.cursor = cursor
        this.handlers.onEvent(ev)
      },
      onReset: () => {
        this.cursor = null
        this.handlers.onReset()
        this.open()
      },
      onClose: (reason) => {
        this.shut()
        this.handlers.onClose(reason)
      },
      onSession: (n) => this.handlers.onSession(n),
      onError: (reason, retryAfterMs) => this.fail(reason, retryAfterMs ?? 0),
    })
  }

  fail(reason: FailReason, retryAfterMs = 0) {
    this.shut()
    if (reason === 'unauthenticated') {
      this.handlers.onFailed(reason, 0)
      return
    }
    this.attempt += 1
    const { baseMs, maxMs } = this.backoff
    const delay = Math.max(retryAfterMs, Math.min(maxMs, baseMs * 2 ** (this.attempt - 1)))
    this.handlers.onFailed(reason, delay)
    if (this.running) this.retryTimer = setTimeout(() => this.open(), delay)
  }
}

/**
 * Puts the server events in order into the query cache and owns the connection state and the
 * reconnect loop: the one event stream of the page, the stream of the open session, and the
 * renewal of the login the server announces. Transport independent.
 */
export class StreamController {
  private readonly qc: QueryClient
  private readonly transport: StreamTransport
  private readonly renew: () => Promise<unknown>
  private readonly backoff: { baseMs: number; maxMs: number }
  private main: Channel
  private session: { id: string; channel: Channel } | null = null
  private offlineSince: string | null = null
  private state: ConnectionState
  private listeners = new Set<Listener>()
  private running = false
  private renewTimer: ReturnType<typeof setTimeout> | null = null
  private renewing = false

  constructor(o: StreamControllerOptions) {
    this.transport = o.transport
    this.qc = o.queryClient
    this.renew = o.renew ?? (() => Promise.resolve())
    this.backoff = o.backoff ?? { baseMs: 1000, maxMs: 30000 }
    this.state = { state: 'live', since: new Date().toISOString() }
    this.main = new Channel((after, h) => this.transport.connect(after, h), this.backoff, {
      onOpen: () => this.opened(),
      onEvent: (ev) => applyEvent(this.qc, ev),
      onReset: () => void this.qc.invalidateQueries(),
      onClose: (reason) => this.closed(reason),
      onSession: (n) => this.scheduleRenew(n),
      onFailed: (reason, delay) => this.failed(reason, delay),
    })
  }

  get cursor(): string | null {
    return this.main.position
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
    this.main.start()
    document.addEventListener('visibilitychange', this.onVisible)
    window.addEventListener('focus', this.onVisible)
  }

  stop(): void {
    this.running = false
    this.main.stop()
    this.session?.channel.stop()
    this.session = null
    if (this.renewTimer) clearTimeout(this.renewTimer)
    this.renewTimer = null
    document.removeEventListener('visibilitychange', this.onVisible)
    window.removeEventListener('focus', this.onVisible)
  }

  /** "Try now": skip the wait and connect at once. */
  tryNow(): void {
    if (!this.running) return
    this.main.open()
  }

  /** A request found the login over. The page stays; the person is asked to sign in again. */
  signedOut(): void {
    if (this.state.state === 'signed_out') return
    this.main.halt()
    this.session?.channel.halt()
    this.set({ state: 'signed_out', since: new Date().toISOString() })
  }

  /** Streams the open session; returns what stops it. Only one session is open at a time. */
  watchSession(id: string): () => void {
    const connect = this.transport.connectSession
    if (!connect || !this.running) return () => {}
    this.session?.channel.stop()
    const channel = new Channel((after, h) => connect.call(this.transport, id, after, h), this.backoff, {
      onOpen: () => {},
      onEvent: (ev) => applyEvent(this.qc, ev),
      onReset: () => {
        void this.qc.invalidateQueries({ queryKey: keys.transcript(id) })
        void this.qc.invalidateQueries({ queryKey: keys.session(id) })
      },
      onClose: (reason) => {
        if (reason !== 'paused') this.closed(reason)
        else void this.renewThen(() => channel.open())
      },
      onSession: () => {},
      onFailed: (reason) => {
        if (reason === 'unauthenticated') this.signedOut()
      },
    })
    const mine = { id, channel }
    this.session = mine
    channel.start()
    return () => {
      channel.stop()
      if (this.session === mine) this.session = null
    }
  }

  private opened() {
    const wasDown = this.offlineSince !== null || this.state.state !== 'live'
    this.offlineSince = null
    this.set({ state: 'live', since: new Date().toISOString() })
    if (wasDown) void this.qc.invalidateQueries()
  }

  private failed(reason: FailReason, delayMs: number) {
    if (reason === 'unauthenticated') {
      this.set({ state: 'signed_out', since: new Date().toISOString() })
      return
    }
    this.offlineSince ??= new Date().toISOString()
    this.set({
      state: 'reconnecting',
      offlineSince: this.offlineSince,
      nextTryAt: new Date(Date.now() + delayMs).toISOString(),
      attempt: this.main.attempt,
    })
  }

  private closed(reason: 'paused' | 'ended' | 'forbidden') {
    const since = new Date().toISOString()
    if (reason === 'ended') this.set({ state: 'signed_out', since })
    else if (reason === 'forbidden') this.set({ state: 'forbidden', since })
    else void this.renewThen(() => this.main.open())
  }

  /** The server paused the stream because nobody renewed the login: renew, then go on. */
  private async renewThen(go: () => void) {
    try {
      await this.renew()
      go()
    } catch (e) {
      this.main.fail(isApiError(e) && e.code === 'unauthenticated' ? 'unauthenticated' : 'unavailable', isApiError(e) ? (e.retryAfterMs ?? 0) : 0)
    }
  }

  private scheduleRenew(expiresIn: number) {
    if (this.renewTimer) clearTimeout(this.renewTimer)
    this.renewTimer = null
    if (expiresIn <= 0) return
    const ms = expiresIn * 1000
    this.renewTimer = setTimeout(() => this.renewDue(), Math.max(ms - RENEW_LEAD_MS, ms / 2))
  }

  /** Only a visible page renews: an open stream is not use. */
  private renewDue() {
    this.renewTimer = null
    if (document.visibilityState !== 'visible') {
      this.renewWhenVisible = true
      return
    }
    void this.doRenew()
  }
  private renewWhenVisible = false

  private async doRenew() {
    if (this.renewing) return
    this.renewing = true
    try {
      await this.renew()
    } catch {
      // a 401 reaches the page through the sign-out signal; anything else is tried again by the next announcement
    } finally {
      this.renewing = false
    }
  }

  private onVisible = () => {
    if (document.visibilityState !== 'visible') return
    if (this.renewWhenVisible) {
      this.renewWhenVisible = false
      void this.doRenew()
    }
    if (this.state.state === 'signed_out') this.main.open()
  }
}
