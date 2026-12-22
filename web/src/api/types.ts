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

export type ActorKind = 'person' | 'mcp' | 'agent' | 'webhook' | 'schedule' | 'git' | 'system'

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
  /** the time of the last visit that was marked, null for a first visit */
  lastVisitAt: string | null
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

/** The few calm shapes a session or a run shows. The server has many states; each maps to one of these. */
export const SESSION_STATES = ['working', 'needs_you', 'queued', 'done', 'failed', 'stopped'] as const
export type SessionState = (typeof SESSION_STATES)[number]

/** Unknown server values become 'unknown' (the UI shows "Unknown"). */
export function normalizeState(state: string): SessionState | 'unknown' {
  return (SESSION_STATES as readonly string[]).includes(state) ? (state as SessionState) : 'unknown'
}

export interface PastPage {
  sessions: Session[]
  nextCursor: string
}

export interface Session {
  /** a session id; `run:<id>` for a queued run that has no session yet */
  id: string
  /** tree by parentId; null for a root */
  parentId: string | null
  title: string
  /** agent name */
  agent: string
  state: OpenString<SessionState>
  startedBy: Actor
  /** what started the run: source and its reference (hook/event, schedule name, sdd:spec) */
  trigger?: { source: string; ref: string }
  createdAt: string
  updatedAt: string
  /** "what it does now" or why it waits, one plain sentence */
  liveLine: string | null
  /** 1 based while queued */
  queuePosition: number | null
  /** why it needs the person, while state is needs_you */
  waitingFor: OpenString<AttentionKind> | null
  childCount: number
  archived: boolean
  failure: { reason: string; message: string } | null
  /** free text that groups the session tree */
  project: string | null
  /** the run that started it, when known */
  runId: string | null
  /** helpers inside the session (only known from the tree) */
  subagents: Subagent[]
  /** the any-messages rooms it sits in (only known from the session itself) */
  rooms?: SessionRoom[]
}

export interface SessionRoom {
  name: string
  role: OpenString<'parent' | 'child'>
  state: OpenString<'pending' | 'open' | 'archiving' | 'archived'>
}

export interface Subagent {
  id: string
  name: string
  running: boolean
  startedAt: string
  endedAt: string | null
}

export interface SessionNode {
  session: Session
  children: SessionNode[]
}

export interface StartSessionInput {
  agent: string
  prompt: string
  /** optional free text that groups the session tree */
  project?: string
}

export interface AgentOption {
  name: string
  namespace: string
  description: string
  ready: boolean
  reason: string
  warnings: string[]
  live: { queued: number; running: number; sessions: number }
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
  /** suggested answers; any text is accepted as well */
  options: string[]
  multiple: boolean
}

export interface ToolRef {
  id: string
  name: string
  args: Record<string, unknown>
}

interface ItemBase {
  id: string
  at: string
  /** the helper inside the session that produced it */
  subagentId?: string
  /** the item it belongs under */
  parentItemId?: string
  /** the text or output was cut by the server */
  truncated?: boolean
}

export type TranscriptItem =
  | (ItemBase & { kind: 'person_message'; text: string; delivery: 'sending' | 'delivered' | 'queued'; actor: Actor })
  | (ItemBase & { kind: 'agent_text'; text: string; streaming: boolean })
  | (ItemBase & { kind: 'thought'; text: string })
  | (ItemBase & { kind: 'status'; text: string })
  | (ItemBase & {
      kind: 'tool_call'
      callId: string
      name: string
      input: Record<string, unknown>
      output: string | null
      state: 'running' | 'done' | 'failed' | 'stopped'
      startedAt: string
      endedAt: string | null
    })
  | (ItemBase & { kind: 'child_session'; childSessionId: string; title: string; childState: OpenString<SessionState> })
  | (ItemBase & { kind: 'question'; approvalId: string; questions: Question[]; answered: boolean })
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

export type MessageDelivery = 'delivered' | 'queued'

export interface SendMessageInput {
  text: string
  /** one key per user intent; a repeat returns the first answer */
  idempotencyKey: string
}

export interface SendMessageResult {
  delivery: MessageDelivery
  /** the run a queued message started */
  runId?: string
}

export interface AnswerInput {
  questionId: string
  values: string[]
}

// ---------- attention ----------

