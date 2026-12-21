import { describe, expect, it } from 'vitest'
import type { StreamHandlers } from '../client'
import { isApiError, type ChangeSet, type ServerEvent, type TranscriptItem } from '../types'
import { MockBackend } from './backend'
import type { SCENARIOS } from './world'

const mk = (scenario: (typeof SCENARIOS)[number] = 'busy', extra: Record<string, unknown> = {}) =>
  new MockBackend({ scenario, frozen: true, latency: 0, ...extra })

async function fails<T>(p: Promise<T>) {
  try {
    await p
  } catch (e) {
    if (isApiError(e)) return e
    throw e
  }
  throw new Error('expected an ApiError')
}

const noop: StreamHandlers = { onOpen() {}, onEvent() {}, onReset() {}, onClose() {}, onSession() {}, onError() {} }

describe('scenarios', () => {
  it('busy is the default shape of a busy homelab', async () => {
    const b = mk()
    const sessions = await b.api.listSessions()
    expect(sessions).toHaveLength(11)
    expect(sessions.filter((s) => s.parentId).length).toBeGreaterThanOrEqual(3)
    const d = await b.api.getDashboard()
    expect(d.attention.map((a) => a.kind).sort()).toEqual(['answer_question', 'approve_push', 'failed_run', 'failed_trigger'])
    const since = d.attention.map((a) => a.since)
    expect(since).toEqual([...since].sort())
    expect(d.queue.waiting).toBe(3)
    expect(d.queue.reason).toMatch(/slots are busy/)
    expect(d.health.some((h) => h.state !== 'ok')).toBe(true)
  })

  it('calm needs nothing from the person', async () => {
    const b = mk('calm')
    const d = await b.api.getDashboard()
    expect(d.attention).toHaveLength(0)
    expect(d.counts.needs_you ?? 0).toBe(0)
    expect(d.counts.failed ?? 0).toBe(0)
    expect(d.health.every((h) => h.state === 'ok')).toBe(true)
  })

  it('past sessions page by cursor, newest first, and hide archived unless asked', async () => {
    const b = mk()
    const base = (await b.api.listSessions())[0]!
    const at = (i: number) => new Date(Date.UTC(2026, 0, 1, 0, i)).toISOString()
    for (let i = 0; i < 55; i++) {
      b.core.world.sessions.push({ ...base, id: `p${i}`, parentId: null, state: 'done', archived: i === 54, updatedAt: at(i) })
    }
    const first = await b.api.listPastSessions({ archived: false })
    expect(first.sessions).toHaveLength(50)
    expect(first.sessions.every((s) => !s.parentId && !s.archived)).toBe(true)
    const times = first.sessions.map((s) => s.updatedAt)
    expect(times).toEqual([...times].sort().reverse())
    expect(first.nextCursor).not.toBe('')
    const second = await b.api.listPastSessions({ archived: false, cursor: first.nextCursor })
    expect(second.nextCursor).toBe('')
    expect(new Set([...first.sessions, ...second.sessions].map((s) => s.id)).size).toBe(first.sessions.length + second.sessions.length)
    const all = await b.api.listPastSessions({ archived: true })
    expect(all.sessions.map((s) => s.id)).toContain('p54')
  })

  it('empty has no sessions, triggers or objects, but the kinds exist', async () => {
    const b = mk('empty')
    expect(await b.api.listSessions()).toEqual([])
    expect(await b.api.listWebhooks()).toEqual([])
    expect(await b.api.listSchedules()).toEqual([])
    const kinds = await b.api.listConfigKinds()
    expect(kinds.length).toBeGreaterThanOrEqual(6)
    for (const k of kinds.filter((x) => x.id !== 'secrets')) expect(await b.api.listConfigObjects(k.id)).toEqual([])
  })

  it('long has very long names, Polish text and a transcript of 2,000 items', async () => {
    const b = mk('long')
    const sessions = await b.api.listSessions()
    expect(sessions.some((s) => s.title.length > 120)).toBe(true)
    expect(sessions.some((s) => /[ąęłńśźż]/.test(s.title))).toBe(true)
    expect(b.core.world.transcripts.get('s-history')).toHaveLength(2000)
  })

  it('errors fails every area, and each can be switched off', async () => {
    const b = mk('errors')
    expect((await fails(b.api.getDashboard())).code).toBe('unavailable')
    expect((await fails(b.api.listWebhooks())).retryable).toBe(true)
    b.setFailing([])
    expect((await b.api.getDashboard()).queue.limit).toBe(3)
  })

  it('offline loses the connection: calls fail and streams break', async () => {
    const b = mk('offline')
    const errors: string[] = []
    const c = b.transport.connect(null, { ...noop, onOpen: () => errors.push('open'), onError: (r) => errors.push(r) })
    await new Promise((r) => setTimeout(r, 5))
    b.setOffline(true)
    expect((await fails(b.api.listSessions())).code).toBe('offline')
    expect(errors).toEqual(['open', 'network'])
    c.close()
    b.setOffline(false)
    expect(await b.api.listSessions()).toHaveLength(11)
  })

  it('the offline scenario starts the loss after 2 seconds', async () => {
    const { vi } = await import('vitest')
    vi.useFakeTimers()
    const b = new MockBackend({ scenario: 'offline', latency: 0 })
    b.start()
    expect(b.core.offline).toBe(false)
    vi.advanceTimersByTime(2100)
    expect(b.core.offline).toBe(true)
    b.stop()
    vi.useRealTimers()
  })
})

