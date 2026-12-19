import { describe, expect, it } from 'vitest'
import type { SkillSummary } from '../types'
import { mountable } from './skills'

const base: SkillSummary = { name: 'x', description: '', category: 'c', version: 1, manualOnly: false, source: null }
const source = { repo: 'o/r', path: 'skills/x', version: 'main', sha: 'a'.repeat(40), modified: false, url: '' }

describe('mountable', () => {
  it('is true only with repo, sha and path provenance', () => {
    expect(mountable({ ...base, source })).toBe(true)
    expect(mountable(base)).toBe(false)
    expect(mountable({ ...base, source: { ...source, sha: '' } })).toBe(false)
    expect(mountable({ ...base, source: { ...source, path: '' } })).toBe(false)
    expect(mountable({ ...base, source: { ...source, repo: '' } })).toBe(false)
  })
})
