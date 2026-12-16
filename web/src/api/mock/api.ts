import { parse } from 'yaml'
import type { ConsoleApi } from '../client'
import {
  ApiError,
  type AgentOption,
  type AnswerInput,
  type ApproveInput,
  type ChangeSet,
  type ConfigKind,
  type ConfigObject,
  type ConfigObjectSummary,
  type ConfigSchema,
  type Dashboard,
  type FieldError,
  type FilePatch,
  type FileText,
  type NewReviewComment,
  type Person,
  type Review,
  type ReviewComment,
  type SaveConfigInput,
  type SaveConfigResult,
  type Schedule,
  type SystemInfo,
  type ScheduleInput,
  type SendBackInput,
  type SendMessageInput,
  type SendMessageResult,
  type Session,
  type StartSessionInput,
  type StopResult,
  type TranscriptItem,
  type TranscriptPage,
  type TriggerRun,
  type Webhook,
  type WebhookInput,
  type WebhookTestResult,
} from '../types'
import type { Target } from '../http/sessions'
import { descendants } from '../tree'
import type { Core} from './core';
import { SYSTEM_ACTOR, type Area } from './core'
import { computeUsedBy, KIND_META, nextResourceVersion } from './fixtures/config'
import { diffFor } from './fixtures/changes'
import { AreaMock } from './area'
import { checkAgainstSchema } from './schemaCheck'
import { CRD_SCHEMAS } from './schemas'
import type { Simulation } from './sim'
import { configKinds } from './world'

const clone = <T>(v: T): T => structuredClone(v)

function conflict(message: string, current: unknown): ApiError {
  return new ApiError({ code: 'conflict', message, detail: 'The version you sent is not the current one.', current })
}

/** The input without its `baseVersion`: that one is a precondition, not a field. */
function withoutBase<T extends { baseVersion?: number }>(input: T): Omit<T, 'baseVersion'> {
  const copy = { ...input }
  delete copy.baseVersion
  return copy
}

function humanCron(cron: string): string {
  const m = /^(\d+) (\d+) \* \* (\*|[0-6]|[0-6]-[0-6])$/.exec(cron.trim())
  if (!m) return `Cron ${cron}`
  const [, mi, h, d] = m
  const time = `${String(h).padStart(2, '0')}:${String(mi).padStart(2, '0')}`
  const days = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday']
  if (d === '*') return `Every day at ${time}`
  if (d!.includes('-')) return d === '1-5' ? `Weekdays at ${time}` : `Days ${d} at ${time}`
  return `Every ${days[Number(d)]} at ${time}`
}

export class MockApi implements ConsoleApi {
  private idem = new Map<string, SendMessageResult>()
  private seq = 0

  private readonly area: AreaMock

  constructor(private readonly core: Core, private readonly sim: Simulation) {
    this.area = new AreaMock(core)
  }

  // ----- Matrix, alerts, queue and activity: see area.ts -----
  listMatrixChats = () => this.area.listMatrixChats()
  listMatrixRequests = () => this.area.listMatrixRequests()
  allowMatrixChat: ConsoleApi['allowMatrixChat'] = (r, i) => this.area.allowMatrixChat(r, i)
  blockMatrixChat: ConsoleApi['blockMatrixChat'] = (r, s) => this.area.blockMatrixChat(r, s)
  approveMatrixRequest: ConsoleApi['approveMatrixRequest'] = (id, i) => this.area.approveMatrixRequest(id, i)
  rejectMatrixRequest: ConsoleApi['rejectMatrixRequest'] = (id, s) => this.area.rejectMatrixRequest(id, s)
  getAlertSettings = () => this.area.getAlertSettings()
  putAlertSettings: ConsoleApi['putAlertSettings'] = (s) => this.area.putAlertSettings(s)
  getQueue = () => this.area.getQueue()
  listActiveRuns = () => this.area.listActiveRuns()
  pauseQueue: ConsoleApi['pauseQueue'] = (i) => this.area.pauseQueue(i)
  resumeQueue: ConsoleApi['resumeQueue'] = (i) => this.area.resumeQueue(i)
  moveRun: ConsoleApi['moveRun'] = (id, p) => this.area.moveRun(id, p)
  releaseRun: ConsoleApi['releaseRun'] = (id) => this.area.releaseRun(id)
  listQuotas = () => this.area.listQuotas()
  resetQuota: ConsoleApi['resetQuota'] = (k) => this.area.resetQuota(k)
  listAudit: ConsoleApi['listAudit'] = (f, c) => this.area.listAudit(f, c)

  private get w() {
    return this.core.world
  }
  private call<T>(area: Area | null, fn: () => T): Promise<T> {
    return this.core.call(area, fn)
  }
  private id(prefix: string): string {
    return `${prefix}-${this.core.now().toString(36)}${++this.seq}`
  }

