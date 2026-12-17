import { describe as suite, expect, it } from 'vitest'
import { DEFAULT_BUILDER, describe, describeCron, fromCron, toCron } from './builder'
import type { Builder } from './builder'

const b = (patch: Partial<Builder>): Builder => ({ ...DEFAULT_BUILDER, ...patch })

suite('builder to cron', () => {
  it.each([
    [b({ kind: 'daily', hour: 6, minute: 30 }), '30 6 * * *'],
    [b({ kind: 'weekdays', hour: 7, minute: 30 }), '30 7 * * 1-5'],
    [b({ kind: 'weekly', hour: 6, minute: 0, days: [1] }), '0 6 * * 1'],
    [b({ kind: 'weekly', hour: 6, minute: 0, days: [4, 1, 1] }), '0 6 * * 1,4'],
    [b({ kind: 'monthly', hour: 8, minute: 15, dom: 3 }), '15 8 3 * *'],
    [b({ kind: 'hours', minute: 10, every: 4 }), '10 */4 * * *'],
  ])('%j makes %s', (builder, cron) => {
    expect(toCron(builder)).toBe(cron)
  })
})

suite('cron to builder', () => {
  it.each(['30 6 * * *', '30 7 * * 1-5', '0 6 * * 1', '0 6 * * 1,4', '0 6 * * 0,6', '15 8 3 * *', '10 */4 * * *', '0 */1 * * *'])('%s round trips', (cron) => {
    const parsed = fromCron(cron)
    expect(parsed).not.toBeNull()
    expect(toCron(parsed!)).toBe(cron)
  })

  it('reads Sunday as 7 and as 0', () => {
    expect(fromCron('0 6 * * 7')?.days).toEqual([0])
  })

  it('all seven days read back as every day', () => {
    expect(fromCron('0 6 * * 0,1,2,3,4,5,6')?.kind).toBe('daily')
  })

  it.each(['0 6 * 1 *', '0 6,18 * * *', '0 6 1,15 * *', '0 6 * * 1-3', '0 */5 * * *', '0 6 * * 5#2', 'not a cron', '0 6 * *', '0 25 * * *'])(
    '%s stays text',
    (cron) => {
      expect(fromCron(cron)).toBeNull()
      expect(describeCron(cron)).toBeNull()
    },
  )

  it('minute steps have no builder fields but still read in words', () => {
    expect(fromCron('*/30 * * * *')).toBeNull()
    expect(describeCron('*/30 * * * *')).toBe('Every 30 minutes')
  })
})

suite('describe', () => {
  it('uses plain words', () => {
    expect(describeCron('30 6 * * *')).toBe('Every day at 06:30')
    expect(describeCron('30 7 * * 1-5')).toBe('Weekdays at 07:30')
    expect(describeCron('0 6 * * 1')).toBe('Every Monday at 06:00')
    expect(describeCron('0 6 * * 4,1')).toBe('Every Monday and Thursday at 06:00')
    expect(describeCron('0 6 * * 6,0,3')).toBe('Every Wednesday, Saturday and Sunday at 06:00')
    expect(describeCron('15 8 1 * *')).toBe('On the 1st of every month at 08:15')
    expect(describeCron('15 8 22 * *')).toBe('On the 22nd of every month at 08:15')
    expect(describeCron('15 8 11 * *')).toBe('On the 11th of every month at 08:15')
    expect(describeCron('10 */4 * * *')).toBe('Every 4 hours, 10 minutes past')
    expect(describe({ ...DEFAULT_BUILDER, kind: 'hours', every: 1, minute: 0 })).toBe('Every hour, 00 minutes past')
  })
})