export type AttentionKind =
  | 'approve_push'
  | 'approve_tool'
  | 'approve_forge'
  | 'answer_question'
  | 'failed_run'
  | 'failed_trigger'
  | 'connector_login'
  | 'stop_not_confirmed'
  | 'kagent_unavailable'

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
      approvalId: string
      headSha: string
      repository: string
      branch: string
      files: number
      additions: number
      deletions: number
    })
  | (AttentionBase & { kind: 'approve_tool'; approvalId: string; tools: string[] })
  | (AttentionBase & { kind: 'approve_forge'; approvalId: string; action: string; repository: string; number: string | null })
  | (AttentionBase & { kind: 'answer_question'; approvalId: string; question: string })
  | (AttentionBase & { kind: 'failed_run'; runId: string; reason: string })
  | (AttentionBase & { kind: 'failed_trigger'; triggerKind: 'webhook' | 'schedule'; triggerId: string; runId: string; message: string })
  | (AttentionBase & { kind: 'connector_login'; connector: string; message: string })
  | (AttentionBase & { kind: 'stop_not_confirmed'; runId: string | null })
  | (AttentionBase & { kind: 'kagent_unavailable' })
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
  /** a hint only: such a file is shown like any other */
  generated: boolean
  tooLarge: boolean
  /** kept in Git LFS on either side: no hunks, only sizes */
  lfs: { oldSize: number | null; newSize: number | null } | null
}

export interface Check {
  name: string
  state: OpenString<'pending' | 'success' | 'failure' | 'neutral'>
  url: string | null
}

/** A part of the pushed content that is replaced by a marker because it looks like a secret. */
export interface HiddenPlace {
  kind: string
  characters: number
  path: string | null
  line: number | null
  commit: string | null
  size: number | null
}

export interface ChangeWarning {
  code: string
  message: string
  path: string | null
  line: number | null
  commit: string | null
}

export interface LostCommit {
  sha: string
  subject: string
  author: string
  at: string
  /** it did not come through the gate from this agent */
  foreign: boolean
}

export interface Lost {
  count: number
  foreign: number
  /** newest first, at most 50 */
  commits: LostCommit[]
}

export interface ForgeOption {
  name: string
  value: string
}

/** An agent's call to open or merge a pull request, waiting for a person. One approval lets the agent repeat that call once. */
export interface ForgeApproval {
  id: string
  sessionId: string | null
  state: OpenString<'pending' | 'approved' | 'rejected' | 'expired' | 'superseded'>
  agent: string
  action: OpenString<'open' | 'merge'>
  repository: string
  number: string | null
  head: string | null
  base: string | null
  title: string
  text: string
  link: string | null
  headSha: string | null
  approvable: boolean
  checks: OpenString<'passed' | 'failed' | 'running' | 'unknown'>
  note: string
  options: ForgeOption[]
  expiresAt: string | null
  usedAt: string | null
  changeId: string | null
  decidedAt: string | null
  decidedBy?: Actor
  comment: string
}

export interface ForgeDecision {
  approve: boolean
  comment?: string
  /** the head commit the person saw: required to approve a call that has a change */
  expectedHead?: string
  acknowledgeHidden?: boolean
}

export interface ChangeSet {
  id: string
  sessionId: string
  /** the approval that decides it */
  approvalId: string
  /** moves with every new commit; approval carries it */
  version: number
  repository: string
  branch: string
  targetBranch: string
  title: string
  commits: Commit[]
  headSha: string
  baseSha: string
  /** the branch as the host has it now; differs from baseSha when it moved */
  upstreamSha: string
  files: ChangedFile[]
  additions: number
  deletions: number
  /** the server's state: pending, approved, pushing, pushed, rejected, superseded, stale or failed */
  state: OpenString<'pending' | 'approved' | 'pushing' | 'pushed' | 'rejected' | 'superseded' | 'stale' | 'failed'>
  /** the content of an approval to open or merge a pull request: it is never pushed */
  forge: boolean
  /** the push rewrites the ref */
  force: boolean
  /** what a force push removes from the branch; null when the server did not say */
  lost: Lost | null
  /** why the push failed */
  pushError: string | null
  checks: Check[]
  hidden: { count: number; places: HiddenPlace[] }
  warnings: ChangeWarning[]
  /** how many warnings of each kind there are, the most severe first; more than `warnings` lists when cut */
  warningTotals: { code: string; count: number }[]
  /** who decided it and when, once state is not pending */
  decidedBy?: Actor
}