  // ----- system -----
  getSystem(): Promise<SystemInfo> {
    return this.call(null, () => ({
      name: 'any-agents',
      version: '0.0.0',
      kagent: { version: '0.0.0', reachable: this.w.scenario !== 'offline' },
      features: { schedules: true, webhooks: true },
      modules: [
        { id: 'rag', title: 'RAG', status: 'external', url: 'https://rag.example.com' },
        { id: 'skills', title: 'Skills', status: 'placeholder' },
        { id: 'specs', title: 'Specifications', status: 'external', url: 'https://specs.example.com' },
      ],
    }))
  }

  // ----- person -----
  getMe(): Promise<Person> {
    return this.call(null, () => clone(this.w.me))
  }
  renewSession(): Promise<Person> {
    return this.call(null, () => {
      this.w.me.sessionExpiresAt = this.core.iso(this.core.now() + 8 * 3600_000)
      return clone(this.w.me)
    })
  }

  // ----- dashboard -----
  getDashboard(): Promise<Dashboard> {
    return this.call('dashboard', () => {
      const live = this.w.sessions.filter((s) => !s.archived)
      const counts: Record<string, number> = {}
      for (const s of live) counts[s.state] = (counts[s.state] ?? 0) + 1
      return clone({
        generatedAt: this.core.iso(),
        counts,
        queue: this.core.queueSummary(),
        health: this.w.health,
        pools: [{ name: 'default', slotsUsed: live.filter((s) => s.state === 'working').length, slotsTotal: this.w.limit, workers: 2, fits: true, note: '' }],
        quotas: [],
        last24h: { runsSucceeded: 14, runsFailed: 1, recovered: 0, quotaHits: 0, deliveriesAccepted: 9, deliveriesIgnored: 2 },
        attention: [...this.w.attention].sort((a, b) => a.since.localeCompare(b.since)),
        working: live.filter((s) => s.state === 'working'),
        finished: { since: this.w.finishedSince, sessions: live.filter((s) => s.state === 'done' && s.updatedAt >= this.w.finishedSince) },
      })
    })
  }

  // ----- sessions -----
  listAgents(): Promise<AgentOption[]> {
    return this.call('sessions', () => clone(this.w.agents))
  }
  listSessions(): Promise<Session[]> {
    return this.call('sessions', () => clone(this.w.sessions))
  }
  getSession(id: string): Promise<Session> {
    return this.call('sessions', () => clone(this.core.session(id)))
  }
  startSession(input: StartSessionInput): Promise<Session> {
    return this.call('sessions', () => {
      const agent = this.w.agents.find((a) => a.name === input.agent)
      if (!agent) throw new ApiError({ code: 'validation', message: 'Pick an agent that exists.', detail: `unknown agent ${input.agent}` })
      if (input.prompt.trim() === '') throw new ApiError({ code: 'validation', message: 'Write what the agent should do.' })
      const actor = this.core.person()
      const id = this.id('s')
      const at = this.core.iso()
      const running = this.w.sessions.filter((s) => s.state === 'working').length
      const state = running >= this.w.limit ? 'queued' : 'working'
      this.w.sessions.push({
        id, parentId: null, title: input.prompt.trim().split('\n')[0]!.slice(0, 80), agent: input.agent, state, startedBy: actor, createdAt: at, updatedAt: at,
        liveLine: state === 'working' ? 'Starting up' : null, queuePosition: null, waitingFor: null, childCount: 0, archived: false,
        failure: null, project: input.project ?? null, runId: null, subagents: [],
      })
      this.w.transcripts.set(id, [{ id: `${id}-i1`, at, kind: 'person_message', text: input.prompt, delivery: 'delivered', actor }])
      this.core.touch(id, actor, () => {})
      if (state === 'working') this.sim.startWork(id, this.core.rng.int(10, 24))
      this.core.emitQueue(actor)
      return clone(this.core.session(id))
    })
  }
  renameSession(id: string, title: string): Promise<Session> {
    return this.call('sessions', () => {
      if (title.trim() === '') throw new ApiError({ code: 'validation', message: 'The title cannot be empty.' })
      return clone(this.core.touch(id, this.core.person(), (s) => { s.title = title.trim() }))
    })
  }
  archiveSession(id: string): Promise<Session> {
    return this.call('sessions', () => clone(this.core.touch(id, this.core.person(), (s) => { s.archived = true })))
  }
  stopSession(id: string, opts?: { includeChildren: boolean }): Promise<StopResult> {
    return this.call('sessions', () => {
      const actor = this.core.person()
      const targets = [this.core.session(id), ...(opts?.includeChildren === false ? [] : descendants(this.w.sessions, id))].filter((s) => ['working', 'queued', 'needs_you'].includes(s.state))
      for (const s of targets) {
        this.sim.stopWork(s.id)
        this.core.touch(s.id, actor, (x) => { x.state = 'stopped'; x.liveLine = null; x.waitingFor = null })
        this.core.resolveAttention((a) => a.sessionId === s.id, actor)
      }
      this.core.emitQueue(actor)
      return { session: clone(this.core.session(id)), stoppedChildren: targets.filter((s) => s.id !== id).length }
    })
  }

