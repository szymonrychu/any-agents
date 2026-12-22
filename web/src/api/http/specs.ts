import type { GraphStyle } from '@/ui'
import { ApiError } from '../types'
import type {
  SpecAction,
  SpecApproval,
  SpecApprovalInput,
  SpecBoardColumn,
  SpecCard,
  SpecCardInput,
  SpecCardPatch,
  SpecCardPlace,
  SpecCardTreeInput,
  SpecComment,
  SpecCreateInput,
  SpecDecideInput,
  SpecDecision,
  SpecDocInput,
  SpecDocKind,
  SpecDocRow,
  SpecDocument,
  SpecDocVersion,
  SpecEdge,
  SpecEditInput,
  SpecEvent,
  SpecGraphEdge,
  SpecGraphNode,
  SpecHistoryInput,
  SpecImportInput,
  SpecLink,
  SpecNodeRow,
  SpecPage,
  SpecProgress,
  SpecPublishInput,
  SpecStatus,
  SpecStep,
  SpecSubscription,
  SpecSummary,
  SpecsFilter,
  SpecTask,
  SpecTaskDetail,
  SpecTaskInput,
  SpecTaskNode,
  SpecTaskPatch,
  SpecTaskStatus,
  SpecTasksFilter,
} from '../types'
import { upstreamCall } from './upstream'

export interface SpecsApi {
  listSpecs(filter?: SpecsFilter): Promise<SpecSummary[]>
  getSpecBoard(label?: string): Promise<SpecBoardColumn[]>
  getSpecPage(name: string): Promise<SpecPage>
  getSpecGraphStyle(): Promise<GraphStyle>
  getSpecDoc(name: string, kind: SpecDocKind, version?: number): Promise<SpecDocument | null>
  getSpecOutline(name: string, kind: SpecDocKind, topic?: string): Promise<SpecCard[]>
  listSpecApprovals(name: string): Promise<SpecApproval[]>
  approveSpec(name: string, input: SpecApprovalInput): Promise<SpecApproval>
  listSpecDecisions(name: string): Promise<SpecDecision[]>
  listSpecSubscriptions(name: string): Promise<SpecSubscription[]>
  listSessionSubscriptions(session: string): Promise<SpecSubscription[]>
  endSpecSubscription(id: number): Promise<void>
  decideSpec(input: SpecDecideInput): Promise<SpecDecision>
  listSpecTasks(filter?: SpecTasksFilter): Promise<SpecTask[]>
  getSpecTask(id: number): Promise<SpecTaskDetail>
  listSpecHistory(input?: SpecHistoryInput): Promise<SpecEvent[]>
  createSpec(input: SpecCreateInput): Promise<SpecSummary>
  updateSpec(name: string, patch: SpecEditInput): Promise<SpecSummary>
  moveSpec(name: string, relativeTo: string, position: 'before' | 'after'): Promise<void>
  putSpecDoc(name: string, input: SpecDocInput): Promise<SpecDocVersion>
  addSpecCard(name: string, input: SpecCardInput): Promise<void>
  addSpecCardTree(name: string, input: SpecCardTreeInput): Promise<void>
  updateSpecCard(name: string, id: number, patch: SpecCardPatch): Promise<void>
  deleteSpecCard(name: string, id: number): Promise<void>
  moveSpecCard(name: string, id: number, place: SpecCardPlace): Promise<void>
  splitSpecCard(name: string, id: number, at: number, title: string): Promise<void>
  joinSpecCard(name: string, id: number): Promise<void>
  explodeSpecCard(name: string, id: number, splitLevel: number): Promise<void>
  importSpecOutline(name: string, input: SpecImportInput): Promise<void>
  publishSpecOutline(name: string, input: SpecPublishInput): Promise<SpecDocVersion>
  createSpecTask(input: SpecTaskInput): Promise<SpecTask>
  updateSpecTask(id: number, patch: SpecTaskPatch): Promise<SpecTask>
  createSpecTaskTree(spec: string, partOf: number, nodes: SpecTaskNode[]): Promise<void>
  addSpecEdge(edge: SpecEdge): Promise<void>
  removeSpecEdge(edge: SpecEdge): Promise<void>
  listSpecComments(target: string): Promise<SpecComment[]>
  addSpecComment(target: string, body: string): Promise<SpecComment>
}

