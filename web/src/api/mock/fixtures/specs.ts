import type { GraphStyle } from '@/ui'
import { ApiError } from '../../types'
import { canRepick, stateOf } from '../../http/specs'
import type {
  SpecAction,
  SpecApproval,
  SpecBoardColumn,
  SpecCard,
  SpecCardInput,
  SpecCardNode,
  SpecCardPatch,
  SpecCardPlace,
  SpecCardTreeInput,
  SpecComment,
  SpecCreateInput,
  SpecDecideInput,
  SpecDecision,
  SpecSubscription,
  SpecDocGroup,
  SpecDocInput,
  SpecDocRow,
  SpecDocument,
  SpecDocVersion,
  SpecEdge,
  SpecEditInput,
  SpecEvent,
  SpecGraphEdge,
  SpecGraphNode,
  SpecImportInput,
  SpecLink,
  SpecNodeRow,
  SpecPage,
  SpecProgress,
  SpecPublishInput,
  SpecStatus,
  SpecSummary,
  SpecTask,
  SpecTaskDetail,
  SpecTaskInput,
  SpecTaskNode,
  SpecTaskPatch,
  SpecTaskStatus,
} from '../../types'

interface Version {
  topic?: string
  note: string
  body: string
}

interface Tree {
  kind: string
  topic: string
  cards: SpecCard[]
}

interface SddSpec {
  id: number
  name: string
  title: string
  status: SpecStatus
  labels: string[]
  externalRef: string
  versions: Record<string, Version[]>
  trees: Tree[]
}

interface SddTask {
  id: number
  spec: string
  title: string
  status: SpecTaskStatus
  assignee: string
  labels: string[]
  kind: string
  body: string
  partOf: number
  dependsOn: string[]
}

export interface SddState {
  specs: SddSpec[]
  tasks: SddTask[]
  decisions: { spec: string; decision: SpecDecision }[]
  approvals: Record<string, SpecApproval[]>
  events: SpecEvent[]
  comments: { target: string; comment: SpecComment }[]
  subscriptions: SpecSubscription[]
}

const card = (id: number, title: string, body: string, children: SpecCard[] = []): SpecCard => ({ id, title, body, children })

const spec = (id: number, name: string, title: string, status: SpecStatus, labels: string[], externalRef: string, versions: Record<string, Version[]>, trees: Tree[] = []): SddSpec => ({
  id,
  name,
  title,
  status,
  labels,
  externalRef,
  versions,
  trees,
})

const task = (id: number, specName: string, title: string, status: SpecTaskStatus, extra: Partial<SddTask> = {}): SddTask => ({
  id,
  spec: specName,
  title,
  status,
  assignee: '',
  labels: [],
  kind: 'task',
  body: '',
  partOf: 0,
  dependsOn: [],
  ...extra,
})

const decision = (id: number, question: string, chosen: number, parent = 0, parentOption = 0): SpecDecision => ({
  id,
  optionIds: [1, 2],
  parent,
  parentOption,
  locked: false,
  question,
  options: ['Per pool', 'Global'],
  recommended: 0,
  chosen,
  answer: '',
  infoRequest: '',
  note: '',
  state: chosen < 0 ? 'open' : 'decided',
})

const QUEUE_PLAN_V2 = '# Queue limits\n\nCap how many runs a pool takes at once so one template cannot starve the rest.\n\n```mermaid\nflowchart TD\n  A-->B\n```\n'