describe('offline with a frozen clock', () => {
  it('still loses the connection after 2 seconds', async () => {
    const { vi } = await import('vitest')
    vi.useFakeTimers()
    const b = new MockBackend({ scenario: 'offline', frozen: true, latency: 0 })
    b.start()
    expect(b.core.offline).toBe(false)
    vi.advanceTimersByTime(2100)
    expect(b.core.offline).toBe(true)
    b.stop()
    vi.useRealTimers()
  })
})

describe('fixtures', () => {
  it('has one waiting change set of 6 files, a question, a failed session and long transcript', async () => {
    const b = mk()
    const cs = await b.api.getChangeSet('s-registry')
    expect(cs.repository).toBe('example-org/deploy')
    expect(cs.files).toHaveLength(6)
    const sessions = await b.api.listSessions()
    expect(sessions.filter((s) => s.state === 'failed')).toHaveLength(1)
    expect(sessions.filter((s) => s.waitingFor === 'answer_question')).toHaveLength(1)
    const all: TranscriptItem[] = []
    let cursor: string | undefined
    for (let i = 0; i < 10; i++) {
      const page = await b.api.getTranscript('s-registry', { before: cursor, limit: 20 })
      all.unshift(...page.items)
      if (!page.olderCursor) break
      cursor = page.olderCursor
    }
    expect(all.length).toBeGreaterThanOrEqual(60)
    expect(new Set(all.map((i) => i.id)).size).toBe(all.length)
    expect((await b.api.listWebhooks())).toHaveLength(4)
    expect((await b.api.listSchedules())).toHaveLength(4)
    expect((await b.api.listSchedules()).some((s) => s.lastRun?.state === 'failed')).toBe(true)
  })

  it('no lorem ipsum and no secret value anywhere', () => {
    const b = mk()
    const text = JSON.stringify([...b.core.world.transcripts.values()]) + JSON.stringify([...b.core.world.config.values()])
    expect(text.toLowerCase()).not.toContain('lorem')
    expect(text).not.toMatch(/(sk-ant|ghp_|glpat-|-----BEGIN)/)
  })

  it('has no em dash or arrow characters', () => {
    const b = mk('long')
    const text = JSON.stringify([...b.core.world.transcripts.values()]) + JSON.stringify(b.core.world.sessions)
    expect(text).not.toMatch(/[—–→←‘’“”·]/)
  })
})

