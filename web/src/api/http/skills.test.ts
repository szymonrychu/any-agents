import { describe, expect, it, vi } from 'vitest'
import type { SkillSummary } from '../types'
import { mountable, proposalsOf, skillGraphOf, skillsApi, skillViewOf } from './skills'

const base: SkillSummary = { name: 'x', description: '', category: 'c', version: 1, manualOnly: false, publishedAt: '', publishedBy: '', source: null }
const ART = `harbor.example.com/skills/default/x@sha256:${'a'.repeat(64)}`

describe('mountable', () => {
  it('is true for a published skill and false without an artifact', () => {
    expect(mountable({ ...base, artifact: ART, artifactPath: 'x' })).toBe(true)
    expect(mountable(base)).toBe(false)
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

describe('proposalsOf', () => {
  const ev = (seq: number, skill: string, agent: string) => ({ seq, skill, action: 'draft_saved', actor: 'u', actor_name: 'u', agent, at: `2026-12-0${seq}T10:00:00Z`, data: null })

  it('keeps a skill whose newest event is by an agent and whose draft is unpublished', () => {
    const events = [ev(5, 'a', 'dreamer'), ev(4, 'b', 'dreamer'), ev(3, 'b', ''), ev(2, 'c', 'dreamer'), ev(1, 'a', '')]
    expect(proposalsOf(events, new Set(['a', 'b'])).map((p) => [p.skill, p.by])).toEqual([['a', 'dreamer'], ['b', 'dreamer']])
    expect(proposalsOf([ev(2, 'a', ''), ev(1, 'a', 'dreamer')], new Set(['a']))).toEqual([])
  })
})

describe('importSkills', () => {
  it('posts the any-skills import body to /repos/import', async () => {
    const fetchMock = vi.fn<typeof fetch>(async () => Response.json({ sha: 'abc', results: [] }))
    vi.stubGlobal('fetch', fetchMock)
    await skillsApi.importSkills({
      repo: 'example-org/agent-skills',
      version: 'main',
      sha: 'abc',
      category: 'ops',
      skills: [
        { path: 'skills/a', name: 'a', category: '' },
        { path: 'skills/b', name: 'b2', category: 'x' },
      ],
    })
    const [url, init] = fetchMock.mock.calls[0]!
    expect(String(url).endsWith('/repos/import')).toBe(true)
    expect(JSON.parse(String(init?.body))).toEqual({
      repo: 'example-org/agent-skills',
      version: 'main',
      sha: 'abc',
      category: 'ops',
      skills: [
        { path: 'skills/a', name: 'a', category: '' },
        { path: 'skills/b', name: 'b2', category: 'x' },
      ],
      publish: true,
    })
  })
})
