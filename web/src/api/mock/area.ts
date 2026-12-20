import { ApiError } from '../types'
import type {
  AgentTool,
  AlertSettings,
  AllowChatInput,
  AuditFilter,
  AuditPage,
  AuditRecord,
  ChatResult,
  MatrixChat,
  MatrixRequest,
  PauseInput,
  Quota,
  QueueState,
  RequestResult,
  RunLine,
} from '../areaTypes'
import type { AgentToolsApi } from '../http/agenttools'
import type { AlertsApi } from '../http/alerts'
import type { MatrixApi } from '../http/matrix'
import type { QueueApi } from '../http/queue'
import type { Core } from './core'
import { agentToolSeed, alertDefaults, auditSeed, chatSeed, queueSeed, quotaSeed, requestSeed } from './fixtures/area'

const clone = <T>(v: T): T => structuredClone(v)

/** Matrix chats and requests, alert settings, the queue and the activity log of the mock. */
export class AreaMock implements MatrixApi, AlertsApi, AgentToolsApi, QueueApi {
  private chats: MatrixChat[]
  private requests: MatrixRequest[]
  private alerts: AlertSettings = alertDefaults()
  private agentTools: AgentTool[] = agentToolSeed()
  private queue: QueueState
  private active: RunLine[]
  private failed: RunLine[]
  private quotas: Quota[]
  private audit: AuditRecord[]
  private seq = 100

  constructor(private readonly core: Core) {
    const now = core.now()
    this.chats = chatSeed(now)
    this.requests = requestSeed(now)
    const q = queueSeed(now)
    this.queue = q.queue
    this.active = q.active
    this.failed = q.failed
    this.quotas = quotaSeed(now)
    this.audit = auditSeed(now)
  }

  private token(): string {
    return `seen-${++this.seq}`
  }

  // ----- Matrix -----
  private chat(roomId: string): MatrixChat {
    const c = this.chats.find((x) => x.roomId === roomId)
    if (!c) throw new ApiError({ code: 'not_found', message: 'This chat is not known.' })
    return c
  }
  private fresh(c: MatrixChat, seen: string): void {
    if (c.seen !== seen) throw new ApiError({ code: 'conflict', message: 'This chat changed since you looked. It is shown again.', status: 409 })
  }
  listMatrixChats(): Promise<MatrixChat[]> {
    return this.core.call('matrix', () => clone(this.chats))
  }
  listMatrixRequests(): Promise<MatrixRequest[]> {
    return this.core.call('matrix', () => clone(this.requests))
  }
  allowMatrixChat(roomId: string, input: AllowChatInput): Promise<ChatResult> {
    return this.core.call('matrix', () => {
      const c = this.chat(roomId)
      this.fresh(c, input.seen)
      if (c.encrypted) throw new ApiError({ code: 'conflict', message: 'An encrypted chat cannot be allowed.', status: 409 })
      const agent = input.agent ?? c.agent
      if (!agent) throw new ApiError({ code: 'validation', message: 'No agent answers in this chat. Pick one.', status: 422 })
      const denied = c.access.rule?.startsWith('deny')
      const ready = agent.name !== 'offline-agent'
      c.agent = agent
      c.configured = true
      if (!denied) c.access = { allowed: true, reason: 'RuleAllows', rule: `allow-${c.objectName}` }
      const invited = c.membership === 'Invite' || c.messageRequest
      if (!denied) {
        c.needsYou = []
        c.names.waiting = []
        if (invited) {
          c.membership = 'Join'
          c.messageRequest = false
        }
      }
      c.seen = this.token()
      const result = denied ? 'StillBlocked' : !ready ? 'AllowedAgentNotReady' : invited ? 'AllowedAccepting' : 'Allowed'
      return { result, chat: clone(c) }
    })
  }
  blockMatrixChat(roomId: string, seen: string): Promise<ChatResult> {
    return this.core.call('matrix', () => {
      const c = this.chat(roomId)
      this.fresh(c, seen)
      c.access = { allowed: false, reason: 'RuleDenies', rule: `deny-${c.objectName}` }
      c.needsYou = []
      c.names.waiting = []
      c.seen = this.token()
      return { result: 'Blocked', chat: clone(c) }
    })
  }
  private request(id: number): MatrixRequest {
    const r = this.requests.find((x) => x.id === id)
    if (!r) throw new ApiError({ code: 'not_found', message: 'This request is not known.' })
    if (r.state === 'Done' || r.state === 'Rejected' || r.state === 'Failed') throw new ApiError({ code: 'conflict', message: 'This request was decided already.', status: 409 })
    return r
  }
  approveMatrixRequest(id: number, input: { seen: string; pick?: string }): Promise<RequestResult> {
    return this.core.call('matrix', () => {
      const r = this.request(id)
      if (r.seen !== input.seen) throw new ApiError({ code: 'conflict', message: 'This request changed since you looked. It is shown again.', status: 409 })
      if (r.state === 'Candidates' && !r.names.candidates.some((c) => c.pick === input.pick)) throw new ApiError({ code: 'validation', message: 'Pick one of the people shown.', status: 422 })
      r.state = 'Confirmed'
      r.decidedAt = this.core.iso()
      r.decidedBy = 'person'
      r.seen = this.token()
      return { result: 'Approved', request: clone(r) }
    })
  }
  rejectMatrixRequest(id: number, seen: string): Promise<RequestResult> {
    return this.core.call('matrix', () => {
      const r = this.request(id)
      if (r.seen !== seen) throw new ApiError({ code: 'conflict', message: 'This request changed since you looked. It is shown again.', status: 409 })
      r.state = 'Rejected'
      r.decidedAt = this.core.iso()
      r.decidedBy = 'person'
      r.seen = this.token()
      return { result: 'Rejected', request: clone(r) }
    })
  }

