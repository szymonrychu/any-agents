import { afterEach, describe, expect, it, vi } from 'vitest'
import type { SpecDecision } from '../types'
import { boardOf, sortDecisions, specPageOf, specsApi } from './specs'
import { withLocks } from '../mock/fixtures/specs'

afterEach(() => vi.unstubAllGlobals())

describe('getSpecDoc', () => {
  it('turns a 404 into null', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{"error":"not found"}', { status: 404 })))
    await expect(specsApi.getSpecDoc('s', 'retro')).resolves.toBeNull()
  })

  it('still throws other failures', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{"error":"down"}', { status: 502 })))
    await expect(specsApi.getSpecDoc('s', 'retro')).rejects.toMatchObject({ code: 'unavailable' })
  })
})

describe('listSessionSubscriptions', () => {
  it('keeps the active subscriptions of one session', async () => {
    const wire = (id: number, spec: string, session: string, state: string) => ({ id, spec, agent: 'kagent/dev', session, level: 2, state })
    const fetchMock = vi.fn(async () => new Response(JSON.stringify([wire(1, 'a', 's1', 'active'), wire(2, 'b', 's1', 'ended'), wire(3, 'c', 's2', 'active')]), { status: 200 }))
    vi.stubGlobal('fetch', fetchMock)
    const got = await specsApi.listSessionSubscriptions('s1')
    expect(got.map((x) => x.spec)).toEqual(['a'])
    expect(String((fetchMock.mock.calls[0] as unknown[])[0])).not.toContain('spec=')
  })
})

describe('sortDecisions', () => {
  it('puts open first, then by id', () => {
    const d = (id: number, state: SpecDecision['state']): SpecDecision => ({ id, question: '', options: [], recommended: -1, chosen: -1, answer: '', infoRequest: '', note: '', state, optionIds: [], parent: 0, parentOption: 0, locked: false })
    expect(sortDecisions([d(1, 'decided'), d(3, 'open'), d(2, 'retired'), d(4, 'open')]).map((x) => x.id)).toEqual([3, 4, 1, 2])
  })
})

const spec = { id: 5, name: 'alpha', title: 'Alpha', status: 'review' as const, labels: ['queue'], external_ref: 'JIRA-7', created_by: 'me', created_at: '2026-12-01T00:00:00Z', updated_at: '2026-12-02T00:00:00Z' }

describe('spec views', () => {
  it('maps the board and spec views', () => {
    const board = boardOf({
      columns: [
        { status: 'draft', specs: [] },
        {
          status: 'review',
          specs: [
            {
              spec: { ...spec, labels: null },
              blocked: true,
              progress: { done: 1, total: 4, percent: 25, by_status: { done: 1, todo: 3 }, blocked: [] },
              actions: [{ status: 'draft', label: 'Back to draft', class: '' }],
              moves: 'draft archived approved',
            },
          ],
        },
      ],
    })
    expect(board.map((c) => c.status)).toEqual(['draft', 'review'])
    expect(board[1]!.specs[0]).toMatchObject({ name: 'alpha', labels: [], blocked: true, externalRef: 'JIRA-7', progress: { done: 1, total: 4, percent: 25 }, moves: ['draft', 'archived', 'approved'] })
    expect(board[1]!.specs[0]!.actions).toEqual([{ status: 'draft', label: 'Back to draft', class: '' }])

    const page = specPageOf({
      view: {
        spec,
        progress: { done: 1, total: 2, percent: 50, by_status: { done: 1, todo: 1 }, blocked: [] },
        blocked_by: ['S-9'],
        approval: { id: 3, spec: 'alpha', verdict: 'reject', note: 'needs more', by: 'sam', at: '2026-12-03T00:00:00Z', versions: { plan: 2 } },
      },
      docs: [
        { kind: 'plan', topic: '', meta: { spec: 'alpha', kind: 'plan', version: 2, note: 'second', created_by: 'me', created_at: '2026-12-02T00:00:00Z' } },
        { kind: 'research', topic: 'prior-art', meta: null },
      ],
      documents: [
        { kind: 'plan', topic: '', versions: [{ spec: 'alpha', kind: 'plan', version: 2, note: 'second', created_by: 'me', created_at: '2026-12-02T00:00:00Z' }] },
        { kind: 'research', topic: 'prior-art', versions: [{ spec: 'alpha', kind: 'research', topic: 'prior-art', version: 3, note: 'survey', created_by: 'me', created_at: '2026-12-02T00:00:00Z' }] },
      ],
      steps: [{ status: 'draft', class: 'past' }, { status: 'review', class: 'now' }],
      actions: [{ status: 'draft', label: 'Back to draft', class: '' }],
      open_decisions: 2,
      graph: {
        nodes: [
          { id: 'S-5', label: 'S-5 Alpha', title: 'Alpha', status: 'review', slot: 'review', class: 'review', kind: '', done: 1, total: 2, parent: true, url: '/specs/alpha' },
          { id: 'T-2', label: 'T-2 Wait', title: 'Wait', status: 'todo', slot: 'blocker', class: 'todo blocked blocker', kind: 'blocker', done: 0, total: 1, external: false, blocked_by: ['S-9'], url: '/tasks/2' },
        ],
        edges: [{ id: 'T-2>depends_on>S-9', source: 'T-2', target: 'S-9', label: 'depends_on', open: true }, { id: 'S-5>contains>T-2', source: 'S-5', target: 'T-2', label: 'contains' }],
      },
      nodes: [
        { ref: 'S-5', title: 'Alpha', status: 'review', blocked: false, done: 1, total: 2, url: '/specs/alpha' },
        { ref: 'T-2', title: 'Wait', status: 'todo', kind: 'blocker', blocked: true, done: 0, total: 1, url: '/tasks/2' },
      ],
    })
    expect(page.spec).toMatchObject({ name: 'alpha', blocked: true, progress: { done: 1, total: 2, percent: 50 } })
    expect(page.byStatus).toEqual({ done: 1, todo: 1 })
    expect(page.docs).toEqual([
      { kind: 'plan', topic: '', version: 2, note: 'second' },
      { kind: 'research', topic: 'prior-art', version: 0, note: '' },
    ])
    expect(page.documents.map((g) => `${g.kind}:${g.topic}:${g.versions.map((v) => v.version)}`)).toEqual(['plan::2', 'research:prior-art:3'])
    expect(page.approval).toMatchObject({ verdict: 'reject', by: 'sam', versions: { plan: 2 } })
    expect(page.openDecisions).toBe(2)
    expect(page.graph.nodes[1]).toMatchObject({ id: 'T-2', slot: 'blocker', classes: ['todo', 'blocked', 'blocker'], blockedBy: ['S-9'], external: false })
    expect(page.graph.edges.map((e) => [e.label, e.open])).toEqual([['depends_on', true], ['contains', false]])
    expect(page.nodes.map((n) => [n.ref, n.blockedBy])).toEqual([['S-5', []], ['T-2', ['S-9']]])
  })
})

