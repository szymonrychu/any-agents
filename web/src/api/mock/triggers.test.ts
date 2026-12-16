import { describe, expect, it } from 'vitest'
import type { StreamHandlers } from '../client'
import { isApiError, type ServerEvent } from '../types'
import { MockBackend } from './backend'

const mk = () => new MockBackend({ scenario: 'busy', frozen: true, latency: 0 })

async function fails<T>(p: Promise<T>) {
  try {
    await p
  } catch (e) {
    if (isApiError(e)) return e
    throw e
  }
  throw new Error('expected an ApiError')
}

const hookInput = (w: Awaited<ReturnType<ReturnType<typeof mk>['api']['getWebhook']>>) => ({
  name: w.name, signature: w.signature, enabled: w.enabled, agent: w.agent, prompt: w.prompt, maxRunsPerDay: w.maxRunsPerDay,
})

const noop: StreamHandlers = { onOpen() {}, onEvent() {}, onReset() {}, onClose() {}, onSession() {}, onError() {} }

describe('versions of webhooks and schedules', () => {
  it('counts every change of a webhook and names who made it', async () => {
    const b = mk()
    const w = await b.api.getWebhook('wh-github')
    expect(w.version).toBe(1)
    const on = await b.api.setWebhookEnabled('wh-github', false)
    expect(on.version).toBe(2)
    expect(on.changedBy).toMatchObject({ kind: 'person' })
    const upd = await b.api.updateWebhook('wh-github', { ...hookInput(on), maxRunsPerDay: 9, baseVersion: 2 })
    expect(upd.version).toBe(3)
    expect(upd).not.toHaveProperty('baseVersion')
  })

  it('refuses an update made from an old version with 409 and the current webhook', async () => {
    const b = mk()
    const w = await b.api.getWebhook('wh-gitlab')
    b.editTriggerOutside('webhook', 'wh-gitlab', { maxRunsPerDay: 2 })
    const err = await fails(b.api.updateWebhook('wh-gitlab', { ...hookInput(w), baseVersion: w.version }))
    expect(err.code).toBe('conflict')
    expect(err.status).toBe(409)
    const current = err.current as typeof w
    expect(current.maxRunsPerDay).toBe(2)
    expect(current.changedBy).toMatchObject({ kind: 'mcp', name: 'helper session' })
    // without a base version the update overwrites
    expect((await b.api.updateWebhook('wh-gitlab', hookInput(w))).maxRunsPerDay).toBe(w.maxRunsPerDay)
  })

  it('does the same for schedules and tells the stream', async () => {
    const b = mk()
    const events: ServerEvent[] = []
    b.transport.connect(null, { ...noop, onEvent: (e) => events.push(e) })
    await new Promise((r) => setTimeout(r, 5))
    const s = await b.api.getSchedule('sc-rotation')
    b.editTriggerOutside('schedule', 'sc-rotation', { cron: '0 7 * * 1' }, 'helper session')
    expect(events.at(-1)).toMatchObject({ type: 'schedule.upsert', actor: { kind: 'mcp' } })
    const input = { name: s.name, cron: s.cron, timezone: s.timezone, enabled: s.enabled, agent: s.agent, prompt: s.prompt, maxConcurrent: s.maxConcurrent }
    const err = await fails(b.api.updateSchedule('sc-rotation', { ...input, baseVersion: s.version }))
    expect(err.code).toBe('conflict')
    expect((err.current as typeof s).cron).toBe('0 7 * * 1')
  })

  it('can change something without telling the stream, so the page learns of it from a 409', async () => {
    const b = mk()
    const events: ServerEvent[] = []
    b.transport.connect(null, { ...noop, onEvent: (e) => events.push(e) })
    await new Promise((r) => setTimeout(r, 5))
    const before = events.length
    b.editTriggerOutside('webhook', 'wh-alerts', { maxRunsPerDay: 1 }, 'helper session', false)
    expect(events.length).toBe(before)
    expect((await b.api.getWebhook('wh-alerts')).version).toBe(2)
  })
})
