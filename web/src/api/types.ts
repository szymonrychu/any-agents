// Data shapes of the console API (after frontend-needs.md).
// Enums may grow: every open enum accepts any string, and the helpers below map
// unknown values to "unknown" instead of crashing.

export type OpenString<T extends string> = T | (string & {})

// ---------- system ----------

export type ModuleStatus = OpenString<'placeholder' | 'external' | 'native'>

export interface SystemModule {
  id: OpenString<'rag' | 'skills' | 'specs'>
  title: string
  status: ModuleStatus
  /** where an external module lives; absent for a placeholder */
  url?: string
}

export interface SystemInfo {
  name: string
  version: string
  kagent: { version: string; reachable: boolean }
  features: Record<string, boolean>
  modules: SystemModule[]
}

// ---------- actors and people ----------

export type ActorKind = 'person' | 'mcp' | 'webhook' | 'schedule' | 'git' | 'system'

export interface Actor {
  kind: OpenString<ActorKind>
  name: string
  /** ISO time of the change */
  at: string
}

export interface Person {
  id: string
  name: string
  roles: string[]
  /** names of the operations the person may call; writes and admin actions show only when listed */
  operations: string[]
  /** absolute time the browser session ends; null when the issuer gives no end */
  sessionExpiresAt: string | null
}

// ---------- errors ----------

export type ApiErrorCode =
  | 'unauthenticated'
  | 'forbidden'
  | 'not_found'
  | 'conflict'
  | 'validation'
  | 'read_only'
  | 'precondition_failed'
  | 'limit_reached'
  | 'unavailable'
  | 'offline'
  | 'internal'

/** The one error shape of the API: code, message for a person, detail, retryable. */
export class ApiError extends Error {
  readonly code: OpenString<ApiErrorCode>
  readonly detail: string
  readonly retryable: boolean
  readonly status: number
  /** 409 and 412 carry the current object so the caller can show both versions */
  readonly current: unknown
  /** field errors of a validation failure, by dotted path */
  readonly fields: readonly { path: string; message: string }[]
  /** 503 with Retry-After: when to try again */
  readonly retryAfterMs: number | null

  constructor(init: {
    code: OpenString<ApiErrorCode>
    message: string
    detail?: string
    retryable?: boolean
    status?: number
    current?: unknown
    fields?: readonly { path: string; message: string }[]
    retryAfterMs?: number | null
  }) {
    super(init.message)
    this.name = 'ApiError'
    this.code = init.code
    this.detail = init.detail ?? ''
    this.retryable = init.retryable ?? false
    this.status = init.status ?? statusOf(init.code)
    this.current = init.current
    this.fields = init.fields ?? []
    this.retryAfterMs = init.retryAfterMs ?? null
  }
}

function statusOf(code: string): number {
  switch (code) {
    case 'unauthenticated':
      return 401
    case 'forbidden':
    case 'read_only':
      return 403
    case 'not_found':
      return 404
    case 'conflict':
      return 409
    case 'precondition_failed':
      return 412
    case 'limit_reached':
      return 429
    case 'validation':
      return 422
    case 'unavailable':
    case 'offline':
      return 503
    default:
      return 500
  }
}

export function isApiError(e: unknown): e is ApiError {
  return e instanceof ApiError
}

// ---------- sessions ----------

export const SESSION_STATES = [
  'working',
  'needs_you',
  'queued',
  'paused',
  'done',
  'failed',
  'stopped',
] as const
export type SessionState = (typeof SESSION_STATES)[number]

/** Unknown server values become 'unknown' (the UI shows "Unknown"). */
export function normalizeState(state: string): SessionState | 'unknown' {
  return (SESSION_STATES as readonly string[]).includes(state) ? (state as SessionState) : 'unknown'
}

export interface Session {
  id: string
  /** tree by parentId; null for a root */
  parentId: string | null
  title: string
  /** agent template name */
  agent: string
  state: OpenString<SessionState>
  startedBy: Actor
  createdAt: string
  updatedAt: string
  /** "what it does now", one plain sentence */
  liveLine: string | null
  /** 1 based while queued */
  queuePosition: number | null
  /** why it needs the person, while state is needs_you */
  waitingFor: OpenString<AttentionKind> | null
  childCount: number
  /** children that stop too when this one is stopped */
  runningChildren: number
  archived: boolean
  failure: { reason: string; message: string } | null
  repository: string | null
  version: number
}

