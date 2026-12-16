import type {
  AgentOption,
  Actor,
  AttentionItem,
  ChangeSet,
  ConfigKind,
  ConfigObject,
  HealthPart,
  Person,
  Review,
  Schedule,
  Session,
  TranscriptItem,
  TriggerRun,
  Webhook,
} from '../types'
import { CONFIG_SEEDS, KIND_META, seedToObject } from './fixtures/config'
import { MATRIX_SEEDS } from './fixtures/matrix'
import { rotateChangeSet, type FileVersions } from './fixtures/changes'
import { TITLE_WORDS_PL } from './fixtures/pools'
import { generateTranscript, registryTranscript, shortTranscript, TranscriptBuilder } from './fixtures/transcripts'
import { createRng, type Rng } from './rng'
import { CRD_SCHEMAS } from './schemas'

export type Scenario = 'busy' | 'calm' | 'empty' | 'offline' | 'errors' | 'long'
export const SCENARIOS: readonly Scenario[] = ['busy', 'calm', 'empty', 'offline', 'errors', 'long']

export interface World {
  nowMs: number
  scenario: Scenario
  me: Person
  agents: AgentOption[]
  sessions: Session[]
  transcripts: Map<string, TranscriptItem[]>
  attention: AttentionItem[]
  changeSets: Map<string, ChangeSet>
  fileVersions: Map<string, Map<string, FileVersions>>
  reviews: Map<string, Review>
  health: HealthPart[]
  webhooks: Webhook[]
  schedules: Schedule[]
  runs: TriggerRun[]
  config: Map<string, ConfigObject[]>
  limit: number
  finishedSince: string
}

/** What an operator may call. */
export const ALL_OPERATIONS = [
  'resource_apply', 'resource_delete', 'matrix_chat_allow', 'matrix_chat_block', 'matrix_request_approve', 'matrix_request_reject',
  'session_interrupt', 'session_recover', 'session_delete', 'session_send', 'session_archive', 'session_rename', 'run_create', 'run_cancel', 'run_retry', 'approval_decide',
  'alert_settings_put', 'queue_pause', 'queue_resume', 'run_move', 'run_release', 'quota_reset', 'audit_list',
]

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
}

const DEFS: Def[] = [
  { id: 's-registry', parentId: null, title: 'Rotate Registry robot token', agent: 'implementor', state: 'needs_you', by: 'schedule', byName: 'weekly rotation', createdAgo: 42, updatedAgo: 3, repo: 'example-org/deploy', prompt: '' },
  { id: 's-registry-consumers', parentId: 's-registry', title: 'Check chart consumers of the Registry robot secret', agent: 'researcher', state: 'done', by: 'mcp', byName: 'implementor', createdAgo: 38, updatedAgo: 31, prompt: 'List every chart and job that reads the registry-robot secrets, by name.', end: 'done' },
  { id: 's-history', parentId: null, title: 'S-18 task 3: history-service paging with an opaque cursor', agent: 'implementor', state: 'working', by: 'person', byName: 'alex', createdAgo: 95, updatedAgo: 0, live: 'Running tests in history-service', repo: 'example-org/history-service', prompt: 'Implement task 3 of S-18: page the history endpoint with an opaque cursor and a limit of 100.' },
  { id: 's-history-tests', parentId: 's-history', title: 'Write cursor tests for the history endpoint', agent: 'claude-code', state: 'working', by: 'mcp', byName: 'implementor', createdAgo: 20, updatedAgo: 0, live: 'Writing paging tests', prompt: 'Write table tests for the cursor encode and decode functions, including a tampered cursor.' },
  { id: 's-history-np', parentId: 's-history', title: 'Check NetworkPolicy for history-service', agent: 'researcher', state: 'done', by: 'mcp', byName: 'implementor', createdAgo: 60, updatedAgo: 48, prompt: 'Which pods may call history-service today, and does a new consumer need a policy change?', end: 'done' },
  { id: 's-4k', parentId: null, title: 'Library cleanup: duplicate 4K originals', agent: 'chat-agent', state: 'needs_you', by: 'person', byName: 'alex', createdAgo: 55, updatedAgo: 18, prompt: 'Find movies that exist twice in the Gallery library, once as a 4K original and once re-encoded, and tell me what to delete.' },
  { id: 's-jf', parentId: null, title: 'Bump the gallery chart to 10.11.4', agent: 'claude-code', state: 'failed', by: 'webhook', byName: 'github-webhook', createdAgo: 130, updatedAgo: 112, repo: 'example-org/charts', prompt: 'Renovate opened a bump of the gallery image to 10.11.4. Update appVersion and the chart version, and check the plugin compatibility notes.', end: 'failed' },
  { id: 's-mr42', parentId: null, title: 'Review !42 chat-agent', agent: 'reviewer', state: 'working', by: 'webhook', byName: 'github-webhook', createdAgo: 12, updatedAgo: 0, live: 'Reading merge request 42', repo: 'example-org/deploy', prompt: 'Review merge request !42 against its spec and post findings.' },
  { id: 's-market', parentId: null, title: 'Morning cost scan', agent: 'report-researcher', state: 'done', by: 'schedule', byName: 'morning scan', createdAgo: 400, updatedAgo: 385, prompt: 'Summarise overnight spend per team and list anything that crossed a budget level.', end: 'done' },
  { id: 's-reporter', parentId: null, title: 'Weekly cost report', agent: 'reporter', state: 'done', by: 'person', byName: 'alex', createdAgo: 210, updatedAgo: 25, prompt: 'Go through the open cost items and write down for each one why it is still open.' },
  { id: 's-renovate', parentId: null, title: 'Renovate: grafana 12.3 values for the monitoring release', agent: 'implementor', state: 'queued', by: 'webhook', byName: 'github-webhook', createdAgo: 8, updatedAgo: 8, repo: 'example-org/deploy', prompt: 'Apply the Renovate bump of grafana to 12.3 and fix the values that changed.' },
  { id: 's-docs', parentId: null, title: 'Docs pass: deploy README', agent: 'implementor', state: 'queued', by: 'person', byName: 'alex', createdAgo: 5, updatedAgo: 5, repo: 'example-org/deploy', prompt: 'Bring the README of the deploy repository in line with the folder layout.' },
  { id: 's-local', parentId: null, title: 'Local model smoke test', agent: 'local-chat', state: 'stopped', by: 'person', byName: 'alex', createdAgo: 1500, updatedAgo: 1490, prompt: 'Say hello in one sentence.' },
  { id: 's-drift', parentId: null, title: 'Weekly cluster drift report', agent: 'researcher', state: 'done', by: 'schedule', byName: 'weekly drift', createdAgo: 2900, updatedAgo: 2880, prompt: 'Compare live objects in the kagent namespace with the deploy raw manifests and list differences.', end: 'done' },
]

