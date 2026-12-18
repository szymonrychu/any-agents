import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { client } from '../generated/client.gen'
import { changesApi, changesEvents } from './changes'
import { toForgeApproval } from './forge'
import type { Approval } from '../generated'

const wire = (id: string, ref: string, kind: string) => ({
  id, session_id: 's1', approval_id: `a${id}`, run_id: '1', version: 1, repository: 'example-org/app', ref, kind, target_branch: 'main', base_sha: 'b', head_sha: `h${id}`, upstream_sha: 'b',
  force: false, lost: { count: 0, foreign: 0, commits: [] }, state: 'pending', title: 't', commits: [], files: [], warnings: [], warning_totals: [], hidden: { count: 0, places: [] }, checks: [], comments: [], viewed_paths: [],
  additions: 0, deletions: 0, created_at: '2026-12-17T10:00:00Z',
})

beforeAll(() => client.setConfig({ baseUrl: 'http://localhost' }))
afterEach(() => vi.unstubAllGlobals())

describe('held pull request calls', () => {
  it('never show as pushes of a session', async () => {
    const items = [wire('1', 'refs/heads/agent/a', 'push'), wire('2', 'forge/a2', 'forge'), wire('3', 'refs/heads/forge/not-a-call', 'push')]
    vi.stubGlobal('fetch', vi.fn(async (req: Request) => {
      const url = new URL(req.url)
      const body = url.pathname === '/api/v1/changes' ? { items, next_cursor: '' } : items.find((c) => url.pathname.endsWith(`/changes/${c.id}`))
      return new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } })
    }))
    expect((await changesApi.listPending('s1')).map((c) => c.id)).toEqual(['1', '3'])
    expect((await changesApi.getChangeSet('s1')).id).toBe('1')
    const ev = changesEvents['change.updated']!(wire('2', 'forge/a2', 'forge'), {})
    expect(ev.map((e) => e.type)).toEqual(['invalidate', 'review.update'])
    expect(changesEvents['change.updated']!(wire('1', 'refs/heads/agent/a', 'push'), {}).map((e) => e.type)).toEqual(['changeset.update', 'review.update'])
  })

  it('keep every option as it came', () => {
    const a = {
      id: 'x', kind: 'forge', state: 'pending', session_id: '', created_at: '2026-12-17T10:00:00Z', title: 't',
      forge: { action: 'merge', agent: { namespace: 'agents', name: 'helper' }, approvable: true, checks: 'passed', repository: 'example-org/app', server: 's', tool: 't', options: [{ name: 'method', value: 'squash' }, { name: 'strange', value: 'x' }] },
    } as unknown as Approval
    expect(toForgeApproval(a)).toMatchObject({ sessionId: null, options: [{ name: 'method', value: 'squash' }, { name: 'strange', value: 'x' }] })
  })
})