export interface SessionNode {
  session: Session
  children: SessionNode[]
}

export interface StartSessionInput {
  agent: string
  prompt: string
  repository?: string
}

export interface AgentOption {
  name: string
  description: string
  ready: boolean
}

export interface StopResult {
  session: Session
  /** how many children stopped with it */
  stoppedChildren: number
}

// ---------- transcript ----------

export interface Question {
  id: string
  question: string
  options: string[]
  multiple: boolean
  allowFreeText: boolean
  answer: string[] | null
}

export interface ToolRef {
  id: string
  name: string
  args: Record<string, unknown>
}

interface ItemBase {
  id: string
  at: string
}

export type TranscriptItem =
  | (ItemBase & { kind: 'person_message'; text: string; delivery: 'sending' | 'delivered' | 'after_step' | 'queued'; actor: Actor })
  | (ItemBase & { kind: 'agent_text'; text: string; streaming: boolean })
  | (ItemBase & {
      kind: 'tool_call'
      callId: string
      name: string
      input: Record<string, unknown>
      output: string | null
      state: 'running' | 'done' | 'failed'
      startedAt: string
      endedAt: string | null
    })
  | (ItemBase & { kind: 'child_session'; childSessionId: string; title: string; childState: OpenString<SessionState> })
  | (ItemBase & { kind: 'question'; question: Question })
  | (ItemBase & { kind: 'approval_request'; approvalId: string; tools: ToolRef[]; decision: null | { approved: boolean; note: string } })
  | (ItemBase & { kind: 'error'; message: string })
  | (ItemBase & { kind: 'state_change'; from: OpenString<SessionState>; to: OpenString<SessionState>; actor: Actor })
  | (ItemBase & { kind: 'unknown'; rawKind: string })

export type TranscriptItemKind = TranscriptItem['kind']

export interface TranscriptPage {
  /** oldest first */
  items: TranscriptItem[]
  /** cursor for the page before the first item; null when this is the start */
  olderCursor: string | null
}

export type MessageDelivery = 'delivered' | 'after_step' | 'queued'

export interface SendMessageInput {
  text: string
  /** one key per user intent; a repeat returns the first answer */
  idempotencyKey: string
}

export interface SendMessageResult {
  itemId: string
  delivery: MessageDelivery
}

// ---------- attention ----------

export type AttentionKind =
  | 'approve_push'
  | 'approve_tool'
  | 'answer_question'
  | 'failed_session'
  | 'failed_trigger'
  | 'connector_login'

interface AttentionBase {
  id: string
  sessionId: string | null
  title: string
  agent: string
  since: string
  expiresAt: string | null
}

export type AttentionItem =
  | (AttentionBase & {
      kind: 'approve_push'
      changeSetId: string
      headSha: string
      repository: string
      branch: string
      files: number
      additions: number
      deletions: number
    })
  | (AttentionBase & { kind: 'approve_tool'; approvalId: string; tools: string[] })
  | (AttentionBase & { kind: 'answer_question'; questionId: string; question: string })
  | (AttentionBase & { kind: 'failed_session'; reason: string })
  | (AttentionBase & { kind: 'failed_trigger'; triggerKind: 'webhook' | 'schedule'; triggerId: string; runId: string; message: string })
  | (AttentionBase & { kind: 'connector_login'; connector: string; message: string })
  | (AttentionBase & { kind: 'unknown'; rawKind: string })

// ---------- changes and review ----------

export interface Commit {
  sha: string
  message: string
  author: string
  at: string
}

export type FileStatus = 'added' | 'modified' | 'deleted' | 'renamed'

export interface ChangedFile {
  path: string
  oldPath: string | null
  status: OpenString<FileStatus>
  additions: number
  deletions: number
  binary: boolean
  generated: boolean
  tooLarge: boolean
}

export interface ChangeSet {
  id: string
  sessionId: string
  /** moves with every new commit; approval carries it */
  version: number
  repository: string
  branch: string
  targetBranch: string
  title: string
  commits: Commit[]
  headSha: string
  baseSha: string
  files: ChangedFile[]
  additions: number
  deletions: number
  status: OpenString<'open' | 'sent_back' | 'pushed'>
  /** who decided it and when, once status is not open */
  decidedBy?: Actor
}