function makeSession(d: Def, nowMs: number): Session {
  return {
    id: d.id,
    parentId: d.parentId,
    title: d.title,
    agent: d.agent,
    state: d.state,
    startedBy: { kind: d.by, name: d.byName, at: iso(nowMs - d.createdAgo * min) },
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


export function buildAgents(): AgentOption[] {
  return [
    { name: 'implementor', namespace: 'agents', description: 'Implements an approved spec as a PR and answers review comments', ready: true },
    { name: 'reviewer', namespace: 'agents', description: 'Reviews one merge request against its spec', ready: true },
    { name: 'researcher', namespace: 'agents', description: 'Reads, searches and reports, never changes anything', ready: true },
    { name: 'claude-code', namespace: 'agents', description: 'General coding agent in a sandbox', ready: true },
    { name: 'chat-agent', namespace: 'agents', description: 'Chat with the owner, can start other agents', ready: false },
    { name: 'reporter', namespace: 'agents', description: 'Writes the weekly cost report', ready: true },
    { name: 'report-researcher', namespace: 'agents', description: 'Cost research for the reporter', ready: true },
    { name: 'local-chat', namespace: 'agents', description: 'Local model smoke test, no tools', ready: true },
  ]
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

function buildTriggers(nowMs: number, world: Pick<World, 'sessions'>, failedSchedule: boolean) {
  const run = (id: string, kind: 'webhook' | 'schedule', triggerId: string, agoMin: number, state: string, sessionId: string | null, message: string | null): TriggerRun => ({
    id, triggerId, triggerKind: kind, at: iso(nowMs - agoMin * min), state, sessionId, message,
  })
  const has = (id: string) => world.sessions.some((s) => s.id === id)
  const sid = (id: string) => (has(id) ? id : null)
  const runs: TriggerRun[] = [
    run('r-wh1-1', 'webhook', 'wh-github', 130, 'succeeded', sid('s-jf'), 'Pull request opened by renovate'),
    run('r-wh1-2', 'webhook', 'wh-github', 12, 'succeeded', sid('s-mr42'), 'Merge request !42 updated'),
    run('r-wh1-3', 'webhook', 'wh-github', 8, 'succeeded', sid('s-renovate'), 'Pull request opened by renovate'),
    run('r-wh1-0', 'webhook', 'wh-github', 1400, 'skipped', null, 'Daily limit of 8 reviewer runs reached'),
    run('r-wh2-1', 'webhook', 'wh-gitlab', 300, 'succeeded', null, 'Pipeline passed on main'),
    run('r-wh3-1', 'webhook', 'wh-alerts', 700, 'succeeded', null, 'Alert KubePodCrashLooping resolved'),
    run('r-sc1-1', 'schedule', 'sc-rotation', 42, 'succeeded', sid('s-registry'), null),
    run('r-sc2-1', 'schedule', 'sc-scan', 400, 'succeeded', sid('s-market'), null),
    run('r-sc3-1', 'schedule', 'sc-drift', 2900, 'succeeded', sid('s-drift'), null),
    run('r-sc4-1', 'schedule', 'sc-backup', 560, failedSchedule ? 'failed' : 'succeeded', null, failedSchedule ? 'Agent researcher was updating and could not start a session. The run was not retried.' : null),
    run('r-sc4-0', 'schedule', 'sc-backup', 1990, 'succeeded', null, null),
  ]
  const last = (id: string) => runs.filter((r) => r.triggerId === id).sort((a, b) => b.at.localeCompare(a.at))[0] ?? null
  const wh = (id: string, name: string, agent: string, sig: Webhook['signature'], prompt: string, vars: string[], max: number, enabled = true): Webhook => ({
    id, name, url: `https://agents.example.com/hooks/${name}`, signature: sig, enabled, agent, prompt, variables: vars, maxRunsPerDay: max,
    lastRun: last(id), version: 1,
  })
  const webhooks: Webhook[] = [
    wh('wh-github', 'github-webhook', 'reviewer', 'hmac-sha256', 'A {{event}} happened on {{repository}}: {{title}} ({{url}}). Review it against its spec and post your findings as comments.', ['event', 'repository', 'title', 'url', 'sender'], 8),
    wh('wh-gitlab', 'gitlab-pipelines', 'implementor', 'token', 'Pipeline {{pipeline_id}} on {{ref}} finished as {{status}}. If it failed, read the job log and fix the cause.', ['pipeline_id', 'ref', 'status', 'project'], 5),
    wh('wh-alerts', 'alertmanager', 'researcher', 'token', 'Alert {{alertname}} is {{status}} in {{namespace}}. Look at the pod events and recent logs and say what you think is wrong.', ['alertname', 'status', 'namespace', 'pod'], 20),
    wh('wh-report', 'report-trigger', 'reporter', 'hmac-sha256', 'Spend of {{team}} crossed {{level}}. Say whether the reason for the budget still stands.', ['team', 'level'], 10, false),
  ]
  const sch = (id: string, name: string, cron: string, human: string, agent: string, prompt: string, enabled = true): Schedule => {
    const next: string[] = []
    for (let i = 1; i <= 3; i++) next.push(iso(nowMs + i * 24 * 60 * min - 60 * min))
    return { id, name, cron, timezone: 'Europe/Berlin', humanTime: human, enabled, agent, prompt, variables: ['date'], maxConcurrent: 1, nextRuns: enabled ? next : [], lastRun: last(id), version: 1 }
  }
  const schedules: Schedule[] = [
    sch('sc-rotation', 'weekly rotation', '0 6 * * 1', 'Every Monday at 06:00', 'implementor', 'Rotate the Registry robot token as described in docs/runbooks/registry-robot-rotation.md.'),
    sch('sc-scan', 'morning scan', '30 7 * * 1-5', 'Weekdays at 07:30', 'report-researcher', 'Summarise overnight spend per team on {{date}}.'),
    sch('sc-drift', 'weekly drift', '0 8 * * 0', 'Every Sunday at 08:00', 'researcher', 'Compare live objects in the kagent namespace with the deploy raw manifests.'),
    sch('sc-backup', 'nightly backup check', '15 3 * * *', 'Every day at 03:15', 'researcher', 'Check that last night\'s database backups exist and are not empty.'),
  ]
  return { runs, webhooks, schedules }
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
  const fileVersions = new Map<string, Map<string, FileVersions>>()
  const reviews = new Map<string, Review>()
  const attention: AttentionItem[] = []

  for (const d of defs) {
    const start = nowMs - d.createdAgo * min
    if (d.id === 's-registry') {
      transcripts.set(d.id, registryTranscript(d.id, 's-registry-consumers', start))
      const { changeSet, built } = rotateChangeSet(d.id, nowMs - 4 * min)
      if (calm) changeSet.state = 'pushed'
      changeSets.set(d.id, changeSet)
      fileVersions.set(d.id, built.versions)
      reviews.set(d.id, { sessionId: d.id, changeSetId: changeSet.id, comments: [], viewed: [] })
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
    tr.runs.length = 0
  } else if (!calm) {
    const failed = tr.runs.find((r) => r.id === 'r-sc4-1')!
    attention.push({ id: 'at-backup', kind: 'failed_trigger', sessionId: null, title: 'Schedule "nightly backup check" failed', agent: 'researcher', since: failed.at, expiresAt: null, triggerKind: 'schedule', triggerId: 'sc-backup', runId: failed.id, message: failed.message ?? '' })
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
    attention,
    changeSets,
    fileVersions,
    reviews,
    health: buildHealth(nowMs, calm || empty),
    webhooks: tr.webhooks,
    schedules: tr.schedules,
    runs: tr.runs,
    config,
    limit: 3,
    finishedSince: iso(nowMs - 6 * 60 * min),
  }
}