const views = upstreamCall('/api/sdd/views', 'sdd', 'X-Any-Sdd-Tenant')
const v1 = upstreamCall('/api/sdd/v1', 'sdd', 'X-Any-Sdd-Tenant')

export const HISTORY_PAGE = 50

interface WireProgress {
  done: number
  total: number
  percent: number
  by_status?: Record<string, number>
  blocked?: string[]
}

interface WireSpec {
  name: string
  title: string
  status: SpecStatus
  labels?: string[] | null
  external_ref?: string
  progress?: WireProgress
  blocked?: boolean
}

const progressOf = (p?: WireProgress): SpecProgress => ({ done: p?.done ?? 0, total: p?.total ?? 0, percent: p?.percent ?? 0 })

const specOf = (s: WireSpec, progress = s.progress, blocked = s.blocked): SpecSummary => ({
  name: s.name,
  title: s.title,
  status: s.status,
  labels: s.labels ?? [],
  progress: progressOf(progress),
  blocked: blocked ?? false,
  externalRef: s.external_ref ?? '',
})

const actionOf = (a: SpecAction): SpecAction => ({ status: a.status, label: a.label, class: a.class })

interface WireApproval {
  id: number
  spec?: string
  verdict: SpecApproval['verdict']
  note: string
  by: string
  at: string
  versions?: Record<string, number> | null
}

const approvalOf = (a: WireApproval): SpecApproval => ({ id: a.id, verdict: a.verdict, note: a.note, by: a.by, at: a.at, versions: a.versions ?? {} })

export interface WireBoard {
  columns: {
    status: SpecStatus
    specs: { spec: WireSpec; blocked: boolean; progress: WireProgress; actions: SpecAction[]; moves: string }[]
  }[]
}

export const boardOf = (b: WireBoard): SpecBoardColumn[] =>
  b.columns.map((c) => ({
    status: c.status,
    specs: c.specs.map((s) => ({
      ...specOf(s.spec, s.progress, s.blocked),
      actions: s.actions.map(actionOf),
      moves: s.moves ? (s.moves.split(' ') as SpecStatus[]) : [],
    })),
  }))

interface WireDocMeta {
  spec?: string
  kind: string
  topic?: string
  version: number
  note: string
  created_by: string
  created_at: string
}

interface WireGraphNode {
  id: string
  label: string
  title: string
  status: string
  slot: string
  class: string
  kind?: string
  done: number
  total: number
  external?: boolean
  parent?: boolean
  blocked_by?: string[]
  url: string
}

export interface WireSpecView {
  view: { spec: WireSpec; progress: WireProgress; blocked_by?: string[] | null; approval?: WireApproval | null }
  docs: { kind: string; topic: string; meta: WireDocMeta | null }[]
  documents: { kind: string; topic: string; versions: WireDocMeta[] }[]
  steps: SpecStep[]
  actions: SpecAction[]
  open_decisions: number
  graph: {
    nodes: WireGraphNode[]
    edges: { id: string; source: string; target: string; label: string; open?: boolean }[]
  }
  nodes: { ref: string; title: string; status: string; kind?: string; blocked: boolean; done: number; total: number; external?: boolean; url: string }[]
}

const graphNodeOf = (n: WireGraphNode): SpecGraphNode => ({
  id: n.id,
  label: n.label,
  title: n.title,
  status: n.status,
  slot: n.slot,
  classes: n.class.split(' ').filter(Boolean),
  kind: n.kind ?? '',
  done: n.done,
  total: n.total,
  external: n.external ?? false,
  blockedBy: n.blocked_by ?? [],
  url: n.url,
})

const graphEdgeOf = (e: WireSpecView['graph']['edges'][number]): SpecGraphEdge => ({ id: e.id, source: e.source, target: e.target, label: e.label, open: e.open ?? false })

