import {
  approvalDecide,
  approvalGet,
  changeBlobGet,
  changeCommentAdd,
  changeCommentDelete,
  changeFileGet,
  changeGet,
  changeList,
  changeViewedSet,
  type Change,
  type ReviewComment as WireComment,
} from '../generated'
import { ApiError, isApiError } from '../types'
import type {
  ApproveInput,
  ChangeSet,
  ChangeWarning,
  FilePatch,
  FileText,
  HiddenPlace,
  NewReviewComment,
  Review,
  ReviewComment,
  SendBackInput,
  ServerEventInput,
} from '../types'
import { allPages, ok, type EventMappers } from './core'
import { sameRef } from '../changeRef'
import { toActor } from './map'

export interface ChangesApi {
  /** the change of a session that waits for a decision, else its newest one */
  getChangeSet(sessionId: string): Promise<ChangeSet>
  /** one change by id; it never moves: a new push is a new change and the old one is superseded */
  getChange(changeId: string): Promise<ChangeSet>
  /** every pending change of the session, one per branch */
  listPending(sessionId: string): Promise<ChangeSet[]>
  /** the pending change of the same repository and branch as this one, or null */
  getPendingChange(of: ChangeSet): Promise<ChangeSet | null>
  getFilePatch(changeId: string, path: string): Promise<FilePatch>
  getFileText(changeId: string, path: string, side: 'old' | 'new'): Promise<FileText>
  getReview(changeId: string): Promise<Review>
  setFileViewed(changeId: string, path: string, headSha: string, viewed: boolean): Promise<Review>
  addReviewComment(changeId: string, comment: NewReviewComment): Promise<ReviewComment>
  removeReviewComment(changeId: string, commentId: string): Promise<Review>
  /** refused with the current change when it was superseded; sends the head that was shown and nothing else */
  approveChangeSet(changeId: string, input: ApproveInput): Promise<ChangeSet>
  /** rejects with the note; the open review comments go with it. Refused as approve when it was superseded */
  sendBackChangeSet(changeId: string, input: SendBackInput): Promise<ChangeSet>
}

/** A held pull request or merge request is a change too, but it is never pushed: the push pages leave it out. */
export const isForgeChange = (c: Change): boolean => c.kind === 'forge'

