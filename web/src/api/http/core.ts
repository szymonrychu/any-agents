import { client } from '../generated/client.gen'
import { ApiError, type ApiErrorCode, type OpenString, type ServerEventInput } from '../types'

const CODES: Record<string, OpenString<ApiErrorCode>> = {
  invalid: 'validation',
  managed_by_code: 'read_only',
  unauthenticated: 'unauthenticated',
  forbidden: 'forbidden',
  not_found: 'not_found',
  conflict: 'conflict',
  precondition_failed: 'precondition_failed',
  limit_reached: 'limit_reached',
  unavailable: 'unavailable',
  internal: 'internal',
}

interface Body {
  error?: { code?: string; message?: string; details?: Record<string, unknown>; retryable?: boolean } | null
}

function retryAfterMs(res: Response): number | null {
  const v = res.headers.get('Retry-After')
  if (!v) return null
  const secs = Number(v)
  if (Number.isFinite(secs)) return Math.max(0, secs * 1000)
  const at = Date.parse(v)
  return Number.isNaN(at) ? null : Math.max(0, at - Date.now())
}

/** The one place a failed response becomes an ApiError. */
export async function errorFromResponse(res: Response): Promise<ApiError> {
  let body: Body = {}
  try {
    body = (await res.json()) as Body
  } catch {
    // not JSON: a proxy page
  }
  const e = body.error
  const status = res.status
  if (status === 503 || status === 502 || status === 504) {
    return new ApiError({
      code: 'unavailable',
      message: 'Try again shortly.',
      detail: e?.message,
      retryable: true,
      status,
      retryAfterMs: retryAfterMs(res),
    })
  }
  const details = e?.details ?? {}
  const fields = Array.isArray(details.fields) ? (details.fields as { path: string; message: string }[]) : []
  return new ApiError({
    code: (e?.code && CODES[e.code]) || (status === 401 ? 'unauthenticated' : 'internal'),
    message: e?.message || 'The server could not do that.',
    retryable: e?.retryable ?? false,
    status,
    current: details.current,
    fields,
  })
}

const signedOutListeners = new Set<() => void>()

/** Called when any request answers 401: the login is over. */
export function onSignedOut(fn: () => void): () => void {
  signedOutListeners.add(fn)
  return () => signedOutListeners.delete(fn)
}

let signedInBefore = false
let leaving = false

const TRIED = 'any-agents.signin-tried'
const TRY_AGAIN_AFTER_MS = 5 * 60_000

/** The time of the last automatic redirect to the login, null when none, 'unavailable' when the tab cannot remember. */
function readTried(): number | null | 'unavailable' {
  try {
    const v = sessionStorage.getItem(TRIED)
    return v === null ? null : Number(v) || null
  } catch {
    return 'unavailable'
  }
}

function writeTried(on: boolean): void {
  try {
    if (on) sessionStorage.setItem(TRIED, String(Date.now()))
    else sessionStorage.removeItem(TRIED)
  } catch {
    // no storage: the guard then never redirects by itself
  }
}

/** An answer of the server was fine in this tab: a later 401 is an ended sign-in, and the redirect mark is spent. */
export function markSignedIn(): void {
  signedInBefore = true
  writeTried(false)
}

export const wasSignedIn = (): boolean => signedInBefore

/** True while the page is on its way to the login: pages show a short "Signing you in". */
export const isSigningIn = (): boolean => leaving

/** A redirect to the login that did not lead to a working sign-in is not tried again by itself for five minutes. */
export function signInFailed(now = Date.now()): boolean {
  const t = readTried()
  return t !== null && t !== 'unavailable' && now - t < TRY_AGAIN_AFTER_MS
}

/** The address to send a never signed in tab to, or null: the sign-in ended, or one was just tried, or the tab cannot remember a try. */
export function firstVisitLogin(wasSignedIn: boolean, here: Pick<Location, 'pathname' | 'search' | 'hash'>, tried: number | null | 'unavailable' = null, now = Date.now()): string | null {
  if (wasSignedIn || tried === 'unavailable') return null
  if (tried !== null && now - tried < TRY_AGAIN_AFTER_MS) return null
  return loginUrl(here)
}

/** Goes to the login once, with the mark set first so that a sign-in that fails does not loop. */
export function goToLogin(here: Location = window.location): void {
  leaving = true
  writeTried(true)
  here.assign(loginUrl(here))
}

/** A 401 on the first answer of a page load sends the whole page to the login. True when it did. */
export function handleUnauthorized(here: Location = window.location): boolean {
  if (firstVisitLogin(signedInBefore, here, readTried()) === null) return false
  if (!leaving) goToLogin(here)
  return true
}

export async function request(input: RequestInfo | URL, init?: RequestInit): Promise<Response> {
  let res: Response
  try {
    res = await fetch(input, init)
  } catch {
    throw new ApiError({ code: 'offline', message: 'No connection to the server.', retryable: true })
  }
  if (res.ok) {
    signedInBefore = true
    return res
  }
  const err = await errorFromResponse(res)
  if (res.status === 401 && !handleUnauthorized() && signedInBefore) for (const fn of signedOutListeners) fn()
  throw err
}

client.setConfig({ baseUrl: '', credentials: 'same-origin', throwOnError: true, fetch: request })

/** Pass to every generated call: it says the answer is data, a failure throws ApiError. */
export const ok = { throwOnError: true } as const

/** The login route of the server, returning to the page the person is on, with its full path. */
export function loginUrl(here: Pick<Location, 'pathname' | 'search' | 'hash'> = window.location): string {
  let next = here.pathname + here.search + here.hash
  if (next.length > 2048) next = here.pathname
  if (!next.startsWith('/') || next.startsWith('//')) next = '/'
  return `/auth/login?next=${encodeURIComponent(next)}`
}

export interface Page<T> {
  items: T[]
  next_cursor: string
}

/** Follows next_cursor until it is empty. */
export async function allPages<T>(fetchPage: (cursor: string | undefined) => Promise<Page<T>>): Promise<T[]> {
  const out: T[] = []
  let cursor: string | undefined
  do {
    const page = await fetchPage(cursor)
    out.push(...page.items)
    cursor = page.next_cursor || undefined
  } while (cursor)
  return out
}

/** What an area does until its own step fills it in. */
export function unavailable(what: string): Promise<never> {
  return Promise.reject(new ApiError({ code: 'unavailable', message: `${what} is not available yet.`, status: 501 }))
}

/** Turns the data of one wire event into what the cache takes. `sessionId` is set on the stream of one session. */
export type EventMapper = (data: unknown, ctx: { sessionId?: string }) => ServerEventInput[]
export type EventMappers = Record<string, EventMapper>

/** Joins the mappers of the areas: two areas may read the same wire event, and both run. */
export function mergeMappers(...all: EventMappers[]): EventMappers {
  const out: EventMappers = {}
  for (const m of all) {
    for (const [name, fn] of Object.entries(m)) {
      const prev = out[name]
      out[name] = prev ? (data, ctx) => [...prev(data, ctx), ...fn(data, ctx)] : fn
    }
  }
  return out
}
