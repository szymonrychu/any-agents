import { describe, expect, it } from 'vitest'
import { isValidTimeZone, nextRuns, offsetAt, parseCron, zonedToInstant } from './cron'

const at = (iso: string) => Date.parse(iso)
const iso = (ms: number) => new Date(ms).toISOString()

describe('parseCron', () => {
  it('reads numbers, lists, ranges, steps and names', () => {
    const r = parseCron('*/15 6-8 1,15 jan-mar mon-fri')
    expect(r.ok).toBe(true)
    if (!r.ok) return
    expect(r.fields.minutes).toEqual([0, 15, 30, 45])
    expect(r.fields.hours).toEqual([6, 7, 8])
    expect(r.fields.doms).toEqual([1, 15])
    expect(r.fields.months).toEqual([1, 2, 3])
    expect(r.fields.dows).toEqual([1, 2, 3, 4, 5])
  })

  it('takes 7 as Sunday and 5/10 as a step from 5', () => {
    const r = parseCron('5/20 * * * 7')
    expect(r.ok && r.fields.dows).toEqual([0])
    expect(r.ok && r.fields.minutes).toEqual([5, 25, 45])
  })

  it('says what is wrong in a sentence', () => {
    expect(parseCron('0 6 * *')).toMatchObject({ ok: false })
    expect(parseCron('61 6 * * *')).toMatchObject({ ok: false, error: expect.stringContaining('minute') })
    expect(parseCron('0 6 * * funday')).toMatchObject({ ok: false })
    expect(parseCron('0 9-6 * * *')).toMatchObject({ ok: false, error: expect.stringContaining('backwards') })
  })
})

describe('time zones', () => {
  it('knows the offset of a zone, with and without daylight saving', () => {
    expect(offsetAt(at('2026-12-16T12:00:00Z'), 'Europe/Berlin')).toBe(3_600_000)
    expect(offsetAt(at('2026-07-16T12:00:00Z'), 'Europe/Berlin')).toBe(7_200_000)
    expect(offsetAt(at('2026-07-16T12:00:00Z'), 'UTC')).toBe(0)
    expect(offsetAt(at('2026-07-16T12:00:00Z'), 'America/New_York')).toBe(-4 * 3_600_000)
  })

  it('rejects unknown zones', () => {
    expect(isValidTimeZone('Europe/Berlin')).toBe(true)
    expect(isValidTimeZone('Mars/Olympus')).toBe(false)
  })
})