export interface FilePatch {
  path: string
  oldPath: string | null
  headSha: string
  /** unified diff text; null for binary or too large files */
  diff: string | null
}

export interface FileText {
  path: string
  side: 'old' | 'new'
  headSha: string
  text: string
}

export interface ReviewComment {
  id: string
  path: string
  side: 'old' | 'new'
  /** the line, or the last line of a range */
  line: number
  /** first line of a range on the same side; absent for a single line */
  startLine?: number
  body: string
  headSha: string
  createdAt: string
  /** the line it sits on changed in a newer head */
  outdated: boolean
}

export interface Review {
  sessionId: string
  changeSetId: string
  comments: ReviewComment[]
  /** files marked viewed, per head commit */
  viewed: { path: string; headSha: string }[]
}

export interface NewReviewComment {
  path: string
  side: 'old' | 'new'
  line: number
  startLine?: number
  body: string
  headSha: string
}

export interface ApproveInput {
  headSha: string
  version: number
}

export interface SendBackInput {
  headSha: string
  version: number
  comments: NewReviewComment[]
  note: string
}

// ---------- dashboard ----------

export interface QueueSummary {
  waiting: number
  running: number
  limit: number
  /** why the first waiting session waits */
  reason: string | null
  first: { sessionId: string; title: string } | null
}

export interface HealthPart {
  name: string
  state: OpenString<'ok' | 'degraded' | 'down'>
  since: string
  /** what it means for the person */
  effect: string
}

export interface Dashboard {
  generatedAt: string
  counts: Record<string, number>
  queue: QueueSummary
  health: HealthPart[]
  /** oldest first */
  attention: AttentionItem[]
  working: Session[]
  finished: { since: string; sessions: Session[] }
}

// ---------- webhooks and schedules ----------

export interface TriggerRun {
  id: string
  triggerId: string
  triggerKind: 'webhook' | 'schedule'
  at: string
  state: OpenString<'started' | 'succeeded' | 'failed' | 'skipped'>
  sessionId: string | null
  message: string | null
}

export interface Webhook {
  id: string
  name: string
  url: string
  signature: OpenString<'hmac-sha256' | 'token' | 'none'>
  enabled: boolean
  agent: string
  prompt: string
  variables: string[]
  maxRunsPerDay: number
  lastRun: TriggerRun | null
  /** counts every change; an update that sends an older `baseVersion` is refused with 409 */
  version: number
  /** who made the last change, when the server knows */
  changedBy?: Actor
}

export interface WebhookInput {
  name: string
  signature: Webhook['signature']
  enabled: boolean
  agent: string
  prompt: string
  maxRunsPerDay: number
  /** the `version` the form was made from; leave out to overwrite */
  baseVersion?: number
}

export interface Schedule {
  id: string
  name: string
  cron: string
  timezone: string
  /** the cron in plain words */
  humanTime: string
  enabled: boolean
  agent: string
  prompt: string
  variables: string[]
  maxConcurrent: number
  nextRuns: string[]
  lastRun: TriggerRun | null
  /** counts every change; an update that sends an older `baseVersion` is refused with 409 */
  version: number
  /** who made the last change, when the server knows */
  changedBy?: Actor
}

export interface ScheduleInput {
  name: string
  cron: string
  timezone: string
  enabled: boolean
  agent: string
  prompt: string
  maxConcurrent: number
  /** the `version` the form was made from; leave out to overwrite */
  baseVersion?: number
}

export interface WebhookTestResult {
  renderedPrompt: string
  signatureOk: boolean
  runId: string | null
}

// ---------- settings (kagent objects) ----------

export interface JsonSchema {
  type?: string
  description?: string
  properties?: Record<string, JsonSchema>
  items?: JsonSchema
  required?: string[]
  enum?: unknown[]
  default?: unknown
  additionalProperties?: boolean | JsonSchema
  minimum?: number
  maximum?: number
  minItems?: number
  maxItems?: number
  minLength?: number
  maxLength?: number
  pattern?: string
  format?: string
  [key: string]: unknown
}

export type ConfigSection = OpenString<'agents' | 'models' | 'tools' | 'network' | 'runtime' | 'console' | 'matrix'>

