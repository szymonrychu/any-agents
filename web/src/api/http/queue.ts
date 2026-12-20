import { auditList, queueClear, queueGet, queuePause, queueResume, quotaList, quotaReset, runCancel, runList, runMove, runRelease, runRetry, type QueueGetResponse, type Run, type WaitReason as WireWait } from '../generated'
import { ACTIVE_STATES } from '../areaTypes'
import type { AuditFilter, AuditPage, PauseInput, Quota, QueueState, RunLine, WaitReason } from '../areaTypes'
import { known } from '../time'
import { projectScope } from './tenants'
import { allPages, ok, type EventMappers } from './core'

export interface QueueApi {
  getQueue(): Promise<QueueState>
  /** the runs that start or run now */
  listActiveRuns(): Promise<RunLine[]>
  pauseQueue(input: PauseInput): Promise<QueueState>
  resumeQueue(input: { agent?: { name: string; namespace: string }; reason?: string }): Promise<QueueState>
  /** a higher priority starts earlier */
  moveRun(id: string, priority: number, reason?: string): Promise<void>
  /** ends a run whose stop was not confirmed and frees its slot */
  releaseRun(id: string, reason?: string): Promise<void>
  listFailedRuns(): Promise<RunLine[]>
  cancelRun(id: string, reason?: string): Promise<void>
  clearQueue(states: string[], reason?: string): Promise<{ cancelled: number; cancelRequested: number }>
  retryQueueRun(id: string, reason?: string): Promise<void>
  listQuotas(): Promise<Quota[]>
  resetQuota(key: string, reason?: string): Promise<Quota>
  listAudit(filter: AuditFilter, cursor?: string): Promise<AuditPage>
}

const wait = (w: WireWait | undefined): WaitReason | undefined => (w ? { code: w.code, message: w.message, since: w.since, ...(w.until ? { until: w.until } : {}) } : undefined)

function queueFromWire(q: QueueGetResponse): QueueState {
  return {
    paused: q.paused,
    ...(q.pause_reason ? { pauseReason: q.pause_reason } : {}),
    pausedAgents: q.paused_agents,
    counts: q.counts,
    waiting: q.waiting.map((w) => ({
      position: w.position,
      runId: w.run_id,
      title: w.title,
      agent: w.agent,
      priority: w.priority,
      queuedAt: w.queued_at,
      ...(wait(w.wait_reason) ? { waitReason: wait(w.wait_reason)! } : {}),
    })),
    slots: q.slots.map((s) => ({ name: s.name, namespace: s.namespace, slotsTotal: s.slots_total, slotsUsed: s.slots_used, ...(s.note ? { note: s.note } : {}) })),
  }
}

function runLine(r: Run): RunLine {
  return {
    id: r.id,
    title: r.title,
    agent: r.agent,
    state: r.state,
    priority: r.priority,
    ...(known(r.started_at) ? { startedAt: r.started_at! } : {}),
    ...(r.session_id ? { sessionId: r.session_id } : {}),
    ...(wait(r.wait_reason) ? { waitReason: wait(r.wait_reason)! } : {}),
  }
}

const quotaFromWire = (q: { key: string; agent?: { name: string; namespace: string }; used: number; limit: number; window: string; resets_at: string; exhausted: boolean; group?: string; unlimited?: boolean }): Quota => ({
  key: q.key,
  ...(q.agent ? { agent: q.agent } : {}),
  used: q.used,
  limit: q.limit,
  window: q.window,
  resetsAt: q.resets_at,
  exhausted: q.exhausted,
  ...(q.group ? { group: q.group } : {}),
  ...(q.unlimited ? { unlimited: true } : {}),
})

export const queueApi: QueueApi = {
  async getQueue() {
    return queueFromWire((await queueGet({ ...ok, query: projectScope() })).data)
  },
  async listActiveRuns() {
    const lists = await Promise.all(ACTIVE_STATES.map((state) => allPages(async (cursor) => (await runList({ ...ok, query: { state, ...projectScope(), ...(cursor ? { cursor } : {}) } })).data)))
    return lists.flat().map(runLine)
  },
  async pauseQueue(input) {
    return queueFromWire((await queuePause({ ...ok, body: { reason: input.reason, ...(input.agent ? { agent: input.agent } : {}) } })).data)
  },
  async resumeQueue(input) {
    return queueFromWire((await queueResume({ ...ok, body: { ...(input.agent ? { agent: input.agent } : {}), ...(input.reason ? { reason: input.reason } : {}) } })).data)
  },
  async moveRun(id, priority, reason) {
    await runMove({ ...ok, path: { id }, body: { priority, ...(reason ? { reason } : {}) } })
  },
  async releaseRun(id, reason) {
    await runRelease({ ...ok, path: { id }, body: reason ? { reason } : {} })
  },
  async listFailedRuns() {
    const lists = await Promise.all(['failed', 'cancelled'].map(async (state) => (await runList({ ...ok, query: { state, limit: 10, ...projectScope() } })).data.items))
    return lists.flat().map(runLine)
  },
  async cancelRun(id, reason) {
    await runCancel({ ...ok, path: { id }, body: reason ? { reason } : {} })
  },
  async clearQueue(states, reason) {
    const { data } = await queueClear({ ...ok, body: { states, ...(reason ? { reason } : {}) } })
    return { cancelled: data.cancelled, cancelRequested: data.cancel_requested }
  },
  async retryQueueRun(id, reason) {
    await runRetry({ ...ok, path: { id }, body: reason ? { reason } : {} })
  },
  async listQuotas() {
    const items = await allPages(async (cursor) => (await quotaList({ ...ok, query: { ...projectScope(), ...(cursor ? { cursor } : {}) } })).data)
    return items.map(quotaFromWire)
  },
  async resetQuota(key, reason) {
    return quotaFromWire((await quotaReset({ ...ok, path: { key }, body: reason ? { reason } : {} })).data)
  },
  async listAudit(filter, cursor) {
    const { data } = await auditList({ ...ok, query: { limit: 50, ...projectScope(), ...(filter.actor ? { actor: filter.actor } : {}), ...(filter.operation ? { operation: filter.operation } : {}), ...(cursor ? { cursor } : {}) } })
    return {
      items: data.items.map((a) => ({
        id: a.id,
        at: a.at,
        actor: { kind: a.actor.kind, name: a.actor.name, subject: a.actor.subject, via: a.actor.via },
        operation: a.operation,
        kind: a.kind,
        target: a.target,
        outcome: a.outcome,
        ...(a.code ? { code: a.code } : {}),
      })),
      nextCursor: data.next_cursor ?? '',
    }
  },
}

/** The queue and its runs moved: the pages read them again. */
export const queueEvents: EventMappers = {
  'queue.updated': () => [{ type: 'invalidate', key: ['queue'] }],
  'run.updated': () => [{ type: 'invalidate', key: ['queue'] }],
  'run.created': () => [{ type: 'invalidate', key: ['queue'] }],
}
