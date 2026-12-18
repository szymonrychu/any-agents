import type { ChangeSet, ForgeApproval, Review } from '../../types'
import { buildChanges, CHANGE_FILES, type FileVersions } from './changes'

const HOUR = 3_600_000
const iso = (ms: number) => new Date(ms).toISOString()
const HEAD = (c: string) => c.repeat(40)

/** The content of a held pull request: the same files as the push of the registry session, never pushed. */
function forgeChange(approvalId: string, sessionId: string, title: string, head: string, hidden: number, nowMs: number): { change: ChangeSet; files: Map<string, FileVersions> } {
  const built = buildChanges(CHANGE_FILES)
  const change: ChangeSet = {
    id: `forge-${approvalId}`,
    sessionId,
    version: 1,
    repository: 'example-org/deploy',
    branch: `forge/${approvalId}`,
    targetBranch: 'main',
    title,
    commits: [
      { sha: HEAD('7'), message: 'feat(registry): robot tokens expire after 90 days', author: 'infra-coder', at: iso(nowMs - 3 * HOUR) },
      { sha: head, message: 'docs(registry): runbook for rotating robot tokens', author: 'infra-coder', at: iso(nowMs - 2 * HOUR) },
    ],
    headSha: head,
    baseSha: HEAD('5'),
    upstreamSha: HEAD('5'),
    files: built.files,
    additions: built.additions,
    deletions: built.deletions,
    state: 'pending',
    approvalId,
    forge: true,
    force: false,
    lost: null,
    pushError: null,
    checks: [],
    hidden: hidden > 0 ? { count: hidden, places: [{ kind: 'secret', characters: 40, path: 'deploy/registry/values/robot-ci.yaml', line: 12, commit: null, size: null }] } : { count: 0, places: [] },
    warnings: [],
    warningTotals: [],
  }
  return { change, files: built.versions }
}

/** Three calls: a merge whose content has a hidden part, a new pull request, and a merge whose head is not known. */
export function buildForgeCalls(
  nowMs: number,
  calm: boolean,
  changes: Map<string, ChangeSet>,
  changeFiles: Map<string, Map<string, FileVersions>>,
  reviews: Map<string, Review>,
): Map<string, ForgeApproval> {
  const out = new Map<string, ForgeApproval>()
  if (calm) return out
  const base = { state: 'pending', agent: 'infra-coder', repository: 'example-org/deploy', approvable: true, checks: 'passed', note: '', expiresAt: iso(nowMs + 20 * HOUR), usedAt: null, decidedAt: null, comment: '' } as const
  const defs: { id: string; sessionId: string | null; call: Partial<ForgeApproval>; withChange: number | null }[] = [
    {
      id: 'fa-merge',
      sessionId: 's-4k',
      withChange: 1,
      call: { action: 'merge', number: '12', head: 'agents/rotate-registry-robot', base: 'main', title: 'Rotate the Registry robot token', text: 'Rotates the token of the CI robot.\nThe old token stops working when this lands.', link: 'https://git.example.com/example-org/deploy/pull/12', headSha: HEAD('8'), options: [{ name: 'method', value: 'squash' }, { name: 'delete branch', value: 'yes' }], checks: 'running' },
    },
    {
      id: 'fa-open',
      sessionId: null,
      withChange: 1,
      call: { action: 'open', number: null, head: 'agents/add-metrics', base: 'main', title: 'Count the runs of each state', text: 'Adds a counter for the runs of each state.', link: null, headSha: HEAD('9') },
    },
    {
      id: 'fa-merge-unknown',
      sessionId: 's-registry',
      withChange: null,
      call: { action: 'merge', number: '7', head: null, base: 'main', title: 'Add metrics to the queue', text: '', link: 'https://git.example.com/example-org/deploy/pull/7', headSha: null, approvable: false, checks: 'unknown', note: 'The head commit of this pull request is not known, so it cannot be approved.' },
    },
  ]
  for (const d of defs) {
    const call: ForgeApproval = { ...base, id: d.id, sessionId: d.sessionId, action: 'merge', number: null, head: null, base: null, title: '', text: '', link: null, headSha: null, changeId: null, options: [], ...d.call }
    if (d.withChange !== null) {
      const { change, files } = forgeChange(d.id, d.sessionId ?? '', call.title, call.headSha ?? HEAD('9'), d.withChange, nowMs)
      changes.set(change.id, change)
      changeFiles.set(change.id, files)
      reviews.set(change.id, { sessionId: change.sessionId, changeSetId: change.id, comments: [], viewed: [] })
      call.changeId = change.id
    }
    out.set(d.id, call)
  }
  return out
}