const seed = (): SddState => ({
  specs: [
    spec(1, 'queue-limits', 'Queue limits per pool', 'in_progress', ['queue'], '', {
      plan: [{ note: 'first draft', body: '# Queue limits\n\nDraft: limit the runs of a pool.\n' }, { note: 'agreed', body: QUEUE_PLAN_V2 }],
      impl_plan: [{ note: 'steps', body: '# Implementation\n\n1. Add the limit to the pool.\n2. Enforce it in the queue.\n' }],
      research: [{ topic: 'prior-art', note: 'survey', body: '# Prior art\n\nToken buckets smooth bursts.\n' }, { topic: 'prior-art', note: 'adds leaky buckets', body: '# Prior art\n\nToken buckets smooth bursts. Leaky buckets cap the rate.\n' }, { topic: 'benchmarks', note: 'load run', body: '# Benchmarks\n\nThroughput holds at ten thousand runs per minute.\n' }],
    }, [
      { kind: 'plan', topic: '', cards: [card(1, 'Queue limits', 'Cap how many runs a pool takes at once.', [card(2, 'Problem', 'One template can starve the rest.'), card(3, 'Approach', 'A limit per pool.', [card(4, 'Per pool', 'Each pool carries its own limit.')])])] },
      { kind: 'impl_plan', topic: '', cards: [card(5, 'Implementation', 'Two steps.', [card(6, 'Add the limit', 'A field on the pool.'), card(7, 'Enforce it', 'The queue checks the limit.')])] },
      { kind: 'research', topic: 'prior-art', cards: [card(8, 'Prior art', 'How other queues cap work.', [card(9, 'Token buckets', 'Smooth bursts.')])] },
      { kind: 'research', topic: 'benchmarks', cards: [card(10, 'Benchmarks', 'Load numbers.', [card(11, 'Throughput', 'Ten thousand runs per minute.')])] },
    ]),
    spec(2, 'session-store', 'Keep session usage in the store', 'done', ['usage'], '', {
      plan: [{ note: 'agreed', body: '# Session store\n\nKeep usage in the any-agents store.\n' }],
      retro: [{ note: 'done', body: '# Retro\n\nThe store migration went smoothly.\n' }],
    }),
    spec(3, 'plugin-catalogue', 'Plugin catalogue', 'draft', [], '', {}),
    spec(4, 'audit-export', 'Export the audit trail', 'review', ['audit'], 'JIRA-77', {
      plan: [{ note: 'ready for review', body: '# Audit export\n\nExport every audit event as a CSV file.\n' }],
      impl_plan: [{ note: 'ready for review', body: '# Implementation\n\nStream rows from the store.\n' }],
    }),
    spec(5, 'retention-policy', 'Retention policy', 'approved', [], '', { plan: [{ note: 'approved', body: '# Retention\n\nKeep sessions for ninety days.\n' }] }),
    spec(6, 'old-experiment', 'An old experiment', 'archived', [], '', {}),
  ],
  tasks: [
    task(1, 'queue-limits', 'Add the pool limit field', 'done', { assignee: 'agent' }),
    task(2, 'queue-limits', 'Enforce the limit in the queue', 'in_progress', { assignee: 'agent', body: 'The queue refuses a run once the pool is at its limit.' }),
    task(3, 'queue-limits', 'Show the limit in settings', 'todo', { partOf: 12, dependsOn: ['T-1', 'T-9'], labels: ['ui'] }),
    task(4, 'queue-limits', 'Write the migration', 'todo', { dependsOn: ['T-3'], labels: ['db'] }),
    task(5, 'queue-limits', 'Document the limit', 'done', { dependsOn: ['S-2'] }),
    task(9, 'queue-limits', 'Design sign-off', 'todo', { kind: 'blocker' }),
    task(10, 'queue-limits', 'Add the limit field to the form', 'todo', { partOf: 3 }),
    task(12, 'queue-limits', 'Pool settings page', 'in_progress'),
    task(6, 'session-store', 'Move usage rows', 'done'),
    task(7, 'session-store', 'Drop the old table', 'done'),
    task(8, 'session-store', 'Verify the totals', 'done'),
    task(11, 'audit-export', 'Stream the rows', 'todo', { assignee: 'sam' }),
  ],
  decisions: [
    { spec: 'queue-limits', decision: decision(12, 'Where does the limit apply?', -1) },
    { spec: 'queue-limits', decision: decision(9, 'Count queued runs too?', 0) },
    { spec: 'queue-limits', decision: decision(15, 'Which pool limit?', -1, 12, 1) },
    { spec: 'queue-limits', decision: decision(16, 'Which global cap?', -1, 12, 2) },
    { spec: 'audit-export', decision: decision(14, 'Which events are exported?', -1) },
    { spec: 'audit-export', decision: decision(13, 'Which file format?', 1) },
  ],
  approvals: {
    'retention-policy': [{ id: 1, verdict: 'approve', note: 'Looks right.', by: 'sam', at: '2026-12-09T10:00:00Z', versions: { plan: 1 } }],
  },
  events: events(),
  comments: [],
  subscriptions: [
    { id: 1, spec: 'queue-limits', agent: 'kagent/dev', session: 's-7', level: 2, state: 'active', lastDeliveredAt: '2026-12-09T10:00:00Z', lastError: '' },
    { id: 2, spec: 'queue-limits', agent: 'kagent/review', session: '', level: 3, state: 'failed', lastDeliveredAt: '', lastError: 'any-agents answered 400: bad group' },
    { id: 3, spec: 'queue-limits', agent: 'implementor', session: 's-history', level: 2, state: 'active', lastDeliveredAt: '2026-12-09T10:30:00Z', lastError: '' },
  ],
})

function events(): SpecEvent[] {
  const out: SpecEvent[] = []
  const add = (spec: string, entity: string, kind: string, detail: Record<string, string> = {}) =>
    out.push({ seq: out.length + 1, spec, entity, kind, actor: 'agent', at: new Date(Date.UTC(2026, 11, 1, 9, 0, 0) + out.length * 600000).toISOString(), detail })
  add('queue-limits', 'S-1', 'spec_created')
  add('queue-limits', 'S-1', 'spec_status', { from: 'draft', to: 'in_progress' })
  for (const id of [1, 2, 3, 4, 5, 9, 10, 12]) add('queue-limits', `T-${id}`, 'task_created')
  for (let i = 0; i < 45; i++) add('queue-limits', 'T-2', 'comment_added', { note: `Progress note ${i + 1}` })
  add('queue-limits', 'T-1', 'task_status', { from: 'todo', to: 'done' })
  add('session-store', 'S-2', 'spec_created')
  add('session-store', 'S-2', 'spec_status', { from: 'in_progress', to: 'done' })
  add('audit-export', 'S-4', 'spec_created')
  add('audit-export', 'S-4', 'spec_status', { from: 'draft', to: 'review' })
  return out
}

export const seedSdd = seed

const byName = (s: SddState, name: string): SddSpec => {
  const found = s.specs.find((x) => x.name === name || `S-${x.id}` === name)
  if (!found) throw new ApiError({ code: 'not_found', message: `Spec ${name} does not exist.` })
  return found
}

const taskRef = (id: number) => `T-${id}`
const SPEC_ORDER: SpecStatus[] = ['draft', 'review', 'approved', 'in_progress', 'done', 'archived']