describe('approval and review', () => {
  it('a new push is a new change: the old one is superseded and refuses a decision with the new one', async () => {
    const b = mk()
    const seen = await b.api.getChangeSet('s-registry')
    b.sim.addCommit('s-registry', 'git')
    expect((await b.api.getChange(seen.id)).state).toBe('superseded')
    const e = await fails(b.api.approveChangeSet(seen.id, { headSha: seen.headSha, version: seen.version }))
    expect(e.code).toBe('conflict')
    expect(e.status).toBe(409)
    expect((e.current as ChangeSet).state).toBe('superseded')
    const now = await b.api.getChangeSet('s-registry')
    expect(now.id).not.toBe(seen.id)
    expect(now.version).toBe(seen.version + 1)
    expect((await b.api.getPendingChange(seen))?.id).toBe(now.id)
    expect((await b.api.getDashboard()).attention.some((a) => a.kind === 'approve_push')).toBe(true)
  })

  it('two pending changes on two branches are decided each with its own head', async () => {
    const b = mk()
    const first = await b.api.getChangeSet('s-registry')
    const second = b.sim.addBranchChange('s-registry', 'other')!
    expect((await b.api.listPending('s-registry')).map((c) => c.id).sort()).toEqual([first.id, second.id].sort())
    expect(await b.api.getPendingChange(first)).toBeNull()
    expect((await fails(b.api.approveChangeSet(second.id, { headSha: first.headSha, version: second.version }))).code).toBe('conflict')
    expect((await b.api.approveChangeSet(second.id, { headSha: second.headSha, version: second.version })).state).toBe('pushed')
    expect((await b.api.getChange(first.id)).state).toBe('pending')
    expect((await b.api.approveChangeSet(first.id, { headSha: first.headSha, version: first.version })).state).toBe('pushed')
  })

  it('the old change keeps its own files', async () => {
    const b = mk()
    const seen = await b.api.getChangeSet('s-registry')
    const path = 'docs/runbooks/registry-robot-rotation.md'
    const before = await b.api.getFilePatch(seen.id, path)
    b.sim.addCommit('s-registry', 'git')
    const now = await b.api.getChangeSet('s-registry')
    expect((await b.api.getFilePatch(seen.id, path)).diff).toBe(before.diff)
    expect((await b.api.getFilePatch(now.id, path)).diff).not.toBe(before.diff)
  })

  it('approve with the current head pushes, ends the session and resolves the item', async () => {
    const b = mk()
    const events: ServerEvent[] = []
    b.transport.connect(null, { ...noop, onEvent: (e) => events.push(e) })
    await new Promise((r) => setTimeout(r, 2))
    const cs = await b.api.getChangeSet('s-registry')
    const out = await b.api.approveChangeSet(cs.id, { headSha: cs.headSha, version: cs.version })
    expect(out.state).toBe('pushed')
    expect((await b.api.getSession('s-registry')).state).toBe('done')
    expect((await b.api.getDashboard()).attention.some((a) => a.kind === 'approve_push')).toBe(false)
    expect(events.map((e) => e.type)).toContain('attention.resolved')
    expect(events.every((e) => e.actor.kind)).toBe(true)
    expect((await fails(b.api.approveChangeSet(cs.id, { headSha: cs.headSha, version: cs.version }))).code).toBe('conflict')
  })

  it('send back with comments makes the agent work again and the next push is a new change', async () => {
    const b = mk()
    const cs = await b.api.getChangeSet('s-registry')
    await b.api.addReviewComment(cs.id, { path: 'docs/runbooks/registry-robot-rotation.md', side: 'new', line: 3, body: 'Say which job.', headSha: cs.headSha })
    const out = await b.api.sendBackChangeSet(cs.id, { headSha: cs.headSha, version: cs.version, note: 'Check the runbook wording.' })
    expect(out.state).toBe('rejected')
    expect((await b.api.getSession('s-registry')).state).toBe('working')
    expect((await b.api.getReview(cs.id)).comments).toHaveLength(1)
    for (let i = 0; i < 30; i++) b.tick()
    const after = await b.api.getChangeSet('s-registry')
    expect(after.id).not.toBe(cs.id)
    expect(after.headSha).not.toBe(cs.headSha)
    expect(after.commits.length).toBe(cs.commits.length + 1)
    expect(after.state).toBe('pending')
    expect((await b.api.getSession('s-registry')).state).toBe('needs_you')
    expect((await b.api.getChange(cs.id)).state).toBe('rejected')
  })

  it('viewed files are kept per change, comments are refused on a superseded one', async () => {
    const b = mk()
    const cs = await b.api.getChangeSet('s-registry')
    await b.api.setFileViewed(cs.id, cs.files[0]!.path, cs.headSha, true)
    expect((await b.api.getReview(cs.id)).viewed).toHaveLength(1)
    await b.api.setFileViewed(cs.id, cs.files[0]!.path, cs.headSha, false)
    expect((await b.api.getReview(cs.id)).viewed).toHaveLength(0)
    await b.api.setFileViewed(cs.id, cs.files[0]!.path, cs.headSha, true)
    b.sim.addCommit('s-registry', 'git')
    const now = await b.api.getChangeSet('s-registry')
    expect((await b.api.getReview(now.id)).viewed).toHaveLength(0)
    const e = await fails(b.api.addReviewComment(cs.id, { path: cs.files[0]!.path, side: 'new', line: 1, body: 'x', headSha: cs.headSha }))
    expect(e.code).toBe('conflict')
  })

  it('serves a unified diff per file and full text on demand', async () => {
    const b = mk()
    const cs = await b.api.getChangeSet('s-registry')
    const p = await b.api.getFilePatch(cs.id, cs.files[0]!.path)
    expect(p.diff).toContain('@@')
    const t = await b.api.getFileText(cs.id, cs.files[0]!.path, 'old')
    expect(t.text).toContain('robotAccounts')
  })
})