describe('nextRuns', () => {
  it('gives the next three runs of a daily cron in the zone', () => {
    const runs = nextRuns('30 6 * * *', 'Europe/Berlin', at('2026-12-16T12:00:00Z'))
    expect(runs.map(iso)).toEqual(['2026-12-17T05:30:00.000Z', '2026-12-18T05:30:00.000Z', '2026-12-19T05:30:00.000Z'])
  })

  it('does not give the run that is happening right now', () => {
    expect(nextRuns('0 12 * * *', 'UTC', at('2026-12-16T12:00:00Z'), 1).map(iso)).toEqual(['2026-12-17T12:00:00.000Z'])
  })

  it('weekdays skip the weekend', () => {
    // 2026-12-18 is a Friday
    const runs = nextRuns('30 7 * * 1-5', 'UTC', at('2026-12-18T08:00:00Z'))
    expect(runs.map(iso)).toEqual(['2026-12-21T07:30:00.000Z', '2026-12-22T07:30:00.000Z', '2026-12-23T07:30:00.000Z'])
  })

  it('every four hours follows the wall clock of the zone', () => {
    const runs = nextRuns('15 */4 * * *', 'Europe/Berlin', at('2026-12-16T12:00:00Z'))
    // 13:00 local is 12:00Z; next 16:15 local, 20:15 local, 00:15 local
    expect(runs.map(iso)).toEqual(['2026-12-16T15:15:00.000Z', '2026-12-16T19:15:00.000Z', '2026-12-16T23:15:00.000Z'])
  })

  it('monthly on the 31st skips months without one', () => {
    const runs = nextRuns('0 6 31 * *', 'UTC', at('2026-01-31T07:00:00Z'))
    expect(runs.map(iso)).toEqual(['2026-03-31T06:00:00.000Z', '2026-05-31T06:00:00.000Z', '2026-07-31T06:00:00.000Z'])
  })

  it('a restricted day of month and day of week match either, as in Vixie cron', () => {
    // the 13th or any Friday; 2026-02-12 is a Thursday
    const runs = nextRuns('0 0 13 * 5', 'UTC', at('2026-02-12T00:00:01Z'), 3)
    expect(runs.map(iso)).toEqual(['2026-02-13T00:00:00.000Z', '2026-02-20T00:00:00.000Z', '2026-02-27T00:00:00.000Z'])
  })

  it('returns nothing for a cron or zone it cannot read, or one that never fires', () => {
    expect(nextRuns('nope', 'UTC', 0)).toEqual([])
    expect(nextRuns('0 6 * * *', 'Mars/Olympus', 0)).toEqual([])
    expect(nextRuns('0 6 31 2 *', 'UTC', at('2026-01-01T00:00:00Z'))).toEqual([])
  })

  describe('daylight saving', () => {
    // Europe/Berlin: 2026-03-29 02:00 -> 03:00 (clocks forward), 2026-10-25 03:00 -> 02:00 (clocks back)
    it('a daily run keeps its local time across the change to summer time', () => {
      const runs = nextRuns('30 6 * * *', 'Europe/Berlin', at('2026-03-27T12:00:00Z'), 4)
      expect(runs.map(iso)).toEqual([
        '2026-03-28T05:30:00.000Z', // 06:30 at +1
        '2026-03-29T04:30:00.000Z', // 06:30 at +2
        '2026-03-30T04:30:00.000Z',
        '2026-03-31T04:30:00.000Z',
      ])
    })

    it('a daily run keeps its local time across the change back to winter time', () => {
      const runs = nextRuns('30 6 * * *', 'Europe/Berlin', at('2026-10-23T12:00:00Z'), 4)
      expect(runs.map(iso)).toEqual([
        '2026-10-24T04:30:00.000Z', // +2
        '2026-10-25T05:30:00.000Z', // +1
        '2026-10-26T05:30:00.000Z',
        '2026-10-27T05:30:00.000Z',
      ])
    })

    it('a time that does not exist runs right after the change, shifted by the gap', () => {
      // 02:30 on 2026-03-29 does not exist in Berlin. It runs at 03:30 local = 01:30Z.
      const runs = nextRuns('30 2 * * *', 'Europe/Berlin', at('2026-03-28T12:00:00Z'), 3)
      expect(runs.map(iso)).toEqual(['2026-03-29T01:30:00.000Z', '2026-03-30T00:30:00.000Z', '2026-03-31T00:30:00.000Z'])
    })

    it('a time that happens twice runs once, the first time', () => {
      // 02:30 on 2026-10-25 shows twice: 00:30Z (+2) and 01:30Z (+1). Only the first.
      const runs = nextRuns('30 2 * * *', 'Europe/Berlin', at('2026-10-24T12:00:00Z'), 3)
      expect(runs.map(iso)).toEqual(['2026-10-25T00:30:00.000Z', '2026-10-26T01:30:00.000Z', '2026-10-27T01:30:00.000Z'])
    })

    it('every hour does not run twice at the same moment on the day of the gap', () => {
      const runs = nextRuns('0 * * * *', 'Europe/Berlin', at('2026-03-29T00:30:00Z'), 4)
      // 01:30 local before the change is 00:30Z. Next: 02:00 does not exist (runs 03:00 local = 01:00Z), then 03:00 is the same instant, then 04:00 local.
      expect(runs.map(iso)).toEqual(['2026-03-29T01:00:00.000Z', '2026-03-29T02:00:00.000Z', '2026-03-29T03:00:00.000Z', '2026-03-29T04:00:00.000Z'])
    })

    it('works in a zone with a half hour offset and none at all', () => {
      expect(nextRuns('0 6 * * *', 'Asia/Kolkata', at('2026-12-16T12:00:00Z'), 1).map(iso)).toEqual(['2026-12-17T00:30:00.000Z'])
      expect(nextRuns('0 6 * * *', 'UTC', at('2026-12-16T12:00:00Z'), 1).map(iso)).toEqual(['2026-12-17T06:00:00.000Z'])
    })
  })

  it('zonedToInstant answers the same wall clock back', () => {
    const t = zonedToInstant(2026, 7, 1, 9, 0, 'America/New_York')
    expect(iso(t)).toBe('2026-07-01T13:00:00.000Z')
  })
})
