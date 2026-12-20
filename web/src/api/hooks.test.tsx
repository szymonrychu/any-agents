// @vitest-environment jsdom
import { act, renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { useQueue } from './areaHooks'
import { MockBackend } from './mock/backend'
import { ConsoleProvider, createQueryClient } from './provider'
import {
  useApproveChangeSet,
  useChange, useChangeSet,
  useConnection,
  usePastSessions,
  useDashboard,
  useRetryRun,
  useSendMessage,
  useSessions,
  useTranscript,
} from './hooks'
import { isApiError } from './types'

function setup(scenario: 'busy' | 'offline' = 'busy') {
  const backend = new MockBackend({ scenario, frozen: true, latency: 0 })
  const qc = createQueryClient()
  const wrapper = ({ children }: { children: ReactNode }) => (
    <ConsoleProvider backend={backend} queryClient={qc}>
      {children}
    </ConsoleProvider>
  )
  return { backend, wrapper, qc }
}

describe('hooks on the mock', () => {
  it('the dashboard follows the stream: approving elsewhere removes the item and says who', async () => {
    const { backend, wrapper } = setup()
    const { result } = renderHook(() => useDashboard(), { wrapper })
    await waitFor(() => expect(result.current.data).toBeDefined())
    expect(result.current.data!.attention.some((a) => a.kind === 'approve_push')).toBe(true)
    const cs = await backend.api.getChangeSet('s-registry')
    await act(async () => {
      await backend.api.approveChangeSet(cs.id, { headSha: cs.headSha, version: cs.version })
    })
    await waitFor(() => expect(result.current.data!.attention.some((a) => a.kind === 'approve_push')).toBe(false))
    expect(result.current.data!.counts.needs_you).toBe(1)
  })

  it('retrying a run reads the queue again', async () => {
    const { backend, wrapper } = setup()
    const getQueue = vi.spyOn(backend.api, 'getQueue')
    const { result } = renderHook(() => ({ queue: useQueue(), retry: useRetryRun() }), { wrapper })
    await waitFor(() => expect(result.current.queue.data).toBeDefined())
    const before = getQueue.mock.calls.length
    await act(async () => {
      await result.current.retry.mutateAsync('s-jf')
    })
    await waitFor(() => expect(getQueue.mock.calls.length).toBeGreaterThan(before))
  })

  it('sessions filter on the client', async () => {
    const { wrapper } = setup()
    const { result } = renderHook(() => useSessions({ states: ['failed'] }), { wrapper })
    await waitFor(() => expect(result.current.data).toBeDefined())
    expect(result.current.data!.map((s) => s.id)).toEqual(['s-jf'])
  })

  it('past sessions load the next page on demand and add archived roots when asked', async () => {
    const { backend, wrapper } = setup()
    const base = (await backend.api.listSessions())[0]!
    for (let i = 0; i < 55; i++) {
      backend.core.world.sessions.push({ ...base, id: `p${i}`, parentId: null, state: 'done', archived: i === 54, updatedAt: new Date(Date.UTC(2026, 0, 1, 0, i)).toISOString() })
    }
    const { result, rerender } = renderHook(({ archived }) => usePastSessions(archived), { wrapper, initialProps: { archived: false } })
    await waitFor(() => expect(result.current.data).toBeDefined())
    const ids = () => result.current.data!.pages.flatMap((p) => p.sessions.map((s) => s.id))
    expect(result.current.hasNextPage).toBe(true)
    const first = ids().length
    await act(async () => {
      await result.current.fetchNextPage()
    })
    await waitFor(() => expect(ids().length).toBeGreaterThan(first))
    expect(result.current.hasNextPage).toBe(false)
    expect(ids()).not.toContain('p54')
    rerender({ archived: true })
    await waitFor(() => expect(ids()).toContain('p54'))
  })

  it('past sessions keep the rows on screen while the other archived page loads', async () => {
    const { wrapper } = setup()
    const { result, rerender } = renderHook(({ archived }) => usePastSessions(archived), { wrapper, initialProps: { archived: false } })
    await waitFor(() => expect(result.current.data).toBeDefined())
    const shown = result.current.data
    rerender({ archived: true })
    expect(result.current.data).toBe(shown)
    await waitFor(() => expect(result.current.data).not.toBe(shown))
    expect(result.current.data).toBeDefined()
  })

  it('transcript: newest page, older pages on demand, live text appended', async () => {
    const { backend, wrapper } = setup()
    const { result } = renderHook(() => useTranscript('s-registry'), { wrapper })
    await waitFor(() => expect(result.current.items.length).toBeGreaterThan(0))
    const first = result.current.items.length
    expect(result.current.hasOlder).toBe(true)
    await act(async () => {
      await result.current.loadOlder()
    })
    expect(result.current.items.length).toBeGreaterThan(first)
    await act(async () => {
      await result.current.loadOlder()
    })
    await waitFor(() => expect(result.current.hasOlder).toBe(false))
    expect(result.current.items.length).toBeGreaterThanOrEqual(60)
    // live: a message while the session is idle appends through the stream
    await act(async () => {
      await backend.api.sendMessage('s-registry', { text: 'Thanks.', idempotencyKey: 'a' })
    })
    await waitFor(() => expect(result.current.items.at(-1)).toMatchObject({ kind: 'person_message', text: 'Thanks.' }))
  })

  it('a send shows a sending line first, then what happens to it', async () => {
    const { wrapper } = setup()
    const t = renderHook(() => ({ tr: useTranscript('s-history'), send: useSendMessage('s-history') }), { wrapper })
    await waitFor(() => expect(t.result.current.tr.items.length).toBeGreaterThan(0))
    await act(async () => {
      await t.result.current.send.mutateAsync({ text: 'Use 100.', idempotencyKey: 'x1' })
    })
    await waitFor(() => expect(t.result.current.send.status).toBe('success'))
    const mine = t.result.current.tr.items.filter((i) => i.kind === 'person_message' && i.text === 'Use 100.')
    expect(mine).toHaveLength(1)
    expect(mine[0]).toMatchObject({ delivery: 'queued' })
  })

  it('a superseded change stays in the cache as it was, the session shows the new one, and a 409 on it is kept', async () => {
    const { backend, wrapper } = setup()
    const seen = await backend.api.getChangeSet('s-registry')
    const h = renderHook(() => ({ cs: useChangeSet('s-registry'), old: useChange(seen.id), approve: useApproveChangeSet(seen.id) }), { wrapper })
    await waitFor(() => expect(h.result.current.old.data).toBeDefined())
    act(() => backend.sim.addCommit('s-registry', 'git'))
    await waitFor(() => expect(h.result.current.cs.data!.id).not.toBe(seen.id))
    await waitFor(() => expect(h.result.current.old.data!.state).toBe('superseded'))
    expect(h.result.current.old.data!.headSha).toBe(seen.headSha)
    await act(async () => {
      await h.result.current.approve.mutateAsync({ headSha: seen.headSha, version: seen.version }).catch((e) => {
        expect(isApiError(e) && e.status).toBe(409)
      })
    })
    expect(h.result.current.old.data!.state).toBe('superseded')
  })

  it('the connection goes live, then reconnecting with a next try time, and try now brings it back', async () => {
    const { backend, wrapper } = setup()
    const { result } = renderHook(() => useConnection(), { wrapper })
    await waitFor(() => expect(result.current.state).toBe('live'))
    act(() => backend.setOffline(true))
    await waitFor(() => expect(result.current.state).toBe('reconnecting'))
    if (result.current.state === 'reconnecting') {
      expect(Date.parse(result.current.nextTryAt)).toBeGreaterThan(Date.parse(result.current.offlineSince) - 1)
    }
    backend.setOffline(false)
    act(() => result.current.tryNow())
    await waitFor(() => expect(result.current.state).toBe('live'))
  })

  it('a signed out stream reports signed out', async () => {
    const { backend, wrapper } = setup()
    const { result } = renderHook(() => useConnection(), { wrapper })
    await waitFor(() => expect(result.current.state).toBe('live'))
    act(() => backend.signOut())
    await waitFor(() => expect(result.current.state).toBe('signed_out'))
  })
})
