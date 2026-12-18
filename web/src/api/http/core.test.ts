import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { client } from '../generated/client.gen'
import { agentList } from '../generated'
import type { ApiError } from '../types'
import { allPages, firstVisitLogin, loginUrl, markSignedIn, onSignedOut, signInFailed } from './core'

function answer(status: number, body: unknown, headers: Record<string, string> = {}) {
  vi.stubGlobal('fetch', vi.fn(async () => new Response(typeof body === 'string' ? body : JSON.stringify(body), { status, headers })))
}
async function fails(): Promise<ApiError> {
  try {
    await agentList()
  } catch (e) {
    return e as ApiError
  }
  throw new Error('did not fail')
}

beforeAll(() => client.setConfig({ baseUrl: 'http://localhost' }))
afterEach(() => vi.unstubAllGlobals())

describe('error mapping', () => {
  it('a conflict and a failed precondition carry the current object', async () => {
    answer(409, { error: { code: 'conflict', message: 'moved', retryable: false, details: { current: { version: 4 } } } })
    expect(await fails()).toMatchObject({ code: 'conflict', status: 409, current: { version: 4 } })
    answer(412, { error: { code: 'precondition_failed', message: 'head moved', retryable: false, details: { current: { head: 'b' } } } })
    expect(await fails()).toMatchObject({ code: 'precondition_failed', current: { head: 'b' } })
  })

  it('invalid carries field errors, managed_by_code is read only', async () => {
    answer(400, { error: { code: 'invalid', message: 'bad', retryable: false, details: { fields: [{ path: 'spec.cron', message: 'five parts' }] } } })
    expect(await fails()).toMatchObject({ code: 'validation', fields: [{ path: 'spec.cron', message: 'five parts' }] })
    answer(409, { error: { code: 'managed_by_code', message: 'owned by git', retryable: false } })
    expect(await fails()).toMatchObject({ code: 'read_only' })
  })

  it('503 with Retry-After says try again shortly and is not a sign-out', async () => {
    const out = vi.fn()
    const off = onSignedOut(out)
    answer(503, { error: { code: 'unavailable', message: 'issuer away', retryable: true } }, { 'Retry-After': '7' })
    expect(await fails()).toMatchObject({ code: 'unavailable', message: 'Try again shortly.', retryAfterMs: 7000, retryable: true })
    expect(out).not.toHaveBeenCalled()
    off()
  })

  it('401 tells the app the login is over', async () => {
    markSignedIn()
    const out = vi.fn()
    const off = onSignedOut(out)
    answer(401, { error: { code: 'unauthenticated', message: 'sign in', retryable: false } })
    expect(await fails()).toMatchObject({ code: 'unauthenticated' })
    expect(out).toHaveBeenCalledOnce()
    off()
  })

  it('a lost connection is offline, a proxy page is unavailable', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => Promise.reject(new TypeError('failed'))))
    expect(await fails()).toMatchObject({ code: 'offline', retryable: true })
    answer(502, '<html>bad gateway</html>')
    expect(await fails()).toMatchObject({ code: 'unavailable' })
  })
})

describe('paging and login', () => {
  it('follows next_cursor to the end', async () => {
    const pages: Record<string, { items: number[]; next_cursor: string }> = { '': { items: [1, 2], next_cursor: 'a' }, a: { items: [3], next_cursor: '' } }
    expect(await allPages(async (c) => pages[c ?? '']!)).toEqual([1, 2, 3])
  })

  it('login returns to the full current path', () => {
    expect(loginUrl({ pathname: '/agents/s1', search: '?tab=review', hash: '#x' })).toBe('/auth/login?next=%2Fagents%2Fs1%3Ftab%3Dreview%23x')
  })
})

describe('a 401 at first visit and after an ended sign-in', () => {
  const here = { pathname: '/agents/s1/review', search: '?change=2', hash: '#x' }
  it('sends a tab that was never signed in to the login, and keeps the banner for an ended one', () => {
    expect(firstVisitLogin(false, here)).toBe('/auth/login?next=%2Fagents%2Fs1%2Freview%3Fchange%3D2%23x')
    expect(firstVisitLogin(true, here)).toBeNull()
  })
  it('does not redirect again within five minutes of a try, or when the tab cannot remember one', () => {
    const now = 1_000_000_000
    expect(firstVisitLogin(false, here, now - 60_000, now)).toBeNull()
    expect(firstVisitLogin(false, here, now - 6 * 60_000, now)).not.toBeNull()
    expect(firstVisitLogin(false, here, 'unavailable', now)).toBeNull()
  })
  it('keeps the mark until the first good answer clears it', () => {
    sessionStorage.setItem('any-agents.signin-tried', String(Date.now()))
    expect(signInFailed()).toBe(true)
    markSignedIn()
    expect(signInFailed()).toBe(false)
  })
  it('passes only a local path as next', () => {
    expect(loginUrl({ pathname: '//elsewhere.example', search: '', hash: '' })).toBe('/auth/login?next=%2F')
    expect(loginUrl(here)).toContain('next=%2Fagents')
  })
})