const satisfied = (s: SddState, ref: string): boolean => {
  const id = Number(ref.slice(2))
  if (ref.startsWith('S-')) return ['done', 'archived'].includes(s.specs.find((x) => x.id === id)?.status ?? '')
  return ['done', 'dropped'].includes(s.tasks.find((t) => t.id === id)?.status ?? '')
}

const unmet = (s: SddState, t: SddTask): string[] => t.dependsOn.filter((r) => !satisfied(s, r))

const leaves = (s: SddState, root: number, specName: string): SddTask[] => {
  const all = s.tasks.filter((t) => t.spec === specName)
  const under = (id: number): SddTask[] => {
    const kids = all.filter((t) => t.partOf === id)
    return kids.length === 0 ? all.filter((t) => t.id === id) : kids.flatMap((k) => under(k.id))
  }
  return root === 0 ? all.filter((t) => !all.some((k) => k.partOf === t.id)) : under(root)
}

const rollup = (ts: SddTask[]): SpecProgress => {
  const counted = ts.filter((t) => t.status !== 'dropped')
  const done = counted.filter((t) => t.status === 'done').length
  return { done, total: counted.length, percent: counted.length ? Math.round((done * 100) / counted.length) : 0 }
}

const summary = (s: SddState, sp: SddSpec): SpecSummary => ({
  name: sp.name,
  title: sp.title,
  status: sp.status,
  labels: [...sp.labels],
  progress: rollup(leaves(s, 0, sp.name)),
  blocked: false,
  externalRef: sp.externalRef,
})

export const sddSpecs = (s: SddState, f: { status?: string; label?: string; externalRef?: string }): SpecSummary[] =>
  s.specs.filter((x) => (!f.status || x.status === f.status) && (!f.label || x.labels.includes(f.label)) && (!f.externalRef || x.externalRef === f.externalRef)).map((x) => summary(s, x))

const MANUAL: Record<string, SpecStatus[]> = {
  draft: ['review', 'archived'],
  review: ['draft', 'archived'],
  approved: ['in_progress', 'archived'],
  in_progress: ['done', 'archived'],
  done: ['in_progress', 'archived'],
  archived: [],
}

const LABELS: Record<string, string> = { draft: 'Back to draft', review: 'Move to review', in_progress: 'Start (in_progress)', done: 'Mark done', archived: 'Archive' }

const actionsOf = (from: SpecStatus): SpecAction[] =>
  MANUAL[from]!.map((status) => ({ status, label: from === 'done' && status === 'in_progress' ? 'Reopen' : LABELS[status]!, class: status === 'archived' ? 'secondary' : status === 'draft' ? '' : 'primary' }))

export const sddBoard = (s: SddState, label?: string): SpecBoardColumn[] =>
  SPEC_ORDER.map((status) => ({
    status,
    specs: s.specs
      .filter((x) => x.status === status && (!label || x.labels.includes(label)))
      .map((x) => ({ ...summary(s, x), actions: actionsOf(status), moves: [...MANUAL[status]!, ...(status === 'review' ? (['approved'] as SpecStatus[]) : [])] })),
  }))

const docRows = (sp: SddSpec): SpecDocRow[] => {
  const rows: SpecDocRow[] = ['plan', 'impl_plan', 'retro'].map((kind) => ({ kind, topic: '', version: sp.versions[kind]?.length ?? 0, note: sp.versions[kind]?.at(-1)?.note ?? '' }))
  for (const t of sp.trees) if (!rows.some((r) => r.kind === t.kind && r.topic === t.topic)) rows.push({ kind: t.kind, topic: t.topic, version: 0, note: '' })
  return rows
}

const docGroups = (sp: SddSpec): SpecDocGroup[] => {
  const groups: SpecDocGroup[] = []
  for (const kind of Object.keys(sp.versions)) {
    sp.versions[kind]!.forEach((_, i) => {
      const v = docMeta(sp, kind, i + 1)
      const g = groups.find((x) => x.kind === kind && x.topic === v.topic)
      if (g) g.versions.unshift(v)
      else groups.push({ kind, topic: v.topic, versions: [v] })
    })
  }
  return groups
}

const slotOf = (t: SddTask) => (t.kind === 'blocker' ? 'blocker' : t.status)

