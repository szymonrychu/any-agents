import { describe, expect, it } from 'vitest'
import { documentOf } from './rag'

describe('rag views', () => {
  it('maps the document view', () => {
    const d = documentOf({
      collection: 'runbooks',
      path: 'queue/stuck-runs.md',
      status: 'ready',
      deleted: false,
      version: 3,
      size_bytes: 120,
      updated_at: '2026-12-10T09:00:00Z',
      read_groups: ['ops'],
      write_groups: ['ops-admin'],
      meta: { owner: 'platform' },
      lines: [
        { n: 1, text: '# Stuck runs', hit: false },
        { n: 2, text: 'Check the pool quota first.', hit: true, first: true },
      ],
      range: { start: 2, end: 2 },
      chunk: { id: 'c1', heading_path: 'Stuck runs', text: 'Check the pool quota first.', start_line: 2, end_line: 2 },
      out: [{ relation: 'relates_to', out: true, ingest: false, collection: 'runbooks', path: 'queue/quota.md', foreign: false }],
      in: [{ relation: 'see_also', out: false, ingest: false, collection: 'decisions', path: 'adr/0007.md', foreign: true }],
      similar: [{ collection: 'runbooks', path: 'queue/quota.md', score: 0.8 }],
    })
    expect(d.lines).toEqual([
      { n: 1, text: '# Stuck runs', hit: false, first: false },
      { n: 2, text: 'Check the pool quota first.', hit: true, first: true },
    ])
    expect(d.range).toEqual({ start: 2, end: 2 })
    expect(d.sizeBytes).toBe(120)
    expect(d.writeGroups).toEqual(['ops-admin'])
    expect(d.out.map((r) => `${r.relation}:${r.path}`)).toEqual(['relates_to:queue/quota.md'])
    expect(d.in.map((r) => `${r.relation}:${r.foreign}`)).toEqual(['see_also:true'])
  })
})