export const specPageOf = (v: WireSpecView): SpecPage => {
  const blockedBy = v.view.blocked_by ?? []
  const blockers = new Map(v.graph.nodes.map((n) => [n.id, n.blocked_by ?? []]))
  const docs: SpecDocRow[] = v.docs.map((d) => ({ kind: d.kind, topic: d.topic, version: d.meta?.version ?? 0, note: d.meta?.note ?? '' }))
  const nodes: SpecNodeRow[] = v.nodes.map((n) => ({
    ref: n.ref,
    title: n.title,
    kind: n.kind ?? '',
    status: n.status,
    blocked: n.blocked,
    done: n.done,
    total: n.total,
    external: n.external ?? false,
    blockedBy: blockers.get(n.ref) ?? [],
  }))
  return {
    spec: specOf(v.view.spec, v.view.progress, blockedBy.length > 0),
    byStatus: v.view.progress.by_status ?? {},
    docs,
    documents: v.documents.map((g) => ({ kind: g.kind, topic: g.topic, versions: g.versions.map(docVersionOf) })),
    blockedBy,
    approval: v.view.approval ? approvalOf(v.view.approval) : null,
    steps: v.steps.map((s) => ({ status: s.status, class: s.class })),
    actions: v.actions.map(actionOf),
    openDecisions: v.open_decisions,
    nodes,
    graph: { nodes: v.graph.nodes.map(graphNodeOf), edges: v.graph.edges.map(graphEdgeOf) },
  }
}

interface WireDecision {
  id: number
  question: string
  options?: string[]
  recommended: number
  chosen: number
  answer?: string
  info_request?: string
  note?: string
  replaced_by?: number
  withdrawn?: boolean
  option_ids?: number[]
  parent?: number
  parent_option?: number
  state?: SpecDecision['state']
  locked?: boolean
}

/** A decision holds an answer: a chosen option or an own answer (a locked one keeps it dormant). */
export const hasAnswer = (d: { chosen: number; answer?: string }) => d.chosen >= 0 || !!d.answer

/** Re-picking a decided answer is allowed while the spec can still change: draft and review. */
export const canRepick = (status: string) => status === 'draft' || status === 'review'

const decisionOf = (d: WireDecision): SpecDecision => ({
  id: d.id,
  question: d.question,
  options: d.options ?? [],
  recommended: d.recommended,
  chosen: d.chosen,
  answer: d.answer ?? '',
  infoRequest: d.info_request ?? '',
  note: d.note ?? '',
  state: d.state ?? (d.replaced_by || d.withdrawn ? 'retired' : hasAnswer(d) ? 'decided' : 'open'),
  optionIds: d.option_ids ?? (d.options ?? []).map((_, i) => i),
  parent: d.parent ?? 0,
  parentOption: d.parent_option ?? 0,
  locked: d.locked ?? d.state === 'locked',
})

/** The state any-sdd gives a decision: a follow-up is locked until its parent's chosen option id is its parent_option (or while the parent is locked or retired). The mock uses it too. */
export const withLocks = (list: SpecDecision[]): SpecDecision[] => {
  const byId = new Map(list.map((d) => [d.id, d]))
  const locked = (d: SpecDecision, depth = 0): boolean => {
    const p = byId.get(d.parent)
    if (!p || depth > list.length) return false
    return p.state === 'retired' || locked(p, depth + 1) || p.optionIds[p.chosen] !== d.parentOption
  }
  return list.map((d) => {
    const l = d.state !== 'retired' && locked(d)
    return { ...d, locked: l, state: d.state === 'retired' ? 'retired' : l ? 'locked' : hasAnswer(d) ? 'decided' : 'open' }
  })
}

export const sortDecisions = (list: SpecDecision[]): SpecDecision[] =>
  [...list].sort((a, b) => Number(b.state === 'open') - Number(a.state === 'open') || a.id - b.id)

interface WireSubscription {
  id: number
  spec: string
  agent: string
  session?: string
  level: SpecSubscription['level']
  state: SpecSubscription['state']
  last_delivered_at?: string
  last_error?: string
}

const subscriptionOf = (s: WireSubscription): SpecSubscription => ({
  id: s.id,
  spec: s.spec,
  agent: s.agent,
  session: s.session ?? '',
  level: s.level,
  state: s.state,
  lastDeliveredAt: s.last_delivered_at ?? '',
  lastError: s.last_error ?? '',
})

interface WireTask {
  id: number
  spec: string
  title: string
  body: string
  kind: string
  status: SpecTaskStatus
  assignee?: string
  labels?: string[] | null
  blocked: boolean
  part_of?: string
  depends_on?: string[]
  blocked_by?: string[]
}

const taskOf = (t: WireTask): SpecTask => ({ id: t.id, spec: t.spec, title: t.title, status: t.status, assignee: t.assignee ?? '', labels: t.labels ?? [], blocked: t.blocked })

interface WireLink {
  other: { ref: string; title: string; status: string }
}

