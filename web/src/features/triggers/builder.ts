// The plain-language schedule builder and the cron text it stands for. Both directions, so the two stay in sync.
// A cron the builder cannot show is not forced into it: fromCron returns null and the screen keeps the text.
import { parseCron } from './cron'

export type BuilderKind = 'daily' | 'weekdays' | 'weekly' | 'monthly' | 'hours'

export interface Builder {
  kind: BuilderKind
  hour: number
  minute: number
  /** weekly: days of the week, 0 is Sunday */
  days: number[]
  /** monthly: day of the month */
  dom: number
  /** hours: every N hours */
  every: number
}

/** Steps that divide the day evenly, so "every N hours" does not jump at midnight. */
export const HOUR_STEPS = [1, 2, 3, 4, 6, 8, 12] as const

export const DEFAULT_BUILDER: Builder = { kind: 'daily', hour: 6, minute: 0, days: [1], dom: 1, every: 4 }

export const WEEKDAY_NAMES = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'] as const
/** Monday first, the way the chips are laid out. */
export const WEEK_ORDER = [1, 2, 3, 4, 5, 6, 0] as const

export function toCron(b: Builder): string {
  switch (b.kind) {
    case 'daily':
      return `${b.minute} ${b.hour} * * *`
    case 'weekdays':
      return `${b.minute} ${b.hour} * * 1-5`
    case 'weekly': {
      const days = [...new Set(b.days)].sort((x, y) => x - y)
      return `${b.minute} ${b.hour} * * ${days.length ? days.join(',') : '1'}`
    }
    case 'monthly':
      return `${b.minute} ${b.hour} ${b.dom} * *`
    case 'hours':
      return `${b.minute} */${b.every} * * *`
  }
}

const isInt = (s: string) => /^\d+$/.test(s)

/** The builder that makes exactly this cron, or null when the builder cannot show it. */
export function fromCron(cron: string): Builder | null {
  if (!parseCron(cron).ok) return null
  const p = cron.trim().split(/\s+/)
  const [mi, h, dom, mon, dow] = p as [string, string, string, string, string]
  if (!isInt(mi) || mon !== '*') return null
  const minute = Number(mi)
  const base = { ...DEFAULT_BUILDER, minute }
  const hourStep = /^\*\/(\d+)$/.exec(h)
  if (hourStep && dom === '*' && dow === '*') {
    const every = Number(hourStep[1])
    return (HOUR_STEPS as readonly number[]).includes(every) ? { ...base, kind: 'hours', every } : null
  }
  if (!isInt(h)) return null
  const hour = Number(h)
  if (dom === '*' && dow === '*') return { ...base, kind: 'daily', hour }
  if (dom === '*' && dow === '1-5') return { ...base, kind: 'weekdays', hour }
  if (dom === '*' && /^[0-7](,[0-7])*$/.test(dow)) {
    const days = [...new Set(dow.split(',').map((d) => Number(d) % 7))].sort((x, y) => x - y)
    // A cron that names the same days as another kind reads back as that kind: all seven is daily.
    if (days.length === 7) return { ...base, kind: 'daily', hour }
    return { ...base, kind: 'weekly', hour, days }
  }
  if (isInt(dom) && dow === '*') {
    const d = Number(dom)
    return d >= 1 && d <= 31 ? { ...base, kind: 'monthly', hour, dom: d } : null
  }
  return null
}

const two = (n: number) => String(n).padStart(2, '0')
export const clock = (hour: number, minute: number) => `${two(hour)}:${two(minute)}`

function ordinal(n: number): string {
  const v = n % 100
  if (v >= 11 && v <= 13) return `${n}th`
  return `${n}${({ 1: 'st', 2: 'nd', 3: 'rd' } as Record<number, string>)[n % 10] ?? 'th'}`
}

function joinNames(names: string[]): string {
  if (names.length <= 1) return names.join('')
  return `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`
}

/** "Every day at 06:30". Same words as the builder's own labels. */
export function describe(b: Builder): string {
  const at = clock(b.hour, b.minute)
  switch (b.kind) {
    case 'daily':
      return `Every day at ${at}`
    case 'weekdays':
      return `Weekdays at ${at}`
    case 'weekly': {
      const days = WEEK_ORDER.filter((d) => b.days.includes(d)).map((d) => WEEKDAY_NAMES[d]!)
      return `Every ${joinNames(days)} at ${at}`
    }
    case 'monthly':
      return `On the ${ordinal(b.dom)} of every month at ${at}`
    case 'hours':
      return b.every === 1 ? `Every hour, ${two(b.minute)} minutes past` : `Every ${b.every} hours, ${two(b.minute)} minutes past`
  }
}

/** The few minute-based shapes the builder has no field for. */
function describeLoose(cron: string): string | null {
  const t = cron.trim().replace(/\s+/g, ' ')
  if (t === '* * * * *') return 'Every minute'
  const step = /^\*\/(\d+) \* \* \* \*$/.exec(t)
  if (step) return Number(step[1]) === 1 ? 'Every minute' : `Every ${step[1]} minutes`
  const hourly = /^(\d+) \* \* \* \*$/.exec(t)
  if (hourly) return `Every hour, ${two(Number(hourly[1]))} minutes past`
  return null
}

/** The cron in plain words, or null when it needs the text. */
export function describeCron(cron: string): string | null {
  const b = fromCron(cron)
  return b ? describe(b) : describeLoose(cron)
}
