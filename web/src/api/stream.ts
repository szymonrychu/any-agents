import { notifyManager, type InfiniteData, type QueryClient } from '@tanstack/react-query'
import { isEpaper } from '@/theme/useEpaper'
import type { StreamHandlers, StreamTransport } from './client'
import { keys } from './keys'
import type {
  AttentionItem,
  ChangeSet,
  ConnectionState,
  Dashboard,
  Review,
  Delivery,
  PastPage,
  Schedule,
  ServerEvent,
  Session,
  TranscriptItem,
  TranscriptPage,
  Webhook,
} from './types'
import { isApiError, normalizeState } from './types'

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
  // The server counts a stopped session with the idle ones, as done
  const bucket = (s: Session) => (s.state === 'stopped' ? 'done' : s.state)
  if (prev && !prev.archived) counts[bucket(prev)] = Math.max(0, (counts[bucket(prev)] ?? 0) - 1)
  if (next && !next.archived) counts[bucket(next)] = (counts[bucket(next)] ?? 0) + 1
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


function patchDelivery(qc: QueryClient, d: Delivery) {
  qc.setQueryData<Delivery[]>(keys.deliveries(d.webhook), (l) => (l ? upsertBy(l, d, (x) => x.id === d.id).sort((a, b) => b.receivedAt.localeCompare(a.receivedAt)) : l))
  const ref = { id: d.id, at: d.receivedAt, outcome: d.outcome }
  qc.setQueryData<Webhook[]>(keys.webhooks, (l) => l?.map((w) => (w.name === d.webhook ? { ...w, lastDelivery: ref } : w)))
  qc.setQueryData<Webhook>(keys.webhook(d.webhook), (w) => (w ? { ...w, lastDelivery: ref } : w))
}

function patchPast(qc: QueryClient, s: Session) {
  if (s.parentId) return
  const finished = ['done', 'stopped', 'failed'].includes(normalizeState(s.state))
  for (const [key, data] of qc.getQueriesData<InfiniteData<PastPage>>({ queryKey: keys.pastSessionsRoot })) {
    if (!data) continue
    const pages = data.pages.map((p) => ({ ...p, sessions: p.sessions.filter((x) => x.id !== s.id) }))
    if (finished && (key[1] === true || !s.archived) && pages[0]) pages[0] = { ...pages[0], sessions: [s, ...pages[0].sessions] }
    qc.setQueryData<InfiniteData<PastPage>>(key, { ...data, pages })
  }
}

