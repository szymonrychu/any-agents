import { describe, expect, it } from 'vitest'
import { actorText, ago, changedText, dateText, fillPrompt, insertAt, payloadKeys, runShape, samplePayload, unknownVariables, variablesIn, whenText } from './format'

const at = (iso: string) => Date.parse(iso)
const NOW = at('2026-12-16T12:00:00Z')

describe('ago', () => {
  it.each([
    ['2026-12-16T11:59:40Z', 'just now'],
    ['2026-12-16T11:55:00Z', '5 min ago'],
    ['2026-12-16T10:00:00Z', '2 h ago'],
    ['2026-12-15T12:00:00Z', '1 day ago'],
    ['2026-12-10T12:00:00Z', '6 days ago'],
    ['2026-11-01T12:00:00Z', 'on 1 Nov'],
  ])('%s is %s', (iso, text) => expect(ago(iso, NOW)).toBe(text))
})

describe('whenText', () => {
  it('names today, tomorrow and the weekday, in the zone of the schedule', () => {
    expect(whenText(at('2026-12-16T17:00:00Z'), 'UTC', NOW)).toBe('today 17:00')
    expect(whenText(at('2026-12-17T05:30:00Z'), 'Europe/Berlin', NOW)).toBe('tomorrow 06:30')
    // 23:30Z is already the next day in Berlin
    expect(whenText(at('2026-12-16T23:30:00Z'), 'Europe/Berlin', NOW)).toBe('tomorrow 00:30')
    expect(whenText(at('2026-12-21T05:00:00Z'), 'UTC', NOW)).toBe('Monday 05:00')
    expect(whenText(at('2027-01-04T05:00:00Z'), 'UTC', NOW)).toBe('4 Jan 2027 05:00')
  })

  it('dateText has the weekday and date', () => {
    expect(dateText(at('2026-12-17T05:30:00Z'), 'Europe/Berlin', NOW)).toBe('Thursday 17 Dec, 06:30')
  })
})

describe('words', () => {
  it('maps run states, unknown ones included', () => {
    expect(runShape('succeeded')).toBe('done')
    expect(runShape('skipped')).toBe('stopped')
    expect(runShape('from the future')).toBe('unknown')
  })

  it('says who changed something', () => {
    const when = '2026-12-16T11:58:00Z'
    expect(changedText({ kind: 'mcp', name: 'helper session', at: when }, NOW)).toBe('Changed by helper session over MCP, 2 min ago')
    expect(actorText({ kind: 'person', name: 'alex', at: when })).toBe('alex')
    expect(actorText({ kind: 'strange', name: 'x', at: when })).toBe('x')
  })
})

describe('prompts', () => {
  it('finds, compares and fills variables', () => {
    const p = 'A {{event}} on {{ repository }} by {{who}} and {{event}} again'
    expect(variablesIn(p)).toEqual(['event', 'repository', 'who'])
    expect(unknownVariables(p, ['event', 'repository'])).toEqual(['who'])
    expect(unknownVariables(p, [])).toEqual([])
    expect(fillPrompt(p, { event: 'push', repository: 'infra' })).toBe('A push on infra by <who is missing> and push again')
  })

  it('makes a sample payload from the variables and reads its keys back', () => {
    const s = samplePayload(['event', 'pipeline_id'])
    expect(JSON.parse(s)).toEqual({ event: 'example event', pipeline_id: 'example pipeline id' })
    expect(payloadKeys(s)).toEqual(['event', 'pipeline_id'])
    expect(payloadKeys('[1]')).toBeNull()
    expect(payloadKeys('{oops')).toBeNull()
  })

  it('inserts at the cursor and replaces a selection', () => {
    expect(insertAt('Hello world', 6, 6, '{{x}}')).toEqual({ text: 'Hello {{x}}world', cursor: 11 })
    expect(insertAt('Hello world', 6, 11, '{{x}}')).toEqual({ text: 'Hello {{x}}', cursor: 11 })
    expect(insertAt('abc', 99, 99, '!')).toEqual({ text: 'abc!', cursor: 4 })
  })
})
