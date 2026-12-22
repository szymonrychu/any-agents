import { describe, expect, it } from 'vitest'
import { sddDecide, sddDecisions, sddPage, seedSdd } from './specs'

describe('mock decisions', () => {
  it('locks follow-ups until the parent option is chosen and keeps the open count honest', () => {
    const s = seedSdd()
    const states = () => Object.fromEntries(sddDecisions(s, 'queue-limits').map((d) => [d.id, d.state]))
    expect(states()).toMatchObject({ 12: 'open', 15: 'locked', 16: 'locked' })
    expect(sddPage(s, 'queue-limits').openDecisions).toBe(1)
    expect(() => sddDecide(s, { id: 15, chosen: 0 })).toThrow(/locked/)
    sddDecide(s, { id: 12, chosen: 0 })
    expect(states()).toMatchObject({ 12: 'decided', 15: 'open', 16: 'locked' })
  })

  it('refuses a changed answer once the spec is past review', () => {
    const s = seedSdd()
    expect(() => sddDecide(s, { id: 9, chosen: 1 })).toThrow(/frozen/)
    expect(sddDecide(s, { id: 13, chosen: 0 }).chosen).toBe(0)
  })
})
