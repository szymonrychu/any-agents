/** Builds a unified diff (context 3) from two texts with a plain LCS over lines. */
export function unifiedDiff(oldPath: string | null, newPath: string | null, oldText: string, newText: string, context = 3): { diff: string; additions: number; deletions: number } {
  const a = oldText === '' ? [] : oldText.replace(/\n$/, '').split('\n')
  const b = newText === '' ? [] : newText.replace(/\n$/, '').split('\n')
  const n = a.length
  const m = b.length
  const dp: number[][] = Array.from({ length: n + 1 }, () => new Array<number>(m + 1).fill(0))
  for (let i = n - 1; i >= 0; i--) {
    for (let j = m - 1; j >= 0; j--) {
      dp[i]![j] = a[i] === b[j] ? dp[i + 1]![j + 1]! + 1 : Math.max(dp[i + 1]![j]!, dp[i]![j + 1]!)
    }
  }
  type Op = { t: ' ' | '-' | '+'; s: string }
  const ops: Op[] = []
  let i = 0
  let j = 0
  while (i < n && j < m) {
    if (a[i] === b[j]) {
      ops.push({ t: ' ', s: a[i]! })
      i++
      j++
    } else if (dp[i + 1]![j]! >= dp[i]![j + 1]!) {
      ops.push({ t: '-', s: a[i++]! })
    } else {
      ops.push({ t: '+', s: b[j++]! })
    }
  }
  while (i < n) ops.push({ t: '-', s: a[i++]! })
  while (j < m) ops.push({ t: '+', s: b[j++]! })

  const additions = ops.filter((o) => o.t === '+').length
  const deletions = ops.filter((o) => o.t === '-').length
  const head = [`--- ${oldPath ? `a/${oldPath}` : '/dev/null'}`, `+++ ${newPath ? `b/${newPath}` : '/dev/null'}`]
  if (additions + deletions === 0) return { diff: '', additions, deletions }

  // positions (old line, new line) before each op
  const pos: { o: number; nw: number }[] = []
  let oc = 1
  let nc = 1
  for (const op of ops) {
    pos.push({ o: oc, nw: nc })
    if (op.t !== '+') oc++
    if (op.t !== '-') nc++
  }
  const changed = ops.map((o, k) => (o.t === ' ' ? -1 : k)).filter((k) => k >= 0)
  const ranges: [number, number][] = []
  for (const k of changed) {
    const lo = Math.max(0, k - context)
    const hi = Math.min(ops.length - 1, k + context)
    const last = ranges[ranges.length - 1]
    if (last && lo <= last[1] + 1) last[1] = Math.max(last[1], hi)
    else ranges.push([lo, hi])
  }
  const lines = [...head]
  for (const [lo, hi] of ranges) {
    const slice = ops.slice(lo, hi + 1)
    const oldCount = slice.filter((o) => o.t !== '+').length
    const newCount = slice.filter((o) => o.t !== '-').length
    const start = pos[lo]!
    lines.push(`@@ -${oldCount === 0 ? start.o - 1 : start.o},${oldCount} +${newCount === 0 ? start.nw - 1 : start.nw},${newCount} @@`)
    for (const op of slice) lines.push(op.t + op.s)
  }
  return { diff: lines.join('\n') + '\n', additions, deletions }
}