  recoverSession(id: string): Promise<Session> {
    return this.call('sessions', () => clone(this.core.touch(id, this.core.person(), (s) => { s.state = 'working'; s.failure = null; s.liveLine = 'Recovering' })))
  }
  deleteSession(id: string): Promise<void> {
    return this.call('sessions', () => {
      this.core.session(id)
      this.w.sessions = this.w.sessions.filter((s) => s.id !== id)
      this.core.emit({ type: 'session.removed', sessionId: id }, this.core.person())
    })
  }
  retryRun(runId: string): Promise<Session> {
    return this.call('sessions', () => clone(this.core.session(runId)))
  }
  getApprovalTarget(id: string): Promise<Target> {
    return this.call('sessions', () => {
      const a = this.w.attention.find((x) => 'approvalId' in x && x.approvalId === id)
      if (a && a.sessionId) return { sessionId: a.sessionId, changeId: a.kind === 'approve_push' ? a.changeSetId : null, settled: false }
      for (const [sessionId, items] of this.w.transcripts) {
        const it = items.find((i) => (i.kind === 'question' || i.kind === 'approval_request') && i.approvalId === id)
        if (it) return { sessionId, changeId: null, settled: true }
      }
      for (const cs of this.w.changeSets.values()) if (cs.approvalId === id) return { sessionId: cs.sessionId, changeId: cs.id, settled: cs.state !== 'pending' }
      throw new ApiError({ code: 'not_found', message: 'This approval does not exist.' })
    })
  }
  getRunTarget(id: string): Promise<Target> {
    return this.call('sessions', () => {
      const s = this.w.sessions.find((x) => x.id === id || `r-${x.id}` === id)
      if (!s) throw new ApiError({ code: 'not_found', message: 'This run does not exist.' })
      return { sessionId: s.id, changeId: null, settled: ['done', 'failed', 'stopped'].includes(s.state) }
    })
  }
  markVisit(): Promise<void> {
    return this.call(null, () => {})
  }

  // ----- transcript -----
  getTranscript(sessionId: string, opts: { before?: string; limit?: number } = {}): Promise<TranscriptPage> {
    return this.call('transcript', () => {
      this.core.session(sessionId)
      const all = this.w.transcripts.get(sessionId) ?? []
      const limit = Math.min(Math.max(opts.limit ?? 50, 1), 200)
      let end = all.length
      if (opts.before) {
        const m = /^t1:(\d+)$/.exec(atob(opts.before))
        if (!m) throw new ApiError({ code: 'validation', message: 'That page cursor is not valid.' })
        end = Math.min(Number(m[1]), all.length)
      }
      const start = Math.max(0, end - limit)
      return { items: clone(all.slice(start, end)), olderCursor: start > 0 ? btoa(`t1:${start}`) : null }
    })
  }
  sendMessage(sessionId: string, input: SendMessageInput): Promise<SendMessageResult> {
    return this.call('transcript', () => {
      const key = `${sessionId}:${input.idempotencyKey}`
      const seen = this.idem.get(key)
      if (seen) return seen
      if (input.text.trim() === '') throw new ApiError({ code: 'validation', message: 'Write a message first.' })
      const s = this.core.session(sessionId)
      const actor = this.core.person()
      const delivery = s.state === 'working' ? 'after_turn' : s.state === 'queued' ? 'queued' : 'delivered'
      const item: TranscriptItem = { id: this.id(`${sessionId}-m`), at: this.core.iso(), kind: 'person_message', text: input.text, delivery, actor }
      this.pushItem(sessionId, item, actor)
      if (['done', 'needs_you', 'stopped', 'failed'].includes(s.state) && s.state !== 'failed') {
        this.core.touch(sessionId, actor, (x) => { x.state = 'working'; x.liveLine = 'Reading your message'; x.waitingFor = null })
        this.sim.startWork(sessionId, this.core.rng.int(6, 12))
      }
      const out: SendMessageResult = { delivery }
      this.idem.set(key, out)
      return out
    })
  }
  private pushItem(sessionId: string, item: TranscriptItem, actor = SYSTEM_ACTOR(this.core.iso())): void {
    const list = this.w.transcripts.get(sessionId) ?? []
    list.push(item)
    this.w.transcripts.set(sessionId, list)
    this.core.emit({ type: 'transcript.append', sessionId, item: clone(item) }, actor)
  }
  private approvalItem(approvalId: string): { sessionId: string; item: TranscriptItem } | null {
    for (const [sessionId, list] of this.w.transcripts) {
      const item = list.find((i) => (i.kind === 'question' || i.kind === 'approval_request') && i.approvalId === approvalId)
      if (item) return { sessionId, item }
    }
    return null
  }
  answerQuestion(approvalId: string, answers: AnswerInput[]): Promise<void> {
    return this.call('transcript', () => {
      const actor = this.core.person()
      const found = this.approvalItem(approvalId)
      if (!found || found.item.kind !== 'question') throw new ApiError({ code: 'not_found', message: 'This question does not exist any more.' })
      const { sessionId, item } = found
      if (item.answered) throw conflict('This question was already answered.', clone(item))
      if (answers.length === 0 || answers.some((a) => a.values.length === 0)) throw new ApiError({ code: 'validation', message: 'Pick or write an answer.' })
      item.answered = true
      this.core.emit({ type: 'transcript.update', sessionId, item: clone(item) }, actor)
      this.core.resolveAttention((a) => a.kind === 'answer_question' && a.approvalId === approvalId, actor)
      this.core.touch(sessionId, actor, (s) => { s.state = 'working'; s.waitingFor = null; s.liveLine = 'Reading your answer' })
      this.sim.startWork(sessionId, this.core.rng.int(6, 12))
      this.core.emitQueue(actor)
    })
  }
  decideTool(approvalId: string, decision: { approved: boolean; note: string }): Promise<void> {
    return this.call('transcript', () => {
      const actor = this.core.person()
      const found = this.approvalItem(approvalId)
      if (!found || found.item.kind !== 'approval_request') throw new ApiError({ code: 'not_found', message: 'This approval request does not exist any more.' })
      const { sessionId, item } = found
      if (item.decision) throw conflict('This request was already decided.', clone(item))
      item.decision = decision
      this.core.emit({ type: 'transcript.update', sessionId, item: clone(item) }, actor)
      this.core.resolveAttention((a) => a.kind === 'approve_tool' && a.approvalId === approvalId, actor)
      this.core.touch(sessionId, actor, (s) => { s.state = 'working'; s.waitingFor = null })
      this.sim.startWork(sessionId, 6)
    })
  }

