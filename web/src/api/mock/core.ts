import { ApiError, type Actor, type AttentionItem, type ServerEvent, type Session } from '../types'
import type { StreamHandlers } from '../client'
import { createRng, type Rng } from './rng'
import { buildWorld, refreshDerived, type Scenario, type World } from './world'

export type Area = 'dashboard' | 'sessions' | 'transcript' | 'changes' | 'config' | 'webhooks' | 'schedules' | 'matrix' | 'queue'
export const AREAS: readonly Area[] = ['dashboard', 'sessions', 'transcript', 'changes', 'config', 'webhooks', 'schedules', 'matrix', 'queue']

export interface MockOptions {
  scenario?: Scenario
  seed?: number
  /** no movement at all: for screenshots */
  frozen?: boolean
  /** [min, max] milliseconds per call, or 0 for none */
  latency?: number | [number, number]
  /** milliseconds between ticks of the simulation */
  tickMs?: number
  /** base time of the fixtures; defaults to now (frozen: a fixed time) */
  nowMs?: number
}

export const FROZEN_NOW = Date.parse('2026-12-16T12:00:00Z')

type Distribute<E> = E extends ServerEvent ? Omit<E, 'id' | 'actor'> : never
export type EventInput = Distribute<ServerEvent>

export const SYSTEM_ACTOR = (at: string): Actor => ({ kind: 'system', name: 'kagent', at })

interface Subscriber {
  handlers: StreamHandlers
  open: boolean
}

/** State and plumbing shared by the API, the simulation and the transport. */
export class Core {
  world: World
  readonly rng: Rng
  readonly opts: Required<Omit<MockOptions, 'nowMs'>> & { nowMs: number }
  offline = false
  signedOut = false
  failing = new Set<Area>()
  log: ServerEvent[] = []
  private nextId = 1
  private subs = new Set<Subscriber>()
  private logLimit = 400
  private readonly start: number

  constructor(o: MockOptions = {}) {
    const frozen = o.frozen ?? false
    const nowMs = o.nowMs ?? (frozen ? FROZEN_NOW : Date.now())
    this.opts = {
      scenario: o.scenario ?? 'busy',
      seed: o.seed ?? 7,
      frozen,
      latency: o.latency ?? [60, 260],
      tickMs: o.tickMs ?? 600,
      nowMs,
    }
    this.start = Date.now()
    this.rng = createRng(this.opts.seed)
    this.world = buildWorld(this.opts.scenario, this.opts.seed, nowMs)
    if (this.opts.scenario === 'errors') for (const a of AREAS) this.failing.add(a)
  }

  /** Current time of the mock world. Frozen worlds do not move. */
  now(): number {
    return this.opts.frozen ? this.opts.nowMs : this.opts.nowMs + (Date.now() - this.start)
  }
  iso(ms = this.now()): string {
    return new Date(ms).toISOString()
  }
  actor(kind: Actor['kind'], name: string): Actor {
    return { kind, name, at: this.iso() }
  }
  person(): Actor {
    return this.actor('person', this.world.me.name)
  }

  // ----- calls -----

  async call<T>(area: Area | null, fn: () => T): Promise<T> {
    await this.delay()
    if (this.signedOut) throw new ApiError({ code: 'unauthenticated', message: 'Your session ended. Sign in again.' })
    if (this.offline) throw new ApiError({ code: 'offline', message: 'No connection to the server.', retryable: true })
    if (area && this.failing.has(area)) {
      throw new ApiError({ code: 'unavailable', message: `The ${area} part of the server is not answering.`, detail: `mock: area "${area}" is set to fail`, retryable: true })
    }
    return fn()
  }

  private delay(): Promise<void> {
    const l = this.opts.latency
    const ms = Array.isArray(l) ? this.rng.int(l[0], l[1]) : l
    if (ms <= 0) return Promise.resolve()
    return new Promise((r) => setTimeout(r, ms))
  }

  // ----- events -----

  emit(e: EventInput, actor: Actor = SYSTEM_ACTOR(this.iso())): ServerEvent {
    const ev = { ...e, id: this.nextId++, actor } as ServerEvent
    this.log.push(ev)
    if (this.log.length > this.logLimit) this.log.splice(0, this.log.length - this.logLimit)
    for (const s of this.subs) if (s.open) s.handlers.onEvent(ev, String(ev.id))
    return ev
  }

  get lastEventId(): number {
    return this.nextId - 1
  }

  subscribe(after: string | null, handlers: StreamHandlers): { close(): void } {
    const sub: Subscriber = { handlers, open: false }
    let closed = false
    setTimeout(() => {
      if (closed) return
      if (this.signedOut) return handlers.onError('unauthenticated')
      if (this.offline) return handlers.onError('network')
      handlers.onOpen()
      const oldest = this.log[0]?.id ?? this.nextId
      const lastId = after === null ? null : Number(after)
      if (lastId !== null && lastId < oldest - 1) {
        handlers.onReset()
        return
      }
      if (lastId !== null) for (const ev of this.log) if (ev.id > lastId) handlers.onEvent(ev, String(ev.id))
      sub.open = true
      this.subs.add(sub)
    }, 0)
    return {
      close: () => {
        closed = true
        this.subs.delete(sub)
      },
    }
  }

  /** Breaks every open stream the way a lost connection does. */
  dropStreams(reason: 'network' | 'unauthenticated'): void {
    const list = [...this.subs]
    this.subs.clear()
    for (const s of list) s.handlers.onError(reason)
  }

  // ----- world helpers -----

  session(id: string): Session {
    const s = this.world.sessions.find((x) => x.id === id)
    if (!s) throw new ApiError({ code: 'not_found', message: 'This session does not exist.' })
    return s
  }

  /** Changes a session in place, bumps its version and tells everyone. */
  touch(id: string, actor: Actor, mutate: (s: Session) => void): Session {
    const s = this.session(id)
    mutate(s)
    s.updatedAt = this.iso()
    refreshDerived(this.world.sessions)
    this.emit({ type: 'session.upsert', session: { ...s, trigger: undefined } }, actor)
    return s
  }

  /** Resolves attention items of a session, with the actor. */
  resolveAttention(match: (a: AttentionItem) => boolean, actor: Actor): void {
    const gone = this.world.attention.filter(match)
    this.world.attention = this.world.attention.filter((a) => !match(a))
    for (const a of gone) this.emit({ type: 'attention.resolved', itemId: a.id }, actor)
  }

  raiseAttention(item: AttentionItem, actor: Actor): void {
    this.world.attention = [...this.world.attention.filter((a) => a.id !== item.id), item].sort((a, b) => a.since.localeCompare(b.since))
    this.emit({ type: 'attention.upsert', item }, actor)
  }

  queueSummary() {
    const w = this.world
    const waiting = w.sessions.filter((s) => s.state === 'queued').sort((a, b) => a.createdAt.localeCompare(b.createdAt))
    const running = w.sessions.filter((s) => s.state === 'working').length
    const first = waiting[0]
    return {
      waiting: waiting.length,
      held: 0,
      paused: false,
      oldestWaitSeconds: 0,
      running,
      limit: w.limit,
      reason: first ? (running >= w.limit ? `All ${w.limit} worker slots are busy. It starts when one frees up.` : 'Starting now.') : null,
      first: first ? { sessionId: first.id, title: first.title } : null,
    }
  }

  emitQueue(actor?: Actor): void {
    this.emit({ type: 'queue.update', queue: this.queueSummary() }, actor)
  }
}