export function toChange(c: Change, decidedBy?: ChangeSet['decidedBy']): ChangeSet {
  const places: HiddenPlace[] = (c.hidden?.places ?? []).map((p) => ({
    kind: p.kind,
    characters: p.characters,
    path: p.path ?? null,
    line: p.line ?? null,
    commit: p.commit ?? null,
    size: p.size ?? null,
  }))
  const warnings: ChangeWarning[] = (c.warnings ?? []).map((w) => ({ code: w.code, message: w.message, path: w.path ?? null, line: w.line ?? null, commit: w.commit ?? null }))
  return {
    id: c.id,
    sessionId: c.session_id,
    approvalId: c.approval_id,
    version: c.version,
    repository: c.repository,
    branch: c.ref.replace(/^refs\/heads\//, ''),
    targetBranch: c.target_branch,
    title: c.title,
    commits: c.commits.map((x) => ({ sha: x.sha, message: x.subject, author: x.author, at: x.at })),
    headSha: c.head_sha,
    baseSha: c.base_sha,
    upstreamSha: c.upstream_sha,
    files: c.files.map((f) => ({
      path: f.path,
      oldPath: f.old_path ?? null,
      status: f.status,
      additions: f.additions,
      deletions: f.deletions,
      binary: f.binary,
      generated: f.generated,
      tooLarge: f.too_large,
      lfs: f.lfs ? { oldSize: f.lfs.old_size ?? null, newSize: f.lfs.new_size ?? null } : null,
    })),
    additions: c.additions,
    deletions: c.deletions,
    state: c.state,
    forge: isForgeChange(c),
    force: c.force,
    lost: c.lost && typeof c.lost.count === 'number' ? { count: c.lost.count, foreign: c.lost.foreign ?? 0, commits: (c.lost.commits ?? []).map((x) => ({ sha: x.sha, subject: x.subject, author: x.author, at: x.at, foreign: x.foreign })) } : null,
    pushError: c.push_error ?? null,
    checks: c.checks.map((k) => ({ name: k.name, state: k.state, url: k.url ?? null })),
    hidden: { count: c.hidden?.count ?? 0, places },
    warnings,
    warningTotals: c.warning_totals ?? [],
    ...(decidedBy ? { decidedBy } : {}),
  }
}

function toComment(c: WireComment): ReviewComment {
  return { id: c.id, path: c.path, side: c.side as 'old' | 'new', line: c.line, body: c.body, author: c.author.name, headSha: c.head_sha, createdAt: c.created_at, outdated: c.outdated }
}

export function toReview(sessionId: string, c: Change): Review {
  return { sessionId, changeSetId: c.id, comments: c.comments.map(toComment), viewed: c.viewed_paths.map((path) => ({ path, headSha: c.head_sha })) }
}

async function load(sessionId: string): Promise<Change> {
  const list = await allPages((cursor) => changeList({ ...ok, query: { session_id: sessionId, cursor, limit: 200 } }).then((r) => r.data))
  const pushes = list.filter((c) => !isForgeChange(c as Change))
  const pick = pushes.find((c) => c.state === 'pending') ?? [...pushes].sort((a, b) => b.created_at.localeCompare(a.created_at))[0]
  if (!pick) throw new ApiError({ code: 'not_found', message: 'This session has no changes.', status: 404 })
  return pick as Change
}

async function get(id: string): Promise<Change> {
  const { data } = await changeGet({ ...ok, path: { id } })
  return data as Change
}

/** Builds a unified diff of one file from its structured hunks. */
export function hunksToDiff(oldPath: string, newPath: string, hunks: { header: string; lines: { kind: string; text: string }[] }[]): string {
  const out = [`--- a/${oldPath}`, `+++ b/${newPath}`]
  for (const h of hunks) {
    out.push(h.header)
    for (const l of h.lines) out.push((l.kind === 'add' ? '+' : l.kind === 'del' ? '-' : ' ') + l.text)
  }
  return out.join('\n') + '\n'
}

/** A refusal that carries the current change: the cache gets the mapped one, not the wire object. */
function withCurrent(e: unknown): never {
  if (isApiError(e) && e.current && typeof e.current === 'object' && 'head_sha' in e.current) {
    const cur = e.current as Change
    throw new ApiError({ code: e.code, message: e.message, detail: e.detail, retryable: e.retryable, status: e.status, current: toChange(cur), fields: e.fields })
  }
  throw e
}

async function withDecider(c: Change): Promise<ChangeSet> {
  if (c.state === 'pending') return toChange(c)
  const { data: a } = await approvalGet({ ...ok, path: { id: c.approval_id } })
  return toChange(c, a.decided_by ? toActor(a.decided_by, a.decided_at ?? c.created_at) : undefined)
}

async function decide(changeId: string, body: { decision: 'approve' | 'reject'; expected_head?: string; comment?: string; acknowledge_hidden?: boolean; acknowledge_lost?: boolean }): Promise<ChangeSet> {
  const before = await get(changeId)
  try {
    await approvalDecide({ ...ok, path: { id: before.approval_id }, body })
  } catch (e) {
    withCurrent(e)
  }
  return withDecider(await get(changeId))
}

export const changesApi: ChangesApi = {
  async getChangeSet(sessionId) {
    return withDecider(await get((await load(sessionId)).id))
  },

  async getChange(changeId) {
    return withDecider(await get(changeId))
  },

  async listPending(sessionId) {
    const list = await allPages((cursor) => changeList({ ...ok, query: { session_id: sessionId, state: 'pending', cursor, limit: 200 } }).then((r) => r.data))
    return list.filter((c) => !isForgeChange(c as Change)).map((c) => toChange(c as Change))
  },

  async getPendingChange(of) {
    return (await changesApi.listPending(of.sessionId)).find((c) => sameRef(c, of) && c.id !== of.id) ?? null
  },

  async getFilePatch(changeId, path) {
    const { data } = await changeFileGet({ ...ok, path: { id: changeId }, query: { path } })
    const f = data.file
    const diff = f.binary || f.too_large || !!f.lfs ? null : hunksToDiff(f.old_path ?? f.path, f.path, data.hunks)
    return { path, oldPath: f.old_path ?? null, changeId, diff }
  },

  async getFileText(changeId, path, side) {
    const { data } = await changeBlobGet({ ...ok, path: { id: changeId }, query: { path, side } })
    return { path, side, changeId, text: data.text, truncated: data.truncated, binary: data.binary }
  },

  async getReview(changeId) {
    const c = await get(changeId)
    return toReview(c.session_id, c)
  },

  async setFileViewed(changeId, path, headSha, viewed) {
    try {
      await changeViewedSet({ ...ok, path: { id: changeId }, body: { path, head_sha: headSha, viewed } })
    } catch (e) {
      withCurrent(e)
    }
    const c = await get(changeId)
    return toReview(c.session_id, c)
  },

  async addReviewComment(changeId, c) {
    try {
      const { data } = await changeCommentAdd({ ...ok, path: { id: changeId }, body: { path: c.path, side: c.side, line: c.line, body: c.body, head_sha: c.headSha } })
      return toComment(data)
    } catch (e) {
      withCurrent(e)
    }
  },

  async removeReviewComment(changeId, commentId) {
    await changeCommentDelete({ ...ok, path: { id: changeId, comment_id: commentId } })
    const c = await get(changeId)
    return toReview(c.session_id, c)
  },

  approveChangeSet(changeId, input) {
    return decide(changeId, { decision: 'approve', expected_head: input.headSha, ...(input.acknowledgeHidden ? { acknowledge_hidden: true } : {}), ...(input.acknowledgeLost ? { acknowledge_lost: true } : {}) })
  },

  sendBackChangeSet(changeId, input) {
    return decide(changeId, { decision: 'reject', expected_head: input.headSha, comment: input.note })
  },
}

export const changesEvents: EventMappers = {
  'change.updated': (d) => {
    const c = d as Change
    const cs = toChange(c)
    const review: ServerEventInput = { type: 'review.update', review: toReview(c.session_id, c) }
    // a held pull request call is not a push: only its own page follows it
    if (cs.forge) return [{ type: 'invalidate', key: ['change', cs.id] }, review]
    return [{ type: 'changeset.update', changeSet: cs }, review]
  },
}