/** Writes one event into the query cache. Unknown event types are ignored. */
export function applyEvent(qc: QueryClient, ev: ServerEvent): void {
  switch (ev.type) {
    case 'session.upsert': {
      const prev =
        qc.getQueryData<Session>(keys.session(ev.session.id)) ??
        qc.getQueryData<Session[]>(keys.sessions)?.find((s) => s.id === ev.session.id)
      const next = !prev ? ev.session : { ...ev.session, subagents: ev.session.subagents.length ? ev.session.subagents : prev.subagents, rooms: ev.session.rooms ?? prev.rooms, trigger: ev.session.trigger ?? prev.trigger }
      qc.setQueryData(keys.session(next.id), next)
      qc.setQueryData<Session[]>(keys.sessions, (l) => (l ? upsertBy(l, next, (s) => s.id === next.id) : l))
      patchPast(qc, next)
      patchDashboardForSession(qc, prev, next)
      return
    }
    case 'session.removed': {
      const prev = qc.getQueryData<Session[]>(keys.sessions)?.find((s) => s.id === ev.sessionId)
      qc.setQueryData<Session[]>(keys.sessions, (l) => l?.filter((s) => s.id !== ev.sessionId))
      qc.setQueriesData<InfiniteData<PastPage>>({ queryKey: keys.pastSessionsRoot }, (d) =>
        d && { ...d, pages: d.pages.map((p) => ({ ...p, sessions: p.sessions.filter((s) => s.id !== ev.sessionId) })) },
      )
      // An open page keeps what it shows and learns from the 404 that the session is gone
      void qc.invalidateQueries({ queryKey: keys.session(ev.sessionId) })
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
      void qc.invalidateQueries({ queryKey: keys.agents })
      return
    case 'health.part':
      qc.setQueryData<Dashboard>(keys.dashboard, (d) => (d ? { ...d, health: upsertBy(d.health, ev.part, (h) => h.name === ev.part.name) } : d))
      return
    case 'refresh':
      void qc.invalidateQueries({ queryKey: keys.dashboard })
      void qc.invalidateQueries({ queryKey: keys.agents })
      return
    case 'transcript.tool_result':
      patchTranscript(qc, ev.sessionId, (items) =>
        items.map((i) => (i.kind === 'tool_call' && i.callId === ev.callId ? { ...i, output: ev.output, state: !ev.failed ? 'done' : ev.output === 'interrupted' ? 'stopped' : 'failed', endedAt: ev.at } : i)),
      )
      return
    case 'health.update':
      qc.setQueryData<Dashboard>(keys.dashboard, (d) => (d ? { ...d, health: ev.parts } : d))
      return
    case 'changeset.update':
      qc.setQueryData(keys.change(ev.changeSet.id), ev.changeSet)
      qc.setQueryData<ChangeSet[]>(keys.sessionChanges(ev.changeSet.sessionId), (l) => l && (ev.changeSet.state === 'pending' ? upsertBy(l, ev.changeSet, (c) => c.id === ev.changeSet.id) : l.filter((c) => c.id !== ev.changeSet.id)))
      // the session shows the pending change; an old one that was superseded does not take its place
      qc.setQueryData<ChangeSet>(keys.changeSet(ev.changeSet.sessionId), (cur) => (!cur || cur.id === ev.changeSet.id || ev.changeSet.state === 'pending' ? ev.changeSet : cur))
      return
    case 'review.update':
      qc.setQueryData<Review>(keys.review(ev.review.changeSetId), ev.review)
      return
    case 'config.changed':
      void qc.invalidateQueries({ queryKey: keys.configObjects(ev.kind) })
      if (ev.deleted) qc.removeQueries({ queryKey: keys.configObject(ev.kind, ev.namespace, ev.name) })
      else void qc.invalidateQueries({ queryKey: keys.configObject(ev.kind, ev.namespace, ev.name) })
      return
    case 'invalidate':
      void qc.invalidateQueries({ queryKey: ev.key })
      return
    case 'webhook.upsert':
      qc.setQueryData(keys.webhook(ev.webhook.name), ev.webhook)
      qc.setQueryData<Webhook[]>(keys.webhooks, (l) => (l ? upsertBy(l, ev.webhook, (w) => w.name === ev.webhook.name) : l))
      return
    case 'webhook.removed':
      qc.setQueryData<Webhook[]>(keys.webhooks, (l) => l?.filter((w) => w.name !== ev.name))
      qc.removeQueries({ queryKey: keys.webhook(ev.name) })
      return
    case 'schedule.upsert':
      qc.setQueryData(keys.schedule(ev.schedule.name), ev.schedule)
      qc.setQueryData<Schedule[]>(keys.schedules, (l) => (l ? upsertBy(l, ev.schedule, (w) => w.name === ev.schedule.name) : l))
      return
    case 'schedule.removed':
      qc.setQueryData<Schedule[]>(keys.schedules, (l) => l?.filter((w) => w.name !== ev.name))
      qc.removeQueries({ queryKey: keys.schedule(ev.name) })
      return
    case 'delivery.append':
      patchDelivery(qc, ev.delivery)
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
  /** resets in a row without an event in between: they back off like failures */
  private resets = 0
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
        this.resets = 0
        if (cursor !== null) this.cursor = cursor
        this.handlers.onEvent(ev)
      },
      onReset: () => {
        this.cursor = null
        this.shut()
        this.handlers.onReset()
        this.resets += 1
        const { baseMs, maxMs } = this.backoff
        const delay = this.resets === 1 ? 0 : Math.min(maxMs, baseMs * 2 ** (this.resets - 2))
        if (this.retryTimer) clearTimeout(this.retryTimer)
        this.retryTimer = setTimeout(() => this.open(), delay)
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
  /** the next open reloads every snapshot: the first one, and the one after a reset */
  private refresh = true
  private held: ServerEvent[] = []
  private flushTimer: ReturnType<typeof setTimeout> | null = null

  private deliver = (ev: ServerEvent): void => {
    if (!isEpaper() && this.held.length === 0) {
      applyEvent(this.qc, ev)
      return
    }
    this.held.push(ev)
    this.flushTimer ??= setTimeout(() => {
      this.flushTimer = null
      const batch = this.held.splice(0)
      notifyManager.batch(() => batch.forEach((e) => applyEvent(this.qc, e)))
    }, 1000)
  }

  constructor(o: StreamControllerOptions) {
    this.transport = o.transport
    this.qc = o.queryClient
    this.renew = o.renew ?? (() => Promise.resolve())
    this.backoff = o.backoff ?? { baseMs: 1000, maxMs: 30000 }
    this.state = { state: 'live', since: new Date().toISOString() }
    this.main = new Channel((after, h) => this.transport.connect(after, h), this.backoff, {
      onOpen: () => this.opened(),
      onEvent: this.deliver,
      onReset: () => {
        this.refresh = true
      },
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
    if (this.flushTimer) clearTimeout(this.flushTimer)
    this.flushTimer = null
    this.held = []
    this.main.stop()
    this.session?.channel.stop()
    this.session = null
    if (this.renewTimer) clearTimeout(this.renewTimer)
    this.renewTimer = null
    document.removeEventListener('visibilitychange', this.onVisible)
    window.removeEventListener('focus', this.onVisible)
  }

  restart(): void {
    this.refresh = true
    this.main.open()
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
    let refresh = true
    const channel = new Channel((after, h) => connect.call(this.transport, id, after, h), this.backoff, {
      onOpen: () => {
        if (!refresh) return
        refresh = false
        void this.qc.invalidateQueries({ queryKey: keys.transcript(id) })
        void this.qc.invalidateQueries({ queryKey: keys.session(id) })
      },
      onEvent: this.deliver,
      onReset: () => {
        refresh = true
      },
      onClose: (reason) => {
        if (reason !== 'paused') this.closed(reason)
        else void this.renewThen(channel, () => channel.open())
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
    if (wasDown || this.refresh) {
      this.refresh = false
      void this.qc.invalidateQueries()
    }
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
    else void this.renewThen(this.main, () => this.main.open())
  }

  /** The server paused the stream because nobody renewed the login: renew, then go on. */
  private async renewThen(channel: Channel, go: () => void) {
    try {
      await this.renew()
      go()
    } catch (e) {
      channel.fail(isApiError(e) && e.code === 'unauthenticated' ? 'unauthenticated' : 'unavailable', isApiError(e) ? (e.retryAfterMs ?? 0) : 0)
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
