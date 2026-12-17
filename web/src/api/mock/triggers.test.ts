import { describe, expect, it } from 'vitest'
import type { StreamHandlers } from '../client'
import { isApiError, type ServerEvent } from '../types'
import { MockBackend } from './backend'

const mk = () => new MockBackend({ scenario: 'busy', frozen: true, latency: 0 })
const noop: StreamHandlers = { onOpen() {}, onEvent() {}, onReset() {}, onClose() {}, onSession() {}, onError() {} }

async function fails<T>(p: Promise<T>) {
  try {
    await p
  } catch (e) {
    if (isApiError(e)) return e
    throw e
  }
  throw new Error('expected an ApiError')
}

describe('webhooks and schedules of the mock', () => {
  it('refuses a write made from an old version with 409 and the current object, and tells the stream of a change from outside', async () => {
    const b = mk()
    const events: ServerEvent[] = []
    b.transport.connect(null, { ...noop, onEvent: (e) => events.push(e) })
    await new Promise((r) => setTimeout(r, 5))
    const w = await b.api.getWebhook('github')
    b.editTriggerOutside('webhook', 'github', { enabled: false })
    expect(events.at(-1)).toMatchObject({ type: 'webhook.upsert', actor: { kind: 'mcp' } })
    const err = await fails(b.api.putWebhook('github', { spec: w.spec, version: w.version }))
    expect(err.code).toBe('conflict')
    expect((err.current as typeof w).enabled).toBe(false)
  })

  it('refuses a write to an object that git manages', async () => {
    const b = mk()
    const w = await b.api.getWebhook('gitlab')
    expect(w.managedBy.writable).toBe(false)
    expect((await fails(b.api.putWebhook('gitlab', { spec: w.spec, version: w.version }))).code).toBe('read_only')
  })

  it('tests a delivery without starting anything', async () => {
    const b = mk()
    const before = (await b.api.listDeliveries('github')).length
    const r = await b.api.testWebhook('github', 'pull_request', { action: 'opened', number: 3, repository: { full_name: 'example-owner/app-a' } })
    expect(r).toMatchObject({ matched: true, rule: 'reviewer' })
    expect(r.prompt).toContain('example-owner/app-a')
    expect((await b.api.listDeliveries('github')).length).toBe(before)
  })

  it('runs a schedule now and pauses it', async () => {
    const b = mk()
    const run = await b.api.runScheduleNow('weekly-drift')
    expect((await b.api.getSession(run.sessionId!)).startedBy.kind).toBe('schedule')
    const s = await b.api.setSchedulePaused('weekly-rotation', true)
    expect(s.paused).toBe(true)
    expect(s.nextRuns).toEqual([])
  })
})
