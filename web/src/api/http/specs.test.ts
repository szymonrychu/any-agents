import { afterEach, describe, expect, it, vi } from 'vitest'
import type { SpecDecision } from '../types'
import { sortDecisions, specsApi } from './specs'

afterEach(() => vi.unstubAllGlobals())

describe('getSpecDoc', () => {
  it('turns a 404 into null', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{"error":"not found"}', { status: 404 })))
    await expect(specsApi.getSpecDoc('s', 'retro')).resolves.toBeNull()
  })

  it('still throws other failures', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{"error":"down"}', { status: 502 })))
    await expect(specsApi.getSpecDoc('s', 'retro')).rejects.toMatchObject({ code: 'unavailable' })
  })
})

describe('sortDecisions', () => {
  it('puts open first, then by id', () => {
    const d = (id: number, state: SpecDecision['state']): SpecDecision => ({ id, question: '', options: [], recommended: -1, chosen: -1, note: '', state })
    expect(sortDecisions([d(1, 'decided'), d(3, 'open'), d(2, 'retired'), d(4, 'open')]).map((x) => x.id)).toEqual([3, 4, 1, 2])
  })
})
