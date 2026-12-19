import type { GraphStyle } from '@/ui'
import type {
  RagCollection,
  RagCollectionInput,
  RagLinkInput,
  RagMetaChange,
  RagUpload,
  RagDocument,
  RagGraph,
  RagGraphEdge,
  RagGraphInput,
  RagGraphNode,
  RagHit,
  RagJob,
  RagJobsInput,
  RagMetaField,
  RagMetaInput,
  RagMetaPage,
  RagRelated,
  RagSearchInput,
  RagSpan,
  RagVia,
  TenantList,
} from '../types'
import { upstreamCall } from './upstream'

export interface RagApi {
  listCollections(): Promise<RagCollection[]>
  searchRag(input: RagSearchInput): Promise<RagHit[]>
  getRagDocument(collection: string, path: string, chunk?: string): Promise<RagDocument>
  getRagGraph(input: RagGraphInput): Promise<RagGraph>
  getRagGraphStyle(): Promise<GraphStyle>
  listRagMetaFields(): Promise<RagMetaField[]>
  findRagByMeta(input: RagMetaInput): Promise<RagMetaPage>
  listRagJobs(input?: RagJobsInput): Promise<RagJob[]>
  getRagJob(id: string): Promise<RagJob>
  listRagTenants(): Promise<TenantList>
  createRagCollection(input: RagCollectionInput): Promise<RagCollection>
  deleteRagCollection(name: string): Promise<void>
  uploadRagDocuments(collection: string, files: File[]): Promise<RagUpload>
  setRagMeta(collection: string, path: string, change: RagMetaChange): Promise<void>
  linkRagDocuments(input: RagLinkInput): Promise<void>
  unlinkRagDocuments(input: RagLinkInput): Promise<void>
  deleteRagDocument(collection: string, path: string): Promise<void>
}

const views = upstreamCall('/api/rag/views', 'rag', 'X-Any-Rag-Tenant')
const v1 = upstreamCall('/api/rag/v1', 'rag', 'X-Any-Rag-Tenant')

const encoded = (path: string) => path.split('/').map(encodeURIComponent).join('/')

interface WireRelated {
  relation: string
  out: boolean
  ingest: boolean
  collection: string
  path: string
  foreign: boolean
}

const relatedOf = (r: WireRelated): RagRelated => ({
  relation: r.relation,
  out: r.out,
  ingest: r.ingest,
  collection: r.collection,
  path: r.path,
  foreign: r.foreign,
})

interface WireChunk {
  id: string
  heading_path: string
  text: string
  start_line: number
  end_line: number
}

interface WireHit {
  collection: string
  path: string
  chunk_id: string
  heading_path: string
  score: number
  snippet: string
  highlights: RagSpan[]
  via: { methods: string[]; relation?: string; seed?: string }
  related: WireRelated[]
  more: WireRelated[]
}

const viaOf = (v: WireHit['via']): RagVia => ({ methods: v.methods, relation: v.relation ?? '', seed: v.seed ?? '' })

export const hitOf = (h: WireHit): RagHit => ({
  collection: h.collection,
  path: h.path,
  chunkId: h.chunk_id,
  heading: h.heading_path,
  score: h.score,
  snippet: h.snippet,
  highlights: h.highlights.map((s) => ({ start: s.start, end: s.end })),
  via: viaOf(h.via),
  related: h.related.map(relatedOf),
  more: h.more.map(relatedOf),
})

export interface WireDocument {
  collection: string
  path: string
  status: string
  deleted: boolean
  version: number
  size_bytes: number
  updated_at: string
  read_groups: string[]
  write_groups: string[]
  front_matter?: Record<string, unknown>
  meta?: Record<string, string>
  lines: { n: number; text: string; hit: boolean; first?: boolean }[]
  range?: RagSpan
  chunk?: WireChunk
  out: WireRelated[]
  in: WireRelated[]
  similar: { collection: string; path: string; score: number }[]
}

export const documentOf = (d: WireDocument): RagDocument => ({
  collection: d.collection,
  path: d.path,
  status: d.status,
  deleted: d.deleted,
  version: d.version,
  sizeBytes: d.size_bytes,
  updatedAt: d.updated_at,
  readGroups: d.read_groups,
  writeGroups: d.write_groups,
  frontMatter: d.front_matter ?? {},
  meta: d.meta ?? {},
  lines: d.lines.map((l) => ({ n: l.n, text: l.text, hit: l.hit, first: l.first ?? false })),
  range: d.range ? { start: d.range.start, end: d.range.end } : null,
  chunk: d.chunk ? { id: d.chunk.id, heading: d.chunk.heading_path, text: d.chunk.text, startLine: d.chunk.start_line, endLine: d.chunk.end_line } : null,
  out: d.out.map(relatedOf),
  in: d.in.map(relatedOf),
  similar: d.similar.map((s) => ({ collection: s.collection, path: s.path, score: s.score })),
})

interface WireGraph {
  nodes: { id: string; label: string; kind: RagGraphNode['kind']; collection?: string; path?: string; degree: number; slot: string }[]
  edges: { id: string; source: string; target: string; label: string; kind: RagGraphEdge['kind']; dashed?: boolean; score?: number }[]
  layout: { mode: RagGraph['mode'] }
}

