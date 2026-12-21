import { parse, stringify } from 'yaml'
import type { ConsoleApi } from '../client'
import {
  ApiError,
  type AgentOption,
  type GlobalOverview,
  type ProjectDetail,
  type ProjectInput,
  type ProjectOption,
  type Usage,
  type UsageBucket,
  type UsageRange,
  type AnswerInput,
  type PastPage,
  type ApproveInput,
  type ChangeSet,
  type ConfigKind,
  type ExposedSecret,
  type ConfigObject,
  type ConfigObjectSummary,
  type ConfigSchema,
  type Dashboard,
  type FieldError,
  type FilePatch,
  type ForgeApproval,
  type ForgeDecision,
  type FileText,
  type NewReviewComment,
  type Plugin,
  type PluginScan,
  type PluginSource,
  type PluginUsage,
  type RepoImport,
  type RepoImportInput,
  type RepoScan,
  type RepoScanInput,
  type RagCollection,
  type RagCollectionInput,
  type RagLinkInput,
  type RagMetaChange,
  type RagUpload,
  type RagDocument,
  type RagGraph,
  type RagGraphEdge,
  type RagGraphInput,
  type RagGraphNode,
  type RagHit,
  type RagJob,
  type RagJobsInput,
  type RagMetaField,
  type RagMetaInput,
  type RagMetaPage,
  type RagMethod,
  type RagRef,
  type RagRelated,
  type RagSearchInput,
  type SkillCategory,
  type SkillClosureEntry,
  type SpecApproval,
  type SpecApprovalInput,
  type SpecBoardColumn,
  type SpecCard,
  type SpecComment,
  type SpecEdge,
  type SpecTaskInput,
  type SpecTaskNode,
  type SpecTaskPatch,
  type SpecCardInput,
  type SpecCardPatch,
  type SpecCardPlace,
  type SpecCardTreeInput,
  type SpecImportInput,
  type SpecPublishInput,
  type SpecCreateInput,
  type SpecDocInput,
  type SpecDocVersion,
  type SpecEditInput,
  type SpecDecideInput,
  type SpecDecision,
  type SpecSubscription,
  type SpecDocKind,
  type SpecDocument,
  type SpecEvent,
  type SpecHistoryInput,
  type SpecPage,
  type SpecSummary,
  type SpecsFilter,
  type SpecTask,
  type SpecTaskDetail,
  type SpecTasksFilter,
  type SkillDetail,
  type SkillsFilter,
  type SkillsHome,
  type SkillSummary,
  type SkillEvent,
  type SkillGraph,
  type SkillProposal,
  type SkillTool,
  type SkillView,
  type TemplateSkillsInput,
  type TemplateSkillsResult,
  type DeletedSkill,
  type SkillCard,
  type SkillCardInput,
  type SkillCardPatch,
  type SkillCardPlace,
  type SkillChanges,
  type SkillCreateInput,
  type SkillDraft,
  type SkillFileInput,
  type SkillPublishInput,
  type SkillSettingsInput,
  type SkillVersion,
  type Person,
  type Review,
  type ReviewComment,
  type SaveConfigInput,
  type SaveConfigResult,
  type SystemInfo,
  type SendBackInput,
  type SendMessageInput,
  type SendMessageResult,
  type Session,
  type StartSessionInput,
  type StopResult,
  type TranscriptItem,
  type TranscriptPage,
  type TriggerWrite,
} from '../types'
import type { Target } from '../http/sessions'
import { descendants } from '../tree'
import type { Core} from './core';
import { SYSTEM_ACTOR, type Area } from './core'
import { computeUsedBy, KIND_META, nextResourceVersion } from './fixtures/config'
import { sameRef } from '../changeRef'
import { lfsHidesDiff } from '../../features/review/diff/lfs'
import { diffFor, type FileVersions } from './fixtures/changes'
import { AreaMock } from './area'
import { PLUGIN_SEED_COUNT, SCANNABLE } from './fixtures/plugins'
import { RAG_COLLECTIONS, RAG_DOCUMENTS, RAG_GRAPH_STYLE, RAG_JOBS, RAG_LINKS, RAG_META_FIELDS } from './fixtures/rag'
import type { RagFixtureDoc, RagFixtureLink } from './fixtures/rag'
import { SDD_GRAPH_STYLE, sddAddComment, sddAddEdge, sddComments, sddCreateTask, sddCreateTaskTree, sddRemoveEdge, sddUpdateTask, sddAddCard, sddAddCardTree, sddDeleteCard, sddExplodeCard, sddImportOutline, sddJoinCard, sddMoveCard, sddMoveSpec, sddPublishOutline, sddSplitCard, sddUpdateCard, sddApprovals, sddApprove, sddBoard, sddCreateSpec, sddDecide, sddDecisions, sddEndSubscription, sddSessionSubscriptions, sddSubscriptions, sddDoc, sddHistory, sddOutline, sddPage, sddPutDoc, sddSpecs, sddTask, sddTasks, sddUpdateSpec, seedSdd } from './fixtures/specs'
import { HISTORY_PAGE, sortDecisions } from '../http/specs'
import type { GraphStyle } from '@/ui'
import { getTenant } from '../http/tenants'
import { BIG_REPO, categorySlots, DELETED_SKILLS, LIVE_TEST_SEED, PLUGIN_REPO, SCANNABLE_REPO, SKILL_EVENTS, SKILL_FILES, SKILL_MENTIONS, SKILL_PROPOSALS, SKILL_ROLES, SKILL_SEED, SKILL_TOOL_LIST, SKILL_TOOLS, SKILL_VERSIONS, SKILL_WRITER_DRAFTS, SKILLS_GRAPH_STYLE } from './fixtures/skills'
import { SKILLS_HISTORY_PAGE } from '../http/skills'
import type { SkillCardNode } from '../http/skills'
import { checkAgainstSchema } from './schemaCheck'
import { CRD_SCHEMAS } from './schemas'
import type { Simulation } from './sim'
import { MockTriggers } from './triggers'
import { MessagesMock } from './messages'
import { configKinds } from './world'

const MOCK_SECRETS = [
  { name: 'anthropic-key', keys: ['api-key'], exposed: true },
  { name: 'github-webhook', keys: ['secret'], exposed: true },
  { name: 'forge', keys: ['token', 'ssh-key'], exposed: true },
  { name: 'registry-pull', keys: ['dockerconfigjson'], exposed: false },
]

const clone = <T>(v: T): T => structuredClone(v)
const META_PAGE = 50
const PAST_PAGE = 50

const SCAN_KEYS = ['repo', 'version', 'folder']
const IMPORT_KEYS = ['repo', 'version', 'sha', 'skills', 'category', 'publish']
const PICK_KEYS = ['path', 'name', 'category']

function refuseUnknownKeys(body: object, allowed: string[]): void {
  const key = Object.keys(body).find((k) => !allowed.includes(k))
  if (key) throw new ApiError({ code: 'validation', status: 400, message: `invalid JSON body: json: unknown field "${key}"` })
}

function scannedRepo(repo: string): RepoScan | null {
  return [SCANNABLE_REPO, PLUGIN_REPO, BIG_REPO].find((r) => r.repo === repo) ?? null
}

function conflict(message: string, current: unknown): ApiError {
  return new ApiError({ code: 'conflict', message, detail: 'The version you sent is not the current one.', current })
}

const MOCK_INPUT = 12000
const MOCK_OUTPUT = 3000
const MOCK_COST = 0.08

const USAGE_STEPS: Record<UsageRange, { step: number; count: number }> = {
  '24h': { step: 3600_000, count: 24 },
  '7d': { step: 86_400_000, count: 7 },
  '30d': { step: 86_400_000, count: 30 },
}

interface MockDraft {
  rev: number
  draftRev: number
  cards: SkillCard[]
  files: Record<string, { text: string; executable: boolean }>
}

function locate(cards: SkillCard[], id: number): { list: SkillCard[]; index: number } | null {
  const index = cards.findIndex((c) => c.id === id)
  if (index >= 0) return { list: cards, index }
  for (const c of cards) {
    const found = locate(c.children, id)
    if (found) return found
  }
  return null
}

const renderCards = (cards: SkillCard[], depth = 1): string =>
  cards.map((c) => `${'#'.repeat(depth)} ${c.title}\n\n${c.body ? `${c.body}\n\n` : ''}${renderCards(c.children, depth + 1)}`).join('')

export class MockApi implements ConsoleApi {
  private idem = new Map<string, SendMessageResult>()
  private seq = 0

  private readonly area: AreaMock

