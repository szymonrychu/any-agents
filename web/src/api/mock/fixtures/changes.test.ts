import { describe, expect, it } from 'vitest'
import { diffFor, rotateChangeSet } from './changes'

describe('change set fixture', () => {
  const { changeSet, built } = rotateChangeSet('s1', Date.now())
  it('has 6 files covering every shape the review must show', () => {
    expect(changeSet.files).toHaveLength(6)
    const by = (s: string) => changeSet.files.filter((f) => f.status === s)
    expect(by('renamed')).toHaveLength(1)
    expect(by('deleted')).toHaveLength(1)
    expect(by('added')).toHaveLength(1)
    expect(changeSet.files.some((f) => f.generated)).toBe(true)
    const long = changeSet.files.find((f) => f.path.endsWith('registry.yaml'))!
    expect(diffFor(built.versions.get(long.path)!).split('\n').length).toBeGreaterThan(40)
    const text = [...built.versions.values()].map(diffFor).join('\n')
    expect(text.split('\n').some((l) => l.length > 200)).toBe(true)
  })
  it('totals match the files', () => {
    expect(changeSet.additions).toBe(changeSet.files.reduce((n, f) => n + f.additions, 0))
    expect(changeSet.deletions).toBe(changeSet.files.reduce((n, f) => n + f.deletions, 0))
  })
})
