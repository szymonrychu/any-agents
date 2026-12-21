import {
  agentList,
  approvalDecide,
  approvalGet,
  approvalList,
  queueGet,
  runCancel,
  runCreate,
  runGet,
  runList,
  runRetry,
  sessionArchive,
  sessionDelete,
  sessionGet,
  sessionInterrupt,
  sessionItems,
  sessionList,
  sessionRecover,
  sessionRename,
  sessionSend,
  sessionTree,
  type Agent,
  type Approval,
  type Item,
  type SessionItemsData,
  type SessionNode,
} from '../generated'
import { ApiError } from '../types'
import type {
  AgentOption,
  AnswerInput,
  PastPage,
  Session,
  SendMessageInput,
  SendMessageResult,
  ServerEventInput,
  StartSessionInput,
  StopResult,
  TranscriptItem,
  TranscriptPage,
} from '../types'
import { allPages, ok, type EventMappers } from './core'
import { projectScope } from './tenants'
import { RUN_PREFIX, flattenTree, fromRun, isRunId, runIdOf, toActor, toSession } from './map'

/** Where an approval or a run is shown, for the address routes. */
export interface Target {
  sessionId: string | null
  /** the approval is a push: the review screen is the place */
  changeId: string | null
  /** the approval is an agent's call to open or merge a pull request: it has its own page */
  forge: boolean
  /** it is decided or finished already: the place says so */
  settled: boolean
  /** a newer push replaced this approval: the address says so and offers the newer one */
  superseded: boolean
}

export interface SessionsApi {
  listAgents(): Promise<AgentOption[]>
  /** every session of the tree, and the runs that wait in the queue without a session */
  listSessions(): Promise<Session[]>
  listPastSessions(opts: { cursor?: string; archived: boolean }): Promise<PastPage>
  /** a session id, or `run:<id>` for a run that has no session */
  getSession(id: string): Promise<Session>
  startSession(input: StartSessionInput): Promise<Session>
  renameSession(id: string, title: string): Promise<Session>
  archiveSession(id: string): Promise<Session>
  /** a queued run is cancelled; a session is interrupted, with its running children when asked */
  stopSession(id: string, opts?: { includeChildren: boolean }): Promise<StopResult>
  recoverSession(id: string): Promise<Session>
  deleteSession(id: string, opts?: { force: boolean }): Promise<void>
  /** starts a failed or cancelled run again */
  retryRun(runId: string): Promise<Session>

  /** the messages that wait in the queue for the next run of a session */
  listQueuedMessages(sessionId: string): Promise<TranscriptItem[]>

  /** newest page, or the page before `before` (a seq); oldest first, the pending questions and approvals in place */
  getTranscript(sessionId: string, opts?: { before?: string; limit?: number }): Promise<TranscriptPage>
  /** carries an idempotency key; the answer says what happens to the message */
  sendMessage(sessionId: string, input: SendMessageInput): Promise<SendMessageResult>
  answerQuestion(approvalId: string, answers: AnswerInput[]): Promise<void>
  decideTool(approvalId: string, decision: { approved: boolean; note: string }): Promise<void>

  /** where an approval of the address /approvals/<id> belongs */
  getApprovalTarget(id: string): Promise<Target>
  /** where a run of the address /runs/<id> belongs */
  getRunTarget(id: string): Promise<Target>
}

const PAGE = 50

let agents: { name: string; namespace: string }[] = []

export const toAgentOption = (a: Agent): AgentOption => ({
  name: a.name,
  namespace: a.namespace,
  description: [a.harness, a.model].filter(Boolean).join(', '),
  ready: a.ready,
  reason: a.reason ?? '',
  warnings: a.warnings,
  live: a.live,
})

async function loadAgents(): Promise<AgentOption[]> {
  const list = await allPages((cursor) => agentList({ ...ok, query: { cursor, limit: 200, ...projectScope() } }).then((r) => r.data))
  agents = list.map((a) => ({ name: a.name, namespace: a.namespace }))
  return list.map(toAgentOption)
}