  // ----- changes and review -----
  private changeSet(sessionId: string): ChangeSet {
    const cs = this.w.changeSets.get(sessionId)
    if (!cs) throw new ApiError({ code: 'not_found', message: 'This session has no changes to review.' })
    return cs
  }
  getChangeSet(sessionId: string): Promise<ChangeSet> {
    return this.call('changes', () => clone(this.changeSet(sessionId)))
  }
  getFilePatch(sessionId: string, path: string): Promise<FilePatch> {
    return this.call('changes', () => {
      const cs = this.changeSet(sessionId)
      const f = cs.files.find((x) => x.path === path)
      const v = this.w.fileVersions.get(sessionId)?.get(path)
      if (!f || !v) throw new ApiError({ code: 'not_found', message: 'This file is not in the change set.' })
      return { path, oldPath: f.oldPath, headSha: cs.headSha, diff: f.binary || f.tooLarge ? null : diffFor(v) }
    })
  }
  getFileText(sessionId: string, path: string, side: 'old' | 'new'): Promise<FileText> {
    return this.call('changes', () => {
      const cs = this.changeSet(sessionId)
      const v = this.w.fileVersions.get(sessionId)?.get(path)
      if (!v) throw new ApiError({ code: 'not_found', message: 'This file is not in the change set.' })
      return { path, side, headSha: cs.headSha, text: side === 'old' ? v.oldText : v.newText, truncated: false }
    })
  }
  private review(sessionId: string): Review {
    const cs = this.changeSet(sessionId)
    let r = this.w.reviews.get(sessionId)
    if (!r) {
      r = { sessionId, changeSetId: cs.id, comments: [], viewed: [] }
      this.w.reviews.set(sessionId, r)
    }
    return r
  }
  getReview(sessionId: string): Promise<Review> {
    return this.call('changes', () => clone(this.review(sessionId)))
  }
  setFileViewed(sessionId: string, path: string, headSha: string, viewed: boolean): Promise<Review> {
    return this.call('changes', () => {
      const r = this.review(sessionId)
      const rest = r.viewed.filter((v) => !(v.path === path && v.headSha === headSha))
      const next = { ...r, viewed: viewed ? [...rest, { path, headSha }] : rest }
      this.w.reviews.set(sessionId, next)
      this.core.emit({ type: 'review.update', review: clone(next) }, this.core.person())
      return clone(next)
    })
  }
  addReviewComment(sessionId: string, c: NewReviewComment): Promise<ReviewComment> {
    return this.call('changes', () => {
      const cs = this.changeSet(sessionId)
      if (c.headSha !== cs.headSha) throw conflict('The agent added commits. Show the new version before commenting.', clone(cs))
      if (c.body.trim() === '') throw new ApiError({ code: 'validation', message: 'Write the comment first.' })
      const r = this.review(sessionId)
      const comment: ReviewComment = { ...c, id: this.id('c'), author: 'You', createdAt: this.core.iso(), outdated: false }
      const next = { ...r, comments: [...r.comments, comment] }
      this.w.reviews.set(sessionId, next)
      this.core.emit({ type: 'review.update', review: clone(next) }, this.core.person())
      return clone(comment)
    })
  }
  removeReviewComment(sessionId: string, commentId: string): Promise<Review> {
    return this.call('changes', () => {
      const r = this.review(sessionId)
      const next = { ...r, comments: r.comments.filter((c) => c.id !== commentId) }
      this.w.reviews.set(sessionId, next)
      this.core.emit({ type: 'review.update', review: clone(next) }, this.core.person())
      return clone(next)
    })
  }
  private checkHead(sessionId: string, input: { headSha: string; version: number; acknowledgeHidden?: boolean }): ChangeSet {
    const cs = this.changeSet(sessionId)
    if (cs.state !== 'pending') throw conflict('This change set was already decided.', clone(cs))
    if (cs.headSha !== input.headSha || cs.version !== input.version) {
      throw conflict('The agent added commits since you opened this. Review the new version.', clone(cs))
    }
    return cs
  }
  approveChangeSet(sessionId: string, input: ApproveInput): Promise<ChangeSet> {
    return this.call('changes', () => {
      const cs = this.checkHead(sessionId, input)
      if (cs.hidden.count > 0 && !input.acknowledgeHidden) throw conflict('Parts of this change are hidden. Say you know.', clone(cs))
      const actor = this.core.person()
      const done: ChangeSet = { ...cs, state: 'pushed', version: cs.version + 1, decidedBy: actor }
      this.w.changeSets.set(sessionId, done)
      this.core.emit({ type: 'changeset.update', changeSet: clone(done) }, actor)
      this.core.resolveAttention((a) => a.kind === 'approve_push' && a.sessionId === sessionId, actor)
      this.pushItem(sessionId, { id: this.id(`${sessionId}-p`), at: this.core.iso(), kind: 'agent_text', text: `Pushed ${cs.commits.length} commits to ${cs.repository}, branch ${cs.branch}.`, streaming: false })
      this.core.touch(sessionId, actor, (s) => { s.state = 'done'; s.waitingFor = null; s.liveLine = null })
      return clone(done)
    })
  }
  sendBackChangeSet(sessionId: string, input: SendBackInput): Promise<ChangeSet> {
    return this.call('changes', () => {
      const cs = this.checkHead(sessionId, input)
      const actor = this.core.person()
      const r = this.review(sessionId)
      const next = r
      this.core.emit({ type: 'review.update', review: clone(next) }, actor)
      const lines = r.comments.map((c) => `${c.path}:${c.line} (${c.side}): ${c.body}`)
      const text = [input.note.trim(), ...lines].filter(Boolean).join('\n') || 'Please look at this again.'
      this.pushItem(sessionId, { id: this.id(`${sessionId}-m`), at: this.core.iso(), kind: 'person_message', text, delivery: 'delivered', actor }, actor)
      const sent: ChangeSet = { ...cs, state: 'rejected', decidedBy: actor }
      this.w.changeSets.set(sessionId, sent)
      this.core.emit({ type: 'changeset.update', changeSet: clone(sent) }, actor)
      this.core.resolveAttention((a) => a.kind === 'approve_push' && a.sessionId === sessionId, actor)
      this.core.touch(sessionId, actor, (s) => { s.state = 'working'; s.waitingFor = null; s.liveLine = 'Reading your comments' })
      this.sim.startWork(sessionId, 5, 'review')
      this.core.emitQueue(actor)
      return clone(sent)
    })
  }

