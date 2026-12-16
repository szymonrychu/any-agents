// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest'
import { createBackend } from './index'
import { getMockBackend, resetMockBackend } from './mock/backend'

type Hooked = { __anyAgentsMock?: unknown }

describe('the test hook', () => {
  afterEach(() => {
    resetMockBackend()
    delete (window as unknown as Hooked).__anyAgentsMock
  })

  it('is set when the mock is the backend in use, and only then', () => {
    getMockBackend('?clock=frozen')
    expect((window as unknown as Hooked).__anyAgentsMock).toBeUndefined()
    const backend = createBackend()
    expect((window as unknown as Hooked).__anyAgentsMock).toBe(backend)
  })
})