interface WireTaskView {
  task: WireTask
  blocked_by: WireLink[]
  depends_on: WireLink[]
  required_by: WireLink[]
  part_of: WireLink[]
  children: WireLink[]
}

const linkOf = (l: WireLink): SpecLink => ({ ref: l.other.ref, title: l.other.title, status: l.other.status })

const taskDetailOf = (v: WireTaskView): SpecTaskDetail => ({
  ...taskOf(v.task),
  kind: v.task.kind,
  body: v.task.body,
  blockedBy: v.blocked_by.map(linkOf),
  dependsOn: v.depends_on.map(linkOf),
  requiredBy: v.required_by.map(linkOf),
  partOf: v.part_of.map(linkOf),
  children: v.children.map(linkOf),
})

interface WireOutlineNode {
  id: number
  title: string
  body: string
  children?: WireOutlineNode[]
}

const cardOf = (n: WireOutlineNode): SpecCard => ({ id: n.id, title: n.title, body: n.body, children: (n.children ?? []).map(cardOf) })

interface WireComment {
  id: number
  body: string
  created_by: string
  created_at: string
}

const commentOf = (c: WireComment): SpecComment => ({ id: c.id, body: c.body, by: c.created_by, at: c.created_at })

const docVersionOf = (d: WireDocMeta): SpecDocVersion => ({ kind: d.kind, topic: d.topic ?? '', version: d.version, note: d.note, by: d.created_by, at: d.created_at })

const query = (entries: [string, string | undefined][]): string => {
  const q = new URLSearchParams()
  for (const [k, v] of entries) if (v) q.set(k, v)
  const s = q.toString()
  return s ? `?${s}` : ''
}

const seg = encodeURIComponent

