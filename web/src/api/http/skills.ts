import type { GraphStyle } from '@/ui'
import type {
  DeletedSkill,
  RepoImport,
  RepoImportInput,
  RepoScan,
  RepoScanInput,
  SkillCard,
  SkillCardInput,
  SkillCardPatch,
  SkillCardPlace,
  SkillCategory,
  SkillClosureEntry,
  SkillChanges,
  SkillCreateInput,
  SkillDetail,
  SkillDraft,
  SkillFileInput,
  SkillPublishInput,
  SkillSettingsInput,
  SkillEvent,
  SkillGraph,
  SkillProposal,
  SkillProvenance,
  SkillTool,
  SkillSummary,
  SkillsFilter,
  SkillsHome,
  SkillView,
  TemplateSkillsInput,
  TemplateSkillsResult,
} from '../types'
import { templateSkillsAdd } from '../generated'
import { ok } from './core'
import { upstreamCall } from './upstream'

export interface SkillsApi {
  listSkillCategories(): Promise<SkillCategory[]>
  listSkills(filter?: SkillsFilter): Promise<SkillSummary[]>
  getSkillsHome(filter?: SkillsFilter): Promise<SkillsHome>
  getSkill(name: string, version?: number): Promise<SkillDetail>
  getSkillFile(name: string, path: string, version?: number): Promise<string>
  getSkillView(name: string): Promise<SkillView>
  getSkillsClosure(names: string[]): Promise<SkillClosureEntry[]>
  addTemplateSkills(input: TemplateSkillsInput): Promise<TemplateSkillsResult>
  listSkillProposals(): Promise<SkillProposal[]>
  listSkillTools(): Promise<SkillTool[]>
  getSkillsGraph(drafts: boolean): Promise<SkillGraph>
  getSkillsGraphStyle(): Promise<GraphStyle>
  getSkillsRoles(): Promise<string[]>
  listSkillsHistory(before?: number): Promise<SkillEvent[]>
  listDeletedSkills(): Promise<DeletedSkill[]>
  scanSkillRepo(input: RepoScanInput): Promise<RepoScan>
  importSkills(input: RepoImportInput): Promise<RepoImport>
  createSkill(input: SkillCreateInput): Promise<void>
  getSkillDraft(name: string): Promise<SkillDraft>
  addSkillCard(name: string, input: SkillCardInput): Promise<void>
  addSkillCardTree(name: string, parent: number, nodes: SkillCardNode[]): Promise<void>
  updateSkillCard(id: number, patch: SkillCardPatch): Promise<void>
  deleteSkillCard(id: number, rev: number): Promise<void>
  moveSkillCard(id: number, place: SkillCardPlace): Promise<void>
  splitSkillCard(id: number, rev: number, offset: number, title: string): Promise<void>
  joinSkillCard(id: number, rev: number): Promise<void>
  explodeSkillCard(id: number, rev: number): Promise<void>
  updateSkill(name: string, patch: SkillSettingsInput): Promise<void>
  importSkillOutline(name: string, markdown: string, draftRev: number): Promise<void>
  putSkillFile(name: string, input: SkillFileInput): Promise<void>
  deleteSkillFile(name: string, path: string, draftRev: number): Promise<void>
  getSkillChanges(name: string): Promise<SkillChanges>
  publishSkill(name: string, input: SkillPublishInput): Promise<void>
  restoreSkillVersion(name: string, version: number, draftRev: number): Promise<void>
  deleteSkill(name: string, rev: number): Promise<void>
  undeleteSkill(id: number, name: string, category: string): Promise<void>
  createSkillCategory(name: string): Promise<void>
  renameSkillCategory(name: string, to: string, rev: number): Promise<void>
  deleteSkillCategory(name: string, rev: number): Promise<void>
}

export interface SkillCardNode {
  title: string
  body: string
  children: SkillCardNode[]
}

