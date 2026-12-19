import {
  approvalGet,
  attentionList,
  changeGet,
  dashboardGet,
  meGet,
  queueGet,
  runList,
  sessionList,
  visitMark,
  type Attention,
  type Health,
  type Run,
  type Session as WireSession,
} from '../generated'
import type { AttentionItem, Dashboard, HealthPart, QueueSummary, ServerEventInput, UsageEvents, UsageRange } from '../types'
import { USAGE_RANGES } from '../types'
import { allPages, ok, type EventMappers } from './core'
import { known } from '../time'
import { toForgeApproval } from './forge'
import { RUN_PREFIX, fromRun, shape, toSession } from './map'

export interface DashboardApi {
  getDashboard(): Promise<Dashboard>
  /** keeps the time of this visit on the server; call it when the person leaves the top page */
  markVisit(): Promise<void>
  /** the starts of sessions and the finished runs in the last `range` */
  getUsageEvents(range: UsageRange): Promise<UsageEvents>
}

type QueueWire = Awaited<ReturnType<typeof queueGet>>['data'] extends infer R ? Exclude<R, undefined> : never

/** The queue as the dashboard says it. Works on the answer of queue_get and on the queue.updated event. */
export function toQueue(q: QueueWire): QueueSummary {
  const first = q.waiting[0]
  const oldest = q.waiting.reduce((min, w) => Math.min(min, Date.parse(w.queued_at)), Number.POSITIVE_INFINITY)
  return {
    waiting: q.waiting.length,
    held: q.counts.held ?? 0,
    running: (q.counts.running ?? 0) + (q.counts.starting ?? 0),
    paused: q.paused,
    limit: q.slots.reduce((n, s) => n + s.slots_total, 0),
    oldestWaitSeconds: Number.isFinite(oldest) ? Math.max(0, Math.round((Date.now() - oldest) / 1000)) : 0,
    reason: q.paused ? (q.pause_reason ?? 'The queue is paused.') : (first?.wait_reason?.message ?? null),
    first: first ? { sessionId: RUN_PREFIX + first.run_id, title: first.title } : null,
  }
}

function healthState(status: string): HealthPart['state'] {
  if (status === 'ok' || status === 'healthy' || status === 'up') return 'ok'
  if (status === 'degraded' || status === 'warning') return 'degraded'
  return status === 'down' || status === 'unavailable' || status === 'failed' ? 'down' : status
}

export function toHealth(h: Health): HealthPart {
  return { name: h.component, state: healthState(h.status), since: known(h.checked_at) ?? new Date().toISOString(), effect: h.message ?? '' }
}