export const specsApi: SpecsApi = {
  async listSpecs(filter = {}) {
    return (await v1.call<WireSpec[]>(`/specs${query([['status', filter.status], ['label', filter.label], ['external_ref', filter.externalRef]])}`)).map((s) => specOf(s))
  },
  async getSpecBoard(label) {
    return boardOf(await views.call<WireBoard>(`/board${query([['label', label]])}`))
  },
  async getSpecPage(name) {
    return specPageOf(await views.call<WireSpecView>(`/spec/${seg(name)}`))
  },
  getSpecGraphStyle: () => views.call<GraphStyle>('/graph-style'),
  async getSpecDoc(name, kind, version) {
    try {
      const d = await v1.call<WireDocMeta & { body: string }>(`/specs/${seg(name)}/docs/${seg(kind)}${query([['version', version ? String(version) : undefined]])}`)
      return { ...docVersionOf(d), body: d.body }
    } catch (e) {
      if (e instanceof ApiError && e.code === 'not_found') return null
      throw e
    }
  },
  async getSpecOutline(name, kind, topic) {
    return (await v1.call<WireOutlineNode[]>(`/specs/${seg(name)}/outline/${seg(kind)}${query([['topic', topic]])}`)).map(cardOf)
  },
  async listSpecApprovals(name) {
    return (await v1.call<WireApproval[]>(`/specs/${seg(name)}/approvals`)).map(approvalOf)
  },
  async approveSpec(name, input) {
    return approvalOf(await v1.post<WireApproval>(`/specs/${seg(name)}/approvals`, input))
  },
  async listSpecDecisions(name) {
    return sortDecisions((await v1.call<WireDecision[]>(`/decisions?spec=${seg(name)}`)).map(decisionOf))
  },
  async decideSpec(input) {
    return decisionOf(await v1.post<WireDecision>(`/decisions/${input.id}/decide`, { chosen: input.chosen, answer: input.answer || undefined, ask: input.ask || undefined, note: input.note || undefined }))
  },
  async listSpecSubscriptions(name) {
    return (await v1.call<WireSubscription[]>(`/subscriptions?spec=${seg(name)}`)).map(subscriptionOf)
  },
  async listSessionSubscriptions(session) {
    return (await v1.call<WireSubscription[]>('/subscriptions')).filter((s) => s.state === 'active' && s.session === session).map(subscriptionOf)
  },
  async endSpecSubscription(id) {
    await v1.post(`/subscriptions/${id}/end`)
  },
  async listSpecTasks(filter = {}) {
    const blocked = filter.blocked === undefined ? undefined : String(filter.blocked)
    return (await v1.call<WireTask[]>(`/tasks${query([['spec', filter.spec], ['status', filter.status], ['assignee', filter.assignee], ['blocked', blocked], ['label', filter.label]])}`)).map(taskOf)
  },
  async getSpecTask(id) {
    return taskDetailOf(await views.call<WireTaskView>(`/task/${id}`))
  },
  async listSpecHistory(input = {}) {
    const events = await v1.call<{ seq: number; spec: string; entity: string; kind: string; actor: string; at: string; detail?: Record<string, string> | null }[]>(
      `/history${query([['spec', input.spec], ['task', input.task ? String(input.task) : undefined], ['after', input.after ? String(input.after) : undefined], ['limit', String(HISTORY_PAGE)]])}`,
    )
    return events.map((e) => ({ seq: e.seq, spec: e.spec, entity: e.entity, kind: e.kind, actor: e.actor, at: e.at, detail: e.detail ?? {} }))
  },
  async createSpec(input) {
    return specOf(await v1.post<WireSpec>('/specs', { name: input.name, title: input.title, labels: input.labels, external_ref: input.externalRef || undefined }))
  },
  async updateSpec(name, patch) {
    return specOf(await v1.patch<WireSpec>(`/specs/${seg(name)}`, patch))
  },
  async moveSpec(name, relativeTo, position) {
    await v1.post(`/specs/${seg(name)}/move`, { relative_to: relativeTo, position })
  },
  async putSpecDoc(name, input) {
    return docVersionOf(await v1.post<WireDocMeta>(`/specs/${seg(name)}/docs/${seg(input.kind)}`, { topic: input.topic, body: input.body, note: input.note }))
  },
  async addSpecCard(name, input) {
    await v1.post(`/specs/${seg(name)}/cards`, input)
  },
  async addSpecCardTree(name, input) {
    await v1.post(`/specs/${seg(name)}/cards/tree`, input)
  },
  async updateSpecCard(name, id, patch) {
    await v1.patch(`/specs/${seg(name)}/cards/${id}`, patch)
  },
  async deleteSpecCard(name, id) {
    await v1.del(`/specs/${seg(name)}/cards/${id}`)
  },
  async moveSpecCard(name, id, place) {
    await v1.post(`/specs/${seg(name)}/cards/${id}/move`, place)
  },
  async splitSpecCard(name, id, at, title) {
    await v1.post(`/specs/${seg(name)}/cards/${id}/split`, { at, title })
  },
  async joinSpecCard(name, id) {
    await v1.post(`/specs/${seg(name)}/cards/${id}/join`)
  },
  async explodeSpecCard(name, id, splitLevel) {
    await v1.post(`/specs/${seg(name)}/cards/${id}/explode`, { split_level: splitLevel })
  },
  async importSpecOutline(name, input) {
    await v1.post(`/specs/${seg(name)}/outline/${seg(input.kind)}/import`, { topic: input.topic, markdown: input.markdown, title: input.title, split_level: input.splitLevel, replace: input.replace })
  },
  async publishSpecOutline(name, input) {
    const h = input.header
    const impl_plan = h && { goal: h.goal, architecture: h.architecture, tech_stack: h.techStack, constraints: h.constraints, review_focus: h.reviewFocus }
    return docVersionOf(await v1.post<WireDocMeta>(`/specs/${seg(name)}/outline/${seg(input.kind)}/publish`, { topic: input.topic, impl_plan, note: input.note }))
  },
  async createSpecTask(input) {
    return taskOf(await v1.post<WireTask>('/tasks', { spec: input.spec, title: input.title, body: input.body, assignee: input.assignee, labels: input.labels, part_of: input.partOf }))
  },
  async updateSpecTask(id, patch) {
    return taskOf(await v1.patch<WireTask>(`/tasks/${id}`, patch))
  },
  async createSpecTaskTree(spec, partOf, nodes) {
    await v1.post(`/specs/${seg(spec)}/tasks/tree`, { part_of: partOf, nodes })
  },
  async addSpecEdge(edge) {
    await v1.post('/edges', edge)
  },
  async removeSpecEdge(edge) {
    await v1.del(`/edges${query([['from', edge.from], ['relation', edge.relation], ['to', edge.to]])}`)
  },
  async listSpecComments(target) {
    return (await v1.call<WireComment[]>(`/comments${query([['target', target]])}`)).map(commentOf)
  },
  async addSpecComment(target, body) {
    return commentOf(await v1.post<WireComment>('/comments', { target, body }))
  },
}