const { call, text, post, patch, put, del } = upstreamCall('/api/skills/v1', 'skills', 'X-Any-Skills-Tenant')
const views = upstreamCall('/api/skills/views', 'skills', 'X-Any-Skills-Tenant')

export const SKILLS_HISTORY_PAGE = 20

const encoded = (path: string) => path.split('/').map(encodeURIComponent).join('/')

interface WireSource {
  repo: string
  path: string
  version: string
  sha: string
  modified: boolean
  url: string
}

interface WireSummary {
  name: string
  description: string
  category: string
  version: number
  manual_only: boolean
  published_at?: string
  published_by?: string
  source?: WireSource | null
  artifact?: string
  artifact_path?: string
}

const sourceOf = (s?: WireSource | null): SkillProvenance | null =>
  s ? { repo: s.repo, path: s.path, version: s.version, sha: s.sha, modified: s.modified, url: s.url } : null

const summaryOf = (s: WireSummary): SkillSummary => ({
  name: s.name,
  description: s.description,
  category: s.category,
  version: s.version,
  manualOnly: s.manual_only,
  publishedAt: s.published_at ?? '',
  publishedBy: s.published_by ?? '',
  source: sourceOf(s.source),
  artifact: s.artifact,
  artifactPath: s.artifact_path,
})

interface WireEvent {
  seq: number
  skill?: string
  what: string
  by: string
  at: string
  detail: string
}

const eventOf = (e: WireEvent): SkillEvent => ({ seq: e.seq, skill: e.skill ?? '', what: e.what, by: e.by, at: e.at, detail: e.detail })

interface WireView {
  name: string
  category: string
  description: string
  trigger: string
  version: number
  changed: boolean
  mentions_out: string[]
  mentions_in: string[]
  versions: SkillView['versions']
  history: WireEvent[]
}

export const skillViewOf = (v: WireView): SkillView => ({
  name: v.name,
  category: v.category,
  description: v.description,
  trigger: v.trigger,
  version: v.version,
  changed: v.changed,
  mentionsOut: v.mentions_out,
  mentionsIn: v.mentions_in,
  versions: v.versions.map((x) => ({ version: x.version, note: x.note, by: x.by, at: x.at, override: x.override })),
  history: v.history.map(eventOf),
})

export const skillGraphOf = (g: SkillGraph): SkillGraph => ({
  nodes: g.nodes.map((n) => ({ id: n.id, label: n.label, category: n.category, description: n.description, links: n.links, published: n.published, changed: n.changed, slot: n.slot })),
  edges: g.edges.map((e) => ({ id: e.id, source: e.source, target: e.target })),
})

interface WireV1Event {
  seq: number
  skill: string
  action: string
  actor: string
  actor_name: string
  agent: string
  at: string
  data: Record<string, unknown> | null
}

const v1EventOf = (e: WireV1Event): SkillEvent => ({
  seq: e.seq,
  skill: e.skill,
  what: e.action.replaceAll('_', ' '),
  by: `${e.actor_name || e.actor}${e.agent ? ` (${e.agent})` : ''}`,
  at: e.at,
  detail: Object.entries(e.data ?? {}).filter(([, v]) => typeof v === 'string' || typeof v === 'number').map(([k, v]) => `${k} ${v}`).join(', '),
})

interface WireCard {
  id: number
  parent: number
  rev: number
  title: string
  body: string
}

const cardTree = (flat: WireCard[]): SkillCard[] => {
  const nodes = new Map(flat.map((c) => [c.id, { id: c.id, rev: c.rev, title: c.title, body: c.body, children: [] as SkillCard[] }]))
  const roots: SkillCard[] = []
  for (const c of flat) (nodes.get(c.parent)?.children ?? roots).push(nodes.get(c.id)!)
  return roots
}

export const proposalsOf = (events: WireV1Event[], drafts: Set<string>): SkillProposal[] => {
  const seen = new Set<string>()
  const out: SkillProposal[] = []
  for (const e of events) {
    if (seen.has(e.skill)) continue
    seen.add(e.skill)
    if (e.agent && drafts.has(e.skill)) out.push({ skill: e.skill, by: e.agent, at: e.at })
  }
  return out
}

