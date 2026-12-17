import type { Actor as WireActor, Activity, AgentRef, Outcome, Run, Session as WireSession, SessionNode, QueueItem, WaitReason } from '../generated'
import type { Actor, Session, Subagent } from '../types'

export function toActor(a: WireActor, at: string): Actor {
  const via = a.via
  const kind = via === 'webhook' || via === 'schedule' || via === 'mcp' ? via : a.kind === 'helper' ? 'mcp' : a.kind
  return { kind, name: a.name, at }
}

/** The server writes a time that never happened as year 1; it is no time. */
export function known(t: string | null | undefined): string | undefined {
  return t && Date.parse(t) > Date.UTC(2000, 0, 1) ? t : undefined
}

export const agentName = (a: AgentRef | { name: string; namespace: string }) => a.name

const CAUSE: Record<string, string> = {
  memory_limit: 'It ran out of memory.',
  crashed: 'It crashed.',
  silent: 'It stopped answering.',
  worker_lost: 'Its worker was lost.',
  timeout: 'It took too long.',
  unknown: 'It failed.',
}

export function causeText(cause: string | undefined, fallback = 'It failed.'): string {
  return (cause && CAUSE[cause]) || fallback
}

function activityLine(a: Activity | undefined): string | null {
  if (!a) return null
  if (a.text) return a.text
  if (a.kind === 'tool') return a.tool ? `Running ${a.tool}` : 'Running a tool'
  return a.kind === 'writing' ? 'Writing' : 'Thinking'
}

/** The calm state of a session, the sentence under it, and what it waits for. */
function shape(s: WireSession): Pick<Session, 'state' | 'liveLine' | 'waitingFor' | 'failure'> {
  const none = { waitingFor: null, failure: null }
  switch (s.state) {
    case 'working':
      return { state: 'working', liveLine: activityLine(s.current_activity), ...none }
    case 'waiting_input':
      return { state: 'needs_you', liveLine: 'Waiting for your answer', waitingFor: 'answer_question', failure: null }
    case 'waiting_approval':
      return { state: 'needs_you', liveLine: 'Waiting for your approval', waitingFor: s.changes > 0 ? 'approve_push' : 'approve_tool', failure: null }
    case 'idle':
      return { state: 'done', liveLine: null, ...none }
    case 'stalled':
      return { state: 'failed', liveLine: null, waitingFor: null, failure: { reason: 'stalled', message: 'It stopped making progress.' } }
    case 'crashed':
    case 'failed':
      return { state: 'failed', liveLine: null, waitingFor: null, failure: { reason: s.cause ?? s.state, message: causeText(s.cause, s.state === 'crashed' ? 'It crashed.' : 'It failed.') } }
    case 'deleted':
      return { state: 'stopped', liveLine: null, ...none }
    default:
      return { state: s.state, liveLine: null, ...none }
  }
}

function subagents(n: SessionNode): Subagent[] {
  return n.subagents.map((a) => ({ id: a.id, name: a.name, running: a.state === 'running', startedAt: known(a.started_at) ?? a.started_at, endedAt: known(a.ended_at) ?? null }))
}

/** A bridge until the server says it: a session the person stopped here, which the server still calls idle. A state or outcome from the server wins; it would be read in shape() case 'idle' below. */
export const stoppedByPerson = new Set<string>()

export function toSession(s: WireSession | SessionNode, queue?: QueueItem): Session {
  if (s.state === 'working') stoppedByPerson.delete(s.id)
  const base: Session = {
    id: s.id,
    parentId: s.parent_session_id ?? null,
    title: s.name,
    agent: s.agent.name,
    ...shape(s as WireSession),
    startedBy: toActor(s.creator, s.created_at),
    createdAt: s.created_at,
    updatedAt: known(s.last_activity_at) ?? s.created_at,
    queuePosition: null,
    childCount: s.child_count,
    archived: s.archived,
    project: s.project ?? null,
    runId: s.run_id ?? null,
    subagents: 'subagents' in s ? subagents(s) : [],
  }
  if (!queue && stoppedByPerson.has(s.id) && base.state === 'done') return { ...base, state: 'stopped' }
  return queue ? waiting(base, queue.position, queue.wait_reason) : base
}

function waiting(base: Session, position: number | undefined, reason: WaitReason | undefined): Session {
  return { ...base, state: 'queued', queuePosition: position ?? null, liveLine: reason?.message ?? 'Waiting in the queue', waitingFor: null, failure: null }
}

export function flattenTree(nodes: SessionNode[], out: Session[] = []): Session[] {
  for (const n of nodes) {
    out.push(toSession(n))
    flattenTree(n.children ?? [], out)
  }
  return out
}

function outcomeText(o: Outcome | undefined): string {
  return o ? (o.message || causeText(o.cause)) : 'It failed.'
}

const firstLine = (t: string) => (t.split('\n')[0] ?? '').slice(0, 120)

export const RUN_PREFIX = 'run:'
export const isRunId = (id: string) => id.startsWith(RUN_PREFIX)
export const runIdOf = (id: string) => id.slice(RUN_PREFIX.length)

/** A run as a session row: the run that has no session yet, or the finished run of the dashboard. */
export function fromRun(r: Run, position?: number): Session {
  const at = known(r.finished_at) ?? known(r.started_at) ?? known(r.queued_at) ?? r.created_at
  const base: Session = {
    id: r.session_id ?? RUN_PREFIX + r.id,
    parentId: r.parent_session_id ?? null,
    title: r.title || firstLine(r.prompt),
    agent: r.agent.name,
    state: 'working',
    startedBy: toActor({ ...r.created_by }, r.created_at),
    createdAt: r.created_at,
    updatedAt: at,
    liveLine: null,
    queuePosition: null,
    waitingFor: null,
    childCount: 0,
    archived: false,
    failure: null,
    project: r.project || null,
    runId: r.id,
    subagents: [],
  }
  switch (r.state) {
    case 'held':
    case 'queued':
      return waiting(base, position, r.wait_reason)
    case 'starting':
      return { ...base, liveLine: 'Starting' }
    case 'running':
      return base
    case 'recovering':
      return { ...base, liveLine: 'Recovering' }
    case 'waiting_input':
      return { ...base, state: 'needs_you', waitingFor: 'answer_question', liveLine: 'Waiting for your answer' }
    case 'waiting_approval':
      return { ...base, state: 'needs_you', waitingFor: 'approve_tool', liveLine: 'Waiting for your approval' }
    case 'succeeded':
      return { ...base, state: 'done' }
    case 'failed':
      return { ...base, state: 'failed', failure: { reason: r.outcome?.cause ?? r.outcome?.code ?? 'failed', message: outcomeText(r.outcome) } }
    case 'cancelled':
      return { ...base, state: 'stopped' }
    default:
      return { ...base, state: r.state }
  }
}