async function namespaceOf(name: string): Promise<string> {
  if (!agents.some((a) => a.name === name)) await loadAgents()
  const a = agents.find((x) => x.name === name)
  if (!a) throw new ApiError({ code: 'validation', message: 'Pick an agent that exists.', status: 400 })
  return a.namespace
}

/** Questions and tool calls the server waits on, as transcript items. */
export function approvalItem(a: Approval): TranscriptItem | null {
  const base = { id: `approval:${a.id}`, at: a.created_at }
  if (a.kind === 'question') {
    return {
      ...base,
      kind: 'question',
      approvalId: a.id,
      answered: a.state !== 'pending',
      questions: (a.questions ?? []).map((q) => ({ id: q.id, question: q.text, options: q.options ?? [], multiple: q.multiple })),
    }
  }
  if (a.kind === 'tool') {
    return {
      ...base,
      kind: 'approval_request',
      approvalId: a.id,
      tools: (a.tools ?? []).map((t, i) => ({ id: `${a.id}:${i}`, name: t.name, args: t.input ?? {} })),
      decision: a.state === 'pending' ? null : { approved: a.state === 'approved', note: a.comment ?? '' },
    }
  }
  return null
}

/** Pairs each tool_call with its tool_result; a result whose call is not in the list is dropped. */
export function toItems(items: Item[]): TranscriptItem[] {
  const results = new Map<string, Item>()
  for (const i of items) if (i.kind === 'tool_result' && i.tool) results.set(i.tool.call_id, i)
  const out: TranscriptItem[] = []
  for (const i of items) {
    const it = toItem(i, results.get(i.tool?.call_id ?? ''))
    if (it) out.push(it)
  }
  return out
}

export function toItem(i: Item, result?: Item): TranscriptItem | null {
  const extra = {
    id: i.id,
    at: i.at,
    ...(i.subagent_id ? { subagentId: i.subagent_id } : {}),
    ...(i.parent_item_id ? { parentItemId: i.parent_item_id } : {}),
    ...(i.truncated ? { truncated: true } : {}),
  }
  const text = i.text ?? ''
  switch (i.kind) {
    case 'text':
      if (i.role === 'user') return { ...extra, kind: 'person_message', text, delivery: 'delivered', actor: { kind: 'person', name: 'you', at: i.at } }
      if (i.role === 'system') return { ...extra, kind: 'status', text }
      return { ...extra, kind: 'agent_text', text, streaming: false }
    case 'thought':
      return { ...extra, kind: 'thought', text }
    case 'status':
      return { ...extra, kind: 'status', text }
    case 'error':
      return { ...extra, kind: 'error', message: text || 'Something went wrong.' }
    case 'tool_call': {
      if (!i.tool) return null
      return {
        ...extra,
        kind: 'tool_call',
        callId: i.tool.call_id,
        name: i.tool.name,
        input: i.tool.input ?? {},
        output: result?.tool?.output ?? null,
        state: result ? callState(result.tool?.is_error, result.tool?.output) : 'running',
        startedAt: i.at,
        endedAt: result?.at ?? null,
        ...(result?.truncated ? { truncated: true } : {}),
      }
    }
    default:
      return i.kind === 'tool_result' ? null : { ...extra, kind: 'unknown', rawKind: i.kind }
  }
}

function mergeByTime(items: TranscriptItem[], extra: TranscriptItem[]): TranscriptItem[] {
  const out = [...items]
  for (const e of extra) {
    const at = out.findIndex((x) => x.at > e.at)
    if (at === -1) out.push(e)
    else out.splice(at, 0, e)
  }
  return out
}

async function queueByRun() {
  const { data } = await queueGet({ ...ok, query: projectScope() })
  return new Map(data.waiting.map((w) => [w.run_id, w]))
}

async function firstRunOf(sessionId: string) {
  const runs = await allPages((cursor) => runList({ ...ok, query: { session_id: sessionId, ...(cursor ? { cursor } : {}) } }).then((r) => r.data))
  return runs.reduce((a, b) => (Number(b.id) < Number(a.id) ? b : a))
}