const graphOf = (s: SddState, sp: SddSpec): { nodes: SpecGraphNode[]; edges: SpecGraphEdge[]; rows: SpecNodeRow[] } => {
  const own = s.tasks.filter((t) => t.spec === sp.name)
  const nodes: SpecGraphNode[] = []
  const rows: SpecNodeRow[] = []
  const edges: SpecGraphEdge[] = []
  const progress = rollup(leaves(s, 0, sp.name))
  nodes.push({ id: `S-${sp.id}`, label: `S-${sp.id} ${sp.title}`, title: sp.title, status: sp.status, slot: sp.status, classes: [sp.status, 'spec'], kind: '', done: progress.done, total: progress.total, external: false, blockedBy: [], url: `/specs/${sp.name}` })
  rows.push({ ref: `S-${sp.id}`, title: sp.title, kind: '', status: sp.status, blocked: false, done: progress.done, total: progress.total, external: false, blockedBy: [] })
  for (const t of own) {
    const p = rollup(leaves(s, t.id, sp.name))
    const blockedBy = unmet(s, t)
    const classes = [t.status, ...(blockedBy.length ? ['blocked'] : []), ...(t.kind === 'blocker' ? ['blocker'] : [])]
    nodes.push({ id: taskRef(t.id), label: `${taskRef(t.id)} ${t.title}`, title: t.title, status: t.status, slot: slotOf(t), classes, kind: t.kind, done: p.done, total: p.total, external: false, blockedBy, url: `/tasks/${t.id}` })
    rows.push({ ref: taskRef(t.id), title: t.title, kind: t.kind, status: t.status, blocked: blockedBy.length > 0, done: p.done, total: p.total, external: false, blockedBy })
    if (t.partOf) edges.push({ id: `${taskRef(t.id)}>part_of>${taskRef(t.partOf)}`, source: taskRef(t.id), target: taskRef(t.partOf), label: 'part_of', open: false })
    for (const r of t.dependsOn) {
      edges.push({ id: `${taskRef(t.id)}>depends_on>${r}`, source: taskRef(t.id), target: r, label: 'depends_on', open: !satisfied(s, r) })
      if (r.startsWith('S-') && !nodes.some((n) => n.id === r)) {
        const other = s.specs.find((x) => x.id === Number(r.slice(2)))!
        nodes.push({ id: r, label: `${r} ${other.title}`, title: other.title, status: other.status, slot: other.status, classes: [other.status, 'external'], kind: '', done: 0, total: 0, external: true, blockedBy: [], url: `/specs/${r}` })
        rows.push({ ref: r, title: other.title, kind: '', status: other.status, blocked: false, done: 0, total: 0, external: true, blockedBy: [] })
      }
    }
  }
  for (const t of own.filter((x) => !x.partOf)) edges.push({ id: `S-${sp.id}>contains>${taskRef(t.id)}`, source: `S-${sp.id}`, target: taskRef(t.id), label: 'contains', open: false })
  return { nodes, edges, rows }
}

const latest = (s: SddState, name: string): SpecApproval | null => s.approvals[name]?.at(-1) ?? null

export const sddPage = (s: SddState, name: string): SpecPage => {
  const sp = byName(s, name)
  const g = graphOf(s, sp)
  const own = leaves(s, 0, sp.name)
  const byStatus: Record<string, number> = {}
  for (const t of own) byStatus[t.status] = (byStatus[t.status] ?? 0) + 1
  const lifecycle = sp.status === 'archived' ? SPEC_ORDER : SPEC_ORDER.slice(0, -1)
  const now = lifecycle.indexOf(sp.status)
  return {
    spec: summary(s, sp),
    byStatus,
    docs: docRows(sp),
    documents: docGroups(sp),
    blockedBy: [],
    approval: latest(s, sp.name),
    steps: lifecycle.map((status, i) => ({ status, class: i < now ? 'past' : i === now ? 'now' : '' })),
    actions: actionsOf(sp.status),
    openDecisions: withLocks(s.decisions.filter((d) => d.spec === sp.name).map((d) => d.decision)).filter((d) => d.state === 'open').length,
    nodes: g.rows,
    graph: { nodes: g.nodes, edges: g.edges },
  }
}

const docMeta = (sp: SddSpec, kind: string, v: number): SpecDocVersion => ({ kind, topic: sp.versions[kind]![v - 1]!.topic ?? '', version: v, note: sp.versions[kind]![v - 1]!.note, by: 'agent', at: `2026-12-0${v}T09:00:00Z` })

export const sddDoc = (s: SddState, name: string, kind: string, version?: number): SpecDocument | null => {
  const sp = byName(s, name)
  const list = sp.versions[kind]
  const v = version ?? list?.length ?? 0
  if (!list || !list[v - 1]) return null
  return { ...docMeta(sp, kind, v), body: list[v - 1]!.body }
}

export const sddOutline = (s: SddState, name: string, kind: string, topic = ''): SpecCard[] => byName(s, name).trees.find((t) => t.kind === kind && t.topic === topic)?.cards ?? []

export const sddApprovals = (s: SddState, name: string): SpecApproval[] => [...(s.approvals[byName(s, name).name] ?? [])].reverse()

export const sddApprove = (s: SddState, name: string, verdict: SpecApproval['verdict'], note: string): SpecApproval => {
  const sp = byName(s, name)
  const versions = Object.fromEntries(Object.entries(sp.versions).map(([k, v]) => [k, v.length]))
  const list = (s.approvals[sp.name] ??= [])
  const a: SpecApproval = { id: list.length + 1, verdict, note, by: 'you', at: new Date().toISOString(), versions }
  list.push(a)
  const to: SpecStatus = verdict === 'approve' ? 'approved' : 'draft'
  s.events.push({ seq: s.events.length + 1, spec: sp.name, entity: `S-${sp.id}`, kind: 'approval', actor: 'you', at: a.at, detail: { verdict } })
  s.events.push({ seq: s.events.length + 1, spec: sp.name, entity: `S-${sp.id}`, kind: 'spec_status', actor: 'you', at: a.at, detail: { from: sp.status, to } })
  sp.status = to
  return a
}

export const sddDecisions = (s: SddState, name: string): SpecDecision[] => withLocks(s.decisions.filter((d) => d.spec === byName(s, name).name).map((d) => d.decision))