  // ----- alerts -----
  getAlertSettings(): Promise<AlertSettings> {
    return this.core.call('queue', () => clone(this.alerts))
  }
  putAlertSettings(s: AlertSettings): Promise<AlertSettings> {
    return this.core.call('queue', () => {
      const bad = (s.quietFrom || s.quietTo) && !s.timeZone
      if (bad) throw new ApiError({ code: 'validation', message: 'Quiet hours need a time zone.', fields: [{ path: 'time_zone', message: 'is required with quiet hours' }] })
      this.alerts = clone(s)
      this.core.emit({ type: 'invalidate', key: ['alerts'] }, this.core.person())
      return clone(this.alerts)
    })
  }

  // ----- agent tools -----
  getAgentTools(): Promise<AgentTool[]> {
    return this.core.call('queue', () => clone(this.agentTools))
  }
  putAgentTools(enabled: string[]): Promise<AgentTool[]> {
    return this.core.call('queue', () => {
      this.agentTools = this.agentTools.map((t) => ({ ...t, enabled: enabled.includes(t.name) }))
      return clone(this.agentTools)
    })
  }

  // ----- queue -----
  private resort(): void {
    this.queue.waiting.sort((a, b) => b.priority - a.priority || a.queuedAt.localeCompare(b.queuedAt))
    this.queue.waiting.forEach((w, i) => (w.position = i + 1))
  }
  private changed(): void {
    this.core.emit({ type: 'invalidate', key: ['queue'] }, this.core.person())
  }
  getQueue(): Promise<QueueState> {
    return this.core.call('queue', () => clone(this.queue))
  }
  listActiveRuns(): Promise<RunLine[]> {
    return this.core.call('queue', () => clone(this.active))
  }
  pauseQueue(input: PauseInput): Promise<QueueState> {
    return this.core.call('queue', () => {
      if (!input.reason.trim()) throw new ApiError({ code: 'validation', message: 'Say why.', fields: [{ path: 'reason', message: 'is required' }] })
      if (input.agent) {
        if (!this.queue.pausedAgents.some((a) => a.name === input.agent!.name)) this.queue.pausedAgents.push(input.agent)
      } else {
        this.queue.paused = true
        this.queue.pauseReason = input.reason
      }
      this.changed()
      return clone(this.queue)
    })
  }
  resumeQueue(input: { agent?: { name: string; namespace: string }; reason?: string }): Promise<QueueState> {
    return this.core.call('queue', () => {
      if (input.agent) this.queue.pausedAgents = this.queue.pausedAgents.filter((a) => a.name !== input.agent!.name)
      else {
        this.queue.paused = false
        delete this.queue.pauseReason
        this.queue.pausedAgents = []
      }
      this.changed()
      return clone(this.queue)
    })
  }
  moveRun(id: string, priority: number): Promise<void> {
    return this.core.call('queue', () => {
      const w = this.queue.waiting.find((x) => x.runId === id)
      if (!w) throw new ApiError({ code: 'conflict', message: 'This run is not waiting any more.', status: 409 })
      w.priority = priority
      this.resort()
      this.changed()
    })
  }
  releaseRun(id: string): Promise<void> {
    return this.core.call('queue', () => {
      const w = this.queue.waiting.find((x) => x.runId === id)
      if (!w || w.waitReason?.code !== 'stop_not_confirmed') throw new ApiError({ code: 'conflict', message: 'No stop of this run failed, so there is nothing to release.', status: 409 })
      this.queue.waiting = this.queue.waiting.filter((x) => x.runId !== id)
      this.resort()
      this.changed()
    })
  }
  listFailedRuns(): Promise<RunLine[]> {
    return this.core.call('queue', () => clone(this.failed))
  }
  cancelRun(id: string): Promise<void> {
    return this.core.call('queue', () => {
      const w = this.queue.waiting.find((x) => x.runId === id)
      const r = this.active.find((x) => x.id === id)
      if (!w && !r) throw new ApiError({ code: 'conflict', message: 'This run is not waiting or running any more.', status: 409 })
      const line: RunLine = w ? { id, title: w.title, agent: w.agent, state: 'cancelled', priority: w.priority } : { ...r!, state: 'cancelled' }
      this.queue.waiting = this.queue.waiting.filter((x) => x.runId !== id)
      this.active = this.active.filter((x) => x.id !== id)
      this.failed.unshift(line)
      this.resort()
      this.changed()
    })
  }
  clearQueue(states: string[]): Promise<{ cancelled: number; cancelRequested: number }> {
    return this.core.call('queue', () => {
      const waiting = this.queue.waiting.filter(() => states.includes('queued') || states.includes('held'))
      const running = this.active.filter((r) => states.includes(r.state))
      this.failed.unshift(
        ...waiting.map((w): RunLine => ({ id: w.runId, title: w.title, agent: w.agent, state: 'cancelled', priority: w.priority })),
        ...running.map((r): RunLine => ({ ...r, state: 'cancelled' })),
      )
      this.queue.waiting = this.queue.waiting.filter((w) => !waiting.includes(w))
      this.active = this.active.filter((r) => !running.includes(r))
      this.resort()
      this.changed()
      return { cancelled: waiting.length, cancelRequested: running.length }
    })
  }
  retryQueueRun(id: string): Promise<void> {
    return this.core.call('queue', () => {
      const r = this.failed.find((x) => x.id === id)
      if (!r) throw new ApiError({ code: 'conflict', message: 'This run did not fail or was already retried.', status: 409 })
      this.queue.waiting.push({ position: 0, runId: `${id}-retry-${this.core.now()}`, title: r.title, agent: r.agent, priority: r.priority, queuedAt: new Date(this.core.now()).toISOString() })
      this.resort()
      this.changed()
    })
  }
  listQuotas(): Promise<Quota[]> {
    return this.core.call('queue', () => clone(this.quotas))
  }
  resetQuota(key: string): Promise<Quota> {
    return this.core.call('queue', () => {
      const q = this.quotas.find((x) => x.key === key)
      if (!q) throw new ApiError({ code: 'not_found', message: 'This quota does not exist.' })
      q.used = 0
      q.exhausted = false
      this.changed()
      return clone(q)
    })
  }
  listAudit(filter: AuditFilter, cursor?: string): Promise<AuditPage> {
    return this.core.call('queue', () => {
      const all = this.audit.filter((a) => (!filter.actor || a.actor.subject === filter.actor || a.actor.name === filter.actor) && (!filter.operation || a.operation === filter.operation))
      const from = cursor ? Number(cursor) : 0
      const items = all.slice(from, from + 20)
      return { items: clone(items), nextCursor: from + 20 < all.length ? String(from + 20) : '' }
    })
  }
}