async function toAttention(a: Attention): Promise<AttentionItem> {
  const base = { id: a.id, sessionId: a.session_id ?? null, title: a.title, agent: a.agent?.name ?? '', since: a.since, expiresAt: a.expires_at ?? null }
  switch (a.kind) {
    case 'approve_push': {
      const { data: c } = await changeGet({ ...ok, path: { id: a.change_id ?? '' } })
      return {
        ...base,
        kind: 'approve_push',
        changeSetId: c.id,
        approvalId: a.approval_id ?? c.approval_id,
        headSha: c.head_sha,
        repository: c.repository,
        branch: c.ref.replace(/^refs\/heads\//, ''),
        files: c.files.length,
        additions: c.additions,
        deletions: c.deletions,
      }
    }
    case 'approve_tool': {
      const { data: x } = await approvalGet({ ...ok, path: { id: a.approval_id ?? '' } })
      return { ...base, kind: 'approve_tool', approvalId: x.id, tools: (x.tools ?? []).map((t) => t.name) }
    }
    case 'approve_forge': {
      const { data: x } = await approvalGet({ ...ok, path: { id: a.approval_id ?? '' } })
      const f = toForgeApproval(x)
      return { ...base, kind: 'approve_forge', approvalId: f.id, action: f.action, repository: f.repository, number: f.number }
    }
    case 'answer_question': {
      const { data: x } = await approvalGet({ ...ok, path: { id: a.approval_id ?? '' } })
      return { ...base, kind: 'answer_question', approvalId: x.id, question: x.questions?.[0]?.text ?? a.title }
    }
    case 'failed_run':
      return { ...base, kind: 'failed_run', runId: a.run_id ?? '', reason: a.reason ?? '' }
    case 'failed_trigger':
      return { ...base, kind: 'failed_trigger', triggerKind: a.resource?.kind.toLowerCase() === 'schedule' ? 'schedule' : 'webhook', triggerId: a.resource?.name ?? '', runId: a.run_id ?? '', message: a.reason ?? a.title }
    case 'connector_login':
      return { ...base, kind: 'connector_login', connector: a.resource?.name ?? '', message: a.title }
    case 'stop_not_confirmed':
      return { ...base, kind: 'stop_not_confirmed', runId: a.run_id ?? null }
    case 'kagent_unavailable':
      return { ...base, kind: 'kagent_unavailable' }
    default:
      return { ...base, kind: 'unknown', rawKind: a.kind }
  }
}

export function countSessions(bySessionState: Record<string, number>): Record<string, number> {
  const counts: Record<string, number> = {}
  for (const [state, n] of Object.entries(bySessionState)) {
    const calm = shape({ state, changes: 0 } as WireSession).state
    counts[calm] = (counts[calm] ?? 0) + n
  }
  return counts
}

const DAY = 24 * 3600 * 1000

async function finishedSince(since: string) {
  const states = ['succeeded', 'failed'] as const
  const lists = await Promise.all(
    states.map((state) => allPages((cursor) => runList({ ...ok, query: { state, since, cursor, limit: 200 } }).then((r) => r.data))),
  )
  return lists
    .flat()
    .filter((r: Run) => (r.finished_at ?? r.created_at) >= since)
    .map((r) => fromRun(r))
    .sort((a, b) => b.updatedAt.localeCompare(a.updatedAt))
}

export const dashboardApi: DashboardApi = {
  async getDashboard() {
    const [{ data: d }, me, attention, working, queue] = await Promise.all([
      dashboardGet(ok),
      meGet(ok).then((r) => r.data),
      allPages((cursor) => attentionList({ ...ok, query: { cursor, limit: 200 } }).then((r) => r.data)),
      allPages((cursor) => sessionList({ ...ok, query: { state: 'working', cursor, limit: 200 } }).then((r) => r.data)),
      queueGet(ok).then((r) => r.data),
    ])
    const since = known(me.last_visit_at) ?? new Date(Date.now() - DAY).toISOString()
    const items = await Promise.all(attention.map(toAttention))
    const counts = countSessions(d.sessions)
    counts.queued = queue.waiting.length
    const l = d.last_24h
    return {
      generatedAt: new Date().toISOString(),
      counts,
      queue: { ...toQueue(queue), held: d.queue.held, oldestWaitSeconds: d.queue.oldest_wait_seconds },
      health: d.health.map(toHealth),
      pools: d.pools.map((p) => ({ name: p.name, slotsUsed: p.slots_used, slotsTotal: p.slots_total, workers: p.workers, fits: p.fits, note: p.note ?? '' })),
      quotas: d.quotas_exhausted.map((q) => ({ key: q.key, used: q.used, limit: q.limit, resetsAt: q.resets_at })),
      last24h: {
        runsSucceeded: l.runs_succeeded,
        runsFailed: l.runs_failed,
        recovered: l.recovered,
        quotaHits: l.quota_hits,
        deliveriesAccepted: l.deliveries_accepted,
        deliveriesIgnored: l.deliveries_ignored,
      },
      attention: items.sort((a, b) => a.since.localeCompare(b.since)),
      working: working.map((s) => toSession(s)),
      finished: { since, sessions: await finishedSince(since) },
    }
  },

  async getUsageEvents(range) {
    const since = new Date(Date.now() - USAGE_RANGES[range].span).toISOString()
    const [sessions, runs] = await Promise.all([
      allPages((cursor) => sessionList({ ...ok, query: { since, archived: true, cursor, limit: 200 } }).then((r) => r.data)),
      finishedSince(since),
    ])
    return {
      sessions: sessions.map((s) => s.created_at).filter((at) => at >= since),
      runs: runs.map((r) => ({ at: r.updatedAt, succeeded: r.state !== 'failed' })),
    }
  },

  async markVisit() {
    await visitMark({ ...ok, body: { at: new Date().toISOString() } })
  },
}

const refresh: ServerEventInput[] = [{ type: 'refresh', what: 'dashboard' }]

export const dashboardEvents: EventMappers = {
  'attention.created': () => refresh,
  'attention.resolved': (d) => [{ type: 'attention.resolved', itemId: (d as { id: string }).id }],
  'queue.updated': (d) => [{ type: 'queue.update', queue: toQueue(d as QueueWire) }],
  'health.updated': (d) => [{ type: 'health.part', part: toHealth(d as Health) }],
}