describe('sessions', () => {
  it('answers a question: the session works again and the item is gone', async () => {
    const b = mk()
    const item = b.core.world.transcripts.get('s-4k')!.find((i) => i.kind === 'question')!
    if (item.kind !== 'question') throw new Error('fixture')
    await b.api.answerQuestion(item.approvalId, [{ questionId: item.questions[0]!.id, values: ['Keep all originals'] }])
    expect((await b.api.getSession('s-4k')).state).toBe('working')
    expect((await b.api.getDashboard()).attention.some((a) => a.kind === 'answer_question')).toBe(false)
    expect((await fails(b.api.answerQuestion(item.approvalId, [{ questionId: item.questions[0]!.id, values: ['x'] }]))).code).toBe('conflict')
  })

  it('stop takes the children with it and says how many', async () => {
    const b = mk()
    const r = await b.api.stopSession('s-history')
    expect(r.session.state).toBe('stopped')
    expect(r.stoppedChildren).toBe(1)
    expect((await b.api.getSession('s-history-tests')).state).toBe('stopped')
    expect((await b.api.getSession('s-history-np')).state).toBe('done')
  })

  it('a message while working is read after this step, and a repeat key is not sent twice', async () => {
    const b = mk()
    const a = await b.api.sendMessage('s-history', { text: 'Use 100 as the limit.', idempotencyKey: 'k1' })
    expect(a.delivery).toBe('queued')
    const again = await b.api.sendMessage('s-history', { text: 'Use 100 as the limit.', idempotencyKey: 'k1' })
    expect(again).toEqual(a)
    const items = b.core.world.transcripts.get('s-history')!
    expect(items.filter((i) => i.kind === 'person_message' && i.text === 'Use 100 as the limit.')).toHaveLength(1)
    expect((await b.api.sendMessage('s-renovate', { text: 'hi', idempotencyKey: 'k2' })).delivery).toBe('queued')
  })

  it('starts a session that waits when the slots are full, and the queue advances later', async () => {
    const b = mk()
    const s = await b.api.startSession({ agent: 'researcher', prompt: 'List the nodes that are not Ready.' })
    expect(s.state).toBe('queued')
    await b.api.stopSession('s-history')
    await b.api.stopSession('s-mr42')
    await b.api.stopSession('s-drift')
    for (let i = 0; i < 6; i++) b.tick()
    expect((await b.api.getSession(s.id)).state).toBe('working')
    expect((await fails(b.api.startSession({ agent: 'nobody', prompt: 'x' }))).code).toBe('validation')
  })

  it('streams agent text in small pieces and finishes tool calls', async () => {
    const b = mk()
    const events: ServerEvent[] = []
    b.transport.connect(null, { ...noop, onEvent: (e) => events.push(e) })
    await new Promise((r) => setTimeout(r, 2))
    for (let i = 0; i < 80; i++) b.tick()
    const pieces = events.filter((e) => e.type === 'transcript.text')
    expect(pieces.length).toBeGreaterThan(3)
    expect(pieces.every((e) => e.type === 'transcript.text' && e.append.length <= 14)).toBe(true)
    expect(events.some((e) => e.type === 'transcript.update' && e.item.kind === 'tool_call' && e.item.state === 'done')).toBe(true)
    const ids = events.map((e) => e.id)
    expect(ids).toEqual([...ids].sort((a, c) => a - c))
    expect(new Set(ids).size).toBe(ids.length)
  })

  it('resumes the stream after a given event id, and asks for a resync when it is too old', async () => {
    const b = mk()
    for (let i = 0; i < 40; i++) b.tick()
    const last = b.core.lastEventId
    expect(last).toBeGreaterThan(5)
    const got: ServerEvent[] = []
    b.transport.connect(String(last - 3), { ...noop, onEvent: (e) => got.push(e) })
    await new Promise((r) => setTimeout(r, 2))
    expect(got.map((e) => e.id)).toEqual([last - 2, last - 1, last])
    const old: string[] = []
    b.core.log.splice(0, b.core.log.length - 2)
    b.transport.connect('1', { ...noop, onReset: () => old.push('reset') })
    await new Promise((r) => setTimeout(r, 2))
    expect(old).toEqual(['reset'])
  })
})

