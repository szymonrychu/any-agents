import type { RagDocument, RagLink } from '../../types'

const doc = (collection: string, path: string, content: string, meta: Record<string, string> = {}): RagDocument => ({
  collection,
  path,
  version: 1,
  updatedAt: '2026-12-10T09:00:00Z',
  meta,
  content,
})

export const RAG_COLLECTIONS = ['runbooks', 'decisions']

export const RAG_DOCUMENTS: RagDocument[] = [
  doc('runbooks', 'queue/stuck-runs.md', '# Stuck runs\n\nWhen a run waits too long, check the **pool quota** first, then the queue limits.\n\n- Cancel the run\n- Retry it once the quota resets\n', { owner: 'platform' }),
  doc('runbooks', 'queue/quota.md', '# Pool quota\n\nA pool stops taking runs when its quota is spent. The quota resets on a schedule.\n'),
  doc('decisions', 'adr/0007-session-store.md', '# Session store\n\nSession usage is kept in the any-agents store, not in the cluster.\n', { status: 'accepted' }),
]

export const RAG_LINKS: RagLink[] = [
  { from: { collection: 'runbooks', path: 'queue/stuck-runs.md' }, to: { collection: 'runbooks', path: 'queue/quota.md' }, relation: 'relates_to' },
  { from: { collection: 'decisions', path: 'adr/0007-session-store.md' }, to: { collection: 'runbooks', path: 'queue/stuck-runs.md' }, relation: 'see_also' },
]