async function sessionOf(id: string): Promise<Session> {
  if (isRunId(id)) {
    const { data } = await runGet({ ...ok, path: { id: runIdOf(id) } })
    const q = (await queueByRun()).get(data.run.id)
    return fromRun(data.run, q?.position)
  }
  const { data } = await sessionGet({ ...ok, path: { id } })
  const q = data.run_id ? (await queueByRun()).get(data.run_id) : undefined
  const session = toSession(data, q)
  if (!data.run_id) return session
  let run
  try {
    run = (await runGet({ ...ok, path: { id: data.run_id } })).data.run
  } catch {
    return session
  }
  const first = await firstRunOf(id).catch(() => run)
  const withTrigger: Session = { ...session, trigger: { source: first.source, ref: first.source_ref } }
  const said = run.outcome?.message
  if (session.state !== 'failed' || (session.failure && session.failure.reason !== 'unknown' && session.failure.reason !== 'failed') || !said) return withTrigger
  // The server did not name a cause: the run's outcome says what happened.
  return { ...withTrigger, failure: { reason: run.outcome?.cause ?? 'failed', message: said.charAt(0).toUpperCase() + said.slice(1) } }
}

/** The sessions below the given roots: the list only pages roots, the tree has the rest. */
async function childrenOf(roots: string[]): Promise<Session[]> {
  const { data } = await sessionTree({ ...ok, query: { roots, ...projectScope() } })
  const below = (nodes: SessionNode[]): Session[] => nodes.flatMap((n) => (roots.includes(n.id) ? flattenTree(n.children ?? []) : below(n.children ?? [])))
  return data.groups.flatMap((g) => below(g.sessions))
}

