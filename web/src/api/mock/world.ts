import type {
  AgentOption,
  Actor,
  AttentionItem,
  ChangeSet,
  ConfigKind,
  ConfigObject,
  ForgeApproval,
  HealthPart,
  Person,
  Review,
  Delivery,
  Schedule,
  Session,
  TranscriptItem,
  Webhook,
} from '../types'
import { CONFIG_SEEDS, KIND_META, seedToObject } from './fixtures/config'
import { MATRIX_SEEDS } from './fixtures/matrix'
import { rotateChangeSet, type FileVersions } from './fixtures/changes'
import { buildForgeCalls } from './fixtures/forge'
import { TITLE_WORDS_PL } from './fixtures/pools'
import { generateTranscript, registryTranscript, shortTranscript, TranscriptBuilder } from './fixtures/transcripts'
import { ALL_OPERATIONS } from './operations'
import { createRng, type Rng } from './rng'
import { buildTriggers } from './triggers'
import { CRD_SCHEMAS } from './schemas'

export interface QueuedMessage {
  runId: string
  text: string
  actor: Actor
  at: string
}

export type Scenario = 'busy' | 'calm' | 'empty' | 'offline' | 'errors' | 'long'
export const SCENARIOS: readonly Scenario[] = ['busy', 'calm', 'empty', 'offline', 'errors', 'long']

export interface World {
  nowMs: number
  scenario: Scenario
  me: Person
  agents: Omit<AgentOption, 'live'>[]
  sessions: Session[]
  transcripts: Map<string, TranscriptItem[]>
  /** messages sent to a session that wait for its next run, by session id */
  queuedMessages: Map<string, QueuedMessage[]>
  attention: AttentionItem[]
  /** the current change of a session: the pending one, else the last */
  changeSets: Map<string, ChangeSet>
  /** changes that are not current any more: a new push made a new change and superseded them */
  changes: Map<string, ChangeSet>
  fileVersions: Map<string, Map<string, FileVersions>>
  /** agents' calls to open or merge a pull request, by approval id; their content is a change with forge: true in `changes` */
  forgeCalls: Map<string, ForgeApproval>
  /** the files of changes that are not current, by change id */
  changeFiles: Map<string, Map<string, FileVersions>>
  /** by change id */
  reviews: Map<string, Review>
  health: HealthPart[]
  webhooks: Webhook[]
  schedules: Schedule[]
  deliveries: Delivery[]
  config: Map<string, ConfigObject[]>
  limit: number
  finishedSince: string
}

const min = 60_000
const iso = (ms: number) => new Date(ms).toISOString()

interface Def {
  id: string
  parentId: string | null
  title: string
  agent: string
  state: string
  by: Actor['kind']
  byName: string
  createdAgo: number
  updatedAgo: number
  live?: string
  repo?: string
  prompt: string
  end?: 'working' | 'done' | 'failed'
  room?: 'parent' | 'child'
}

