import type { GraphStyle } from '@/ui'
import type { RagJob, RagMetaField } from '../../types'

export interface RagFixtureDoc {
  collection: string
  path: string
  content: string
  meta: Record<string, string>
  internal: Record<string, string>
  front: Record<string, unknown>
  updatedAt: string
}

const doc = (collection: string, path: string, content: string, meta: Record<string, string> = {}, internal: Record<string, string> = {}, front: Record<string, unknown> = {}): RagFixtureDoc => ({
  collection,
  path,
  content,
  meta,
  internal,
  front,
  updatedAt: '2026-12-10T09:00:00Z',
})

export const RAG_COLLECTIONS = [
  { name: 'runbooks', ftsLanguage: 'english', createdAt: '2026-11-02T08:00:00Z' },
  { name: 'decisions', ftsLanguage: 'english', createdAt: '2026-11-05T08:00:00Z' },
]

export const RAG_DOCUMENTS: RagFixtureDoc[] = [
  doc('runbooks', 'queue/stuck-runs.md', '# Stuck runs\n\nWhen a run waits too long, check the **pool quota** first, then the queue limits.\n\n- Cancel the run\n- Retry it once the quota resets\n', { owner: 'platform' }, { team: 'platform' }, { title: 'Stuck runs', audience: 'on-call' }),
  doc('runbooks', 'queue/quota.md', '# Pool quota\n\nA pool stops taking runs when its quota is spent. The quota resets on a schedule.\n', { owner: 'platform' }),
  doc('runbooks', 'queue/retries.md', '# Retries\n\nA failed run is retried three times with a growing wait.\n'),
  doc('runbooks', 'queue/limits.md', '# Queue limits\n\nThe queue holds at most two hundred waiting runs.\n'),
  doc('runbooks', 'queue/alerts.md', '# Queue alerts\n\nAn alert fires when a run waits longer than ten minutes.\n'),
  doc('decisions', 'adr/0007-session-store.md', '# Session store\n\nSession usage is kept in the any-agents store, not in the cluster.\n', { status: 'accepted' }),
]

const ref = (collection: string, path: string) => ({ collection, path })

export interface RagFixtureLink {
  from: { collection: string; path: string }
  to: { collection: string; path: string }
  relation: string
  ingest: boolean
}

export const RAG_LINKS: RagFixtureLink[] = [
  { from: ref('runbooks', 'queue/stuck-runs.md'), to: ref('runbooks', 'queue/quota.md'), relation: 'relates_to', ingest: false },
  { from: ref('runbooks', 'queue/stuck-runs.md'), to: ref('runbooks', 'queue/retries.md'), relation: 'see_also', ingest: true },
  { from: ref('runbooks', 'queue/stuck-runs.md'), to: ref('runbooks', 'queue/limits.md'), relation: 'builds_on', ingest: false },
  { from: ref('runbooks', 'queue/stuck-runs.md'), to: ref('runbooks', 'queue/alerts.md'), relation: 'see_also', ingest: false },
  { from: ref('decisions', 'adr/0007-session-store.md'), to: ref('runbooks', 'queue/stuck-runs.md'), relation: 'see_also', ingest: false },
]

export const RAG_META_FIELDS: RagMetaField[] = [{ name: 'team', description: 'The owning team', pattern: '^[a-z-]+$', required: false, collections: [] }]

export const RAG_JOBS: RagJob[] = [
  { id: 'job-3', kind: 'embed_document', status: 'running', attempts: 2, lastError: 'embedding service timed out', createdAt: '2026-12-10T09:05:00Z', updatedAt: '2026-12-10T09:05:10Z' },
  { id: 'job-2', kind: 'reembed_collection', status: 'failed', attempts: 3, lastError: 'embedding service timed out', createdAt: '2026-12-10T08:40:00Z', updatedAt: '2026-12-10T08:55:00Z' },
  { id: 'job-1', kind: 'embed_document', status: 'done', attempts: 1, lastError: '', createdAt: '2026-12-10T08:00:00Z', updatedAt: '2026-12-10T08:00:05Z' },
]

const slotRoles = ['primary', 'secondary', 'tertiary', 'error', 'primary-container', 'secondary-container', 'tertiary-container', 'error-container']

export const RAG_GRAPH_STYLE: GraphStyle = {
  layout: { name: 'fcose', quality: 'default', randomize: true, animate: false, packComponents: true, tile: true, nodeRepulsion: 20000, idealEdgeLength: 90, edgeElasticity: 0.4, gravity: 0.3, numIter: 2500, padding: 24 },
  slots: {
    query: { fill: 'error', border: 'surface' },
    ...Object.fromEntries(slotRoles.map((role, i) => [`c${i}`, { fill: role, border: 'surface' }])),
  },
  selectors: [
    { selector: 'node', style: { shape: 'ellipse', width: 'mapData(degree, 0, 20, 10, 36)', height: 'mapData(degree, 0, 20, 10, 36)', 'border-width': 1, color: 'on-surface', 'text-outline-color': 'surface', 'text-outline-width': 2, 'text-valign': 'bottom' } },
    { selector: 'node[kind = "query"]', style: { shape: 'diamond', width: 26, height: 26 } },
    { selector: 'edge', style: { width: 1, 'line-color': 'outline-variant', 'target-arrow-color': 'outline-variant', 'target-arrow-shape': 'triangle', 'curve-style': 'bezier', opacity: 0.55 } },
    { selector: 'edge[?dashed]', style: { 'line-style': 'dashed' } },
    { selector: 'edge[kind = "query"]', style: { 'line-style': 'dotted', 'target-arrow-shape': 'none' } },
    { selector: 'edge[kind = "similar"]', style: { 'line-color': 'tertiary', 'target-arrow-shape': 'none', opacity: 0.3 } },
  ],
}