  // ----- settings -----
  listConfigKinds(): Promise<ConfigKind[]> {
    return this.call('config', () => clone(configKinds()))
  }
  getConfigSchema(id: string): Promise<ConfigSchema> {
    return this.call('config', () => {
      const crd = CRD_SCHEMAS[this.kindName(id)]
      return clone({ spec: crd?.spec ?? { type: 'object' }, status: crd?.status ?? null })
    })
  }
  private kindName(id: string): string {
    const m = KIND_META.find((x) => x.id === id)
    if (!m) throw new ApiError({ code: 'not_found', message: `There is no kind ${id}.` })
    return m.kind
  }
  private idOf(kind: string): string {
    return KIND_META.find((x) => x.kind === kind)?.id ?? kind
  }
  /** What the server shows: the kind id, and who uses the object by kind id. */
  private out(o: ConfigObject): ConfigObject {
    const all = [...this.w.config.values()].flat()
    const used = computeUsedBy(all).get(`${o.kind}/${o.name}`) ?? []
    return { ...clone(o), kind: this.idOf(o.kind), usedBy: used.map((u) => ({ kind: this.idOf(u.kind), name: u.name })) }
  }
  private objects(id: string): ConfigObject[] {
    const list = this.w.config.get(this.kindName(id))
    if (!list) throw new ApiError({ code: 'not_found', message: `There is no kind ${id}.` })
    return list
  }
  private secret(namespace: string, name: string): ConfigObject {
    if (name !== 'anthropic-key') throw new ApiError({ code: 'not_found', message: 'No object refers to a Secret of this name.' })
    return {
      kind: 'secrets', name, namespace, object: { keys: ['api-key'] }, yaml: 'keys:\n  - api-key\n', resourceVersion: '1',
      managedBy: { source: 'unknown', writable: false, reason: 'Secrets are shown by name and key names only.' },
      usedBy: [{ kind: 'modelconfigs', name: 'claude-opus-5-5' }], conditions: [], readiness: 'unknown', summary: 'One key: api-key',
    }
  }
  listConfigObjects(id: string): Promise<ConfigObjectSummary[]> {
    return this.call('config', () => {
      if (id === 'secrets') throw new ApiError({ code: 'forbidden', message: 'Secrets are never listed. Open one from the object that refers to it.' })
      return this.objects(id).map((o) => {
        const { object: _o, yaml: _y, ...rest } = this.out(o)
        void _o
        void _y
        return rest
      })
    })
  }
  private find(id: string, namespace: string, name: string): ConfigObject {
    const o = this.objects(id).find((x) => x.name === name && x.namespace === namespace)
    if (!o) throw new ApiError({ code: 'not_found', message: `${id} ${name} does not exist.` })
    return o
  }
  getConfigObject(id: string, namespace: string, name: string): Promise<ConfigObject> {
    return this.call('config', () => (id === 'secrets' ? this.secret(namespace, name) : this.out(this.find(id, namespace, name))))
  }
  private validateDoc(kind: string, yamlText: string): { doc: Record<string, unknown>; errors: FieldError[] } {
    let doc: unknown
    try {
      doc = parse(yamlText)
    } catch (e) {
      throw new ApiError({ code: 'validation', message: 'The YAML cannot be read.', detail: e instanceof Error ? e.message : String(e) })
    }
    if (!doc || typeof doc !== 'object' || Array.isArray(doc)) throw new ApiError({ code: 'validation', message: 'The document must be one object.' })
    const d = doc as Record<string, unknown>
    const errors: FieldError[] = []
    if (d.kind !== kind) errors.push({ path: 'kind', message: `must be ${kind}` })
    const meta = d.metadata as { name?: string } | undefined
    if (!meta?.name) errors.push({ path: 'metadata.name', message: 'is required' })
    const crd = CRD_SCHEMAS[kind]
    if (crd) errors.push(...checkAgainstSchema(crd.spec, d.spec ?? {}, 'spec').errors)
    return { doc: d, errors }
  }
  private readOnly(o: ConfigObject): ApiError {
    return new ApiError({ code: 'read_only', message: o.managedBy.reason ?? 'This object is read only.', detail: `managed by ${o.managedBy.source}` })
  }
  saveConfigObject(id: string, namespace: string, name: string, input: SaveConfigInput): Promise<SaveConfigResult> {
    return this.call('config', () => {
      const o = this.find(id, namespace, name)
      if (!o.managedBy.writable) throw this.readOnly(o)
      if (input.resourceVersion !== o.resourceVersion) throw conflict('This object changed after you opened it.', this.out(o))
      const { doc, errors } = this.validateDoc(o.kind, input.yaml)
      if ((doc.metadata as { name?: string }).name !== name) errors.push({ path: 'metadata.name', message: 'cannot be changed; use "Copy as new"' })
      if (errors.length > 0) return { ok: false, fieldErrors: errors, object: null }
      if (input.dryRun) return { ok: true, fieldErrors: [], object: this.out(o) }
      o.object = { ...doc, ...(o.object.status ? { status: o.object.status } : {}) }
      o.yaml = input.yaml
      o.resourceVersion = nextResourceVersion()
      o.changedBy = this.core.person()
      this.core.emit({ type: 'config.changed', kind: id, namespace, name, deleted: false }, o.changedBy)
      return { ok: true, fieldErrors: [], object: this.out(o) }
    })
  }
  createConfigObject(id: string, namespace: string, name: string, yamlText: string, dryRun = false): Promise<SaveConfigResult> {
    return this.call('config', () => {
      const kind = this.kindName(id)
      const list = this.objects(id)
      const { doc, errors } = this.validateDoc(kind, yamlText)
      const meta = doc.metadata as { name?: string; namespace?: string }
      if (meta.name !== name) errors.push({ path: 'metadata.name', message: `must be ${name}, the name in the path` })
      if (list.some((x) => x.name === name && x.namespace === namespace)) errors.push({ path: 'metadata.name', message: 'is already used' })
      if (errors.length > 0) return { ok: false, fieldErrors: errors, object: null }
      const object: ConfigObject = {
        kind, name, namespace, object: doc, yaml: yamlText, resourceVersion: nextResourceVersion(),
        managedBy: { source: 'console', writable: true }, usedBy: [], conditions: [], readiness: 'unknown', summary: 'Just created from the console.',
        changedBy: this.core.person(),
      }
      if (dryRun) return { ok: true, fieldErrors: [], object: this.out(object) }
      list.push(object)
      this.core.emit({ type: 'config.changed', kind: id, namespace, name, deleted: false }, this.core.person())
      return { ok: true, fieldErrors: [], object: this.out(object) }
    })
  }

