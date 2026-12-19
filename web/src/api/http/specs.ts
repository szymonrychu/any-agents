import { ApiError } from '../types'
import type { TenantList, SpecDecision, SpecDocKind, SpecProgress, SpecStatus, SpecSummary, SpecsFilter, SpecTask, SpecTaskStatus } from '../types'
import { upstreamCall } from './upstream'

export interface SpecsApi {
  listSpecs(filter?: SpecsFilter): Promise<SpecSummary[]>
  getSpec(name: string): Promise<SpecSummary>
  getSpecDoc(name: string, kind: SpecDocKind): Promise<string | null>
  listSpecTasks(name: string): Promise<SpecTask[]>
  listSpecDecisions(name: string): Promise<SpecDecision[]>
  listSpecsTenants(): Promise<TenantList>
}

const { call } = upstreamCall('/api/sdd/v1', 'sdd', 'X-Any-Sdd-Tenant')

interface WireSpec {
  name: string
  title: string
  status: SpecStatus
  labels?: string[]
  progress?: SpecProgress
  blocked?: boolean
}

const specOf = (s: WireSpec, progress = s.progress): SpecSummary => ({
  name: s.name,
  title: s.title,
  status: s.status,
  labels: s.labels ?? [],
  progress: { done: progress?.done ?? 0, total: progress?.total ?? 0, percent: progress?.percent ?? 0 },
  blocked: s.blocked ?? false,
})

interface WireDecision {
  id: number
  question: string
  options?: string[]
  recommended: number
  chosen: number
  note?: string
  replaced_by?: number
  withdrawn?: boolean
}

const decisionOf = (d: WireDecision): SpecDecision => ({
  id: d.id,
  question: d.question,
  options: d.options ?? [],
  recommended: d.recommended,
  chosen: d.chosen,
  note: d.note ?? '',
  state: d.replaced_by || d.withdrawn ? 'retired' : d.chosen < 0 ? 'open' : 'decided',
})

export const sortDecisions = (list: SpecDecision[]): SpecDecision[] =>
  [...list].sort((a, b) => Number(b.state === 'open') - Number(a.state === 'open') || a.id - b.id)

const seg = encodeURIComponent

export const specsApi: SpecsApi = {
  async listSpecs(filter = {}) {
    const q = new URLSearchParams()
    if (filter.status) q.set('status', filter.status)
    if (filter.label) q.set('label', filter.label)
    return (await call<WireSpec[]>(`/specs?${q}`)).map((s) => specOf(s))
  },
  async getSpec(name) {
    const v = await call<{ spec: WireSpec; progress: SpecProgress }>(`/specs/${seg(name)}`)
    return specOf(v.spec, v.progress)
  },
  async getSpecDoc(name, kind) {
    try {
      return (await call<{ body: string }>(`/specs/${seg(name)}/docs/${kind}`)).body
    } catch (e) {
      if (e instanceof ApiError && e.code === 'not_found') return null
      throw e
    }
  },
  async listSpecTasks(name) {
    const tasks = await call<{ id: number; title: string; status: SpecTaskStatus; assignee?: string; blocked?: boolean }[]>(`/tasks?spec=${seg(name)}`)
    return tasks.map((t) => ({ id: t.id, title: t.title, status: t.status, assignee: t.assignee ?? '', blocked: t.blocked ?? false }))
  },
  async listSpecDecisions(name) {
    return sortDecisions((await call<WireDecision[]>(`/decisions?spec=${seg(name)}`)).map(decisionOf))
  },
  listSpecsTenants: () => call<TenantList>('/tenants'),
}