export interface ConfigKind {
  /** plural in lower case: the address of the kind in the API and in /settings/<id> */
  id: string
  kind: string
  group: string
  version: string
  title: string
  section: ConfigSection
  namespaced: boolean
  writable: boolean
}

/** OpenAPI v3 schema of spec and status, from the CRD */
export interface ConfigSchema {
  spec: JsonSchema
  status: JsonSchema | null
}

export type ConfigCrd = ConfigKind & { schema: ConfigSchema }

export type ManagedSource = 'git' | 'helm' | 'console' | 'unknown'

export interface ManagedBy {
  source: OpenString<ManagedSource>
  repository?: string
  path?: string
  webUrl?: string
  writable: boolean
  reason?: string
}

export interface Condition {
  type: string
  status: 'True' | 'False' | 'Unknown'
  reason: string
  message: string
  lastTransitionTime: string
}

export interface UsedBy {
  /** kind id */
  kind: string
  name: string
  namespace?: string
}

export type Readiness = 'ready' | 'not_ready' | 'unknown'

export interface ConfigObject {
  /** the kind id, as in ConfigKind.id */
  kind: string
  name: string
  /** empty for a cluster-scoped kind */
  namespace: string
  /** the full raw object, nothing dropped */
  object: Record<string, unknown>
  /** the editable document with comments and order */
  yaml: string
  resourceVersion: string
  managedBy: ManagedBy
  usedBy: UsedBy[]
  conditions: Condition[]
  readiness: Readiness
  /** short plain sentence for the list */
  summary: string
  /** who made the last change and when, when the server knows */
  changedBy?: Actor
}

export type ConfigObjectSummary = Omit<ConfigObject, 'object' | 'yaml'>

export interface FieldError {
  /** dotted path such as spec.openAI.maxTokens */
  path: string
  message: string
}

export interface SaveConfigInput {
  yaml: string
  resourceVersion: string
  dryRun?: boolean
}

export type SaveConfigResult =
  | { ok: true; fieldErrors: []; object: ConfigObject }
  /** the server did not accept it: the errors say where */
  | { ok: false; fieldErrors: FieldError[]; object: null }

// ---------- event stream ----------

export interface EventBase {
  /** strictly increasing, resumable by Last-Event-ID */
  id: number
  actor: Actor
}

export type ServerEvent =
  | (EventBase & { type: 'session.upsert'; session: Session })
  | (EventBase & { type: 'session.removed'; sessionId: string })
  | (EventBase & { type: 'transcript.append'; sessionId: string; item: TranscriptItem })
  | (EventBase & { type: 'transcript.text'; sessionId: string; itemId: string; append: string; streaming: boolean })
  | (EventBase & { type: 'transcript.update'; sessionId: string; item: TranscriptItem })
  | (EventBase & { type: 'attention.upsert'; item: AttentionItem })
  | (EventBase & { type: 'attention.resolved'; itemId: string })
  | (EventBase & { type: 'queue.update'; queue: QueueSummary })
  | (EventBase & { type: 'health.update'; parts: HealthPart[] })
  | (EventBase & { type: 'changeset.update'; changeSet: ChangeSet })
  | (EventBase & { type: 'review.update'; review: Review })
  | (EventBase & { type: 'config.changed'; kind: string; namespace: string; name: string; deleted: boolean })
  /** something of this area moved: read it again */
  | (EventBase & { type: 'invalidate'; key: readonly unknown[] })
  | (EventBase & { type: 'webhook.upsert'; webhook: Webhook })
  | (EventBase & { type: 'webhook.removed'; webhookId: string })
  | (EventBase & { type: 'schedule.upsert'; schedule: Schedule })
  | (EventBase & { type: 'schedule.removed'; scheduleId: string })
  | (EventBase & { type: 'run.append'; run: TriggerRun })

export type ServerEventType = ServerEvent['type']

/** What a mapper builds from a wire event; the transport adds the id and actor. */
export type ServerEventInput = ServerEvent extends infer E ? (E extends ServerEvent ? Omit<E, 'id' | 'actor'> : never) : never

export type ConnectionState =
  | { state: 'live'; since: string }
  | { state: 'reconnecting'; offlineSince: string; nextTryAt: string; attempt: number }
  | { state: 'signed_out'; since: string }
  | { state: 'forbidden'; since: string }
