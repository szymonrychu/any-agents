// Plain words for times, run states, people and prompts. Pure functions: the screens pass `now` in.
import type { Actor, TriggerRun } from '@/api'
import { wallOf } from './cron'

const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']
const DAYS = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday']
const two = (n: number) => String(n).padStart(2, '0')

/** "just now", "5 min ago", "2 h ago", "3 days ago". Later than that: the date. */
export function ago(then: string | number, now: number): string {
  const ms = typeof then === 'number' ? then : Date.parse(then)
  if (Number.isNaN(ms)) return 'at an unknown time'
  const s = Math.max(0, Math.round((now - ms) / 1000))
  if (s < 45) return 'just now'
  const m = Math.round(s / 60)
  if (m < 60) return `${m} min ago`
  const h = Math.round(s / 3600)
  if (h < 24) return `${h} h ago`
  const d = Math.round(s / 86400)
  if (d < 14) return `${d} ${d === 1 ? 'day' : 'days'} ago`
  const w = wallOf(ms, 'UTC')
  return `on ${w.day} ${MONTHS[w.month - 1]}`
}

const dayNumber = (ms: number, tz: string) => {
  const w = wallOf(ms, tz)
  return Math.floor(Date.UTC(w.year, w.month - 1, w.day) / 86_400_000)
}

/** "today 18:00", "tomorrow 06:30", "Monday 06:30", "21 Dec 06:30". The wall clock of the zone. */
export function whenText(ms: number, tz: string, now: number): string {
  const w = wallOf(ms, tz)
  const time = `${two(w.hour)}:${two(w.minute)}`
  const diff = dayNumber(ms, tz) - dayNumber(now, tz)
  if (diff === 0) return `today ${time}`
  if (diff === 1) return `tomorrow ${time}`
  if (diff > 1 && diff < 7) return `${DAYS[w.weekday]} ${time}`
  const year = w.year === wallOf(now, tz).year ? '' : ` ${w.year}`
  return `${w.day} ${MONTHS[w.month - 1]}${year} ${time}`
}

/** "Thursday 17 Dec, 06:30": a date for the list of next runs. */
export function dateText(ms: number, tz: string, now: number): string {
  const w = wallOf(ms, tz)
  const year = w.year === wallOf(now, tz).year ? '' : ` ${w.year}`
  return `${DAYS[w.weekday]} ${w.day} ${MONTHS[w.month - 1]}${year}, ${two(w.hour)}:${two(w.minute)}`
}

/** The shape a run's state takes. Unknown states are "unknown", never an error. */
export function runShape(state: string): string {
  switch (state) {
    case 'started':
      return 'working'
    case 'succeeded':
      return 'done'
    case 'failed':
      return 'failed'
    case 'skipped':
      return 'stopped'
    default:
      return 'unknown'
  }
}

/** The word for a run's state. */
export function runWord(state: string): string {
  switch (state) {
    case 'started':
      return 'running'
    case 'succeeded':
      return 'done'
    case 'failed':
      return 'failed'
    case 'skipped':
      return 'skipped'
    default:
      return 'in an unknown state'
  }
}

export function failed(run: TriggerRun | null): boolean {
  return run?.state === 'failed'
}

/** "Helper session over MCP", "alex", "git". */
export function actorText(actor: Actor): string {
  switch (actor.kind) {
    case 'mcp':
      return `${actor.name} over MCP`
    case 'git':
      return `${actor.name} in git`
    case 'webhook':
      return `webhook ${actor.name}`
    case 'schedule':
      return `schedule ${actor.name}`
    case 'system':
      return 'the system'
    default:
      return actor.name
  }
}

/** "Changed by helper session over MCP, 2 min ago". */
export function changedText(actor: Actor, now: number): string {
  return `Changed by ${actorText(actor)}, ${ago(actor.at, now)}`
}

/** `{{name}}` in a prompt, in order of appearance, once each. */
export function variablesIn(prompt: string): string[] {
  return [...new Set([...prompt.matchAll(/\{\{\s*(\w+)\s*\}\}/g)].map((m) => m[1]!))]
}

/** Variables the prompt uses that are not in the list. With no list there is nothing to compare with. */
export function unknownVariables(prompt: string, available: readonly string[]): string[] {
  if (available.length === 0) return []
  return variablesIn(prompt).filter((v) => !available.includes(v))
}

/** The prompt with `{{name}}` filled from a payload. A missing value stays visible as <name is missing>. */
export function fillPrompt(prompt: string, payload: Record<string, unknown>): string {
  return prompt.replace(/\{\{\s*(\w+)\s*\}\}/g, (_m, k: string) => (payload[k] !== undefined ? String(payload[k]) : `<${k} is missing>`))
}

/** A sample payload for a webhook: its variables with an obvious value each. */
export function samplePayload(variables: readonly string[]): string {
  const o: Record<string, string> = {}
  for (const v of variables) o[v] = `example ${v.replace(/_/g, ' ')}`
  return JSON.stringify(o, null, 2)
}

/** Top-level keys of a JSON object text, or null when it is not an object. */
export function payloadKeys(text: string): string[] | null {
  try {
    const v: unknown = JSON.parse(text)
    return v && typeof v === 'object' && !Array.isArray(v) ? Object.keys(v) : null
  } catch {
    return null
  }
}

export interface TextSplice {
  text: string
  /** where the cursor goes */
  cursor: number
}

/** Puts `insert` at the selection of a text, replacing what is selected. */
export function insertAt(text: string, start: number, end: number, insert: string): TextSplice {
  const a = Math.max(0, Math.min(start, text.length))
  const b = Math.max(a, Math.min(end, text.length))
  return { text: text.slice(0, a) + insert + text.slice(b), cursor: a + insert.length }
}

/** Whole number from a text field. Empty and junk become NaN so the field is marked. */
export const parseCount = (text: string): number => (text.trim() === "" ? Number.NaN : Number(text));
export const countText = (n: number): string => (Number.isNaN(n) ? "" : String(n));