  constructor(private readonly core: Core, private readonly sim: Simulation) {
    this.area = new AreaMock(core)
    this.triggers = new MockTriggers(core, sim)
    this.messages = new MessagesMock(core)
    this.plugins = SCANNABLE.slice(0, PLUGIN_SEED_COUNT).map((p, i) => ({
      ...p,
      id: `pl-${i + 1}`,
      addedBy: core.world.me.name,
      addedAt: core.iso(core.now() - (i + 1) * 3_600_000),
    }))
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
  getAgentTools = () => this.area.getAgentTools()
  putAgentTools: ConsoleApi['putAgentTools'] = (e) => this.area.putAgentTools(e)
  getQueue = () => this.area.getQueue()
  listActiveRuns = () => this.area.listActiveRuns()
  pauseQueue: ConsoleApi['pauseQueue'] = (i) => this.area.pauseQueue(i)
  resumeQueue: ConsoleApi['resumeQueue'] = (i) => this.area.resumeQueue(i)
  moveRun: ConsoleApi['moveRun'] = (id, p) => this.area.moveRun(id, p)
  releaseRun: ConsoleApi['releaseRun'] = (id) => this.area.releaseRun(id)
  listFailedRuns = () => this.area.listFailedRuns()
  cancelRun: ConsoleApi['cancelRun'] = (id) => this.area.cancelRun(id)
  clearQueue: ConsoleApi['clearQueue'] = (s) => this.area.clearQueue(s)
  retryQueueRun: ConsoleApi['retryQueueRun'] = (id) => this.area.retryQueueRun(id)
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
      features: { schedules: true, webhooks: true, matrix: true, alerts: true },
      modules: [
        { id: 'rag', title: 'RAG', status: 'native' },
        { id: 'skills', title: 'Skills', status: 'native' },
        { id: 'specs', title: 'Specifications', status: 'native' },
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

  getUsage(range: UsageRange): Promise<Usage> {
    return this.call('dashboard', () => {
      const { step, count } = USAGE_STEPS[range]
      const first = Math.floor(this.core.now() / step) * step - (count - 1) * step
      const empty = (): UsageBucket[] => Array.from({ length: count }, (_, i) => ({ start: this.core.iso(first + i * step), sessions: 0, runsSucceeded: 0, runsFailed: 0, runSeconds: 0, inputTokens: 0, outputTokens: 0, cachedTokens: 0, cost: 0 }))
      const total = empty()
      const byAgent = new Map<string, UsageBucket[]>()
      const add = (agent: string, at: string, change: (b: UsageBucket) => void) => {
        const i = Math.floor((Date.parse(at) - first) / step)
        if (i < 0 || i >= count) return
        if (!byAgent.has(agent)) byAgent.set(agent, empty())
        change(total[i]!)
        change(byAgent.get(agent)![i]!)
      }
      for (const s of this.w.sessions) {
        add(s.agent, s.createdAt, (b) => {
          b.sessions++
          if (!s.agent.endsWith('claude-code')) {
            b.inputTokens += MOCK_INPUT
            b.outputTokens += MOCK_OUTPUT
            b.cost += MOCK_COST
          }
        })
        if (s.state === 'done' || s.state === 'failed') {
          const seconds = Math.round((Date.parse(s.updatedAt) - Date.parse(s.createdAt)) / 1000)
          add(s.agent, s.updatedAt, (b) => {
            b[s.state === 'done' ? 'runsSucceeded' : 'runsFailed']++
            b.runSeconds += seconds
          })
        }
      }
      const agents = [...byAgent].sort(([a], [b]) => a.localeCompare(b)).map(([agent, buckets]) => ({ agent, buckets }))
      const agentsWithoutUsage = agents.filter((a) => a.buckets.every((b) => b.inputTokens + b.outputTokens === 0)).map((a) => a.agent)
      return { range, stepSeconds: step / 1000, total, agents, agentsWithoutUsage, unpricedModels: [] }
    })
  }

  // ----- projects -----
  private projects: ProjectDetail[] = [
    { id: 'default', title: 'Default', managedBy: 'helm', shadowed: false, github: ['example-owner/*'], gitlab: [], agents: ['researcher', 'claude-code', 'report-researcher', 'local-chat'].map((n) => ({ name: `agents/${n}`, pinned: false })) },
    { id: 'live-test', title: 'Live test', managedBy: 'console', shadowed: false, github: ['live-owner/test-repo'], gitlab: [], agents: [{ name: 'agents/local-chat', pinned: false }] },
    { id: 'trading', title: 'Trading', managedBy: 'helm', shadowed: true, github: ['trading-owner/*'], gitlab: ['trading/bots'], agents: ['implementor', 'reviewer'].map((n) => ({ name: `agents/${n}`, pinned: true })) },
  ]
  listProjects(): Promise<ProjectOption[]> {
    return this.call(null, () => this.projects.map((p) => ({ id: p.id, title: p.title })))
  }
  listProjectDetails(): Promise<ProjectDetail[]> {
    return this.call(null, () => clone(this.projects))
  }
  createProject(input: ProjectInput): Promise<void> {
    return this.call(null, () => {
      if (this.projects.some((p) => p.id === input.id)) throw new ApiError({ code: 'conflict', message: 'That project id is taken.' })
      this.projects.push({ id: input.id, title: input.title, managedBy: 'console', shadowed: false, github: input.github, gitlab: input.gitlab, agents: [] })
      this.assign(input)
    })
  }
  updateProject(input: ProjectInput): Promise<void> {
    return this.call(null, () => {
      const p = this.consoleProject(input.id)
      p.title = input.title
      p.github = input.github
      p.gitlab = input.gitlab
      this.assign(input)
    })
  }
  deleteProject(id: string): Promise<void> {
    return this.call(null, () => {
      const p = this.projects.find((x) => x.id === id)
      if (!p) throw new ApiError({ code: 'not_found', message: `There is no console project ${id}.` })
      if (p.managedBy === 'console' && p.agents.length > 0) {
        throw new ApiError({ code: 'precondition_failed', message: `${p.agents.length} agents are assigned to the project ${id}; unassign them first.` })
      }
      if (p.managedBy === 'helm') p.shadowed = false
      else this.projects = this.projects.filter((x) => x.id !== id)
    })
  }
  private consoleProject(id: string): ProjectDetail {
    const p = this.projects.find((x) => x.id === id)
    if (!p) throw new ApiError({ code: 'not_found', message: `There is no console project ${id}.` })
    if (p.managedBy === 'helm') throw new ApiError({ code: 'managed_by_code', message: `The project ${id} is declared in code and cannot be changed here.` })
    return p
  }
  private assign(input: ProjectInput): void {
    const mine = this.consoleProject(input.id)
    const home = this.projects.find((x) => x.id === 'default')!
    const removed = mine.agents.filter((a) => !input.agents.includes(a.name))
    for (const p of this.projects) p.agents = p.agents.filter((a) => a.pinned || !input.agents.includes(a.name))
    mine.agents = input.agents.map((name) => ({ name, pinned: false }))
    home.agents.push(...removed)
  }
  getGlobalOverview(): Promise<GlobalOverview> {
    return this.call('sessions', () => {
      const global = new Set(['chat-agent', 'reporter'])
      const bound = ['default', 'trading', 'global']
      const agents = this.w.agents.filter((a) => global.has(a.name)).map((a) => ({ ...a, live: { queued: 0, running: 0, sessions: 0 } }))
      const sessions = this.w.sessions.filter((x) => global.has(x.agent) && !x.archived).map((x, i) => ({ id: x.id, agent: x.agent, state: x.state, projectId: bound[i % bound.length]! }))
      return clone({ agents, sessions })
    })
  }

  // ----- sessions -----
  listAgents(): Promise<AgentOption[]> {
    return this.call('sessions', () =>
      this.w.agents.map((a) => {
        const own = this.w.sessions.filter((s) => s.agent === a.name && !s.archived)
        const count = (state: string) => own.filter((s) => s.state === state).length
        return {
          ...a,
          live: { queued: count('queued'), running: count('working'), sessions: own.filter((s) => s.state !== 'done' && s.state !== 'stopped').length },
        }
      }),
    )
  }
  listSessions(): Promise<Session[]> {
    return this.call('sessions', () => {
      const root = (s: Session): Session => {
        const parent = s.parentId ? this.w.sessions.find((p) => p.id === s.parentId) : undefined
        return parent && parent !== s ? root(parent) : s
      }
      const idle = (state: string) => state === 'done' || state === 'stopped'
      const live = new Set(this.w.sessions.filter((s) => !idle(s.state)).map((s) => root(s).id))
      return clone(this.w.sessions.filter((s) => live.has(root(s).id)))
    })
  }
  listPastSessions({ cursor, archived }: { cursor?: string; archived: boolean }): Promise<PastPage> {
    return this.call('sessions', () => {
      const roots = this.w.sessions
        .filter((s) => !s.parentId && (archived || !s.archived))
        .sort((a, b) => b.updatedAt.localeCompare(a.updatedAt) || b.id.localeCompare(a.id))
      const from = cursor ? Number(cursor) : 0
      const end = from + PAST_PAGE
      return { sessions: clone(roots.slice(from, end)), nextCursor: end < roots.length ? String(end) : '' }
    })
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
      const call = this.w.forgeCalls.get(id)
      if (call) return { sessionId: call.sessionId, changeId: null, forge: true, settled: call.state !== 'pending', superseded: call.state === 'superseded' }
      const a = this.w.attention.find((x) => 'approvalId' in x && x.approvalId === id)
      if (a && a.sessionId) return { sessionId: a.sessionId, changeId: a.kind === 'approve_push' ? a.changeSetId : null, forge: false, settled: false, superseded: false }
      for (const [sessionId, items] of this.w.transcripts) {
        const it = items.find((i) => (i.kind === 'question' || i.kind === 'approval_request') && i.approvalId === id)
        if (it) return { sessionId, changeId: null, forge: false, settled: true, superseded: false }
      }
      for (const cs of [...this.w.changeSets.values(), ...this.w.changes.values()]) if (cs.approvalId === id) return { sessionId: cs.sessionId, changeId: cs.id, forge: false, settled: cs.state !== 'pending', superseded: cs.state === 'superseded' }
      throw new ApiError({ code: 'not_found', message: 'This approval does not exist.' })
    })
  }
  getForgeApproval(id: string): Promise<ForgeApproval> {
    return this.call('changes', () => clone(this.forgeCall(id)))
  }
  private forgeCall(id: string): ForgeApproval {
    const call = this.w.forgeCalls.get(id)
    if (!call) throw new ApiError({ code: 'not_found', message: 'This approval does not exist.' })
    return call
  }
  decideForge(id: string, input: ForgeDecision): Promise<ForgeApproval> {
    return this.call('changes', () => {
      const call = this.forgeCall(id)
      if (call.state !== 'pending') throw conflict('This approval was already decided.', clone(call))
      const change = call.changeId ? this.change(call.changeId) : null
      if (input.approve) {
        if (!call.approvable || (call.action === 'merge' && !change)) throw conflict('This call cannot be approved: ' + (call.note || 'its head is not known'), clone(call))
        if (change && input.expectedHead !== change.headSha) throw conflict('The change has another head than the one you reviewed', clone(call))
        if (change && change.hidden.count > 0 && !input.acknowledgeHidden) throw conflict('Parts of this change are hidden. Say you know.', clone(call))
      }
      const actor = this.core.person()
      const done: ForgeApproval = { ...call, state: input.approve ? 'approved' : 'rejected', decidedAt: this.core.iso(), decidedBy: actor, comment: input.comment ?? '' }
      this.w.forgeCalls.set(id, done)
      if (change) this.store({ ...change, state: input.approve ? 'approved' : 'rejected', decidedBy: actor })
      this.core.resolveAttention((a) => a.kind === 'approve_forge' && a.approvalId === id, actor)
      this.core.emit({ type: 'invalidate', key: ['forge', id] }, actor)
      return clone(done)
    })
  }
  getRunTarget(id: string): Promise<Target> {
    return this.call('sessions', () => {
      const s = this.w.sessions.find((x) => x.id === id || `r-${x.id}` === id)
      if (!s) throw new ApiError({ code: 'not_found', message: 'This run does not exist.' })
      return { sessionId: s.id, changeId: null, forge: false, settled: ['done', 'failed', 'stopped'].includes(s.state), superseded: false }
    })
  }
  markVisit(): Promise<void> {
    return this.call(null, () => {})
  }

