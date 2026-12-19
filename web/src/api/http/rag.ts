import type { TenantList, RagChunk, RagCollection, RagDocument, RagHit, RagLink, RagSearchInput } from '../types'
import { upstreamCall } from './upstream'

export interface RagApi {
  listCollections(): Promise<RagCollection[]>
  searchRag(input: RagSearchInput): Promise<RagHit[]>
  getRagDocument(collection: string, path: string): Promise<RagDocument>
  listRagLinks(collection: string, path: string): Promise<RagLink[]>
  getRagChunk(id: string): Promise<RagChunk>
  listRagTenants(): Promise<TenantList>
}

const { call, post } = upstreamCall('/api/rag/v1', 'rag', 'X-Any-Rag-Tenant')

const under = (collection: string, kind: 'documents' | 'links', path: string) =>
  `/collections/${encodeURIComponent(collection)}/${kind}/${path.split('/').map(encodeURIComponent).join('/')}`

interface WireChunk {
  id: string
  heading_path: string
  text: string
  start_line: number
  end_line: number
}

const chunkOf = (c: WireChunk): RagChunk => ({ id: c.id, heading: c.heading_path, text: c.text, startLine: c.start_line, endLine: c.end_line })

export const ragApi: RagApi = {
  async listCollections() {
    return (await call<{ name: string }[]>('/collections')).map((c) => ({ name: c.name }))
  },
  async searchRag(input) {
    const hits = await post<{ collection: string; path: string; score: number; snippet: string; chunk: WireChunk }[]>('/search', {
      query: input.query,
      collections: input.collections?.length ? input.collections : undefined,
      limit: input.limit,
    })
    return hits.map((h) => ({ collection: h.collection, path: h.path, score: h.score, snippet: h.snippet, chunk: chunkOf(h.chunk) }))
  },
  async getRagDocument(collection, path) {
    const d = await call<{ collection: string; path: string; version: number; updated_at: string; meta?: Record<string, string>; content?: string }>(
      `${under(collection, 'documents', path)}?content=true`,
    )
    return { collection: d.collection, path: d.path, version: d.version, updatedAt: d.updated_at, meta: d.meta ?? {}, content: d.content ?? '' }
  },
  async listRagLinks(collection, path) {
    const l = await call<{ from: { collection: string; path: string }; to: { collection: string; path: string }; relation?: string }[]>(under(collection, 'links', path))
    return l.map((x) => ({ from: { ...x.from }, to: { ...x.to }, relation: x.relation || 'relates_to' }))
  },
  async getRagChunk(id) {
    return chunkOf(await call<WireChunk>(`/chunks/${encodeURIComponent(id)}`))
  },
  listRagTenants: () => call<TenantList>('/tenants'),
}
