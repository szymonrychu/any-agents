// Public surface of the data layer. Screens import from here, never from ./mock.
import type { Backend } from './client'
import { getMockBackend } from './mock/backend'

export * from './types'
export * from './tree'
export { keys } from './keys'
export type { Backend, ConsoleApi, StreamHandlers, StreamTransport } from './client'
export { StreamController, applyEvent } from './stream'
export { ConsoleProvider, createQueryClient } from './provider'
export { createEventSourceTransport } from './sse'
export * from './hooks'

/**
 * The implementation the app runs on. Until the real client exists (chunk 8) this is the in-memory
 * mock, chosen by the URL: ?scenario=busy|calm|empty|offline|errors|long and ?clock=frozen.
 */
export function createBackend(): Backend {
  const backend = getMockBackend()
  // Test hook: Playwright drives the world through it (offline, new commits, decided elsewhere).
  // It exists only here, where the mock is the backend in use; the real client never sets it.
  if (typeof window !== 'undefined') (window as unknown as { __anyAgentsMock?: unknown }).__anyAgentsMock = backend
  return backend
}