const DEFS: Def[] = [
  { id: 's-registry', parentId: null, title: 'Rotate Registry robot token', agent: 'implementor', state: 'needs_you', by: 'schedule', byName: 'weekly rotation', createdAgo: 42, updatedAgo: 3, repo: 'example-org/deploy', prompt: '' },
  { id: 's-registry-consumers', parentId: 's-registry', title: 'Check chart consumers of the Registry robot secret', agent: 'researcher', state: 'done', by: 'mcp', byName: 'implementor', createdAgo: 38, updatedAgo: 31, prompt: 'List every chart and job that reads the registry-robot secrets, by name.', end: 'done' },
  { id: 's-history', parentId: null, title: 'S-18 task 3: history-service paging with an opaque cursor', agent: 'implementor', state: 'working', by: 'person', byName: 'alex', createdAgo: 95, updatedAgo: 0, live: 'Running tests in history-service', repo: 'example-org/history-service', prompt: 'Implement task 3 of S-18: page the history endpoint with an opaque cursor and a limit of 100.', room: 'parent' },
  { id: 's-history-tests', parentId: 's-history', title: 'Write cursor tests for the history endpoint', agent: 'claude-code', state: 'working', by: 'mcp', byName: 'implementor', createdAgo: 20, updatedAgo: 0, live: 'Writing paging tests', prompt: 'Write table tests for the cursor encode and decode functions, including a tampered cursor.', room: 'child' },
  { id: 's-history-np', parentId: 's-history', title: 'Check NetworkPolicy for history-service', agent: 'researcher', state: 'done', by: 'mcp', byName: 'implementor', createdAgo: 60, updatedAgo: 48, prompt: 'Which pods may call history-service today, and does a new consumer need a policy change?', end: 'done' },
  { id: 's-4k', parentId: null, title: 'Library cleanup: duplicate 4K originals', agent: 'chat-agent', state: 'needs_you', by: 'person', byName: 'alex', createdAgo: 55, updatedAgo: 18, prompt: 'Find movies that exist twice in the Gallery library, once as a 4K original and once re-encoded, and tell me what to delete.' },
  { id: 's-jf', parentId: null, title: 'Bump the gallery chart to 10.11.4', agent: 'claude-code', state: 'failed', by: 'webhook', byName: 'github-webhook', createdAgo: 130, updatedAgo: 112, repo: 'example-org/charts', prompt: 'Renovate opened a bump of the gallery image to 10.11.4. Update appVersion and the chart version, and check the plugin compatibility notes.', end: 'failed' },
  { id: 's-mr42', parentId: null, title: 'Review !42 chat-agent', agent: 'reviewer', state: 'working', by: 'webhook', byName: 'github-webhook', createdAgo: 12, updatedAgo: 0, live: 'Reading merge request 42', repo: 'example-org/deploy', prompt: 'Review merge request !42 against its spec and post findings.' },
  { id: 's-market', parentId: null, title: 'Morning cost scan', agent: 'report-researcher', state: 'done', by: 'schedule', byName: 'morning scan', createdAgo: 400, updatedAgo: 385, prompt: 'Summarise overnight spend per team and list anything that crossed a budget level.', end: 'done' },
  { id: 's-reporter', parentId: null, title: 'Weekly cost report', agent: 'reporter', state: 'done', by: 'person', byName: 'alex', createdAgo: 210, updatedAgo: 25, prompt: 'Go through the open cost items and write down for each one why it is still open.' },
  { id: 's-renovate', parentId: null, title: 'Renovate: grafana 12.3 values for the monitoring release', agent: 'implementor', state: 'queued', by: 'webhook', byName: 'github-webhook', createdAgo: 8, updatedAgo: 8, repo: 'example-org/deploy', prompt: 'Apply the Renovate bump of grafana to 12.3 and fix the values that changed.' },
  { id: 's-docs', parentId: null, title: 'Docs pass: deploy README', agent: 'implementor', state: 'queued', by: 'person', byName: 'alex', createdAgo: 5, updatedAgo: 5, repo: 'example-org/deploy', prompt: 'Bring the README of the deploy repository in line with the folder layout.' },
  { id: 's-local', parentId: null, title: 'Local model smoke test', agent: 'local-chat', state: 'stopped', by: 'person', byName: 'alex', createdAgo: 1500, updatedAgo: 1490, prompt: 'Say hello in one sentence.' },
  { id: 's-drift', parentId: null, title: 'Weekly cluster drift report', agent: 'researcher', state: 'queued', by: 'schedule', byName: 'weekly drift', createdAgo: 2900, updatedAgo: 2880, live: 'No free slot in pool "default"', prompt: 'Compare live objects in the kagent namespace with the deploy raw manifests and list differences.', end: 'done' },
]

function triggerOf(d: Def): { source: string; ref: string } {
  switch (d.by) {
    case 'webhook':
      return { source: 'webhook', ref: d.id === 's-mr42' ? 'github/review' : 'github/renovate' }
    case 'schedule':
      return { source: 'schedule', ref: d.byName.replace(/ /g, '-') }
    case 'mcp':
      return { source: 'session', ref: '' }
    default:
      return { source: 'manual', ref: '' }
  }
}