export const graphOf = (g: WireGraph): RagGraph => ({
  mode: g.layout.mode,
  nodes: g.nodes.map((n) => ({ id: n.id, label: n.label, kind: n.kind, collection: n.collection ?? '', path: n.path ?? '', degree: n.degree, slot: n.slot })),
  edges: g.edges.map((e) => ({ id: e.id, source: e.source, target: e.target, label: e.label, kind: e.kind, dashed: e.dashed ?? false, score: e.score ?? 0 })),
})

const params = (entries: [string, string | undefined][]): string => {
  const q = new URLSearchParams()
  for (const [k, v] of entries) if (v) q.append(k, v)
  const s = q.toString()
  return s ? `?${s}` : ''
}

export const ragApi: RagApi = {
  async listCollections() {
    const cols = await v1.call<{ name: string; fts_language: string; created_at: string }[]>('/collections')
    return cols.map((c) => ({ name: c.name, ftsLanguage: c.fts_language, createdAt: c.created_at }))
  },
  async searchRag(input) {
    const res = await views.post<{ hits: WireHit[] }>('/search', {
      query: input.query,
      collections: input.collections?.length ? input.collections : undefined,
      methods: input.methods?.length ? input.methods : undefined,
      limit: input.limit,
    })
    return res.hits.map(hitOf)
  },
  async getRagDocument(collection, path, chunk) {
    return documentOf(await views.call<WireDocument>(`/document/${encodeURIComponent(collection)}/${encoded(path)}${params([['chunk', chunk]])}`))
  },
  async getRagGraph(input) {
    const q = params([
      ['collection', input.collection],
      ['limit', String(input.limit)],
      ['q', input.query],
      ...(input.methods ?? []).map((m): [string, string] => ['method', m]),
    ])
    return graphOf(await views.call<WireGraph>(`/graph${q}`))
  },
  getRagGraphStyle: () => views.call<GraphStyle>('/graph-style'),
  async listRagMetaFields() {
    const fields = await v1.call<{ name: string; description?: string; pattern?: string; required?: boolean; collections?: string[] }[]>('/meta/fields')
    return fields.map((f) => ({ name: f.name, description: f.description ?? '', pattern: f.pattern ?? '', required: f.required ?? false, collections: f.collections ?? [] }))
  },
  async findRagByMeta(input) {
    const value = input.value ? `/${encoded(input.value)}` : ''
    const page = await v1.call<{ documents: { collection: string; path: string }[]; next_cursor?: string }>(
      `/meta/${input.scope}/${encodeURIComponent(input.key)}${value}${params([['cursor', input.cursor]])}`,
    )
    return { documents: page.documents.map((d) => ({ collection: d.collection, path: d.path })), nextCursor: page.next_cursor ?? '' }
  },
  async listRagJobs(input = {}) {
    const jobs = await v1.call<WireJob[]>(`/jobs${params([['status', input.status], ['kind', input.kind]])}`)
    return jobs.map(jobOf)
  },
  async getRagJob(id) {
    return jobOf(await v1.call<WireJob>(`/jobs/${encodeURIComponent(id)}`))
  },
  listRagTenants: () => v1.call<TenantList>('/tenants'),
  async createRagCollection(input) {
    const c = await v1.post<{ name: string; fts_language: string; created_at: string }>('/collections', { name: input.name, embedder: input.embedder, fts_language: input.ftsLanguage || undefined })
    return { name: c.name, ftsLanguage: c.fts_language, createdAt: c.created_at }
  },
  async deleteRagCollection(name) {
    await v1.del(`/collections/${encodeURIComponent(name)}`)
  },
  async uploadRagDocuments(collection, files) {
    const body = new FormData()
    for (const f of files) body.append('file', f, f.name)
    const res = await v1.form<{ job_ids: string[] }>(`/collections/${encodeURIComponent(collection)}/documents`, body)
    return { jobIds: res.job_ids }
  },
  async setRagMeta(collection, path, change) {
    await v1.patch(`/collections/${encodeURIComponent(collection)}/documents/${encoded(path)}`, { set: change.set, unset: change.unset })
  },
  async linkRagDocuments(input) {
    await v1.post('/links', { from: input.from, to: input.to, relation: input.relation })
  },
  async unlinkRagDocuments(input) {
    const q = params([['from', `${input.from.collection}/${input.from.path}`], ['to', `${input.to.collection}/${input.to.path}`], ['relation', input.relation]])
    await v1.del(`/links${q}`)
  },
  async deleteRagDocument(collection, path) {
    await v1.del(`/collections/${encodeURIComponent(collection)}/documents/${encoded(path)}`)
  },
}

interface WireJob {
  id: string
  kind: string
  status: RagJob['status']
  attempts: number
  last_error?: string
  created_at: string
  updated_at: string
}

const jobOf = (j: WireJob): RagJob => ({ id: j.id, kind: j.kind, status: j.status, attempts: j.attempts, lastError: j.last_error ?? '', createdAt: j.created_at, updatedAt: j.updated_at })
