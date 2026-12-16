import { describe, expect, it } from 'vitest'
import { unifiedDiff } from './diff'

describe('unifiedDiff', () => {
  it('counts changes and numbers hunks', () => {
    const old = 'a\nb\nc\nd\ne\nf\ng\nh\ni\nj\n'
    const nw = 'a\nb\nX\nd\ne\nf\ng\nh\ni\nj\nk\n'
    const r = unifiedDiff('f.txt', 'f.txt', old, nw)
    expect(r.additions).toBe(2)
    expect(r.deletions).toBe(1)
    expect(r.diff).toContain('@@ -1,6 +1,6 @@')
    expect(r.diff).toContain('-c\n+X')
    expect(r.diff.split('\n').filter((l) => l.startsWith('@@')).length).toBe(2)
  })
  it('handles added and deleted files', () => {
    expect(unifiedDiff(null, 'n', '', 'x\ny\n').diff).toContain('@@ -0,0 +1,2 @@')
    expect(unifiedDiff('o', null, 'x\n', '').diff).toContain('@@ -1,1 +0,0 @@')
  })
})