function makeSession(d: Def, nowMs: number): Session {
  return {
    id: d.id,
    parentId: d.parentId,
    title: d.title,
    agent: d.agent,
    state: d.state,
    startedBy: { kind: d.by, name: d.byName, at: iso(nowMs - d.createdAgo * min) },
    trigger: triggerOf(d),
    createdAt: iso(nowMs - d.createdAgo * min),
    updatedAt: iso(nowMs - d.updatedAgo * min),
    liveLine: d.live ?? null,
    queuePosition: null,
    waitingFor: d.id === 's-registry' ? 'approve_push' : d.id === 's-4k' ? 'answer_question' : null,
    childCount: 0,
    archived: false,
    failure: d.state === 'failed' ? { reason: 'RuntimeCrashed', message: 'The worker ran out of memory while indexing the chart repository.' } : null,
    project: d.repo ?? null,
    runId: null,
    subagents: [],
    rooms: d.room ? [{ name: 'spawn-s-history-1', role: d.room, state: 'open' }] : undefined,
  }
}

/** Keeps childCount and queue positions right. Call after every state change. */
export function refreshDerived(sessions: Session[]): void {
  let pos = 0
  const queued = sessions.filter((s) => s.state === 'queued').sort((a, b) => a.createdAt.localeCompare(b.createdAt))
  for (const s of queued) s.queuePosition = ++pos
  for (const s of sessions) {
    if (s.state !== 'queued') s.queuePosition = null
    const kids = sessions.filter((c) => c.parentId === s.id)
    s.childCount = kids.length
  }
}


export function buildAgents(): Omit<AgentOption, 'live'>[] {
  const agents: Omit<AgentOption, 'live' | 'reason' | 'warnings'>[] = [
    { name: 'implementor', namespace: 'agents', description: 'Implements an approved spec as a PR and answers review comments', ready: true },
    { name: 'reviewer', namespace: 'agents', description: 'Reviews one merge request against its spec', ready: true },
    { name: 'researcher', namespace: 'agents', description: 'Reads, searches and reports, never changes anything', ready: true },
    { name: 'claude-code', namespace: 'agents', description: 'General coding agent in a sandbox', ready: true },
    { name: 'chat-agent', namespace: 'agents', description: 'Chat with the owner, can start other agents', ready: false },
    { name: 'reporter', namespace: 'agents', description: 'Writes the weekly cost report', ready: true },
    { name: 'report-researcher', namespace: 'agents', description: 'Cost research for the reporter', ready: true },
    { name: 'local-chat', namespace: 'agents', description: 'Local model smoke test, no tools', ready: true },
  ]
  return agents.map((a) => ({ ...a, reason: a.ready ? '' : 'The model config is not accepted yet', warnings: [] }))
}

function buildHealth(nowMs: number, allOk: boolean): HealthPart[] {
  const ok = (name: string, days: number): HealthPart => ({ name, state: 'ok', since: iso(nowMs - days * 24 * 60 * min), effect: 'Works.' })
  return [
    ok('Controller', 9),
    ok('Worker pools', 2),
    allOk
      ? ok('Tool servers', 2)
      : { name: 'Tool servers', state: 'degraded', since: iso(nowMs - 2 * 24 * 60 * min), effect: 'kagent-api answers Unauthorized, so agents cannot list or start other sessions.' },
    ok('Event stream', 2),
    ok('History database', 9),
    ok('Chat connector', 1),
    ok('GitLab access', 9),
  ]
}

function buildConfig(): Map<string, ConfigObject[]> {
  const out = new Map<string, ConfigObject[]>()
  for (const [kind, seeds] of Object.entries({ ...CONFIG_SEEDS, ...MATRIX_SEEDS })) out.set(kind, seeds.map((s) => seedToObject(kind, s)))
  return out
}