  deleteConfigObject(id: string, namespace: string, name: string): Promise<void> {
    return this.call('config', () => {
      const o = this.find(id, namespace, name)
      if (!o.managedBy.writable) throw this.readOnly(o)
      this.w.config.set(o.kind, this.objects(id).filter((x) => x !== o))
      this.core.emit({ type: 'config.changed', kind: id, namespace, name, deleted: true }, this.core.person())
    })
  }

  /** Counts a change of a webhook or schedule, names who made it and tells everyone. Returns a copy. */
  private changed<T extends Webhook | Schedule>(o: T, type: 'webhook.upsert' | 'schedule.upsert', actor = this.core.person(), announce = true): T {
    o.version += 1
    o.changedBy = actor
    if (announce) this.core.emit(type === 'webhook.upsert' ? { type, webhook: clone(o as Webhook) } : { type, schedule: clone(o as Schedule) }, actor)
    return clone(o)
  }

  /**
   * Test hook: something outside the page (a helper session over MCP) changes a webhook or a schedule.
   * `announce: false` leaves the event stream silent, so the page learns of it only from a 409.
   */
  editTriggerOutside(kind: 'webhook' | 'schedule', id: string, patch: Partial<WebhookInput> & Partial<ScheduleInput>, who = 'helper session', announce = true): void {
    const actor = this.core.actor('mcp', who)
    const fields = withoutBase(patch)
    if (kind === 'webhook') {
      const w = this.webhook(id)
      Object.assign(w, fields)
      w.variables = this.variables(w.prompt)
      this.changed(w, 'webhook.upsert', actor, announce)
    } else {
      const s = this.schedule(id)
      Object.assign(s, fields)
      s.humanTime = humanCron(s.cron)
      s.variables = this.variables(s.prompt)
      s.nextRuns = this.nextRuns(s.enabled)
      this.changed(s, 'schedule.upsert', actor, announce)
    }
  }

