import { describe, expect, it } from 'vitest'
import type { SkillSummary } from '../types'
import { mountable, sameEntry, skillEntry, skillGraphOf, skillViewOf } from './skills'

const base: SkillSummary = { name: 'x', description: '', category: 'c', version: 1, manualOnly: false, publishedAt: '', publishedBy: '', source: null }
const ART = `harbor.example.com/skills/default/x@sha256:${'a'.repeat(64)}`

describe('skillEntry', () => {
  it('mounts the artifact of a published skill', () => {
    expect(skillEntry({ ...base, artifact: ART, artifactPath: 'x' })).toEqual({ name: 'x', source: { oci: ART, path: 'x' } })
    expect(mountable({ ...base, artifact: ART, artifactPath: 'x' })).toBe(true)
  })

  it('mounts the artifact of a modified import, not GitHub', () => {
    const source = { repo: 'o/r', path: 'skills/x', version: 'main', sha: 'b'.repeat(40), modified: true, url: '' }
    expect(skillEntry({ ...base, source, artifact: ART, artifactPath: 'x' })).toEqual({ name: 'x', source: { oci: ART, path: 'x' } })
  })

  it('gives null for a skill without an artifact', () => {
    const source = { repo: 'o/r', path: 'skills/x', version: 'main', sha: 'b'.repeat(40), modified: false, url: '' }
    expect(skillEntry({ ...base, source })).toBeNull()
    expect(mountable(base)).toBe(false)
  })

  it('sameEntry compares name, oci ref and path', () => {
    const e = { name: 'x', source: { oci: ART, path: 'x' } }
    expect(sameEntry({ name: 'x', source: { oci: ART, path: 'x' } }, e)).toBe(true)
    expect(sameEntry({ name: 'x', source: { oci: ART.replace('a', 'b'), path: 'x' } }, e)).toBe(false)
    expect(sameEntry({ name: 'x', source: { oci: ART, path: 'y' } }, e)).toBe(false)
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
