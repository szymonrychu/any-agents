// Five-field cron, read and run locally. No library: the rules are short and the daylight saving ones matter.
//
// Fields: minute hour day-of-month month day-of-week. Each field takes *, a number, a range a-b, a list a,b, steps */n and a-b/n.
// Month and weekday names (JAN, MON) work. Weekday 7 is Sunday. When both day fields are restricted a day matches if
// either does, as in Vixie cron.
//
// Daylight saving, decided here and tested:
// - A time that does not exist on its day (spring forward) runs right after the clock change, shifted by the gap.
// - A time that exists twice (fall back) runs once, the first time.

export interface CronFields {
  minutes: number[]
  hours: number[]
  doms: number[]
  months: number[]
  dows: number[]
  domAny: boolean
  dowAny: boolean
}

export type ParsedCron = { ok: true; fields: CronFields } | { ok: false; error: string }

const MONTHS = ['jan', 'feb', 'mar', 'apr', 'may', 'jun', 'jul', 'aug', 'sep', 'oct', 'nov', 'dec']
const DAYS = ['sun', 'mon', 'tue', 'wed', 'thu', 'fri', 'sat']

interface Spec {
  name: string
  min: number
  max: number
  names?: string[]
  nameBase?: number
}

const SPECS: Spec[] = [
  { name: 'minute', min: 0, max: 59 },
  { name: 'hour', min: 0, max: 23 },
  { name: 'day of month', min: 1, max: 31 },
  { name: 'month', min: 1, max: 12, names: MONTHS, nameBase: 1 },
  { name: 'day of week', min: 0, max: 7, names: DAYS, nameBase: 0 },
]

function value(token: string, spec: Spec): number {
  if (/^\d+$/.test(token)) return Number(token)
  const i = spec.names?.indexOf(token.toLowerCase()) ?? -1
  if (i < 0) throw new Error(`"${token}" is not a ${spec.name}`)
  return i + (spec.nameBase ?? 0)
}

function expand(text: string, spec: Spec): { values: number[]; any: boolean } {
  const out = new Set<number>()
  let any = false
  for (const part of text.split(',')) {
    if (part === '') throw new Error(`The ${spec.name} part has an empty item`)
    const [range, stepText, extra] = part.split('/')
    if (extra !== undefined) throw new Error(`"${part}" has two steps`)
    let step = 1
    if (stepText !== undefined) {
      if (!/^\d+$/.test(stepText) || Number(stepText) < 1) throw new Error(`The step in "${part}" must be 1 or more`)
      step = Number(stepText)
    }
    let lo: number
    let hi: number
    if (range === '*') {
      lo = spec.min
      hi = spec.name === 'day of week' ? 6 : spec.max
      if (stepText === undefined) any = true
    } else if (range!.includes('-')) {
      const [a, b, more] = range!.split('-')
      if (more !== undefined || !a || !b) throw new Error(`"${range}" is not a range`)
      lo = value(a, spec)
      hi = value(b, spec)
      if (lo > hi) throw new Error(`The range "${range}" runs backwards`)
    } else {
      lo = value(range!, spec)
      hi = stepText !== undefined ? spec.max : lo
    }
    if (lo < spec.min || hi > spec.max) throw new Error(`The ${spec.name} must be from ${spec.min} to ${spec.max}`)
    for (let v = lo; v <= hi; v += step) out.add(spec.name === 'day of week' && v === 7 ? 0 : v)
  }
  return { values: [...out].sort((a, b) => a - b), any }
}

/** Reads a five-field cron text. The error is a sentence for the person. */
export function parseCron(text: string): ParsedCron {
  const parts = text.trim().split(/\s+/)
  if (parts.length !== 5 || parts[0] === '') return { ok: false, error: 'Cron needs five parts: minute, hour, day of month, month, day of week.' }
  try {
    const f = parts.map((p, i) => expand(p, SPECS[i]!))
    return {
      ok: true,
      fields: {
        minutes: f[0]!.values,
        hours: f[1]!.values,
        doms: f[2]!.values,
        months: f[3]!.values,
        dows: f[4]!.values,
        domAny: f[2]!.any,
        dowAny: f[4]!.any,
      },
    }
  } catch (e) {
    return { ok: false, error: e instanceof Error ? e.message : 'Not a cron text.' }
  }
}