  // ----- webhooks -----
  listWebhooks(): Promise<Webhook[]> {
    return this.call('webhooks', () => clone(this.w.webhooks))
  }
  private webhook(id: string): Webhook {
    const w = this.w.webhooks.find((x) => x.id === id)
    if (!w) throw new ApiError({ code: 'not_found', message: 'This webhook does not exist.' })
    return w
  }
  getWebhook(id: string): Promise<Webhook> {
    return this.call('webhooks', () => clone(this.webhook(id)))
  }
  private variables(prompt: string): string[] {
    return [...new Set([...prompt.matchAll(/\{\{(\w+)\}\}/g)].map((m) => m[1]!))]
  }
  private checkInput(i: { name: string; agent: string; prompt: string }) {
    if (i.name.trim() === '') throw new ApiError({ code: 'validation', message: 'Give it a name.' })
    if (!this.w.agents.some((a) => a.name === i.agent)) throw new ApiError({ code: 'validation', message: 'Pick an agent that exists.' })
    if (i.prompt.trim() === '') throw new ApiError({ code: 'validation', message: 'Write the prompt.' })
  }
  createWebhook(input: WebhookInput): Promise<Webhook> {
    return this.call('webhooks', () => {
      this.checkInput(input)
      const webhook: Webhook = {
        id: this.id('wh'), name: input.name.trim(), url: `https://agents.example.com/hooks/${input.name.trim().replace(/\s+/g, '-')}`, signature: input.signature,
        enabled: input.enabled, agent: input.agent, prompt: input.prompt, variables: this.variables(input.prompt), maxRunsPerDay: input.maxRunsPerDay,
        lastRun: null, version: 1, changedBy: this.core.person(),
      }
      this.w.webhooks.push(webhook)
      this.core.emit({ type: 'webhook.upsert', webhook: clone(webhook) }, this.core.person())
      return clone(webhook)
    })
  }
  updateWebhook(id: string, input: WebhookInput): Promise<Webhook> {
    return this.call('webhooks', () => {
      this.checkInput(input)
      const w = this.webhook(id)
      if (input.baseVersion !== undefined && input.baseVersion !== w.version) throw conflict('This webhook was changed while you were editing it.', clone(w))
      const fields = withoutBase(input)
      Object.assign(w, { ...fields, name: input.name.trim(), variables: this.variables(input.prompt) })
      return this.changed(w, 'webhook.upsert')
    })
  }
  deleteWebhook(id: string): Promise<void> {
    return this.call('webhooks', () => {
      this.webhook(id)
      this.w.webhooks = this.w.webhooks.filter((x) => x.id !== id)
      this.core.emit({ type: 'webhook.removed', webhookId: id }, this.core.person())
    })
  }
  setWebhookEnabled(id: string, enabled: boolean): Promise<Webhook> {
    return this.call('webhooks', () => {
      const w = this.webhook(id)
      w.enabled = enabled
      return this.changed(w, 'webhook.upsert')
    })
  }
  testWebhook(id: string, samplePayload: string): Promise<WebhookTestResult> {
    return this.call('webhooks', () => {
      const w = this.webhook(id)
      let payload: Record<string, unknown>
      try {
        payload = JSON.parse(samplePayload) as Record<string, unknown>
      } catch {
        throw new ApiError({ code: 'validation', message: 'The sample payload is not valid JSON.' })
      }
      const renderedPrompt = w.prompt.replace(/\{\{(\w+)\}\}/g, (_m, k: string) => (payload[k] !== undefined ? String(payload[k]) : `<${k} is missing>`))
      return { renderedPrompt, signatureOk: true, runId: null }
    })
  }
  private record(kind: 'webhook' | 'schedule', triggerId: string, agent: string, prompt: string): TriggerRun {
    const actor = this.core.actor(kind, kind === 'webhook' ? this.webhook(triggerId).name : this.schedule(triggerId).name)
    const running = this.w.sessions.filter((s) => s.state === 'working').length
    const sid = this.id('s')
    const at = this.core.iso()
    const state = running >= this.w.limit ? 'queued' : 'working'
    this.w.sessions.push({
      id: sid, parentId: null, title: prompt.slice(0, 80), agent, state, startedBy: actor, createdAt: at, updatedAt: at, liveLine: state === 'working' ? 'Starting up' : null,
      queuePosition: null, waitingFor: null, childCount: 0, archived: false, failure: null, project: null, runId: null, subagents: [],
    })
    this.w.transcripts.set(sid, [{ id: `${sid}-i1`, at, kind: 'person_message', text: prompt, delivery: 'delivered', actor }])
    this.core.touch(sid, actor, () => {})
    if (state === 'working') this.sim.startWork(sid, this.core.rng.int(8, 18))
    const run: TriggerRun = { id: this.id('r'), triggerId, triggerKind: kind, at, state: 'succeeded', sessionId: sid, message: 'Started by hand' }
    this.w.runs.push(run)
    this.core.emit({ type: 'run.append', run: clone(run) }, this.core.person())
    this.core.emitQueue()
    return run
  }
  runWebhookNow(id: string): Promise<TriggerRun> {
    return this.call('webhooks', () => {
      const w = this.webhook(id)
      const run = this.record('webhook', id, w.agent, w.prompt.replace(/\{\{(\w+)\}\}/g, '<$1>'))
      w.lastRun = run
      return clone(run)
    })
  }
  listWebhookRuns(id: string): Promise<TriggerRun[]> {
    return this.call('webhooks', () => {
      this.webhook(id)
      return clone(this.w.runs.filter((r) => r.triggerId === id).sort((a, b) => b.at.localeCompare(a.at)))
    })
  }