export interface FilePatch {
  path: string
  oldPath: string | null
  changeId: string
  /** unified diff text; null for binary or too large files */
  diff: string | null
}

export interface FileText {
  path: string
  side: 'old' | 'new'
  changeId: string
  text: string
  /** the server cut the text */
  truncated: boolean
  /** the file is not text */
  binary: boolean
}

export interface ReviewComment {
  id: string
  path: string
  side: 'old' | 'new'
  line: number
  body: string
  author: string
  headSha: string
  createdAt: string
  /** the head moved since the comment was made */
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
  body: string
  headSha: string
}

export interface ApproveInput {
  headSha: string
  version: number
  /** the person saw that parts are hidden; required when hidden.count is above 0 */
  acknowledgeHidden?: boolean
  /** the person saw that commits will be removed; required when lost.count is above 0 */
  acknowledgeLost?: boolean
}

export interface SendBackInput {
  headSha: string
  version: number
  /** says what should change; the open review comments go with it */
  note: string
}

// ---------- dashboard ----------

export interface QueueSummary {
  waiting: number
  held: number
  running: number
  paused: boolean
  /** slots of all pools */
  limit: number
  oldestWaitSeconds: number
  /** why the first waiting run waits, or why the queue is paused */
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

export interface PoolUse {
  name: string
  slotsUsed: number
  slotsTotal: number
  workers: number
  fits: boolean
  note: string
}

export interface QuotaUse {
  key: string
  used: number
  limit: number
  resetsAt: string
}

export interface Last24h {
  runsSucceeded: number
  runsFailed: number
  recovered: number
  quotaHits: number
  deliveriesAccepted: number
  deliveriesIgnored: number
}

export type UsageRange = '24h' | '7d' | '30d'

export interface UsageBucket {
  start: string
  sessions: number
  runsSucceeded: number
  runsFailed: number
  runSeconds: number
  inputTokens: number
  outputTokens: number
  cachedTokens: number
  cost: number
}

export interface Usage {
  range: UsageRange
  stepSeconds: number
  total: UsageBucket[]
  agents: { agent: string; buckets: UsageBucket[] }[]
  agentsWithoutUsage: string[]
  unpricedModels: string[]
}

export interface Dashboard {
  generatedAt: string
  counts: Record<string, number>
  queue: QueueSummary
  health: HealthPart[]
  pools: PoolUse[]
  quotas: QuotaUse[]
  last24h: Last24h
  /** oldest first */
  attention: AttentionItem[]
  working: Session[]
  /** finished since the person's last visit */
  finished: { since: string; sessions: Session[] }
}

// ---------- webhooks and schedules ----------

export interface Variable {
  name: string
  description: string
  example?: string
}

export interface DeliveryRef {
  id: string
  at: string
  outcome: OpenString<'accepted' | 'ignored' | 'rejected' | 'failed'>
}

export interface Delivery {
  id: string
  webhook: string
  receivedAt: string
  event: string
  outcome: DeliveryRef['outcome']
  reason?: string
  groupKey?: string
  runId?: string
  /** set when this delivery is a replay: the id of the delivery it repeats */
  replayOf?: string
  /** who asked for the replay */
  replayedBy?: string
  /** only from getDelivery */
  payload?: Record<string, unknown>
}

export interface TriggerCommon {
  name: string
  /** opaque; sent back with a write, a stale one is a conflict */
  version: string
  /** the spec as stored, every field in it */
  spec: Record<string, unknown>
  managedBy: ManagedBy
  conditions: Condition[]
}

export interface Webhook extends TriggerCommon {
  url: string
  enabled: boolean
  /** which Secret and key sign the deliveries; a Secret value is never here */
  signature: { type: OpenString<'hmac-sha256' | 'github-hmac-sha256' | 'gitlab-token' | 'token' | 'none'>; secretName: string; secretKey: string; configured: boolean }
  variables: Variable[]
  lastDelivery: DeliveryRef | null
}

export interface ScheduleRun {
  runId: string
  at: string
  state: string
}

export interface Schedule extends TriggerCommon {
  cron: string
  timeZone: string
  paused: boolean
  nextRuns: string[]
  lastRun: ScheduleRun | null
}

/** A write: no version creates, a stale version is a conflict. */
export interface TriggerWrite {
  spec: Record<string, unknown>
  version?: string
}

export interface WebhookTestResult {
  matched: boolean
  rule?: string
  agent?: { namespace: string; name: string }
  groupKey?: string
  title?: string
  prompt?: string
  problems: string[]
  used: Variable[]
}

export interface StartedRun {
  runId: string
  sessionId: string | null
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

/** A Secret marked for discovery: its name and the names of its keys, never a value */
export interface ExposedSecret {
  name: string
  namespace: string
  keys: string[]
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


export interface PluginScan {
  name: string
  description: string
  repo: string
  ref: string
  commit: string
  path: string
  skills: string[]
}

export interface Plugin extends PluginScan {
  id: string
  addedBy: string
  addedAt: string
}

export interface PluginSource {
  repo: string
  ref: string
  path: string
}

export interface PluginUsage {
  templates: UsedBy[]
  agents: UsedBy[]
}

export interface SkillProvenance {
  repo: string
  path: string
  version: string
  sha: string
  modified: boolean
  url: string
}

export interface SkillSummary {
  name: string
  description: string
  category: string
  version: number
  manualOnly: boolean
  publishedAt: string
  publishedBy: string
  source: SkillProvenance | null
  artifact?: string
  artifactPath?: string
}

export interface SkillClosureEntry {
  name: string
  category: string
  version: number
  artifact: string
  artifactPath: string
  requested: boolean
  requiredBy: string[]
  tools: string[]
}

export interface SkillProposal {
  skill: string
  by: string
  at: string
}

export interface SkillTool {
  id: number
  server: string
  name: string
  description: string
  gone: boolean
  usedBy: string[]
}

export interface TemplateSkillsInput {
  kind: 'agenttemplate' | 'agent'
  name: string
  skills: string[]
  resourceVersion?: string
}

export interface TemplateSkillsResult {
  added: { name: string; requiredBy: string[] }[]
  already: string[]
  unboundTools: { skill: string; tools: string[] }[]
}

export interface SkillFile {
  path: string
  size: number
}

export interface SkillDetail extends SkillSummary {
  markdown: string
  files: SkillFile[]
}

export interface SkillVersion {
  version: number
  note: string
  by: string
  at: string
  override: boolean
}

export interface SkillEvent {
  seq: number
  skill: string
  what: string
  by: string
  at: string
  detail: string
}

export interface SkillView {
  name: string
  category: string
  description: string
  trigger: string
  version: number
  changed: boolean
  mentionsOut: string[]
  mentionsIn: string[]
  versions: SkillVersion[]
  history: SkillEvent[]
}

export interface SkillGraphNode {
  id: string
  label: string
  category: string
  description: string
  links: number
  published: boolean
  changed: boolean
  slot: string
}

export interface SkillGraphEdge {
  id: string
  source: string
  target: string
}

export interface SkillGraph {
  nodes: SkillGraphNode[]
  edges: SkillGraphEdge[]
}

export interface DeletedSkill {
  id: number
  name: string
  category: string
  version: number
  deletedAt: string
  by: string
}

export interface SkillCategory {
  name: string
  skills: number
  rev: number
}

export interface SkillCard {
  id: number
  rev: number
  title: string
  body: string
  children: SkillCard[]
}

export interface SkillDraftFile {
  path: string
  size: number
  executable: boolean
}

export interface SkillDraft {
  rev: number
  draftRev: number
  cards: SkillCard[]
  files: SkillDraftFile[]
}

export interface SkillChanges {
  version: number
  diff: string
  added: string[]
  removed: string[]
  edited: string[]
  fields: { field: string; from: string; to: string }[]
  findings: { file: string; line: number; kind: string }[]
  unpublished: string[]
}

export interface SkillCreateInput {
  name: string
  description: string
  trigger: string
  category: string
  markdown: string
}

export interface SkillSettingsInput {
  rev: number
  description: string
  trigger: string
  category: string
}

export interface SkillCardInput {
  parent: number
  position?: number
  title: string
  body: string
}

export interface SkillCardPatch {
  rev: number
  title: string
  body: string
}

export interface SkillCardPlace {
  rev: number
  parent: number
  position: number
}

export interface SkillFileInput {
  path: string
  file: Blob
  executable: boolean
  draftRev: number
}

export interface SkillPublishInput {
  draftRev: number
  note: string
  override: boolean
}

export interface ProjectOption {
  id: string
  title: string
}

export interface ProjectAgent {
  name: string
  pinned: boolean
}

export interface ProjectDetail extends ProjectOption {
  managedBy: 'helm' | 'console'
  shadowed: boolean
  github: string[]
  gitlab: string[]
  agents: ProjectAgent[]
}

export interface ProjectInput {
  id: string
  title: string
  github: string[]
  gitlab: string[]
  agents: string[]
}

export interface GlobalSession {
  id: string
  agent: string
  state: OpenString<SessionState>
  projectId: string
}

export interface GlobalOverview {
  agents: AgentOption[]
  sessions: GlobalSession[]
}

export interface SkillsHome {
  groups: { category: SkillCategory; skills: SkillSummary[] }[]
  found: SkillSummary[]
  latest: SkillSummary[]
  deleted: number | null
}

export interface SkillsFilter {
  category?: string
  q?: string
}

export interface RepoScanInput {
  repo: string
  version: string
  folder: string
}

export type RepoSkillStatus = 'new' | 'unchanged' | 'update' | 'edited' | 'taken' | 'blocked'

export interface RepoSkill {
  path: string
  name: string
  description: string
  category: string
  status: RepoSkillStatus
  skill: string
  manual_only: boolean
  problems: string[]
}

export interface RepoScan {
  repo: string
  version: string
  sha: string
  folder: string
  skills: RepoSkill[]
  problems: string[]
}

export interface RepoImportInput {
  repo: string
  version: string
  sha: string
  category: string
  skills: { path: string; name: string; category: string }[]
}

export interface RepoImportResult {
  path: string
  skill: string
  result: 'imported' | 'updated' | 'unchanged' | 'refused'
  reason: string
}

export interface RepoImport {
  sha: string
  results: RepoImportResult[]
}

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
  | (EventBase & { type: 'transcript.tool_result'; sessionId: string; callId: string; output: string; failed: boolean; at: string })
  | (EventBase & { type: 'attention.upsert'; item: AttentionItem })
  | (EventBase & { type: 'attention.resolved'; itemId: string })
  | (EventBase & { type: 'queue.update'; queue: QueueSummary })
  | (EventBase & { type: 'health.update'; parts: HealthPart[] })
  | (EventBase & { type: 'health.part'; part: HealthPart })
  | (EventBase & { type: 'refresh'; what: 'dashboard' })
  | (EventBase & { type: 'changeset.update'; changeSet: ChangeSet })
  | (EventBase & { type: 'review.update'; review: Review })
  | (EventBase & { type: 'config.changed'; kind: string; namespace: string; name: string; deleted: boolean })
  /** something of this area moved: read it again */
  | (EventBase & { type: 'invalidate'; key: readonly unknown[] })
  | (EventBase & { type: 'webhook.upsert'; webhook: Webhook })
  | (EventBase & { type: 'webhook.removed'; name: string })
  | (EventBase & { type: 'schedule.upsert'; schedule: Schedule })
  | (EventBase & { type: 'schedule.removed'; name: string })
  | (EventBase & { type: 'delivery.append'; delivery: Delivery })

export type ServerEventType = ServerEvent['type']

/** What a mapper builds from a wire event; the transport adds the id and actor. */
export type ServerEventInput = ServerEvent extends infer E ? (E extends ServerEvent ? Omit<E, 'id' | 'actor'> : never) : never

export type ConnectionState =
  | { state: 'live'; since: string }
  | { state: 'reconnecting'; offlineSince: string; nextTryAt: string; attempt: number }
  | { state: 'signed_out'; since: string }
  | { state: 'forbidden'; since: string }

export interface RagCollection {
  name: string
  ftsLanguage: string
  createdAt: string
}

export interface RagRef {
  collection: string
  path: string
}

export interface RagChunk {
  id: string
  heading: string
  text: string
  startLine: number
  endLine: number
}

export type RagMethod = 'vector' | 'lexical' | 'graph'

export interface RagRelated extends RagRef {
  relation: string
  out: boolean
  ingest: boolean
  foreign: boolean
}

export interface RagVia {
  methods: string[]
  relation: string
  seed: string
}

export interface RagSpan {
  start: number
  end: number
}

export interface RagHit extends RagRef {
  chunkId: string
  heading: string
  score: number
  snippet: string
  highlights: RagSpan[]
  via: RagVia
  related: RagRelated[]
  more: RagRelated[]
}

export interface RagSearchInput {
  query: string
  collections?: string[]
  methods?: RagMethod[]
  limit: number
}

export interface RagSourceLine {
  n: number
  text: string
  hit: boolean
  first: boolean
}

export interface RagSimilar extends RagRef {
  score: number
}

export interface RagDocument extends RagRef {
  status: string
  deleted: boolean
  version: number
  sizeBytes: number
  updatedAt: string
  readGroups: string[]
  writeGroups: string[]
  frontMatter: Record<string, unknown>
  meta: Record<string, string>
  lines: RagSourceLine[]
  range: RagSpan | null
  chunk: RagChunk | null
  out: RagRelated[]
  in: RagRelated[]
  similar: RagSimilar[]
}

export interface RagGraphNode extends RagRef {
  id: string
  label: string
  kind: 'document' | 'query'
  degree: number
  slot: string
}

export interface RagGraphEdge {
  id: string
  source: string
  target: string
  label: string
  kind: 'link' | 'query' | 'similar'
  dashed: boolean
  score: number
}

export interface RagGraph {
  mode: 'map' | 'search'
  nodes: RagGraphNode[]
  edges: RagGraphEdge[]
}

export interface RagGraphInput {
  collection?: string
  limit: number
  query?: string
  methods?: RagMethod[]
}

export interface RagMetaField {
  name: string
  description: string
  pattern: string
  required: boolean
  collections: string[]
}

export type RagMetaScope = 'meta' | 'internal'

export interface RagMetaInput {
  scope: RagMetaScope
  key: string
  value?: string
  cursor?: string
}

export interface RagMetaPage {
  documents: RagRef[]
  nextCursor: string
}

export type RagJobStatus = 'queued' | 'running' | 'done' | 'failed' | 'dead'

export interface RagJob {
  id: string
  kind: string
  status: RagJobStatus
  attempts: number
  lastError: string
  createdAt: string
  updatedAt: string
}

export interface RagCollectionInput {
  name: string
  embedder: string
  ftsLanguage?: string
}

export interface RagUpload {
  jobIds: string[]
}

export interface RagMetaChange {
  set?: Record<string, string>
  unset?: string[]
}

export interface RagLinkInput {
  from: RagRef
  to: RagRef
  relation: string
}

export interface RagJobsInput {
  status?: string
  kind?: string
}

export type SpecStatus = 'draft' | 'review' | 'approved' | 'in_progress' | 'done' | 'archived'
export type SpecTaskStatus = 'todo' | 'in_progress' | 'review' | 'done' | 'dropped'
export type SpecDocKind = string

export interface SpecProgress {
  done: number
  total: number
  percent: number
}

export interface SpecSummary {
  name: string
  title: string
  status: SpecStatus
  labels: string[]
  progress: SpecProgress
  blocked: boolean
  externalRef: string
}

export interface SpecsFilter {
  status?: SpecStatus
  label?: string
  externalRef?: string
}

export interface SpecAction {
  status: SpecStatus
  label: string
  class: string
}

export interface SpecBoardCard extends SpecSummary {
  actions: SpecAction[]
  moves: SpecStatus[]
}

export interface SpecBoardColumn {
  status: SpecStatus
  specs: SpecBoardCard[]
}

export interface SpecApproval {
  id: number
  verdict: 'approve' | 'reject'
  note: string
  by: string
  at: string
  versions: Record<string, number>
}

export interface SpecApprovalInput {
  verdict: 'approve' | 'reject'
  note: string
}

export interface SpecDocRow {
  kind: SpecDocKind
  topic: string
  version: number
  note: string
}

export interface SpecStep {
  status: SpecStatus
  class: string
}

export interface SpecGraphNode {
  id: string
  label: string
  title: string
  status: string
  slot: string
  classes: string[]
  kind: string
  done: number
  total: number
  external: boolean
  blockedBy: string[]
  url: string
}

export interface SpecGraphEdge {
  id: string
  source: string
  target: string
  label: string
  open: boolean
}

export interface SpecNodeRow {
  ref: string
  title: string
  kind: string
  status: string
  blocked: boolean
  done: number
  total: number
  external: boolean
  blockedBy: string[]
}

export interface SpecDocGroup {
  kind: SpecDocKind
  topic: string
  versions: SpecDocVersion[]
}

export interface SpecPage {
  spec: SpecSummary
  byStatus: Record<string, number>
  docs: SpecDocRow[]
  documents: SpecDocGroup[]
  blockedBy: string[]
  approval: SpecApproval | null
  steps: SpecStep[]
  actions: SpecAction[]
  openDecisions: number
  nodes: SpecNodeRow[]
  graph: { nodes: SpecGraphNode[]; edges: SpecGraphEdge[] }
}

export interface SpecDocVersion {
  kind: SpecDocKind
  topic: string
  version: number
  note: string
  by: string
  at: string
}

export interface SpecDocument extends SpecDocVersion {
  body: string
}

export interface SpecCard {
  id: number
  title: string
  body: string
  children: SpecCard[]
}

export interface SpecTask {
  id: number
  spec: string
  title: string
  status: SpecTaskStatus
  assignee: string
  labels: string[]
  blocked: boolean
}

export interface SpecTasksFilter {
  spec?: string
  status?: SpecTaskStatus
  assignee?: string
  blocked?: boolean
  label?: string
}

export interface SpecLink {
  ref: string
  title: string
  status: string
}

export interface SpecTaskDetail extends SpecTask {
  kind: string
  body: string
  blockedBy: SpecLink[]
  dependsOn: SpecLink[]
  requiredBy: SpecLink[]
  partOf: SpecLink[]
  children: SpecLink[]
}

export interface SpecEvent {
  seq: number
  spec: string
  entity: string
  kind: string
  actor: string
  at: string
  detail: Record<string, string>
}

export interface SpecHistoryInput {
  spec?: string
  task?: number
  after?: number
}

export interface SpecDecideInput {
  id: number
  chosen?: number
  answer?: string
  ask?: string
  note?: string
}

export interface SpecDecision {
  id: number
  question: string
  options: string[]
  recommended: number
  chosen: number
  answer: string
  infoRequest: string
  note: string
  state: 'open' | 'decided' | 'locked' | 'retired'
  /** Stable ids parallel to options. */
  optionIds: number[]
  /** The decision this one follows up, 0 for none. */
  parent: number
  /** The option id of the parent that unlocks this decision, 0 for none. */
  parentOption: number
  locked: boolean
}

export interface SpecSubscription {
  id: number
  spec: string
  agent: string
  session: string
  level: 1 | 2 | 3
  state: 'active' | 'ended' | 'failed'
  lastDeliveredAt: string
  lastError: string
}

export interface SpecCreateInput {
  name: string
  title: string
  labels: string[]
  externalRef: string
}

export interface SpecEditInput {
  title?: string
  labels?: string[]
  status?: SpecStatus
}

export interface SpecDocInput {
  kind: SpecDocKind
  topic: string
  body: string
  note: string
}

export interface SpecCardKey {
  kind: SpecDocKind
  topic: string
}

export interface SpecCardInput extends SpecCardKey {
  parent: number
  position: number
  title: string
  body: string
}

export interface SpecCardNode {
  title: string
  body: string
  children: SpecCardNode[]
}

export interface SpecCardTreeInput extends SpecCardKey {
  parent: number
  position: number
  nodes: SpecCardNode[]
}

export interface SpecCardPatch {
  title?: string
  body?: string
}

export interface SpecCardPlace {
  parent: number
  position: number
}

export interface SpecImportInput extends SpecCardKey {
  markdown: string
  title: string
  splitLevel: number
  replace: boolean
}

export interface SpecImplHeader {
  goal: string
  architecture: string
  techStack: string
  constraints: string[]
  reviewFocus: string[]
}

export interface SpecPublishInput extends SpecCardKey {
  header?: SpecImplHeader
  note: string
}

export interface SpecTaskInput {
  spec: string
  title: string
  body: string
  assignee: string
  labels: string[]
  partOf: number
}

export interface SpecTaskPatch {
  title?: string
  body?: string
  assignee?: string
  labels?: string[]
  status?: SpecTaskStatus
}

export interface SpecTaskNode {
  title: string
  children: SpecTaskNode[]
}

export interface SpecEdge {
  from: string
  relation: 'depends_on' | 'part_of'
  to: string
}

export interface SpecComment {
  id: number
  body: string
  by: string
  at: string
}