  // ----- transcript -----
  listQueuedMessages(sessionId: string): Promise<TranscriptItem[]> {
    return this.call('transcript', () => {
      this.core.session(sessionId)
      return (this.w.queuedMessages.get(sessionId) ?? []).map((m): TranscriptItem => ({ id: `queued-${m.runId}`, at: m.at, kind: 'person_message', text: m.text, delivery: 'queued', actor: clone(m.actor) }))
    })
  }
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
      const delivery = s.state === 'working' || s.state === 'queued' ? 'queued' : 'delivered'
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
  /** a change by id: the current one of its session, or one that a newer push superseded */
  private change(changeId: string): ChangeSet {
    for (const cs of this.w.changeSets.values()) if (cs.id === changeId) return cs
    const old = this.w.changes.get(changeId)
    if (!old) throw new ApiError({ code: 'not_found', message: 'This change does not exist.' })
    return old
  }
  private filesOf(cs: ChangeSet): Map<string, FileVersions> | undefined {
    return this.w.changeSets.get(cs.sessionId)?.id === cs.id ? this.w.fileVersions.get(cs.sessionId) : this.w.changeFiles.get(cs.id)
  }
  private store(cs: ChangeSet): void {
    if (this.w.changeSets.get(cs.sessionId)?.id === cs.id) this.w.changeSets.set(cs.sessionId, cs)
    else this.w.changes.set(cs.id, cs)
  }
  getChangeSet(sessionId: string): Promise<ChangeSet> {
    return this.call('changes', () => {
      const cs = this.w.changeSets.get(sessionId)
      if (!cs) throw new ApiError({ code: 'not_found', message: 'This session has no changes to review.' })
      return clone(cs)
    })
  }
  getChange(changeId: string): Promise<ChangeSet> {
    return this.call('changes', () => clone(this.change(changeId)))
  }
  listPending(sessionId: string): Promise<ChangeSet[]> {
    return this.call('changes', () => {
      const all = [this.w.changeSets.get(sessionId), ...this.w.changes.values()].filter((c): c is ChangeSet => !!c && !c.forge && c.sessionId === sessionId && c.state === 'pending')
      return clone(all)
    })
  }
  getPendingChange(of: ChangeSet): Promise<ChangeSet | null> {
    return this.call('changes', () => {
      const all = [this.w.changeSets.get(of.sessionId), ...this.w.changes.values()]
      const hit = all.find((c) => c && c.sessionId === of.sessionId && c.id !== of.id && c.state === 'pending' && sameRef(c, of))
      return hit ? clone(hit) : null
    })
  }
  getFilePatch(changeId: string, path: string): Promise<FilePatch> {
    return this.call('changes', () => {
      const cs = this.change(changeId)
      const f = cs.files.find((x) => x.path === path)
      const v = this.filesOf(cs)?.get(path)
      if (!f || !v) throw new ApiError({ code: 'not_found', message: 'This file is not in the change set.' })
      return { path, oldPath: f.oldPath, changeId, diff: f.binary || f.tooLarge || lfsHidesDiff(f.lfs) ? null : diffFor(v) }
    })
  }
  getFileText(changeId: string, path: string, side: 'old' | 'new'): Promise<FileText> {
    return this.call('changes', () => {
      const v = this.filesOf(this.change(changeId))?.get(path)
      if (!v) throw new ApiError({ code: 'not_found', message: 'This file is not in the change set.' })
      return { path, side, changeId, text: side === 'old' ? v.oldText : v.newText, truncated: false, binary: false }
    })
  }
  private review(changeId: string): Review {
    const cs = this.change(changeId)
    let r = this.w.reviews.get(changeId)
    if (!r) {
      r = { sessionId: cs.sessionId, changeSetId: cs.id, comments: [], viewed: [] }
      this.w.reviews.set(changeId, r)
    }
    return r
  }
  getReview(changeId: string): Promise<Review> {
    return this.call('changes', () => clone(this.review(changeId)))
  }
  setFileViewed(changeId: string, path: string, headSha: string, viewed: boolean): Promise<Review> {
    return this.call('changes', () => {
      const r = this.review(changeId)
      const rest = r.viewed.filter((v) => !(v.path === path && v.headSha === headSha))
      const next = { ...r, viewed: viewed ? [...rest, { path, headSha }] : rest }
      this.w.reviews.set(changeId, next)
      this.core.emit({ type: 'review.update', review: clone(next) }, this.core.person())
      return clone(next)
    })
  }
  addReviewComment(changeId: string, c: NewReviewComment): Promise<ReviewComment> {
    return this.call('changes', () => {
      const cs = this.change(changeId)
      if (cs.state === 'superseded') throw conflict('A newer version exists. Show it before commenting.', clone(cs))
      if (c.body.trim() === '') throw new ApiError({ code: 'validation', message: 'Write the comment first.' })
      const r = this.review(changeId)
      const comment: ReviewComment = { ...c, id: this.id('c'), author: 'You', createdAt: this.core.iso(), outdated: false }
      const next = { ...r, comments: [...r.comments, comment] }
      this.w.reviews.set(changeId, next)
      this.core.emit({ type: 'review.update', review: clone(next) }, this.core.person())
      return clone(comment)
    })
  }
  removeReviewComment(changeId: string, commentId: string): Promise<Review> {
    return this.call('changes', () => {
      const r = this.review(changeId)
      const next = { ...r, comments: r.comments.filter((c) => c.id !== commentId) }
      this.w.reviews.set(changeId, next)
      this.core.emit({ type: 'review.update', review: clone(next) }, this.core.person())
      return clone(next)
    })
  }
  private checkHead(changeId: string, input: { headSha: string; version: number }): ChangeSet {
    const cs = this.change(changeId)
    if (cs.state === 'superseded') throw conflict('A newer version of this change exists. Review the new version.', clone(cs))
    if (cs.state !== 'pending') throw conflict('This change set was already decided.', clone(cs))
    if (cs.headSha !== input.headSha || cs.version !== input.version) throw conflict('This is not the change you were shown.', clone(cs))
    return cs
  }
  approveChangeSet(changeId: string, input: ApproveInput): Promise<ChangeSet> {
    return this.call('changes', () => {
      const cs = this.checkHead(changeId, input)
      if (cs.hidden.count > 0 && !input.acknowledgeHidden) throw conflict('Parts of this change are hidden. Say you know.', clone(cs))
      if (cs.force && (cs.lost === null || cs.lost.count > 0) && !input.acknowledgeLost) throw conflict('This push removes commits. Say you know.', clone(cs))
      const sessionId = cs.sessionId
      const actor = this.core.person()
      const done: ChangeSet = { ...cs, state: 'pushed', decidedBy: actor }
      this.store(done)
      this.core.emit({ type: 'changeset.update', changeSet: clone(done) }, actor)
      this.core.resolveAttention((a) => a.kind === 'approve_push' && a.sessionId === sessionId, actor)
      this.pushItem(sessionId, { id: this.id(`${sessionId}-p`), at: this.core.iso(), kind: 'agent_text', text: `Pushed ${cs.commits.length} commits to ${cs.repository}, branch ${cs.branch}.`, streaming: false })
      this.core.touch(sessionId, actor, (s) => { s.state = 'done'; s.waitingFor = null; s.liveLine = null })
      return clone(done)
    })
  }
  sendBackChangeSet(changeId: string, input: SendBackInput): Promise<ChangeSet> {
    return this.call('changes', () => {
      const cs = this.checkHead(changeId, input)
      const sessionId = cs.sessionId
      const actor = this.core.person()
      const r = this.review(changeId)
      const lines = r.comments.map((c) => `${c.path}:${c.line} (${c.side}): ${c.body}`)
      const text = [input.note.trim(), ...lines].filter(Boolean).join('\n') || 'Please look at this again.'
      this.pushItem(sessionId, { id: this.id(`${sessionId}-m`), at: this.core.iso(), kind: 'person_message', text, delivery: 'delivered', actor }, actor)
      const sent: ChangeSet = { ...cs, state: 'rejected', decidedBy: actor }
      this.store(sent)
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
    const s = MOCK_SECRETS.find((x) => x.name === name)
    if (!s) throw new ApiError({ code: 'not_found', message: 'No object refers to a Secret of this name.' })
    return {
      kind: 'secrets', name, namespace, object: { keys: s.keys }, yaml: `keys:\n${s.keys.map((k) => `  - ${k}\n`).join('')}`, resourceVersion: '1',
      managedBy: { source: 'unknown', writable: false, reason: 'Secrets are shown by name and key names only.' },
      usedBy: s.name === 'anthropic-key' ? [{ kind: 'modelconfigs', name: 'claude-opus-5-5' }] : [], conditions: [], readiness: 'unknown', summary: `${s.keys.length} key${s.keys.length === 1 ? '' : 's'}: ${s.keys.join(', ')}`,
    }
  }
  exposedSecrets(namespace: string): Promise<ExposedSecret[]> {
    return this.call('config', () => MOCK_SECRETS.filter((s) => s.exposed).map((s) => ({ name: s.name, namespace, keys: [...s.keys] })))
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

  // ----- any-messages: see ./messages -----
  readonly messages: MessagesMock
  getMessagesWhoami: ConsoleApi['getMessagesWhoami'] = () => this.messages.getMessagesWhoami()
  listChannels: ConsoleApi['listChannels'] = (a) => this.messages.listChannels(a)
  listMessages: ConsoleApi['listMessages'] = (c, b) => this.messages.listMessages(c, b)
  getMessageThread: ConsoleApi['getMessageThread'] = (c, id) => this.messages.getMessageThread(c, id)
  postMessage: ConsoleApi['postMessage'] = (c, i) => this.messages.postMessage(c, i)
  listChannelMembers: ConsoleApi['listChannelMembers'] = (c) => this.messages.listChannelMembers(c)
  listUnread: ConsoleApi['listUnread'] = () => this.messages.listUnread()
  markChannel: ConsoleApi['markChannel'] = (c, cur) => this.messages.markChannel(c, cur)
  createChannel: ConsoleApi['createChannel'] = (i) => this.messages.createChannel(i)
  archiveChannel: ConsoleApi['archiveChannel'] = (n) => this.messages.archiveChannel(n)
  unarchiveChannel: ConsoleApi['unarchiveChannel'] = (n) => this.messages.unarchiveChannel(n)
  inviteToChannel: ConsoleApi['inviteToChannel'] = (c, i) => this.messages.inviteToChannel(c, i)
  removeFromChannel: ConsoleApi['removeFromChannel'] = (c, m) => this.messages.removeFromChannel(c, m)
  streamMessages: ConsoleApi['streamMessages'] = (fn) => this.messages.streamMessages(fn)

  // ----- webhooks and schedules: see ./triggers -----
  readonly triggers: MockTriggers
  listWebhooks() { return this.triggers.listWebhooks() }
  getWebhook(name: string) { return this.triggers.getWebhook(name) }
  putWebhook(name: string, input: TriggerWrite) { return this.triggers.putWebhook(name, input) }
  deleteWebhook(name: string, version: string) { return this.triggers.deleteWebhook(name, version) }
  testWebhook(name: string, event: string, payload: Record<string, unknown>) { return this.triggers.testWebhook(name, event, payload) }
  listDeliveries(webhook: string) { return this.triggers.listDeliveries(webhook) }
  getDelivery(id: string) { return this.triggers.getDelivery(id) }
  replayDelivery(id: string) { return this.triggers.replayDelivery(id) }
  getSpecSchema(kind: 'webhooks' | 'schedules') { return this.triggers.getSpecSchema(kind) }
  listSchedules() { return this.triggers.listSchedules() }
  getSchedule(name: string) { return this.triggers.getSchedule(name) }
  putSchedule(name: string, input: TriggerWrite) { return this.triggers.putSchedule(name, input) }
  deleteSchedule(name: string, version: string) { return this.triggers.deleteSchedule(name, version) }
  setSchedulePaused(name: string, paused: boolean) { return this.triggers.setSchedulePaused(name, paused) }
  runScheduleNow(name: string) { return this.triggers.runScheduleNow(name) }
  previewSchedule(cron: string, timeZone: string, count: number) { return this.triggers.previewSchedule(cron, timeZone, count) }

  private plugins: Plugin[]
  private scan(source: PluginSource): PluginScan {
    const found = SCANNABLE.find((p) => p.repo === source.repo && p.path === source.path)
    if (!found) throw new ApiError({ code: 'not_found', message: 'No plugin was found at that repository, ref and path.' })
    return { ...found, ref: source.ref }
  }
  private plugin(id: string): Plugin {
    const p = this.plugins.find((x) => x.id === id)
    if (!p) throw new ApiError({ code: 'not_found', message: `Plugin ${id} does not exist.` })
    return p
  }
  private usageOf(p: Plugin): PluginUsage {
    const uses = (spec: unknown): boolean => {
      const list = (spec as { plugins?: { source?: { git?: { url?: string; commit?: string } } }[] } | undefined)?.plugins
      return !!list?.some((b) => b.source?.git?.url === p.repo && b.source.git.commit === p.commit)
    }
    const refs = (kind: string, id: string, pick: (spec: Record<string, unknown>) => unknown) =>
      (this.w.config.get(kind) ?? []).filter((o) => uses(pick((o.object.spec ?? {}) as Record<string, unknown>))).map((o) => ({ kind: id, name: o.name, namespace: o.namespace }))
    return {
      templates: refs('AgentTemplate', 'agenttemplates', (spec) => spec),
      agents: refs('Agent', 'agents', (spec) => (spec.template as { inline?: unknown } | undefined)?.inline),
    }
  }
  listPlugins(): Promise<Plugin[]> { return this.call(null, () => clone(this.plugins)) }
  getPlugin(id: string): Promise<Plugin> { return this.call(null, () => clone(this.plugin(id))) }
  scanPlugin(source: PluginSource): Promise<PluginScan> { return this.call(null, () => this.scan(source)) }
  addPlugin(source: PluginSource): Promise<Plugin> {
    return this.call(null, () => {
      const scanned = this.scan(source)
      const dup = this.plugins.find((p) => p.repo === scanned.repo && p.commit === scanned.commit && p.path === scanned.path)
      if (dup) throw conflict('This plugin is already in the catalogue.', clone(dup))
      const added: Plugin = { ...scanned, id: this.id('pl'), addedBy: this.w.me.name, addedAt: this.core.iso() }
      this.plugins.push(added)
      return clone(added)
    })
  }
  deletePlugin(id: string): Promise<void> {
    return this.call(null, () => {
      const p = this.plugin(id)
      const u = this.usageOf(p)
      const users = [...u.templates, ...u.agents]
      if (users.length > 0) throw new ApiError({ code: 'precondition_failed', message: `Used by ${users.map((r) => r.name).join(', ')}. Remove it from them first.` })
      this.plugins = this.plugins.filter((x) => x !== p)
    })
  }
  getPluginUsage(id: string): Promise<PluginUsage> { return this.call(null, () => this.usageOf(this.plugin(id))) }
  private sdd = seedSdd()
  private skillsByTenant: Record<string, SkillDetail[]> = { default: clone(SKILL_SEED), 'live-test': clone(LIVE_TEST_SEED) }
  private get skillRows(): SkillDetail[] { return this.skillsByTenant[getTenant('skills') || 'default'] ?? [] }
  private skillChanged = new Set(SKILL_WRITER_DRAFTS)
  private tools: SkillTool[] = clone(SKILL_TOOL_LIST)
  private extraCategories = new Set<string>()
  private deletedSkills: DeletedSkill[] = clone(DELETED_SKILLS)
  private graveyard = new Map<number, SkillDetail>()
  private drafts = new Map<string, MockDraft>()
  private published = new Map<string, Record<string, string>>()
  private versions = new Map<string, SkillVersion[]>()
  private cardSeq = 100
  private skillKey(name: string): string { return `${getTenant('skills') || 'default'}/${name}` }
  private pubFiles(name: string): Record<string, string> {
    const k = this.skillKey(name)
    if (!this.published.has(k)) this.published.set(k, { ...(SKILL_FILES[name] ?? {}) })
    return this.published.get(k)!
  }
  private versionsOf(s: SkillDetail): SkillVersion[] {
    const k = this.skillKey(s.name)
    if (!this.versions.has(k)) this.versions.set(k, s.version > 0 ? SKILL_VERSIONS(s.source) : [])
    return this.versions.get(k)!
  }
  private draftOf(name: string): MockDraft {
    const s = this.skillOf(name)
    const k = this.skillKey(name)
    if (!this.drafts.has(k)) {
      const files = Object.fromEntries(Object.entries(this.pubFiles(name)).map(([path, text]) => [path, { text, executable: false }]))
      this.drafts.set(k, { rev: 1, draftRev: 1, cards: [{ id: ++this.cardSeq, rev: 1, title: s.name, body: s.description, children: [] }], files })
    }
    return this.drafts.get(k)!
  }
  private cardAt(id: number): { draft: MockDraft; name: string; list: SkillCard[]; index: number } {
    const prefix = `${getTenant('skills') || 'default'}/`
    for (const [k, draft] of this.drafts) {
      if (!k.startsWith(prefix)) continue
      const found = locate(draft.cards, id)
      if (found) return { draft, name: k.slice(prefix.length), ...found }
    }
    throw new ApiError({ code: 'not_found', message: `Card ${id} does not exist.` })
  }
  private touch(name: string, draft: MockDraft): void {
    draft.draftRev++
    this.skillChanged.add(name)
  }
  private childrenOf(draft: MockDraft, parent: number): SkillCard[] {
    if (parent === 0) return draft.cards
    const found = locate(draft.cards, parent)
    if (!found) throw new ApiError({ code: 'not_found', message: `Card ${parent} does not exist.` })
    return found.list[found.index]!.children
  }
  private newCard(title: string, body: string): SkillCard { return { id: ++this.cardSeq, rev: 1, title, body, children: [] } }
  createSkill(input: SkillCreateInput): Promise<void> {
    return this.call(null, () => {
      if (this.skillRows.some((x) => x.name === input.name)) throw new ApiError({ code: 'conflict', message: `A skill named ${input.name} already exists.`, status: 409 })
      this.skillRows.push({ name: input.name, description: input.description, category: input.category, version: 0, manualOnly: false, publishedAt: '', publishedBy: '', source: null, markdown: '', files: [] })
      const draft = this.draftOf(input.name)
      draft.cards = input.markdown.trim() ? [this.newCard(input.name, input.markdown)] : []
      this.skillChanged.add(input.name)
    })
  }
  getSkillDraft(name: string): Promise<SkillDraft> {
    return this.call(null, () => {
      const d = this.draftOf(name)
      return clone({ rev: d.rev, draftRev: d.draftRev, cards: d.cards, files: Object.entries(d.files).map(([path, f]) => ({ path, size: f.text.length, executable: f.executable })) })
    })
  }
  addSkillCard(name: string, input: SkillCardInput): Promise<void> {
    return this.call(null, () => {
      const d = this.draftOf(name)
      const list = this.childrenOf(d, input.parent)
      list.splice(input.position ?? list.length, 0, this.newCard(input.title, input.body))
      this.touch(name, d)
    })
  }
  addSkillCardTree(name: string, parent: number, nodes: SkillCardNode[]): Promise<void> {
    return this.call(null, () => {
      const d = this.draftOf(name)
      const build = (n: SkillCardNode): SkillCard => ({ ...this.newCard(n.title, n.body), children: n.children.map(build) })
      this.childrenOf(d, parent).push(...nodes.map(build))
      this.touch(name, d)
    })
  }
  updateSkillCard(id: number, patch: SkillCardPatch): Promise<void> {
    return this.call(null, () => {
      const { draft, name, list, index } = this.cardAt(id)
      list[index] = { ...list[index]!, title: patch.title, body: patch.body, rev: patch.rev + 1 }
      this.touch(name, draft)
    })
  }
  deleteSkillCard(id: number): Promise<void> {
    return this.call(null, () => {
      const { draft, name, list, index } = this.cardAt(id)
      list.splice(index, 1)
      this.touch(name, draft)
    })
  }
  moveSkillCard(id: number, place: SkillCardPlace): Promise<void> {
    return this.call(null, () => {
      const { draft, name, list, index } = this.cardAt(id)
      const [card] = list.splice(index, 1)
      this.childrenOf(draft, place.parent).splice(place.position, 0, card!)
      this.touch(name, draft)
    })
  }
  splitSkillCard(id: number, _rev: number, offset: number, title: string): Promise<void> {
    return this.call(null, () => {
      const { draft, name, list, index } = this.cardAt(id)
      const card = list[index]!
      list.splice(index + 1, 0, this.newCard(title, card.body.slice(offset)))
      card.body = card.body.slice(0, offset)
      this.touch(name, draft)
    })
  }
  joinSkillCard(id: number): Promise<void> {
    return this.call(null, () => {
      const { draft, name, list, index } = this.cardAt(id)
      const prev = list[index - 1]
      if (!prev) throw new ApiError({ code: 'validation', message: 'The first card has nothing to join.', status: 400 })
      const [card] = list.splice(index, 1)
      prev.body = [prev.body, card!.body].filter(Boolean).join('\n')
      prev.children.push(...card!.children)
      this.touch(name, draft)
    })
  }
  explodeSkillCard(id: number): Promise<void> {
    return this.call(null, () => {
      const { draft, name, list, index } = this.cardAt(id)
      const card = list[index]!
      const parts = card.body.split(/^#+ /m)
      card.body = parts.shift()!.trim()
      card.children.push(...parts.map((p) => this.newCard(p.split('\n')[0]!.trim(), p.split('\n').slice(1).join('\n').trim())))
      this.touch(name, draft)
    })
  }
  updateSkill(name: string, patch: SkillSettingsInput): Promise<void> {
    return this.call(null, () => {
      const s = this.skillOf(name)
      Object.assign(s, { description: patch.description, category: patch.category })
      this.draftOf(name).rev++
    })
  }
  importSkillOutline(name: string, markdown: string): Promise<void> {
    return this.call(null, () => {
      const d = this.draftOf(name)
      d.cards = [this.newCard(name, markdown)]
      this.touch(name, d)
    })
  }
  async putSkillFile(name: string, input: SkillFileInput): Promise<void> {
    const text = await input.file.text()
    return this.call(null, () => {
      const d = this.draftOf(name)
      d.files[input.path] = { text, executable: input.executable }
      this.touch(name, d)
    })
  }
  deleteSkillFile(name: string, path: string): Promise<void> {
    return this.call(null, () => {
      const d = this.draftOf(name)
      delete d.files[path]
      this.touch(name, d)
    })
  }
  getSkillChanges(name: string): Promise<SkillChanges> {
    return this.call(null, () => {
      const s = this.skillOf(name)
      const d = this.draftOf(name)
      const pub = this.pubFiles(name)
      const paths = Object.keys(d.files)
      const was = s.markdown.split('\n')
      const now = renderCards(d.cards).split('\n')
      return {
        version: s.version,
        diff: was.join('\n') === now.join('\n') ? '' : [...was.map((l) => `-${l}`), ...now.map((l) => `+${l}`)].join('\n'),
        added: paths.filter((p) => !(p in pub)),
        removed: Object.keys(pub).filter((p) => !(p in d.files)),
        edited: paths.filter((p) => p in pub && pub[p] !== d.files[p]!.text),
        fields: [],
        findings: [],
        unpublished: [],
      }
    })
  }
  publishSkill(name: string, input: SkillPublishInput): Promise<void> {
    return this.call(null, () => {
      const s = this.skillOf(name)
      const d = this.draftOf(name)
      const history = this.versionsOf(s)
      s.version++
      s.publishedAt = this.core.iso()
      s.publishedBy = 'ada'
      s.markdown = renderCards(d.cards)
      s.files = Object.entries(d.files).map(([path, f]) => ({ path, size: f.text.length }))
      this.published.set(this.skillKey(name), Object.fromEntries(Object.entries(d.files).map(([path, f]) => [path, f.text])))
      history.push({ version: s.version, note: input.note, by: 'ada', at: s.publishedAt, override: input.override })
      this.skillChanged.delete(name)
    })
  }
  restoreSkillVersion(name: string): Promise<void> {
    return this.call(null, () => {
      const s = this.skillOf(name)
      this.drafts.delete(this.skillKey(name))
      const d = this.draftOf(name)
      d.cards = s.markdown ? [this.newCard(name, s.markdown)] : []
      this.skillChanged.delete(name)
    })
  }
  deleteSkill(name: string): Promise<void> {
    return this.call(null, () => {
      const s = this.skillOf(name)
      const id = this.deletedSkills.reduce((n, d) => Math.max(n, d.id), 0) + 1
      this.skillsByTenant[getTenant('skills') || 'default'] = this.skillRows.filter((x) => x !== s)
      this.graveyard.set(id, s)
      this.deletedSkills.push({ id, name, category: s.category, version: s.version, deletedAt: this.core.iso(), by: 'ada' })
    })
  }
  undeleteSkill(id: number, name: string, category: string): Promise<void> {
    return this.call(null, () => {
      const gone = this.deletedSkills.find((d) => d.id === id)
      if (!gone) throw new ApiError({ code: 'not_found', message: 'That skill is not in the deleted list.' })
      if (this.skillRows.some((x) => x.name === name)) throw new ApiError({ code: 'conflict', message: `A skill named ${name} already exists.`, status: 409 })
      const row = this.graveyard.get(id) ?? { name, description: '', category, version: gone.version, manualOnly: false, publishedAt: gone.deletedAt, publishedBy: gone.by, source: null, markdown: `# ${name}\n`, files: [] }
      this.skillRows.push({ ...row, name, category })
      this.deletedSkills = this.deletedSkills.filter((d) => d.id !== id)
    })
  }
  createSkillCategory(name: string): Promise<void> {
    return this.call(null, () => {
      if (this.extraCategories.has(name) || this.skillRows.some((s) => s.category === name)) throw new ApiError({ code: 'conflict', message: `The category ${name} already exists.`, status: 409 })
      this.extraCategories.add(name)
    })
  }
  renameSkillCategory(name: string, to: string): Promise<void> {
    return this.call(null, () => {
      for (const s of this.skillRows) if (s.category === name) s.category = to
      this.extraCategories.delete(name)
      this.extraCategories.add(to)
    })
  }
  deleteSkillCategory(name: string): Promise<void> {
    return this.call(null, () => {
      if (this.skillRows.some((s) => s.category === name)) throw new ApiError({ code: 'conflict', message: `The category ${name} still has skills.`, status: 409 })
      this.extraCategories.delete(name)
    })
  }
  private skillOf(name: string): SkillDetail {
    const s = this.skillRows.find((x) => x.name === name)
    if (!s) throw new ApiError({ code: 'not_found', message: `Skill ${name} does not exist.` })
    return s
  }
  listSkillCategories(): Promise<SkillCategory[]> {
    return this.call(null, () => [...new Set([...this.skillRows.map((s) => s.category), ...this.extraCategories])].sort().map((name) => ({ name, rev: 1, skills: this.skillRows.filter((s) => s.category === name).length })))
  }
  listSkills(filter: SkillsFilter = {}): Promise<SkillSummary[]> {
    const q = filter.q?.toLowerCase()
    return this.call(null, () =>
      this.skillRows
        .filter((s) => (q ? `${s.name} ${s.description}`.toLowerCase().includes(q) : !filter.category || s.category === filter.category))
        .map((s) => ({ name: s.name, description: s.description, category: s.category, version: s.version, manualOnly: s.manualOnly, publishedAt: s.publishedAt, publishedBy: s.publishedBy, source: clone(s.source), artifact: s.artifact, artifactPath: s.artifactPath })),
    )
  }
  getSkillsHome(filter: SkillsFilter = {}): Promise<SkillsHome> {
    const q = filter.q?.toLowerCase()
    const sum = (s: SkillDetail): SkillSummary => ({ name: s.name, description: s.description, category: s.category, version: s.version, manualOnly: s.manualOnly, publishedAt: s.publishedAt, publishedBy: s.publishedBy, source: clone(s.source), artifact: s.artifact, artifactPath: s.artifactPath })
    return this.call(null, () => {
      const names = [...new Set(this.skillRows.map((s) => s.category))].sort()
      const only = q ? '' : filter.category
      return {
        groups: q ? [] : names.filter((n) => !only || n === only).map((name) => {
          const skills = this.skillRows.filter((s) => s.category === name).map(sum)
          return { category: { name, rev: 1, skills: skills.length }, skills }
        }),
        found: q ? this.skillRows.filter((s) => `${s.name} ${s.description}`.toLowerCase().includes(q)).map(sum) : [],
        latest: only ? [] : [...this.skillRows].filter((s) => s.version > 0).sort((a, b) => b.publishedAt.localeCompare(a.publishedAt)).slice(0, 10).map(sum),
        deleted: this.deletedSkills.length,
      }
    })
  }
  getSkill(name: string, version?: number): Promise<SkillDetail> {
    return this.call(null, () => {
      const s = this.skillOf(name)
      if (s.version === 0 || (version && version > s.version)) throw new ApiError({ code: 'not_found', message: `Skill ${name} has no version ${version || 'published'}.` })
      return { ...clone(s), markdown: s.markdown.replace(/\{\{tool:(\d+)\}\}/g, (_, id: string) => this.tools.find((t) => t.id === Number(id))?.name ?? '') }
    })
  }
  getSkillFile(name: string, path: string): Promise<string> {
    return this.call(null, () => {
      const text = this.pubFiles(this.skillOf(name).name)[path]
      if (text === undefined) throw new ApiError({ code: 'not_found', message: `File ${path} does not exist.` })
      return text
    })
  }
  getSkillView(name: string): Promise<SkillView> {
    return this.call(null, () => {
      const s = this.skillOf(name)
      const edges = this.skillEdges()
      return {
        name: s.name,
        category: s.category,
        description: s.description,
        trigger: s.description,
        version: s.version,
        changed: this.skillChanged.has(s.name),
        mentionsOut: edges.filter((e) => e.source === name).map((e) => e.target).sort(),
        mentionsIn: edges.filter((e) => e.target === name).map((e) => e.source).sort(),
        versions: clone(this.versionsOf(s)),
        history: clone(SKILL_EVENTS.filter((e) => e.skill === name)),
      }
    })
  }
  private skillEdges() {
    const names = new Set(this.skillRows.map((s) => s.name))
    return this.skillRows.flatMap((s) => (SKILL_MENTIONS[s.name] ?? []).filter((t) => names.has(t)).map((t) => ({ source: s.name, target: t })))
  }
  listSkillProposals(): Promise<SkillProposal[]> {
    return this.call(null, () => SKILL_PROPOSALS.filter((p) => this.skillChanged.has(p.skill)))
  }
  listSkillTools(): Promise<SkillTool[]> {
    return this.call(null, () => clone(this.tools))
  }
  renameTool(server: string, name: string, to: string): void {
    const t = this.tools.find((x) => x.server === server && x.name === name)
    if (!t) throw new Error(`no tool ${server}/${name}`)
    t.name = to
  }
  getSkillsClosure(names: string[]): Promise<SkillClosureEntry[]> {
    return this.call(null, () => {
      const needs = (n: string) => (SKILL_MENTIONS[n] ?? []).filter((t) => this.skillRows.some((s) => s.name === t))
      const order: string[] = []
      const seen = new Set<string>()
      const visit = (n: string) => {
        if (seen.has(n)) return
        seen.add(n)
        needs(n).forEach(visit)
        order.push(n)
      }
      names.forEach(visit)
      const rows = order.map((n) => this.skillOf(n))
      const unpublished = rows.filter((s) => !s.artifact).map((s) => s.name)
      if (unpublished.length > 0) throw new ApiError({ code: 'conflict', message: `Not published: ${unpublished.join(', ')}.`, status: 409 })
      return rows.map((s) => ({
        name: s.name,
        category: s.category,
        version: s.version,
        artifact: s.artifact ?? '',
        artifactPath: s.artifactPath ?? '',
        requested: names.includes(s.name),
        requiredBy: order.filter((o) => needs(o).includes(s.name)),
        tools: SKILL_TOOLS[s.name] ?? [],
      }))
    })
  }
  addTemplateSkills(input: TemplateSkillsInput): Promise<TemplateSkillsResult> {
    return this.call('config', () => {
      const id = input.kind === 'agent' ? 'agents' : 'agenttemplates'
      const o = this.find(id, 'kagent', input.name)
      if (!o.managedBy.writable) throw this.readOnly(o)
      if (input.resourceVersion && input.resourceVersion !== o.resourceVersion) throw conflict('This object changed after you opened it.', this.out(o))
      const needs = (n: string) => (SKILL_MENTIONS[n] ?? []).filter((t) => this.skillRows.some((s) => s.name === t))
      const order: string[] = []
      const seen = new Set<string>()
      const visit = (n: string) => {
        if (seen.has(n)) return
        seen.add(n)
        needs(n).forEach(visit)
        order.push(n)
      }
      input.skills.forEach(visit)
      const rows = order.map((n) => this.skillOf(n))
      const unpublished = rows.filter((s) => !s.artifact).map((s) => s.name)
      if (unpublished.length > 0) throw new ApiError({ code: 'conflict', message: `Not published: ${unpublished.join(', ')}.`, status: 409 })
      const doc = parse(o.yaml) as { spec: Record<string, unknown> & { template?: { inline?: Record<string, unknown> } } }
      const spec = input.kind === 'agent' ? doc.spec.template?.inline : doc.spec
      if (!spec) throw new ApiError({ code: 'validation', message: `${input.name} has no inline template.` })
      const have = ((spec.skills as { name: string }[] | undefined) ?? []).map((s) => s.name)
      const fresh = rows.filter((s) => !have.includes(s.name))
      spec.skills = [...((spec.skills as unknown[] | undefined) ?? []), ...fresh.map((s) => ({ name: s.name, source: { oci: s.artifact, path: s.artifactPath } }))]
      const servers = new Set(((spec.tools as { mcp?: { server?: { name?: string } } }[] | undefined) ?? []).flatMap((t) => t.mcp?.server?.name ?? []))
      const unbound = fresh.flatMap((s) => {
        const tools = (SKILL_TOOLS[s.name] ?? []).filter((t) => !servers.has(t.split('/')[0] ?? ''))
        return tools.length > 0 ? [{ skill: s.name, tools }] : []
      })
      o.object = { ...doc, ...(o.object.status ? { status: o.object.status } : {}) }
      o.yaml = stringify(doc)
      o.resourceVersion = nextResourceVersion()
      o.changedBy = this.core.person()
      this.core.emit({ type: 'config.changed', kind: id, namespace: 'kagent', name: input.name, deleted: false }, o.changedBy)
      return { added: fresh.map((s) => ({ name: s.name, requiredBy: order.filter((x) => needs(x).includes(s.name)) })), already: rows.filter((s) => have.includes(s.name)).map((s) => s.name), unboundTools: unbound }
    })
  }
  getSkillsGraph(drafts: boolean): Promise<SkillGraph> {
    return this.call(null, () => {
      const edges = this.skillEdges().map((e, i) => ({ id: `e${i}`, ...e }))
      const counts: Record<string, number> = {}
      for (const s of this.skillRows) counts[s.category] = (counts[s.category] ?? 0) + 1
      const slots = categorySlots(counts)
      return {
        nodes: this.skillRows.map((s) => ({
          id: s.name,
          label: s.name,
          category: s.category,
          description: s.description,
          links: edges.filter((e) => e.source === s.name || e.target === s.name).length,
          published: !drafts || !this.skillChanged.has(s.name),
          changed: drafts && this.skillChanged.has(s.name),
          slot: slots[s.category]!,
        })),
        edges,
      }
    })
  }
  getSkillsGraphStyle(): Promise<GraphStyle> { return this.call(null, () => clone(SKILLS_GRAPH_STYLE)) }
  getSkillsRoles(): Promise<string[]> { return this.call(null, () => (getTenant('skills') === 'live-test' ? ['reader'] : [...SKILL_ROLES])) }
  listSkillsHistory(before?: number): Promise<SkillEvent[]> {
    return this.call(null, () => clone(SKILL_EVENTS.filter((e) => !before || e.seq < before).slice(0, SKILLS_HISTORY_PAGE)))
  }
  listDeletedSkills(): Promise<DeletedSkill[]> { return this.call(null, () => clone(this.deletedSkills)) }
  scanSkillRepo(input: RepoScanInput): Promise<RepoScan> {
    return this.call(null, () => {
      refuseUnknownKeys(input, SCAN_KEYS)
      const found = scannedRepo(input.repo)
      if (!found) throw new ApiError({ code: 'not_found', message: 'That repository could not be read.' })
      return clone({ ...found, version: input.version || found.version })
    })
  }
  importSkills(input: RepoImportInput): Promise<RepoImport> {
    return this.call(null, () => {
      refuseUnknownKeys(input, IMPORT_KEYS)
      input.skills.forEach((pick) => refuseUnknownKeys(pick, PICK_KEYS))
      const scanned = scannedRepo(input.repo)
      const results = input.skills.map((pick) => {
        const found = scanned?.skills.find((x) => x.path === pick.path)
        if (!found || found.status === 'blocked' || (found.status === 'taken' && pick.name === found.name)) return { path: pick.path, skill: found?.skill ?? '', result: 'refused' as const, reason: found?.problems[0] ?? 'Not in the scan.' }
        const source = { repo: input.repo, path: pick.path, version: input.version, sha: input.sha, modified: false, url: `https://github.com/${input.repo}/tree/${input.sha}/${pick.path}` }
        const row: SkillDetail = { name: pick.name, description: found.description, category: pick.category || input.category || found.category, version: 1, manualOnly: false, publishedAt: '2026-12-06T10:00:00Z', publishedBy: 'ada', source, markdown: `# ${pick.name}\n\n${found.description}\n`, files: [] }
        const at = this.skillRows.findIndex((x) => x.name === pick.name)
        if (at >= 0) this.skillRows[at] = row
        else this.skillRows.push(row)
        return { path: pick.path, skill: pick.name, result: at >= 0 ? ('updated' as const) : ('imported' as const), reason: '' }
      })
      return { sha: input.sha, results }
    })
  }
  private ragCols = clone(RAG_COLLECTIONS)
  private ragDocs = clone(RAG_DOCUMENTS)
  private ragLinks: RagFixtureLink[] = clone(RAG_LINKS)
  private ragJobs = clone(RAG_JOBS)
  listCollections(): Promise<RagCollection[]> { return this.call(null, () => clone(this.ragCols)) }
  private ragDoc(collection: string, path: string): RagFixtureDoc {
    const d = this.ragDocs.find((x) => x.collection === collection && x.path === path)
    if (!d) throw new ApiError({ code: 'not_found', message: `Document ${collection}/${path} does not exist.` })
    return d
  }
  private ragRelated(self: RagRef): { out: RagRelated[]; in: RagRelated[] } {
    const same = (r: RagRef) => r.collection === self.collection && r.path === self.path
    const row = (l: RagFixtureLink, out: boolean): RagRelated => {
      const other = out ? l.to : l.from
      return { relation: l.relation, out, ingest: l.ingest, collection: other.collection, path: other.path, foreign: other.collection !== self.collection }
    }
    return { out: this.ragLinks.filter((l) => same(l.from)).map((l) => row(l, true)), in: this.ragLinks.filter((l) => same(l.to)).map((l) => row(l, false)) }
  }
  private ragParagraphs(d: RagFixtureDoc): { text: string; start: number; end: number }[] {
    const out: { text: string; start: number; end: number }[] = []
    let cur: { text: string[]; start: number } | null = null
    d.content.replace(/\n$/, '').split('\n').forEach((line, i) => {
      if (line.trim() === '') {
        if (cur) out.push({ text: cur.text.join('\n'), start: cur.start, end: i })
        cur = null
      } else if (cur) cur.text.push(line)
      else cur = { text: [line], start: i + 1 }
    })
    if (cur) {
      const c: { text: string[]; start: number } = cur
      out.push({ text: c.text.join('\n'), start: c.start, end: c.start + c.text.length - 1 })
    }
    return out
  }
  searchRag(input: RagSearchInput): Promise<RagHit[]> {
    const q = input.query.toLowerCase()
    const methods = input.methods?.length ? input.methods : (['vector', 'lexical', 'graph'] as RagMethod[])
    const direct = methods.filter((m) => m !== 'graph')
    return this.call(null, () => {
      const hits: RagHit[] = this.ragDocs.filter((d) => !input.collections?.length || input.collections.includes(d.collection)).flatMap((d) => {
        const at = this.ragParagraphs(d).findIndex((p) => p.text.toLowerCase().includes(q))
        const para = this.ragParagraphs(d)[at]
        if (!para || direct.length === 0) return []
        const rel = this.ragRelated(d)
        const all = [...rel.out, ...rel.in]
        const lower = para.text.toLowerCase()
        const start = lower.indexOf(q)
        return [{
          collection: d.collection,
          path: d.path,
          chunkId: `${d.collection}/${d.path}#${at}`,
          heading: this.ragParagraphs(d)[0]!.text.replace(/^#+\s*/, ''),
          score: 0.9,
          snippet: para.text,
          highlights: [{ start, end: start + q.length }],
          via: { methods: direct, relation: '', seed: '' },
          related: all.slice(0, 4),
          more: all.slice(4),
        }]
      })
      const seen = new Set(hits.map((h) => `${h.collection}/${h.path}`))
      if (methods.includes('graph')) {
        for (const h of [...hits]) {
          for (const r of [...h.related, ...h.more]) {
            const key = `${r.collection}/${r.path}`
            const d = this.ragDocs.find((x) => x.collection === r.collection && x.path === r.path)
            if (!d || seen.has(key)) continue
            seen.add(key)
            const para = this.ragParagraphs(d)[0]!
            hits.push({ collection: d.collection, path: d.path, chunkId: `${key}#0`, heading: para.text.replace(/^#+\s*/, ''), score: 0.5, snippet: para.text, highlights: [], via: { methods: ['graph'], relation: r.relation, seed: `${h.collection}/${h.path}` }, related: [], more: [] })
          }
        }
      }
      return hits.slice(0, input.limit)
    })
  }
  getRagDocument(collection: string, path: string, chunk?: string): Promise<RagDocument> {
    return this.call(null, () => {
      const d = this.ragDoc(collection, path)
      const paras = this.ragParagraphs(d)
      const at = chunk?.startsWith(`${collection}/${path}#`) ? Number(chunk.split('#')[1]) : -1
      const para = paras[at]
      const rel = this.ragRelated(d)
      const linked = new Set([...rel.out, ...rel.in].map((r) => `${r.collection}/${r.path}`))
      return clone({
        collection,
        path,
        status: 'ready',
        deleted: false,
        version: 1,
        sizeBytes: d.content.length,
        updatedAt: d.updatedAt,
        readGroups: ['ops'],
        writeGroups: ['ops-admin'],
        frontMatter: d.front,
        meta: d.meta,
        lines: d.content.replace(/\n$/, '').split('\n').map((text, i) => ({ n: i + 1, text, hit: !!para && i + 1 >= para.start && i + 1 <= para.end, first: !!para && i + 1 === para.start })),
        range: para ? { start: para.start, end: para.end } : null,
        chunk: para ? { id: chunk!, heading: paras[0]!.text.replace(/^#+\s*/, ''), text: para.text, startLine: para.start, endLine: para.end } : null,
        out: rel.out,
        in: rel.in,
        similar: this.ragDocs.filter((x) => x !== d && x.collection === collection).slice(0, 3).map((x) => ({ collection: x.collection, path: x.path, score: linked.has(`${x.collection}/${x.path}`) ? 0.9 : 0.6 })),
      })
    })
  }
  getRagGraph(input: RagGraphInput): Promise<RagGraph> {
    return this.call(null, () => {
      const cols = this.ragCols.map((c) => c.name).sort()
      const slot = (c: string) => `c${cols.indexOf(c) % 8}`
      const id = (r: RagRef) => `${r.collection}/${r.path}`
      const q = input.query?.trim() ?? ''
      let docs = this.ragDocs.filter((d) => !input.collection || d.collection === input.collection)
      const nodes: RagGraphNode[] = []
      const edges: RagGraphEdge[] = []
      if (q) {
        nodes.push({ id: 'query', label: q, kind: 'query', collection: '', path: '', degree: 0, slot: 'query' })
        const hits = this.ragDocs.filter((d) => this.ragParagraphs(d).some((p) => p.text.toLowerCase().includes(q.toLowerCase())) && docs.includes(d))
        docs = hits
        for (const d of hits) edges.push({ id: `query>${id(d)}`, source: 'query', target: id(d), label: (input.methods?.length ? input.methods : ['vector', 'lexical']).join(', '), kind: 'query', dashed: false, score: 0 })
      }
      const ids = new Set(docs.map(id))
      const links = this.ragLinks.filter((l) => ids.has(id(l.from)) && ids.has(id(l.to)))
      const degree = (d: RagFixtureDoc) => this.ragLinks.filter((l) => id(l.from) === id(d) || id(l.to) === id(d)).length
      const picked = q ? docs : [...docs].sort((a, b) => degree(b) - degree(a)).slice(0, input.limit)
      const pickedIds = new Set(picked.map(id))
      for (const d of picked) nodes.push({ id: id(d), label: d.path, kind: 'document', collection: d.collection, path: d.path, degree: degree(d), slot: slot(d.collection) })
      for (const l of links.filter((x) => pickedIds.has(id(x.from)) && pickedIds.has(id(x.to)))) edges.push({ id: `${id(l.from)}>${id(l.to)}>${l.relation}`, source: id(l.from), target: id(l.to), label: l.relation, kind: 'link', dashed: l.ingest, score: 0 })
      const first = picked.filter((d) => d.collection === 'runbooks')
      if (first.length > 1) edges.push({ id: `sim:${id(first[0]!)}>${id(first[1]!)}`, source: id(first[0]!), target: id(first[1]!), label: 'similar', kind: 'similar', dashed: false, score: 0.8 })
      return { mode: q ? 'search' : 'map', nodes, edges }
    })
  }
  getRagGraphStyle(): Promise<GraphStyle> { return this.call(null, () => clone(RAG_GRAPH_STYLE)) }
  listRagMetaFields(): Promise<RagMetaField[]> { return this.call(null, () => clone(RAG_META_FIELDS)) }
  findRagByMeta(input: RagMetaInput): Promise<RagMetaPage> {
    return this.call(null, () => {
      const from = input.cursor ? Number(input.cursor) : 0
      const all = this.ragDocs.filter((d) => {
        const map = input.scope === 'internal' ? d.internal : d.meta
        return input.key in map && (input.value === undefined || input.value === '' || map[input.key] === input.value)
      })
      const page = all.slice(from, from + META_PAGE)
      return { documents: page.map((d) => ({ collection: d.collection, path: d.path })), nextCursor: from + META_PAGE < all.length ? String(from + META_PAGE) : '' }
    })
  }
  listRagJobs(input: RagJobsInput = {}): Promise<RagJob[]> {
    return this.call(null, () => clone(this.ragJobs.filter((j) => (!input.status || j.status === input.status) && (!input.kind || j.kind === input.kind))))
  }
  getRagJob(id: string): Promise<RagJob> {
    return this.call(null, () => {
      const j = this.ragJobs.find((x) => x.id === id)
      if (!j) throw new ApiError({ code: 'not_found', message: `Job ${id} does not exist.` })
      return clone(j)
    })
  }
  listSpecs(filter: SpecsFilter = {}): Promise<SpecSummary[]> { return this.call(null, () => sddSpecs(this.sdd, filter)) }
  getSpecBoard(label?: string): Promise<SpecBoardColumn[]> { return this.call(null, () => sddBoard(this.sdd, label)) }
  getSpecPage(name: string): Promise<SpecPage> { return this.call(null, () => sddPage(this.sdd, name)) }
  getSpecGraphStyle(): Promise<GraphStyle> { return this.call(null, () => clone(SDD_GRAPH_STYLE)) }
  getSpecDoc(name: string, kind: SpecDocKind, version?: number): Promise<SpecDocument | null> { return this.call(null, () => sddDoc(this.sdd, name, kind, version)) }
  getSpecOutline(name: string, kind: SpecDocKind, topic?: string): Promise<SpecCard[]> { return this.call(null, () => clone(sddOutline(this.sdd, name, kind, topic))) }
  listSpecApprovals(name: string): Promise<SpecApproval[]> { return this.call(null, () => clone(sddApprovals(this.sdd, name))) }
  approveSpec(name: string, input: SpecApprovalInput): Promise<SpecApproval> { return this.call(null, () => clone(sddApprove(this.sdd, name, input.verdict, input.note))) }
  listSpecDecisions(name: string): Promise<SpecDecision[]> { return this.call(null, () => sortDecisions(clone(sddDecisions(this.sdd, name)))) }
  listSpecSubscriptions(name: string): Promise<SpecSubscription[]> { return this.call(null, () => clone(sddSubscriptions(this.sdd, name))) }
  listSessionSubscriptions(session: string): Promise<SpecSubscription[]> { return this.call(null, () => clone(sddSessionSubscriptions(this.sdd, session))) }
  endSpecSubscription(id: number): Promise<void> { return this.call(null, () => sddEndSubscription(this.sdd, id)) }
  decideSpec(input: SpecDecideInput): Promise<SpecDecision> { return this.call(null, () => clone(sddDecide(this.sdd, input))) }
  listSpecTasks(filter: SpecTasksFilter = {}): Promise<SpecTask[]> { return this.call(null, () => sddTasks(this.sdd, filter)) }
  getSpecTask(id: number): Promise<SpecTaskDetail> { return this.call(null, () => sddTask(this.sdd, id)) }
  listSpecHistory(input: SpecHistoryInput = {}): Promise<SpecEvent[]> { return this.call(null, () => clone(sddHistory(this.sdd, input, HISTORY_PAGE))) }
  private ragWrite<T>(collection: string, fn: () => T): Promise<T> {
    return this.call(null, () => {
      if (collection === 'decisions') throw new ApiError({ code: 'forbidden', message: 'You are not in a write group for decisions.', status: 403 })
      return fn()
    })
  }
  createRagCollection(input: RagCollectionInput): Promise<RagCollection> {
    return this.call(null, () => {
      if (this.ragCols.some((c) => c.name === input.name)) throw new ApiError({ code: 'conflict', message: `Collection ${input.name} already exists.` })
      const c = { name: input.name, ftsLanguage: input.ftsLanguage || 'english', createdAt: this.core.iso() }
      this.ragCols.push(c)
      return clone(c)
    })
  }
  deleteRagCollection(name: string): Promise<void> {
    return this.ragWrite(name, () => {
      this.ragCols = this.ragCols.filter((c) => c.name !== name)
      this.ragDocs = this.ragDocs.filter((d) => d.collection !== name)
      this.ragLinks = this.ragLinks.filter((l) => l.from.collection !== name && l.to.collection !== name)
    })
  }
  uploadRagDocuments(collection: string, files: File[]): Promise<RagUpload> {
    return this.ragWrite(collection, () => {
      const jobIds = files.map((f) => {
        const now = this.core.iso()
        const id = `job-${this.ragJobs.length + 1}`
        this.ragDocs.push({ collection, path: f.name, content: '', meta: {}, internal: {}, front: {}, updatedAt: now })
        this.ragJobs.unshift({ id, kind: 'embed_document', status: 'queued', attempts: 0, lastError: '', createdAt: now, updatedAt: now })
        return id
      })
      return { jobIds }
    })
  }
  setRagMeta(collection: string, path: string, change: RagMetaChange): Promise<void> {
    return this.ragWrite(collection, () => {
      const d = this.ragDoc(collection, path)
      d.meta = { ...d.meta, ...change.set }
      for (const k of change.unset ?? []) delete d.meta[k]
    })
  }
  linkRagDocuments(input: RagLinkInput): Promise<void> {
    return this.ragWrite(input.from.collection, () => {
      this.ragDoc(input.from.collection, input.from.path)
      this.ragDoc(input.to.collection, input.to.path)
      this.ragLinks.push({ from: input.from, to: input.to, relation: input.relation, ingest: false })
    })
  }
  unlinkRagDocuments(input: RagLinkInput): Promise<void> {
    return this.ragWrite(input.from.collection, () => {
      const same = (a: RagRef, b: RagRef) => a.collection === b.collection && a.path === b.path
      this.ragLinks = this.ragLinks.filter((l) => !(same(l.from, input.from) && same(l.to, input.to) && l.relation === input.relation))
    })
  }
  deleteRagDocument(collection: string, path: string): Promise<void> {
    return this.ragWrite(collection, () => {
      this.ragDoc(collection, path)
      this.ragDocs = this.ragDocs.filter((d) => !(d.collection === collection && d.path === path))
      this.ragLinks = this.ragLinks.filter((l) => !(l.from.collection === collection && l.from.path === path) && !(l.to.collection === collection && l.to.path === path))
    })
  }
  createSpec(input: SpecCreateInput): Promise<SpecSummary> { return this.call(null, () => sddCreateSpec(this.sdd, input)) }
  updateSpec(name: string, patch: SpecEditInput): Promise<SpecSummary> { return this.call(null, () => sddUpdateSpec(this.sdd, name, patch)) }
  putSpecDoc(name: string, input: SpecDocInput): Promise<SpecDocVersion> { return this.call(null, () => sddPutDoc(this.sdd, name, input)) }
  addSpecCard(name: string, input: SpecCardInput): Promise<void> { return this.call(null, () => sddAddCard(this.sdd, name, input)) }
  addSpecCardTree(name: string, input: SpecCardTreeInput): Promise<void> { return this.call(null, () => sddAddCardTree(this.sdd, name, input)) }
  moveSpec(name: string, relativeTo: string, position: 'before' | 'after'): Promise<void> { return this.call(null, () => sddMoveSpec(this.sdd, name, relativeTo, position)) }
  updateSpecCard(name: string, id: number, patch: SpecCardPatch): Promise<void> { return this.call(null, () => sddUpdateCard(this.sdd, name, id, patch)) }
  deleteSpecCard(name: string, id: number): Promise<void> { return this.call(null, () => sddDeleteCard(this.sdd, name, id)) }
  moveSpecCard(name: string, id: number, place: SpecCardPlace): Promise<void> { return this.call(null, () => sddMoveCard(this.sdd, name, id, place)) }
  splitSpecCard(name: string, id: number, at: number, title: string): Promise<void> { return this.call(null, () => sddSplitCard(this.sdd, name, id, at, title)) }
  joinSpecCard(name: string, id: number): Promise<void> { return this.call(null, () => sddJoinCard(this.sdd, name, id)) }
  explodeSpecCard(name: string, id: number, splitLevel: number): Promise<void> { return this.call(null, () => sddExplodeCard(this.sdd, name, id, splitLevel)) }
  importSpecOutline(name: string, input: SpecImportInput): Promise<void> { return this.call(null, () => sddImportOutline(this.sdd, name, input)) }
  publishSpecOutline(name: string, input: SpecPublishInput): Promise<SpecDocVersion> { return this.call(null, () => sddPublishOutline(this.sdd, name, input)) }
  createSpecTask(input: SpecTaskInput): Promise<SpecTask> { return this.call(null, () => sddCreateTask(this.sdd, input)) }
  updateSpecTask(id: number, patch: SpecTaskPatch): Promise<SpecTask> { return this.call(null, () => sddUpdateTask(this.sdd, id, patch)) }
  createSpecTaskTree(spec: string, partOf: number, nodes: SpecTaskNode[]): Promise<void> { return this.call(null, () => sddCreateTaskTree(this.sdd, spec, partOf, nodes)) }
  addSpecEdge(edge: SpecEdge): Promise<void> { return this.call(null, () => sddAddEdge(this.sdd, edge)) }
  removeSpecEdge(edge: SpecEdge): Promise<void> { return this.call(null, () => sddRemoveEdge(this.sdd, edge)) }
  listSpecComments(target: string): Promise<SpecComment[]> { return this.call(null, () => clone(sddComments(this.sdd, target))) }
  addSpecComment(target: string, body: string): Promise<SpecComment> { return this.call(null, () => clone(sddAddComment(this.sdd, target, body))) }
}