export const sddDecide = (s: SddState, input: SpecDecideInput): SpecDecision => {
  const found = s.decisions.find((d) => d.decision.id === input.id)
  if (!found) throw new ApiError({ code: 'not_found', message: `Decision ${input.id} does not exist.` })
  const now = sddDecisions(s, found.spec).find((d) => d.id === input.id)
  if (now?.locked) throw new ApiError({ code: 'conflict', message: 'This decision is locked until its parent is answered.', status: 409 })
  if (now?.state === 'decided' && !input.ask && !canRepick(byName(s, found.spec).status)) throw new ApiError({ code: 'conflict', message: 'Answers are frozen once the spec is approved.', status: 409 })
  if (input.ask) found.decision.infoRequest = input.ask
  else Object.assign(found.decision, { chosen: input.chosen ?? -1, answer: input.answer ?? '', infoRequest: '', note: input.note ?? '', state: 'decided' })
  return found.decision
}

export const sddSubscriptions = (s: SddState, name: string): SpecSubscription[] => s.subscriptions.filter((x) => x.spec === byName(s, name).name)

export const sddSessionSubscriptions = (s: SddState, session: string): SpecSubscription[] => s.subscriptions.filter((x) => x.state === 'active' && x.session === session)

export const sddEndSubscription = (s: SddState, id: number): void => {
  const found = s.subscriptions.find((x) => x.id === id)
  if (!found) throw new ApiError({ code: 'not_found', message: `Subscription ${id} does not exist.` })
  found.state = 'ended'
}

const taskRow = (t: SddTask, s: SddState): SpecTask => ({ id: t.id, spec: t.spec, title: t.title, status: t.status, assignee: t.assignee, labels: [...t.labels], blocked: unmet(s, t).length > 0 })

export const sddTasks = (s: SddState, f: { spec?: string; status?: string; assignee?: string; blocked?: boolean; label?: string }): SpecTask[] =>
  s.tasks
    .map((t) => taskRow(t, s))
    .filter((t) => (!f.spec || t.spec === f.spec) && (!f.status || t.status === f.status) && (!f.assignee || t.assignee === f.assignee) && (f.blocked === undefined || t.blocked === f.blocked) && (!f.label || t.labels.includes(f.label)))
    .sort((a, b) => a.id - b.id)

export const sddTask = (s: SddState, id: number): SpecTaskDetail => {
  const t = s.tasks.find((x) => x.id === id)
  if (!t) throw new ApiError({ code: 'not_found', message: `Task ${id} does not exist.` })
  const link = (ref: string): SpecLink => {
    const other = ref.startsWith('S-') ? s.specs.find((x) => x.id === Number(ref.slice(2))) : s.tasks.find((x) => x.id === Number(ref.slice(2)))
    return { ref, title: other?.title ?? '', status: other?.status ?? '' }
  }
  const open = unmet(s, t)
  const ref = taskRef(id)
  return {
    ...taskRow(t, s),
    kind: t.kind,
    body: t.body,
    blockedBy: open.map(link),
    dependsOn: t.dependsOn.filter((r) => !open.includes(r)).map(link),
    requiredBy: s.tasks.filter((x) => x.dependsOn.includes(ref)).map((x) => link(taskRef(x.id))),
    partOf: t.partOf ? [link(taskRef(t.partOf))] : [],
    children: s.tasks.filter((x) => x.partOf === id).map((x) => link(taskRef(x.id))),
  }
}

export const sddHistory = (s: SddState, f: { spec?: string; task?: number; after?: number }, limit: number): SpecEvent[] =>
  s.events.filter((e) => (!f.spec || e.spec === f.spec) && (!f.task || e.entity === taskRef(f.task)) && e.seq > (f.after ?? 0)).slice(0, limit)

export const SDD_GRAPH_STYLE: GraphStyle = {
  layout: { name: 'dagre', rankDir: 'LR', nodeSep: 12, rankSep: 56, edgeSep: 8 },
  slots: {
    draft: { fill: 'surface-container-high', border: 'outline' },
    todo: { fill: 'surface-container-high', border: 'outline' },
    in_progress: { fill: 'tertiary-container', border: 'tertiary' },
    review: { fill: 'secondary-container', border: 'secondary' },
    approved: { fill: 'primary-container', border: 'primary' },
    done: { fill: 'primary-container', border: 'primary' },
    dropped: { fill: 'surface-container-high', border: 'outline-variant' },
    archived: { fill: 'surface-container-high', border: 'outline-variant' },
    blocker: { fill: 'error-container', border: 'error' },
  },
  progress: { direction: 'to-right', done: 'primary-container' },
  selectors: [
    { selector: 'node', style: { shape: 'round-rectangle', 'corner-radius': 6, width: 232, height: 30, 'border-width': 1.5, color: 'on-surface', 'font-size': 11, 'text-wrap': 'wrap', 'text-valign': 'center', 'text-halign': 'center' } },
    { selector: 'node.spec', style: { width: 264, 'font-size': 12, 'font-weight': 600, 'border-width': 2 } },
    { selector: 'node.blocked', style: { 'border-color': 'error', 'border-style': 'dashed', 'border-width': 2, 'background-color': 'error-container' } },
    { selector: 'node.external', style: { 'border-style': 'dotted', opacity: 0.85 } },
    { selector: 'edge', style: { width: 1.25, 'line-color': 'outline-variant', 'curve-style': 'taxi', 'taxi-direction': 'rightward', 'taxi-turn': 18, 'taxi-radius': 6 } },
    { selector: 'edge.dep', style: { 'curve-style': 'bezier', 'line-style': 'dashed', width: 1.5, 'target-arrow-shape': 'triangle', 'target-arrow-color': 'outline-variant', 'arrow-scale': 0.8 } },
    { selector: 'edge.dep.open', style: { 'line-color': 'error', 'target-arrow-color': 'error' } },
    { selector: 'node.match', style: { 'border-color': 'tertiary', 'border-width': 3 } },
    { selector: 'node:selected', style: { 'border-color': 'primary', 'border-width': 3, 'border-style': 'solid' } },
    { selector: '.faded', style: { opacity: 0.15 } },
  ],
}