// ---------- time zones ----------

const formatters = new Map<string, Intl.DateTimeFormat>()

function formatter(tz: string): Intl.DateTimeFormat {
  let f = formatters.get(tz)
  if (!f) {
    f = new Intl.DateTimeFormat('en-US', {
      timeZone: tz, hourCycle: 'h23', year: 'numeric', month: 'numeric', day: 'numeric', hour: 'numeric', minute: 'numeric', second: 'numeric',
    })
    formatters.set(tz, f)
  }
  return f
}

export function isValidTimeZone(tz: string): boolean {
  try {
    formatter(tz)
    return true
  } catch {
    return false
  }
}

export interface Wall {
  year: number
  month: number
  day: number
  hour: number
  minute: number
  /** 0 is Sunday */
  weekday: number
}

/** The wall clock of an instant in a time zone. */
export function wallOf(ms: number, tz: string): Wall {
  const p: Record<string, number> = {}
  for (const part of formatter(tz).formatToParts(new Date(ms))) if (part.type !== 'literal') p[part.type] = Number(part.value)
  const day = new Date(Date.UTC(p.year!, p.month! - 1, p.day!))
  return { year: p.year!, month: p.month!, day: p.day!, hour: p.hour! === 24 ? 0 : p.hour!, minute: p.minute!, weekday: day.getUTCDay() }
}

/** Offset of the zone from UTC at an instant, in milliseconds. */
export function offsetAt(ms: number, tz: string): number {
  const w = wallOf(ms, tz)
  return Date.UTC(w.year, w.month - 1, w.day, w.hour, w.minute) - Math.floor(ms / 60000) * 60000
}

const DAY = 86_400_000

/**
 * The instant at which the wall clock of the zone shows this time.
 * Two instants (fall back): the first. None (spring forward): the time shifted by the gap, which is the first moment after it.
 */
export function zonedToInstant(y: number, mo: number, d: number, h: number, mi: number, tz: string): number {
  const asUtc = Date.UTC(y, mo - 1, d, h, mi)
  const before = offsetAt(asUtc - DAY, tz)
  const after = offsetAt(asUtc + DAY, tz)
  const shows = (t: number) => {
    const w = wallOf(t, tz)
    return w.year === y && w.month === mo && w.day === d && w.hour === h && w.minute === mi
  }
  const candidates = [asUtc - before, asUtc - after].filter(shows)
  if (candidates.length > 0) return Math.min(...candidates)
  return asUtc - before
}

function dayMatches(f: CronFields, month: number, day: number, weekday: number): boolean {
  if (!f.months.includes(month)) return false
  const domOk = f.doms.includes(day)
  const dowOk = f.dows.includes(weekday)
  if (f.domAny && f.dowAny) return true
  if (f.domAny) return dowOk
  if (f.dowAny) return domOk
  return domOk || dowOk
}

/**
 * The next `count` times the cron fires after `from`, as instants. Empty when it never fires within eight years
 * (31 February) or when the cron or the zone is not valid.
 */
export function nextRuns(cron: string, tz: string, from: number, count = 3): number[] {
  const parsed = parseCron(cron)
  if (!parsed.ok || !isValidTimeZone(tz)) return []
  const f = parsed.fields
  const start = wallOf(from, tz)
  let cursor = Date.UTC(start.year, start.month - 1, start.day)
  const out: number[] = []
  for (let i = 0; i < 366 * 8 && out.length < count; i++, cursor += DAY) {
    const date = new Date(cursor)
    const y = date.getUTCFullYear()
    const mo = date.getUTCMonth() + 1
    const d = date.getUTCDate()
    if (!dayMatches(f, mo, d, date.getUTCDay())) continue
    const today: number[] = []
    for (const h of f.hours) for (const mi of f.minutes) today.push(zonedToInstant(y, mo, d, h, mi, tz))
    today.sort((a, b) => a - b)
    for (const t of today) if (t > from && out[out.length - 1] !== t && !out.includes(t)) out.push(t)
  }
  return out.slice(0, count)
}
