// Public surface of the data layer. Screens import from here, never from ./mock.
import type { Backend } from './client'
import { createHttpBackend } from './http'

export * from './types'
export * from './areaTypes'
export * from './tree'
export { keys } from './keys'
export type { ServiceRoot } from './keys'
export { sameRef } from './changeRef'
export { isRealTime, known } from './time'
export type { Backend, ConsoleApi, StreamHandlers, StreamTransport } from './client'
export { StreamController, applyEvent } from './stream'
export { ConsoleProvider, createQueryClient } from './provider'
export * from './hooks'
export * from './areaHooks'
export { GLOBAL_PROJECT } from './http/tenants'
export { goToLogin, isSigningIn, loginUrl, signInFailed } from './http/core'
export { isRunId } from './http/map'
export { mountable, sameEntry, skillEntry } from './http/skills'
export { HISTORY_PAGE } from './http/specs'
export { SKILLS_HISTORY_PAGE } from './http/skills'
export type { SkillEntry } from './http/skills'
export type { Target } from './http/sessions'
export type { Channel, ChannelMember, ChannelMessage, ChannelUnread } from './http/messages'

/**
 * The implementation the app runs on: the server's own API. Dev and the e2e build run the in-memory mock,
 * chosen by the URL: ?scenario=busy|calm|empty|offline|errors|long and ?clock=frozen. A production build
 * has no mock in it (the constant is false, the import below is dropped).
 */
export async function createBackend(): Promise<Backend> {
  if (__WITH_MOCK__ && !new URLSearchParams(location.search).has('http')) {
    const { getMockBackend, MOCK_MARKER } = await import('./mock/backend')
    document.documentElement.dataset.backend = MOCK_MARKER
    const backend = getMockBackend()
    // Test hook: Playwright drives the world through it (offline, new commits, decided elsewhere).
    ;(window as unknown as { __anyAgentsMock?: unknown }).__anyAgentsMock = backend
    return backend
  }
  return createHttpBackend()
}
