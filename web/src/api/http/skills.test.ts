import { describe, expect, it } from 'vitest'
import type { SkillSummary } from '../types'
import { mountable, skillGraphOf, skillViewOf } from './skills'

const base: SkillSummary = { name: 'x', description: '', category: 'c', version: 1, manualOnly: false, publishedAt: '', publishedBy: '', source: null }
const source = { repo: 'o/r', path: 'skills/x', version: 'main', sha: 'a'.repeat(40), modified: false, url: '' }

describe('mountable', () => {
  it('is true only with repo, sha and path provenance', () => {
    expect(mountable({ ...base, source })).toBe(true)
    expect(mountable(base)).toBe(false)
    expect(mountable({ ...base, source: { ...source, sha: '' } })).toBe(false)
    expect(mountable({ ...base, source: { ...source, path: '' } })).toBe(false)
    expect(mountable({ ...base, source: { ...source, repo: '' } })).toBe(false)
  })
})

describe('skills views', () => {
  it('maps the graph and skill views', () => {
    const g = skillGraphOf({
      nodes: [
        { id: 'review-diff', label: 'review-diff', category: 'review', description: 'Review a diff.', links: 2, published: true, changed: false, slot: 'cat-0' },
        { id: 'bump-chart', label: 'bump-chart', category: 'charts', description: 'Bump a chart.', links: 0, published: false, changed: true, slot: 'cat-other' },
      ],
      edges: [{ id: 'e0', source: 'review-diff', target: 'bump-chart' }],
    })
    expect(g.nodes.map((n) => `${n.id}:${n.slot}:${n.published}:${n.changed}`)).toEqual(['review-diff:cat-0:true:false', 'bump-chart:cat-other:false:true'])
    expect(g.edges).toEqual([{ id: 'e0', source: 'review-diff', target: 'bump-chart' }])
    const v = skillViewOf({
      name: 'review-diff',
      category: 'review',
      description: 'Review a diff.',
      trigger: 'when a diff needs review',
      version: 2,
      changed: true,
      mentions_out: ['bump-chart'],
      mentions_in: ['check-spec'],
      versions: [{ version: 2, note: 'tighten', by: 'ada', at: '2026-12-02T10:00:00Z', override: true }],
      history: [{ seq: 9, what: 'published', by: 'ada', at: '2026-12-02T10:00:00Z', detail: 'version 2' }],
    })
    expect(v.mentionsOut).toEqual(['bump-chart'])
    expect(v.mentionsIn).toEqual(['check-spec'])
    expect(v.versions).toEqual([{ version: 2, note: 'tighten', by: 'ada', at: '2026-12-02T10:00:00Z', override: true }])
    expect(v.history.map((e) => `${e.seq}:${e.what}:${e.by}:${e.detail}`)).toEqual(['9:published:ada:version 2'])
    expect(v.changed).toBe(true)
  })
})