export const sessionsApi: SessionsApi = {
  listAgents: loadAgents,

  async listSessions() {
    const [{ data: tree }, queue] = await Promise.all([sessionTree({ ...ok, query: { active: true, ...projectScope() } }), queueGet({ ...ok, query: projectScope() }).then((r) => r.data)])
    const sessions = tree.groups.flatMap((g) => flattenTree(g.sessions))
    const byRun = new Map(sessions.filter((s) => s.runId).map((s) => [s.runId!, s]))
    const waitingRuns = new Map(queue.waiting.map((w) => [w.run_id, w]))
    const asQueued = (s: Session, q: (typeof queue.waiting)[number]): Session => ({ ...s, state: 'queued', queuePosition: q.position, liveLine: q.wait_reason?.message ?? 'Waiting in the queue', waitingFor: null })
    const messages = new Map<string, (typeof queue.waiting)[number]>()
    for (const q of queue.waiting) if (q.continue_session_id && !messages.has(q.continue_session_id)) messages.set(q.continue_session_id, q)
    const out = sessions.map((s) => {
      const q = s.runId ? waitingRuns.get(s.runId) : undefined
      if (q) return asQueued(s, q)
      const m = messages.get(s.id)
      return m && s.state !== 'working' && s.state !== 'needs_you' ? asQueued(s, m) : s
    })
    const listed = new Set(sessions.map((s) => s.id))
    for (const [id, q] of messages) {
      if (!listed.has(id)) out.push(asQueued(await sessionOf(id), q))
    }
    for (const q of queue.waiting) {
      if (byRun.has(q.run_id) || q.continue_session_id) continue
      out.push(
        fromRun(
          {
            id: q.run_id,
            agent: q.agent,
            title: q.title,
            prompt: q.title,
            state: 'queued',
            created_at: q.queued_at,
            queued_at: q.queued_at,
            wait_reason: q.wait_reason,
            created_by: { kind: 'system', name: 'queue', subject: 'queue', via: 'api' },
            project: '',
            attempt: 0,
            event_count: 0,
            group_key: '',
            max_attempts: 0,
            priority: q.priority,
            source: 'manual',
            source_ref: '',
          },
          q.position,
        ),
      )
    }
    return out
  },

  async listPastSessions({ cursor, archived }) {
    const { data } = await sessionList({ ...ok, query: { root_only: true, limit: PAGE, archived, ...projectScope(), ...(cursor ? { cursor } : {}) } })
    const parents = new Set(data.items.filter((s) => s.child_count > 0).map((s) => s.id))
    const kids = parents.size > 0 ? await childrenOf([...parents]) : []
    return { sessions: [...data.items.map((s) => toSession(s)), ...kids], nextCursor: data.next_cursor }
  },

  getSession: sessionOf,

  async startSession(input) {
    const namespace = await namespaceOf(input.agent)
    const { data } = await runCreate({
      ...ok,
      body: { agent: { name: input.agent, namespace }, prompt: input.prompt, idempotency_key: crypto.randomUUID(), ...projectScope(), ...(input.project ? { project: input.project } : {}) },
    })
    return fromRun(data)
  },

  async renameSession(id, title) {
    const { data } = await sessionRename({ ...ok, path: { id }, body: { name: title } })
    return toSession(data)
  },

  async archiveSession(id) {
    const { data } = await sessionArchive({ ...ok, path: { id }, body: { archived: true } })
    return toSession(data)
  },

  async stopSession(id, opts) {
    if (isRunId(id)) {
      const { data } = await runCancel({ ...ok, path: { id: runIdOf(id) }, body: {} })
      return { session: fromRun(data), stoppedChildren: 0 }
    }
    const { data } = await sessionInterrupt({ ...ok, path: { id }, body: { include_children: opts?.includeChildren ?? false } })
    return { session: await sessionOf(id), stoppedChildren: data.stopped.filter((s) => s !== id).length }
  },

  async recoverSession(id) {
    const { data } = await sessionRecover({ ...ok, path: { id } })
    return toSession(data)
  },

  async deleteSession(id, opts) {
    await sessionDelete({ ...ok, path: { id }, query: { force: opts?.force ?? false } })
  },

  async retryRun(runId) {
    const { data } = await runRetry({ ...ok, path: { id: runId }, body: {} })
    return fromRun(data)
  },

  async listQueuedMessages(sessionId) {
    if (isRunId(sessionId)) return []
    const lists = await Promise.all(['queued', 'held'].map((state) => allPages((cursor) => runList({ ...ok, query: { continue_session_id: sessionId, state, ...(cursor ? { cursor } : {}) } }).then((r) => r.data))))
    return lists
      .flat()
      .filter((r) => r.continue_session_id === sessionId && (r.state === 'queued' || r.state === 'held'))
      .map((r): TranscriptItem => ({ id: `queued-${r.id}`, at: r.created_at, kind: 'person_message', text: r.prompt, delivery: 'queued', actor: toActor(r.created_by, r.created_at) }))
  },

  async getTranscript(sessionId, opts = {}) {
    if (isRunId(sessionId)) return { items: [], olderCursor: null }
    const limit = opts.limit ?? PAGE
    const query: SessionItemsData['query'] = opts.before ? { before: opts.before, limit } : { tail: true, limit }
    const { data } = await sessionItems({ ...ok, path: { id: sessionId }, query })
    const items = toItems(data.items)
    const older = data.items.length >= limit && data.items[0] ? String(data.items[0].seq) : null
    if (opts.before) return { items, olderCursor: older }
    const approvals = await allPages((cursor) => approvalList({ ...ok, query: { session_id: sessionId, cursor, limit: 200 } }).then((r) => r.data))
    const first = items[0]?.at ?? ''
    const extra = approvals
      .filter((a) => a.state === 'pending' || a.created_at >= first)
      .map(approvalItem)
      .filter((x): x is TranscriptItem => x !== null)
    return { items: mergeByTime(items, extra), olderCursor: older }
  },

  async sendMessage(sessionId, input) {
    const { data } = await sessionSend({ ...ok, path: { id: sessionId }, body: { text: input.text, idempotency_key: input.idempotencyKey } })
    return { delivery: data.disposition as SendMessageResult['delivery'], ...(data.run_id ? { runId: data.run_id } : {}) }
  },

  async answerQuestion(approvalId, answers) {
    await approvalDecide({ ...ok, path: { id: approvalId }, body: { decision: 'approve', answers: answers.map((a) => ({ question_id: a.questionId, values: a.values })) } })
  },

  async decideTool(approvalId, decision) {
    await approvalDecide({ ...ok, path: { id: approvalId }, body: { decision: decision.approved ? 'approve' : 'reject', ...(decision.note ? { comment: decision.note } : {}) } })
  },

  async getApprovalTarget(id) {
    const { data } = await approvalGet({ ...ok, path: { id } })
    return { sessionId: data.session_id, changeId: data.kind === 'push' ? (data.change_id ?? null) : null, forge: data.kind === 'forge', settled: data.state !== 'pending', superseded: data.state === 'superseded' }
  },

  async getRunTarget(id) {
    const { data } = await runGet({ ...ok, path: { id } })
    const r = data.run
    const settled = ['succeeded', 'failed', 'cancelled'].includes(r.state)
    return { sessionId: r.session_id ?? RUN_PREFIX + r.id, changeId: null, forge: false, settled, superseded: false }
  },
}