export function configKinds(): ConfigKind[] {
  const kinds: ConfigKind[] = KIND_META.map((m) => {
    const crd = CRD_SCHEMAS[m.kind]!
    return { id: m.id, kind: m.kind, group: crd.group, version: crd.version, title: m.title, section: m.section, namespaced: crd.scope === 'Namespaced', writable: true }
  })
  kinds.push({ id: 'secrets', kind: 'Secret', group: '', version: 'v1', title: 'Secrets (names and keys only)', section: 'console', namespaced: true, writable: false })
  return kinds
}

export function buildWorld(scenario: Scenario, seed: number, nowMs: number): World {
  const rng: Rng = createRng(seed)
  const empty = scenario === 'empty'
  const calm = scenario === 'calm'
  const defs = empty ? [] : DEFS.map((d) => ({ ...d }))
  if (scenario === 'long') {
    const pl = TITLE_WORDS_PL
    const byId = (id: string) => defs.find((d) => d.id === id)!
    byId('s-history').title = pl[0]!
    byId('s-4k').title = pl[1]!
    byId('s-jf').title = 'Bump the gallery chart to 10.11.4 and fix every values file that references the removed transcoding.enableToneMapping option across all four environments'
    byId('s-docs').title = 'Dokumentacja: przegląd README repozytorium deploy wraz ze wszystkimi podkatalogami'
  }
  if (calm) {
    const byId = (id: string) => defs.find((d) => d.id === id)!
    byId('s-registry').state = 'done'
    byId('s-4k').state = 'done'
    byId('s-jf').state = 'stopped'
  }
  const sessions = defs.map((d) => makeSession(d, nowMs))
  if (calm) for (const s of sessions) { s.waitingFor = null; s.failure = null }
  refreshDerived(sessions)

  const transcripts = new Map<string, TranscriptItem[]>()
  const changeSets = new Map<string, ChangeSet>()
  const changes = new Map<string, ChangeSet>()
  const changeFiles = new Map<string, Map<string, FileVersions>>()
  const fileVersions = new Map<string, Map<string, FileVersions>>()
  const reviews = new Map<string, Review>()
  const attention: AttentionItem[] = []
  const queuedMessages = new Map<string, QueuedMessage[]>()
  const drift = sessions.find((s) => s.id === 's-drift')
  if (drift) {
    queuedMessages.set(drift.id, [{ runId: '9001', text: 'Also list the CRDs that drifted.', actor: { kind: 'system', name: 'any-messages', at: iso(nowMs - 3 * min) }, at: iso(nowMs - 3 * min) }])
  }

  for (const d of defs) {
    const start = nowMs - d.createdAgo * min
    if (d.id === 's-registry') {
      transcripts.set(d.id, registryTranscript(d.id, 's-registry-consumers', start))
      const { changeSet, built } = rotateChangeSet(d.id, nowMs - 4 * min)
      if (calm) changeSet.state = 'pushed'
      changeSets.set(d.id, changeSet)
      fileVersions.set(d.id, built.versions)
      reviews.set(changeSet.id, { sessionId: d.id, changeSetId: changeSet.id, comments: [], viewed: [] })
      if (!calm) attention.push({ id: 'at-registry', kind: 'approve_push', sessionId: d.id, title: d.title, agent: d.agent, since: iso(nowMs - 3 * min), expiresAt: null, changeSetId: changeSet.id, approvalId: changeSet.approvalId, headSha: changeSet.headSha, repository: changeSet.repository, branch: changeSet.branch, files: changeSet.files.length, additions: changeSet.additions, deletions: changeSet.deletions })
    } else if (d.id === 's-4k') {
      const b = new TranscriptBuilder(d.id, start)
      b.state('queued', 'working', { kind: 'system', name: 'kagent', at: '' })
      b.person(d.prompt)
      b.agent('I listed the movie folders and matched them by title and year. 37 movies exist twice: once as the original and once as an Transcoder re-encode.')
      b.tool('mcp__gallery__list_items', { type: 'Movie', fields: ['Path', 'Size'] }, '1204 items')
      b.tool('Bash', { command: "find /media/movies -name '*2160p*' | wc -l", description: 'Count 4K originals' }, '37')
      b.agent('The 4K originals take 1.3 TB. The re-encodes take 410 GB and play on every client in the house, but they lose HDR10 on 9 titles.')
      if (calm) {
        b.question({ question: 'Keep 4K originals?', options: ['Keep all originals', 'Delete originals that have a re-encode', 'Delete only where HDR10 is not lost'], answered: true })
      } else {
        b.question({ question: 'Keep 4K originals?', options: ['Keep all originals', 'Delete originals that have a re-encode', 'Delete only where HDR10 is not lost'] })
        b.state('working', 'needs_you', { kind: 'system', name: 'kagent', at: '' })
        const q = b.items.find((i) => i.kind === 'question')
        if (q && q.kind === 'question') attention.push({ id: 'at-4k', kind: 'answer_question', sessionId: d.id, title: d.title, agent: d.agent, since: iso(nowMs - 18 * min), expiresAt: iso(nowMs + 23 * 60 * min), approvalId: q.approvalId, question: q.questions[0]!.question })
      }
      transcripts.set(d.id, b.items)
    } else if (d.id === 's-jf') {
      transcripts.set(d.id, shortTranscript(d.id, start, rng, { prompt: d.prompt, end: calm ? 'done' : 'failed', errorText: 'The worker ran out of memory while indexing the chart repository. The session cannot continue.' }))
      if (!calm) attention.push({ id: 'at-jf', kind: 'failed_run', runId: `r-${d.id}`, sessionId: d.id, title: d.title, agent: d.agent, since: iso(nowMs - 112 * min), expiresAt: null, reason: 'The worker ran out of memory while indexing the chart repository.' })
    } else {
      const items = shortTranscript(d.id, start, rng, { prompt: d.prompt, end: d.end })
      if (d.id === 's-history') {
        const b = new TranscriptBuilder(d.id, start + 10 * min)
        b.child('s-history-np', 'Check NetworkPolicy for history-service', 'done')
        b.child('s-history-tests', 'Write cursor tests for the history endpoint', 'working')
        items.push(...b.items.map((i) => ({ ...i, id: `${d.id}-c${i.id}` })))
      }
      transcripts.set(d.id, items)
    }
  }
  if (scenario === 'long' && !empty) transcripts.set('s-history', [...generateTranscript(2000, createRng(seed + 1), 's-history', nowMs - 95 * min, true)])

  const tr = buildTriggers(nowMs, { sessions }, !calm)
  if (empty) {
    tr.webhooks.length = 0
    tr.schedules.length = 0
    tr.deliveries.length = 0
  } else if (!calm) {
    const failed = tr.schedules.find((s) => s.name === 'nightly-backup')!.lastRun!
    attention.push({ id: 'at-backup', kind: 'failed_trigger', sessionId: null, title: 'Schedule "nightly-backup" failed', agent: 'researcher', since: failed.at, expiresAt: null, triggerKind: 'schedule', triggerId: 'nightly-backup', runId: failed.runId, message: 'Agent researcher was updating and could not start a session. The run was not retried.' })
  }
  attention.sort((a, b) => a.since.localeCompare(b.since))

  const config = buildConfig()
  if (empty) for (const k of config.keys()) config.set(k, [])

  return {
    nowMs,
    scenario,
    me: { id: 'u-owner', name: 'alex', roles: ['operator'], sessionExpiresAt: iso(nowMs + 8 * 60 * min), operations: ALL_OPERATIONS, lastVisitAt: iso(nowMs - 6 * 60 * min) },
    agents: buildAgents(),
    sessions,
    transcripts,
    queuedMessages,
    attention,
    changeSets,
    changes,
    forgeCalls: buildForgeCalls(nowMs, calm, changes, changeFiles, reviews),
    fileVersions,
    changeFiles,
    reviews,
    health: buildHealth(nowMs, calm || empty),
    webhooks: tr.webhooks,
    schedules: tr.schedules,
    deliveries: tr.deliveries,
    config,
    limit: 3,
    finishedSince: iso(nowMs - 6 * 60 * min),
  }
}