const record = (s: SddState, sp: SddSpec, entity: string, kind: string, detail: Record<string, string> = {}) =>
  s.events.push({ seq: s.events.length + 1, spec: sp.name, entity, kind, actor: 'you', at: new Date().toISOString(), detail })

export const sddCreateSpec = (s: SddState, input: SpecCreateInput): SpecSummary => {
  if (s.specs.some((x) => x.name === input.name)) throw new ApiError({ code: 'conflict', message: 'already exists', status: 409 })
  const sp = spec(Math.max(0, ...s.specs.map((x) => x.id)) + 1, input.name, input.title, 'draft', input.labels, input.externalRef, {})
  s.specs.push(sp)
  record(s, sp, `S-${sp.id}`, 'spec_created')
  return summary(s, sp)
}

export const sddUpdateSpec = (s: SddState, name: string, patch: SpecEditInput): SpecSummary => {
  const sp = byName(s, name)
  if (patch.status && patch.status !== sp.status) {
    if (!MANUAL[sp.status]!.includes(patch.status)) throw new ApiError({ code: 'validation', message: `A specification in ${sp.status} cannot move to ${patch.status}.`, status: 400 })
    record(s, sp, `S-${sp.id}`, 'spec_status', { from: sp.status, to: patch.status })
    sp.status = patch.status
  }
  if (patch.title !== undefined) sp.title = patch.title
  if (patch.labels !== undefined) sp.labels = [...patch.labels]
  return summary(s, sp)
}

export const sddMoveSpec = (s: SddState, name: string, relativeTo: string, position: 'before' | 'after'): void => {
  const sp = byName(s, name)
  const rel = byName(s, relativeTo)
  if (sp === rel) throw new ApiError({ code: 'validation', message: `spec ${name} cannot move relative to itself`, status: 400 })
  s.specs.splice(s.specs.indexOf(sp), 1)
  s.specs.splice(s.specs.indexOf(rel) + (position === 'after' ? 1 : 0), 0, sp)
}

export const sddPutDoc = (s: SddState, name: string, input: SpecDocInput): SpecDocVersion => {
  const sp = byName(s, name)
  const list = (sp.versions[input.kind] ??= [])
  list.push({ topic: input.topic || undefined, note: input.note, body: input.body })
  record(s, sp, `S-${sp.id}`, 'doc_put', { kind: input.kind })
  return docMeta(sp, input.kind, list.length)
}

const invalid = (message: string) => new ApiError({ code: 'validation', message, status: 400 })

const maxCardId = (s: SddState): number => {
  const walk = (cards: SpecCard[]): number => Math.max(0, ...cards.map((c) => Math.max(c.id, walk(c.children))))
  return Math.max(0, ...s.specs.flatMap((sp) => sp.trees.map((t) => walk(t.cards))))
}

const build = (s: SddState, nodes: SpecCardNode[]): SpecCard[] => {
  let next = maxCardId(s)
  const make = (n: SpecCardNode): SpecCard => ({ id: ++next, title: n.title, body: n.body, children: n.children.map(make) })
  return nodes.map(make)
}

const treeOf = (sp: SddSpec, kind: string, topic: string): Tree => {
  let t = sp.trees.find((x) => x.kind === kind && x.topic === topic)
  if (!t) sp.trees.push((t = { kind, topic, cards: [] }))
  return t
}

interface Place {
  tree: Tree
  list: SpecCard[]
  index: number
  parent: SpecCard | null
}

const locate = (sp: SddSpec, id: number): Place => {
  for (const tree of sp.trees) {
    const walk = (list: SpecCard[], parent: SpecCard | null): Place | null => {
      for (let i = 0; i < list.length; i++) {
        if (list[i]!.id === id) return { tree, list, index: i, parent }
        const hit = walk(list[i]!.children, list[i]!)
        if (hit) return hit
      }
      return null
    }
    const hit = walk(tree.cards, null)
    if (hit) return hit
  }
  throw new ApiError({ code: 'not_found', message: `Card ${id} does not exist.`, status: 404 })
}

const within = (card: SpecCard, id: number): boolean => card.id === id || card.children.some((c) => within(c, id))

const attach = (sp: SddSpec, kind: string, topic: string, parent: number, position: number, cards: SpecCard[]) => {
  const tree = treeOf(sp, kind, topic)
  if (parent === 0) {
    if (tree.cards.length > 0 || cards.length !== 1) throw invalid('A tree takes exactly one root card.')
    tree.cards.push(...cards)
    return
  }
  const at = locate(sp, parent)
  const into = at.list[at.index]!
  into.children.splice(Math.min(position, into.children.length), 0, ...cards)
}

