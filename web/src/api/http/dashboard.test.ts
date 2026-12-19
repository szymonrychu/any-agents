import { describe, expect, it } from 'vitest'
import { countSessions } from './dashboard'

describe('dashboard session counts', () => {
  it('follow the one state mapping of a session', () => {
    expect(countSessions({ working: 2, waiting_input: 1, waiting_approval: 2, stalled: 1, crashed: 1, idle: 4 })).toEqual({
      working: 2,
      needs_you: 3,
      failed: 2,
      done: 4,
    })
  })
})