type Payload<T> = (d: T) => ServerEventInput[]

function on<T>(fn: Payload<T>) {
  return (d: unknown) => fn(d as T)
}

/** Wire events of the main stream that belong to sessions and the queue of runs. */
export const sessionsEvents: EventMappers = {
  'session.created': on((s: Parameters<typeof toSession>[0]) => [{ type: 'session.upsert', session: toSession(s) }]),
  'session.updated': on((s: Parameters<typeof toSession>[0]) => [{ type: 'session.upsert', session: toSession(s) }]),
  'session.deleted': on((s: { id: string }) => [{ type: 'session.removed', sessionId: s.id }]),
  'run.created': on((r: Parameters<typeof fromRun>[0]) => (r.session_id ? [] : runEvent(r))),
  'run.updated': on((r: Parameters<typeof fromRun>[0]) => (r.session_id ? [{ type: 'session.removed', sessionId: RUN_PREFIX + r.id }] : runEvent(r))),
  'approval.created': on((a: Approval) => approvalEvent(a, 'transcript.append')),
  'approval.decided': on((a: Approval) => approvalEvent(a, 'transcript.update')),
}

function runEvent(r: Parameters<typeof fromRun>[0]): ServerEventInput[] {
  return r.continue_session_id ? [{ type: 'invalidate', key: ['sessions'] }] : [{ type: 'session.upsert', session: fromRun(r) }]
}

function approvalEvent(a: Approval, type: 'transcript.append' | 'transcript.update'): ServerEventInput[] {
  if (a.kind === 'forge') return [{ type: 'invalidate', key: ['forge', a.id] }]
  const item = approvalItem(a)
  return item ? [{ type, sessionId: a.session_id, item }] : []
}

/** A call the server cut short answers with an error whose output is "interrupted": that is a stop, not a failure. */
export function callState(isError: boolean | undefined, output: string | undefined): 'done' | 'failed' | 'stopped' {
  return !isError ? 'done' : output === 'interrupted' ? 'stopped' : 'failed'
}

/** The stream of one open session. */
export const sessionStreamEvents: EventMappers = {
  item: (d, ctx) => {
    const i = d as Item
    const sessionId = ctx.sessionId ?? ''
    if (i.kind === 'tool_result' && i.tool) {
      return [{ type: 'transcript.tool_result', sessionId, callId: i.tool.call_id, output: i.tool.output ?? '', failed: i.tool.is_error, at: i.at }]
    }
    const item = toItem(i)
    return item ? [{ type: 'transcript.append', sessionId, item }] : []
  },
  delta: (d, ctx) => {
    const x = d as { item_id: string; text: string }
    return [{ type: 'transcript.text', sessionId: ctx.sessionId ?? '', itemId: x.item_id, append: x.text, streaming: true }]
  },
  state: (d) => [{ type: 'session.upsert', session: toSession(d as Parameters<typeof toSession>[0]) }],
}