const seg = encodeURIComponent

export const mountable = (s: SkillSummary): boolean => !!s.artifact && !!s.artifactPath

export const skillsApi: SkillsApi = {
  listSkillCategories: () => call<SkillCategory[]>('/categories'),
  async listSkills(filter = {}) {
    const q = new URLSearchParams()
    if (filter.q) {
      q.set('q', filter.q)
      q.set('limit', '50')
    } else if (filter.category) q.set('category', filter.category)
    const qs = q.toString()
    return (await call<WireSummary[]>(`/skills${qs ? `?${qs}` : ''}`)).map(summaryOf)
  },
  async getSkillsHome(filter = {}) {
    const q = new URLSearchParams()
    if (filter.q) q.set('q', filter.q)
    else if (filter.category) q.set('category', filter.category)
    const qs = q.toString()
    const h = await views.call<{ groups: { category: SkillCategory; skills: WireSummary[] }[]; found: WireSummary[]; latest: WireSummary[]; deleted?: number }>(`/home${qs ? `?${qs}` : ''}`)
    return {
      groups: h.groups.map((g) => ({ category: { name: g.category.name, skills: g.category.skills, rev: g.category.rev }, skills: g.skills.map(summaryOf) })),
      found: h.found.map(summaryOf),
      latest: h.latest.map(summaryOf),
      deleted: h.deleted ?? null,
    }
  },
  async getSkill(name, version) {
    const d = await call<WireSummary & { markdown: string; files: { path: string; size: number }[] }>(`/skills/${encodeURIComponent(name)}${version ? `?version=${version}` : ''}`)
    return { ...summaryOf(d), markdown: d.markdown, files: d.files.map((f) => ({ path: f.path, size: f.size })) }
  },
  getSkillFile: (name, path, version) => text(`/skills/${encodeURIComponent(name)}/files/${encoded(path)}${version ? `?version=${version}` : ''}`),
  async getSkillView(name) {
    return skillViewOf(await views.call<WireView>(`/skill/${encodeURIComponent(name)}`))
  },
  async getSkillsClosure(names) {
    const q = new URLSearchParams(names.map((n) => ['skill', n]))
    const c = await call<{ skills: { name: string; category: string; version: number; artifact?: string; artifact_path?: string; requested: boolean; required_by: string[]; tools: string[] }[] }>(`/closure?${q}`)
    return c.skills.map((s) => ({ name: s.name, category: s.category, version: s.version, artifact: s.artifact ?? '', artifactPath: s.artifact_path ?? '', requested: s.requested, requiredBy: s.required_by, tools: s.tools }))
  },
  async addTemplateSkills(input) {
    const { data } = await templateSkillsAdd({ ...ok, body: { kind: input.kind, name: input.name, skills: input.skills, ...(input.resourceVersion ? { resource_version: input.resourceVersion } : {}) } })
    return { added: data.added.map((a) => ({ name: a.name, requiredBy: a.required_by })), already: data.already, unboundTools: data.unbound_tools }
  },
  async listSkillProposals() {
    const [events, graph] = await Promise.all([call<WireV1Event[]>('/history?limit=100'), views.call<SkillGraph>('/graph?drafts=true')])
    return proposalsOf(events, new Set(graph.nodes.filter((n) => n.changed || !n.published).map((n) => n.id)))
  },
  async listSkillTools() {
    const tools = await call<{ id: number; server: string; name: string; description: string; gone_at?: string; used_by: string[] }[]>('/tools')
    return tools.map((t) => ({ id: t.id, server: t.server, name: t.name, description: t.description, gone: !!t.gone_at, usedBy: t.used_by }))
  },
  async getSkillsGraph(drafts) {
    return skillGraphOf(await views.call<SkillGraph>(`/graph${drafts ? '?drafts=true' : ''}`))
  },
  getSkillsGraphStyle: () => views.call<GraphStyle>('/graph-style'),
  async getSkillsRoles() {
    return (await call<{ roles: string[] }>('/whoami')).roles
  },
  async listSkillsHistory(before) {
    const q = new URLSearchParams({ limit: String(SKILLS_HISTORY_PAGE) })
    if (before) q.set('before', String(before))
    return (await call<WireV1Event[]>(`/history?${q}`)).map(v1EventOf)
  },
  async listDeletedSkills() {
    const d = await call<{ id: number; name: string; category: string; version: number; deleted_at: string; by: string }[]>('/deleted')
    return d.map((x) => ({ id: x.id, name: x.name, category: x.category, version: x.version, deletedAt: x.deleted_at, by: x.by }))
  },
  scanSkillRepo: (input) => post<RepoScan>('/repos/scan', input),
  importSkills: (input) => post<RepoImport>('/repos/import', { ...input, publish: true }),
  async createSkill(input) {
    await post('/skills', input)
  },
  async getSkillDraft(name) {
    const d = await call<{ rev: number; draft_rev: number; cards: WireCard[]; files: SkillDraft['files'] }>(`/skills/${seg(name)}/draft`)
    return { rev: d.rev, draftRev: d.draft_rev, cards: cardTree(d.cards), files: d.files.map((f) => ({ path: f.path, size: f.size, executable: f.executable })) }
  },
  async addSkillCard(name, input) {
    await post(`/skills/${seg(name)}/cards`, input)
  },
  async addSkillCardTree(name, parent, nodes) {
    await post(`/skills/${seg(name)}/cards/tree`, { parent, nodes })
  },
  async updateSkillCard(id, p) {
    await patch(`/cards/${id}`, p)
  },
  async deleteSkillCard(id, rev) {
    await del(`/cards/${id}?rev=${rev}`)
  },
  async moveSkillCard(id, place) {
    await post(`/cards/${id}/move`, place)
  },
  async splitSkillCard(id, rev, offset, title) {
    await post(`/cards/${id}/split`, { rev, offset, title })
  },
  async joinSkillCard(id, rev) {
    await post(`/cards/${id}/join`, { rev })
  },
  async explodeSkillCard(id, rev) {
    await post(`/cards/${id}/explode`, { rev })
  },
  async updateSkill(name, p) {
    await patch(`/skills/${seg(name)}`, p)
  },
  async importSkillOutline(name, markdown, draftRev) {
    await put(`/skills/${seg(name)}/draft/outline`, { file_name: 'SKILL.md', markdown, draft_rev: draftRev })
  },
  async putSkillFile(name, input) {
    await put(`/skills/${seg(name)}/draft/files/${encoded(input.path)}?draft_rev=${input.draftRev}&executable=${input.executable}`, { raw: input.file, type: 'application/octet-stream' })
  },
  async deleteSkillFile(name, path, draftRev) {
    await del(`/skills/${seg(name)}/draft/files/${encoded(path)}?draft_rev=${draftRev}`)
  },
  getSkillChanges: (name) => call<SkillChanges>(`/skills/${seg(name)}/draft/changes`),
  async publishSkill(name, input) {
    await post(`/skills/${seg(name)}/publish`, { draft_rev: input.draftRev, note: input.note, override: input.override })
  },
  async restoreSkillVersion(name, version, draftRev) {
    await post(`/skills/${seg(name)}/restore`, { version, draft_rev: draftRev })
  },
  async deleteSkill(name, rev) {
    await del(`/skills/${seg(name)}?rev=${rev}`)
  },
  async undeleteSkill(id, name, category) {
    await post(`/deleted/${id}/restore`, { name, category })
  },
  async createSkillCategory(name) {
    await post('/categories', { name })
  },
  async renameSkillCategory(name, to, rev) {
    await patch(`/categories/${seg(name)}`, { name: to, rev })
  },
  async deleteSkillCategory(name, rev) {
    await del(`/categories/${seg(name)}?rev=${rev}`)
  },
}