  // ----- schedules -----
  listSchedules(): Promise<Schedule[]> {
    return this.call('schedules', () => clone(this.w.schedules))
  }
  private schedule(id: string): Schedule {
    const s = this.w.schedules.find((x) => x.id === id)
    if (!s) throw new ApiError({ code: 'not_found', message: 'This schedule does not exist.' })
    return s
  }
  getSchedule(id: string): Promise<Schedule> {
    return this.call('schedules', () => clone(this.schedule(id)))
  }
  private nextRuns(enabled: boolean): string[] {
    if (!enabled) return []
    return [1, 2, 3].map((d) => this.core.iso(this.core.now() + d * 24 * 3600_000))
  }
  private checkSchedule(i: ScheduleInput) {
    this.checkInput(i)
    if (!/^\S+( \S+){4}$/.test(i.cron.trim())) throw new ApiError({ code: 'validation', message: 'The cron text needs five parts, such as 0 6 * * 1.' })
  }
  createSchedule(input: ScheduleInput): Promise<Schedule> {
    return this.call('schedules', () => {
      this.checkSchedule(input)
      const fields = withoutBase(input)
      const s: Schedule = { id: this.id('sc'), ...fields, name: input.name.trim(), humanTime: humanCron(input.cron), variables: this.variables(input.prompt), nextRuns: this.nextRuns(input.enabled), lastRun: null, version: 1, changedBy: this.core.person() }
      this.w.schedules.push(s)
      this.core.emit({ type: 'schedule.upsert', schedule: clone(s) }, this.core.person())
      return clone(s)
    })
  }
  updateSchedule(id: string, input: ScheduleInput): Promise<Schedule> {
    return this.call('schedules', () => {
      this.checkSchedule(input)
      const s = this.schedule(id)
      if (input.baseVersion !== undefined && input.baseVersion !== s.version) throw conflict('This schedule was changed while you were editing it.', clone(s))
      const fields = withoutBase(input)
      Object.assign(s, { ...fields, name: input.name.trim(), humanTime: humanCron(input.cron), variables: this.variables(input.prompt), nextRuns: this.nextRuns(input.enabled) })
      return this.changed(s, 'schedule.upsert')
    })
  }
  deleteSchedule(id: string): Promise<void> {
    return this.call('schedules', () => {
      this.schedule(id)
      this.w.schedules = this.w.schedules.filter((x) => x.id !== id)
      this.core.emit({ type: 'schedule.removed', scheduleId: id }, this.core.person())
    })
  }
  setScheduleEnabled(id: string, enabled: boolean): Promise<Schedule> {
    return this.call('schedules', () => {
      const s = this.schedule(id)
      s.enabled = enabled
      s.nextRuns = this.nextRuns(enabled)
      return this.changed(s, 'schedule.upsert')
    })
  }
  runScheduleNow(id: string): Promise<TriggerRun> {
    return this.call('schedules', () => {
      const s = this.schedule(id)
      const run = this.record('schedule', id, s.agent, s.prompt.replace(/\{\{(\w+)\}\}/g, (_m, k: string) => (k === 'date' ? this.core.iso().slice(0, 10) : `<${k}>`)))
      s.lastRun = run
      return clone(run)
    })
  }
  listScheduleRuns(id: string): Promise<TriggerRun[]> {
    return this.call('schedules', () => {
      this.schedule(id)
      return clone(this.w.runs.filter((r) => r.triggerId === id).sort((a, b) => b.at.localeCompare(a.at)))
    })
  }
}