export const sddAddCard = (s: SddState, name: string, input: SpecCardInput): void => {
  const sp = byName(s, name)
  attach(sp, input.kind, input.topic, input.parent, input.position, build(s, [{ title: input.title, body: input.body, children: [] }]))
}

export const sddAddCardTree = (s: SddState, name: string, input: SpecCardTreeInput): void => {
  attach(byName(s, name), input.kind, input.topic, input.parent, input.position, build(s, input.nodes))
}

export const sddUpdateCard = (s: SddState, name: string, id: number, patch: SpecCardPatch): void => {
  const at = locate(byName(s, name), id)
  const c = at.list[at.index]!
  if (patch.title !== undefined) c.title = patch.title
  if (patch.body !== undefined) c.body = patch.body
}

export const sddDeleteCard = (s: SddState, name: string, id: number): void => {
  const at = locate(byName(s, name), id)
  at.list.splice(at.index, 1)
}

export const sddMoveCard = (s: SddState, name: string, id: number, place: SpecCardPlace): void => {
  const sp = byName(s, name)
  const at = locate(sp, id)
  if (!at.parent || place.parent === 0) throw invalid('The root cannot move or get a sibling.')
  const card = at.list[at.index]!
  if (within(card, place.parent)) throw new ApiError({ code: 'conflict', message: 'conflict', status: 409 })
  const target = locate(sp, place.parent)
  at.list.splice(at.index, 1)
  const into = target.list[target.index]!
  into.children.splice(Math.min(place.position, into.children.length), 0, card)
}

export const sddSplitCard = (s: SddState, name: string, id: number, offset: number, title: string): void => {
  const at = locate(byName(s, name), id)
  const c = at.list[at.index]!
  if (!at.parent) throw invalid('The root card cannot be split.')
  if (offset <= 0 || offset >= c.body.length) throw invalid('The split offset is outside the body.')
  const rest = c.body.slice(offset)
  c.body = c.body.slice(0, offset)
  at.list.splice(at.index + 1, 0, ...build(s, [{ title, body: rest, children: [] }]))
}

export const sddJoinCard = (s: SddState, name: string, id: number): void => {
  const at = locate(byName(s, name), id)
  if (at.index === 0) throw invalid('The card has no previous sibling.')
  const prev = at.list[at.index - 1]!
  const c = at.list[at.index]!
  prev.body = `${prev.body}\n\n${c.title}\n\n${c.body}`
  prev.children.push(...c.children)
  at.list.splice(at.index, 1)
}

