// @vitest-environment jsdom
import { act, renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { describe, expect, it } from 'vitest'
import { MockBackend } from './mock/backend'
import { ConsoleProvider, createQueryClient } from './provider'
import {
  useApproveChangeSet,
  useChangeSet,
  useConnection,
  useDashboard,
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
      await backend.api.approveChangeSet('s-registry', { headSha: cs.headSha, version: cs.version })
    })
    await waitFor(() => expect(result.current.data!.attention.some((a) => a.kind === 'approve_push')).toBe(false))
    expect(result.current.data!.counts.needs_you).toBe(1)
  })

  it('sessions filter on the client', async () => {
    const { wrapper } = setup()
    const { result } = renderHook(() => useSessions({ states: ['failed'] }), { wrapper })
    await waitFor(() => expect(result.current.data).toBeDefined())
    expect(result.current.data!.map((s) => s.id)).toEqual(['s-jf'])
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
    expect(mine[0]).toMatchObject({ delivery: 'after_turn' })
  })

  it('a 409 on approve puts the current change set in the cache', async () => {
    const { backend, wrapper } = setup()
    const h = renderHook(() => ({ cs: useChangeSet('s-registry'), approve: useApproveChangeSet('s-registry') }), { wrapper })
    await waitFor(() => expect(h.result.current.cs.data).toBeDefined())
    const seen = h.result.current.cs.data!
    backend.sim.addCommit('s-registry', 'git')
    await act(async () => {
      await h.result.current.approve.mutateAsync({ headSha: seen.headSha, version: seen.version }).catch((e) => {
        expect(isApiError(e) && e.status).toBe(409)
      })
    })
    await waitFor(() => expect(h.result.current.cs.data!.headSha).not.toBe(seen.headSha))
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