describe('listSpecDecisions', () => {
  const serve = (rows: unknown[]) => vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(rows), { status: 200, headers: { 'content-type': 'application/json' } })))
  const base = { id: 1, question: 'q', options: ['a'], recommended: 0, chosen: -1 }

  it('maps an own answer to a decided decision', async () => {
    serve([{ ...base, answer: 'x' }])
    expect(await specsApi.listSpecDecisions('s')).toMatchObject([{ state: 'decided', answer: 'x', infoRequest: '' }])
  })

  it('maps an info request to an open decision', async () => {
    serve([{ ...base, info_request: 'which pool?' }])
    expect(await specsApi.listSpecDecisions('s')).toMatchObject([{ state: 'open', answer: '', infoRequest: 'which pool?' }])
  })
})

describe('decision tree fields', () => {
  const serve = (rows: unknown[]) => vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(rows), { status: 200, headers: { 'content-type': 'application/json' } })))
  const base = { id: 1, question: 'q', options: ['a', 'b'], recommended: 0, chosen: -1 }

  it('takes the wire state, option ids and parent', async () => {
    serve([{ ...base, id: 2, chosen: 0, state: 'locked', locked: true, option_ids: [7, 9], parent: 1, parent_option: 7 }])
    expect(await specsApi.listSpecDecisions('s')).toMatchObject([{ state: 'locked', locked: true, optionIds: [7, 9], parent: 1, parentOption: 7, chosen: 0 }])
  })

  it('falls back to its own state and index ids for an older server', async () => {
    serve([{ ...base, chosen: 1 }])
    expect(await specsApi.listSpecDecisions('s')).toMatchObject([{ state: 'decided', locked: false, optionIds: [0, 1], parent: 0 }])
  })

  it('takes a locked flag without a state as locked, its answer dormant', async () => {
    serve([{ ...base, chosen: 0, locked: true }])
    expect(await specsApi.listSpecDecisions('s')).toMatchObject([{ state: 'locked', locked: true, chosen: 0 }])
  })

  it('withLocks unlocks only the chosen option and keeps retired parents locking', () => {
    const d = (id: number, extra: Partial<SpecDecision>): SpecDecision => ({ id, question: '', options: ['a', 'b'], recommended: 0, chosen: -1, answer: '', infoRequest: '', note: '', state: 'open', optionIds: [1, 2], parent: 0, parentOption: 0, locked: false, ...extra })
    const list = [d(1, { chosen: 0, state: 'decided' }), d(2, { parent: 1, parentOption: 1 }), d(3, { parent: 1, parentOption: 2, chosen: 0 }), d(4, { parent: 3, parentOption: 1 })]
    expect(withLocks(list).map((x) => x.state)).toEqual(['decided', 'open', 'locked', 'locked'])
    expect(withLocks([{ ...list[0]!, state: 'retired' }, list[1]!]).map((x) => x.state)).toEqual(['retired', 'locked'])
  })
})

describe('decideSpec', () => {
  it('sends only the fields that are set', async () => {
    const fetchMock = vi.fn(async () => new Response('{"id":1,"question":"q","recommended":0,"chosen":-1,"answer":"x"}', { status: 200, headers: { 'content-type': 'application/json' } }))
    vi.stubGlobal('fetch', fetchMock)
    await specsApi.decideSpec({ id: 1, answer: 'x', note: 'n' })
    const init = (fetchMock.mock.calls[0] as unknown as [string, RequestInit])[1]
    expect(JSON.parse(init.body as string)).toEqual({ answer: 'x', note: 'n' })
  })
})