const headings = (md: string, maxLevel: number): { pre: string; nodes: SpecCardNode[] } => {
  const roots: SpecCardNode[] = []
  const stack: { level: number; node: SpecCardNode }[] = []
  const pre: string[] = []
  let cur: SpecCardNode | null = null
  for (const line of md.split('\n')) {
    const m = /^(#{1,6})\s+(.*)$/.exec(line)
    if (m && m[1]!.length <= maxLevel) {
      const level = m[1]!.length
      const node: SpecCardNode = { title: m[2]!.trim(), body: '', children: [] }
      while (stack.length && stack[stack.length - 1]!.level >= level) stack.pop()
      ;(stack.length ? stack[stack.length - 1]!.node.children : roots).push(node)
      stack.push({ level, node })
      cur = node
    } else if (cur) cur.body += `${cur.body ? '\n' : ''}${line}`
    else pre.push(line)
  }
  const trim = (n: SpecCardNode): SpecCardNode => ({ ...n, body: n.body.trim(), children: n.children.map(trim) })
  return { pre: pre.join('\n').trim(), nodes: roots.map(trim) }
}

export const sddExplodeCard = (s: SddState, name: string, id: number, splitLevel: number): void => {
  const at = locate(byName(s, name), id)
  const c = at.list[at.index]!
  const { pre, nodes } = headings(c.body, splitLevel || 6)
  if (nodes.length === 0) throw invalid('The card body has no headings.')
  c.body = pre
  c.children.push(...build(s, nodes))
}

export const sddImportOutline = (s: SddState, name: string, input: SpecImportInput): void => {
  const sp = byName(s, name)
  const tree = treeOf(sp, input.kind, input.topic)
  if (tree.cards.length > 0 && !input.replace) throw new ApiError({ code: 'conflict', message: 'conflict', status: 409 })
  const { pre, nodes } = headings(input.markdown, input.splitLevel || 6)
  const root: SpecCardNode = nodes.length === 1 && pre === '' ? nodes[0]! : { title: input.title, body: pre, children: nodes }
  if (root.title === '') throw invalid('The markdown needs a single top heading or a title.')
  tree.cards = build(s, [root])
}

const compile = (cards: SpecCard[], depth = 1): string =>
  cards.map((c) => `${'#'.repeat(Math.min(depth, 6))} ${c.title}\n\n${c.body ? `${c.body}\n\n` : ''}${compile(c.children, depth + 1)}`).join('')

export const sddPublishOutline = (s: SddState, name: string, input: SpecPublishInput): SpecDocVersion => {
  const sp = byName(s, name)
  const tree = treeOf(sp, input.kind, input.topic)
  if (tree.cards.length === 0) throw invalid('The outline has no cards.')
  if (input.kind === 'impl_plan' && !input.header && !sp.versions.impl_plan?.length) throw invalid('An implementation plan needs its header.')
  return sddPutDoc(s, name, { kind: input.kind, topic: input.topic, body: compile(tree.cards).trimEnd() + '\n', note: input.note })
}

const taskById = (s: SddState, id: number): SddTask => {
  const t = s.tasks.find((x) => x.id === id)
  if (!t) throw new ApiError({ code: 'not_found', message: `Task ${id} does not exist.`, status: 404 })
  return t
}

const specOfTask = (s: SddState, t: SddTask): SddSpec => byName(s, t.spec)

export const sddCreateTask = (s: SddState, input: SpecTaskInput): SpecTask => {
  const sp = byName(s, input.spec)
  if (input.partOf) taskById(s, input.partOf)
  const t = task(Math.max(0, ...s.tasks.map((x) => x.id)) + 1, sp.name, input.title, 'todo', { body: input.body, assignee: input.assignee, labels: [...input.labels], partOf: input.partOf })
  s.tasks.push(t)
  record(s, sp, taskRef(t.id), 'task_created')
  return taskRow(t, s)
}

export const sddUpdateTask = (s: SddState, id: number, patch: SpecTaskPatch): SpecTask => {
  const t = taskById(s, id)
  if (patch.status && patch.status !== t.status) {
    record(s, specOfTask(s, t), taskRef(t.id), 'task_status', { from: t.status, to: patch.status })
    t.status = patch.status
  }
  if (patch.title !== undefined) t.title = patch.title
  if (patch.body !== undefined) t.body = patch.body
  if (patch.assignee !== undefined) t.assignee = patch.assignee
  if (patch.labels !== undefined) t.labels = [...patch.labels]
  return taskRow(t, s)
}

export const sddCreateTaskTree = (s: SddState, spec: string, partOf: number, nodes: SpecTaskNode[]): void => {
  const sp = byName(s, spec)
  const add = (list: SpecTaskNode[], parent: number) => {
    for (const n of list) {
      const t = sddCreateTask(s, { spec: sp.name, title: n.title, body: '', assignee: '', labels: [], partOf: parent })
      add(n.children, t.id)
    }
  }
  add(nodes, partOf)
}

const edgeEnds = (s: SddState, e: SpecEdge): { from: SddTask; to: string } => {
  if (!e.from.startsWith('T-')) throw new ApiError({ code: 'validation', message: 'An edge starts at a task.', status: 400 })
  const from = taskById(s, Number(e.from.slice(2)))
  if (e.to.startsWith('T-')) taskById(s, Number(e.to.slice(2)))
  else if (!s.specs.some((x) => `S-${x.id}` === e.to)) throw new ApiError({ code: 'not_found', message: `${e.to} does not exist.`, status: 404 })
  if (e.relation === 'part_of' && !e.to.startsWith('T-')) throw new ApiError({ code: 'validation', message: 'part_of ends at a task.', status: 400 })
  return { from, to: e.to }
}

export const sddAddEdge = (s: SddState, e: SpecEdge): void => {
  const { from, to } = edgeEnds(s, e)
  if (e.relation === 'part_of') from.partOf = Number(to.slice(2))
  else if (!from.dependsOn.includes(to)) from.dependsOn.push(to)
  record(s, specOfTask(s, from), e.from, 'edge_added', { relation: e.relation, to })
}

export const sddRemoveEdge = (s: SddState, e: SpecEdge): void => {
  const { from, to } = edgeEnds(s, e)
  if (e.relation === 'part_of') from.partOf = 0
  else from.dependsOn = from.dependsOn.filter((r) => r !== to)
  record(s, specOfTask(s, from), e.from, 'edge_removed', { relation: e.relation, to })
}

const commentTarget = (s: SddState, target: string): { sp: SddSpec; key: string } => {
  if (target.startsWith('T-')) return { sp: specOfTask(s, taskById(s, Number(target.slice(2)))), key: target }
  const sp = byName(s, target)
  return { sp, key: sp.name }
}

export const sddComments = (s: SddState, target: string): SpecComment[] => {
  const { key } = commentTarget(s, target)
  return s.comments.filter((c) => c.target === key).map((c) => c.comment)
}

export const sddAddComment = (s: SddState, target: string, body: string): SpecComment => {
  const { sp, key } = commentTarget(s, target)
  const comment: SpecComment = { id: s.comments.length + 1, body, by: 'you', at: new Date().toISOString() }
  s.comments.push({ target: key, comment })
  record(s, sp, key.startsWith('T-') ? key : `S-${sp.id}`, 'comment_added', { note: body })
  return comment
}

/** The state any-sdd gives a decision: a follow-up is locked until its parent's chosen option id is its parent_option (or while the parent is locked or retired). Only the mock computes it; the real server sends state and locked. */
export const withLocks = (list: SpecDecision[]): SpecDecision[] => {
  const byId = new Map(list.map((d) => [d.id, d]))
  const locked = (d: SpecDecision, depth = 0): boolean => {
    const p = byId.get(d.parent)
    if (!p || depth > list.length) return false
    return p.state === 'retired' || locked(p, depth + 1) || p.optionIds[p.chosen] !== d.parentOption
  }
  return list.map((d) => {
    const l = d.state !== 'retired' && locked(d)
    return { ...d, locked: l, state: stateOf({ retired: d.state === 'retired', locked: l, chosen: d.chosen, answer: d.answer }) }
  })
}