describe('determinism and the frozen clock', () => {
  it('same seed gives the same world after the same ticks', () => {
    const run = () => {
      const b = mk('busy', { seed: 11 })
      for (let i = 0; i < 120; i++) b.tick()
      return JSON.stringify([b.core.world.sessions, [...b.core.world.transcripts.entries()], b.core.log.map((e) => e.type)])
    }
    expect(run()).toBe(run())
  })

  it('a different seed moves differently', () => {
    const run = (seed: number) => {
      const b = mk('busy', { seed })
      for (let i = 0; i < 60; i++) b.tick()
      return JSON.stringify([...b.core.world.transcripts.entries()])
    }
    expect(run(1)).not.toBe(run(2))
  })

  it('frozen does not start the timer and keeps the time still', async () => {
    const b = mk()
    b.start()
    const t = b.core.now()
    await new Promise((r) => setTimeout(r, 20))
    expect(b.core.now()).toBe(t)
    expect(b.core.log).toHaveLength(0)
  })
})

describe('settings objects', () => {
  const llama = 'llama-local'
  const ns = 'kagent'
  it('lists kinds by section with their schema and the real objects', async () => {
    const b = mk()
    const kinds = await b.api.listConfigKinds()
    expect(kinds.map((k) => k.id)).toEqual(expect.arrayContaining(['agents', 'modelconfigs', 'matrixrooms', 'secrets']))
    expect(kinds.find((k) => k.id === 'modelconfigs')?.section).toBe('models')
    expect(Object.keys((await b.api.getConfigSchema('modelconfigs')).spec.properties ?? {}).length).toBeGreaterThan(0)
    const obj = await b.api.getConfigObject('harnesses', 'kagent', 'claude-code')
    expect(obj.usedBy.map((u) => u.name)).toContain('implementor')
  })

  it('saves with the resourceVersion and conflicts when it moved', async () => {
    const b = mk()
    const o = await b.api.getConfigObject('modelconfigs', ns, llama)
    const yaml = o.yaml.replace('maxTokens: 2048', 'maxTokens: 3000')
    const saved = await b.api.saveConfigObject('modelconfigs', ns, llama, { yaml, resourceVersion: o.resourceVersion })
    if (!saved.ok) throw new Error('not saved')
    expect(saved.object.resourceVersion).not.toBe(o.resourceVersion)
    expect((saved.object.object.spec as { openAI: { maxTokens: number } }).openAI.maxTokens).toBe(3000)
    expect(saved.object.yaml).toBe(yaml)
    const e = await fails(b.api.saveConfigObject('modelconfigs', ns, llama, { yaml, resourceVersion: o.resourceVersion }))
    expect(e.code).toBe('conflict')
    expect((e.current as { resourceVersion: string }).resourceVersion).toBe(saved.object.resourceVersion)
  })

  it('a dry run returns field errors with paths and stores nothing', async () => {
    const b = mk()
    const o = await b.api.getConfigObject('modelconfigs', ns, llama)
    const bad = o.yaml.replace('provider: OpenAI', 'provider: Nope').replace('maxTokens: 2048', 'maxTokens: many')
    const r = await b.api.saveConfigObject('modelconfigs', ns, llama, { yaml: bad, resourceVersion: o.resourceVersion, dryRun: true })
    expect(r.ok).toBe(false)
    expect(r.fieldErrors.map((f) => f.path).sort()).toEqual(['spec.openAI.maxTokens', 'spec.provider'])
    const same = await b.api.getConfigObject('modelconfigs', ns, llama)
    expect(same.resourceVersion).toBe(o.resourceVersion)
    const real = await b.api.saveConfigObject('modelconfigs', ns, llama, { yaml: bad, resourceVersion: o.resourceVersion })
    expect(real.ok).toBe(false)
  })

  it('refuses to edit what git or helm manage, and a broken YAML is a validation error', async () => {
    const b = mk()
    const g = await b.api.getConfigObject('agents', ns, 'implementor')
    expect((await fails(b.api.saveConfigObject('agents', ns, 'implementor', { yaml: g.yaml, resourceVersion: g.resourceVersion }))).code).toBe('read_only')
    const o = await b.api.getConfigObject('modelconfigs', ns, llama)
    expect((await fails(b.api.saveConfigObject('modelconfigs', ns, llama, { yaml: 'a: [', resourceVersion: o.resourceVersion }))).code).toBe('validation')
  })

  it('copy as new makes a console-managed object', async () => {
    const b = mk()
    const o = await b.api.getConfigObject('agents', ns, 'implementor')
    const dup = await b.api.createConfigObject('agents', ns, 'implementor-copy', o.yaml.replace('name: implementor', 'name: implementor-copy'))
    if (!dup.ok) throw new Error('not created')
    expect(dup.object.managedBy.source).toBe('console')
    expect((await b.api.listConfigObjects('agents')).map((x) => x.name)).toContain('implementor-copy')
    expect((await b.api.createConfigObject('agents', ns, 'implementor', o.yaml)).ok).toBe(false)
  })

  it('says who changed an object, also for an edit made over MCP', async () => {
    const b = mk()
    const o = await b.api.getConfigObject('modelconfigs', ns, llama)
    expect(o.changedBy).toBeUndefined()
    b.editConfigOutside('ModelConfig', llama, (y) => y.replace('maxTokens: 2048', 'maxTokens: 1024'))
    const after = await b.api.getConfigObject('modelconfigs', ns, llama)
    expect(after.changedBy).toMatchObject({ kind: 'mcp', name: 'helper session' })
    expect(after.yaml).toContain('maxTokens: 1024')
    expect(after.resourceVersion).not.toBe(o.resourceVersion)
    const saved = await b.api.saveConfigObject('modelconfigs', ns, llama, { yaml: after.yaml.replace('1024', '512'), resourceVersion: after.resourceVersion })
    if (!saved.ok) throw new Error('not saved')
    expect(saved.object.changedBy?.kind).toBe('person')
  })

  it('deletes a console-managed object and refuses git-managed ones', async () => {
    const b = mk()
    expect((await fails(b.api.deleteConfigObject('agents', ns, 'implementor'))).code).toBe('read_only')
    await b.api.deleteConfigObject('modelconfigs', ns, llama)
    expect((await b.api.listConfigObjects('modelconfigs')).map((x) => x.name)).not.toContain(llama)
    expect((await fails(b.api.getConfigObject('modelconfigs', ns, llama))).code).toBe('not_found')
  })
})

describe('the URL picks the mock', () => {
  it('reads scenario, clock and seed, and keeps one instance per URL', async () => {
    const { getMockBackend, optionsFromSearch, resetMockBackend } = await import('./backend')
    expect(optionsFromSearch('?scenario=calm&clock=frozen&seed=5')).toEqual({ scenario: 'calm', frozen: true, seed: 5 })
    expect(optionsFromSearch('?scenario=nonsense').scenario).toBe('busy')
    expect(optionsFromSearch('').frozen).toBe(false)
    resetMockBackend()
    const a = getMockBackend('?scenario=calm&clock=frozen')
    expect(getMockBackend('?scenario=calm&clock=frozen')).toBe(a)
    await a.api.stopSession('s-history')
    expect(getMockBackend('?scenario=calm&clock=frozen').core.world.sessions.find((s) => s.id === 's-history')?.state).toBe('stopped')
    const e = getMockBackend('?scenario=empty&clock=frozen')
    expect(e).not.toBe(a)
    expect(e.scenario).toBe('empty')
    resetMockBackend()
  })
})
