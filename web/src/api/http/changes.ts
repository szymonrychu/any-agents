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
import { toActor } from './map'

export interface ChangesApi {
  /** the change of a session that waits for a decision, else its newest one */
  getChangeSet(sessionId: string): Promise<ChangeSet>
  getFilePatch(sessionId: string, path: string, headSha: string): Promise<FilePatch>
  getFileText(sessionId: string, path: string, side: 'old' | 'new', headSha: string): Promise<FileText>
  getReview(sessionId: string): Promise<Review>
  setFileViewed(sessionId: string, path: string, headSha: string, viewed: boolean): Promise<Review>
  addReviewComment(sessionId: string, comment: NewReviewComment): Promise<ReviewComment>
  removeReviewComment(sessionId: string, commentId: string): Promise<Review>
  /** refused with the current change when the head moved; sends the head that was shown and nothing else */
  approveChangeSet(sessionId: string, input: ApproveInput): Promise<ChangeSet>
  /** rejects with the note; the open review comments go with it. Refused as approve when the head moved */
  sendBackChangeSet(sessionId: string, input: SendBackInput): Promise<ChangeSet>
}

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
    })),
    additions: c.additions,
    deletions: c.deletions,
    state: c.state,
    force: c.force,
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

const changeIds = new Map<string, string>()

async function changeIdOf(sessionId: string): Promise<string> {
  const known = changeIds.get(sessionId)
  if (known) return known
  return (await load(sessionId)).id
}

async function load(sessionId: string): Promise<Change> {
  const list = await allPages((cursor) => changeList({ ...ok, query: { session_id: sessionId, cursor, limit: 200 } }).then((r) => r.data))
  const pick = list.find((c) => c.state === 'pending') ?? [...list].sort((a, b) => b.created_at.localeCompare(a.created_at))[0]
  if (!pick) throw new ApiError({ code: 'not_found', message: 'This session has no changes.', status: 404 })
  changeIds.set(sessionId, pick.id)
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

async function decide(sessionId: string, body: { decision: 'approve' | 'reject'; expected_head?: string; comment?: string; acknowledge_hidden?: boolean }): Promise<ChangeSet> {
  const id = await changeIdOf(sessionId)
  const before = await get(id)
  try {
    await approvalDecide({ ...ok, path: { id: before.approval_id }, body })
  } catch (e) {
    withCurrent(e)
  }
  const after = await get(id)
  const { data: a } = await approvalGet({ ...ok, path: { id: after.approval_id } })
  return toChange(after, a.decided_by ? toActor(a.decided_by, a.decided_at ?? after.created_at) : undefined)
}

/**
 * Every file read goes through here. The server answers for the live head, so the head is read again after the
 * read: when it moved, the answer is thrown away and the caller gets the current change with a conflict.
 * When the server takes the head with the read, the parameter goes in at this one place.
 */
async function readAtHead<T>(sessionId: string, headSha: string, read: (changeId: string) => Promise<T>): Promise<T> {
  const id = await changeIdOf(sessionId)
  const data = await read(id)
  const now = await get(id)
  if (now.head_sha !== headSha) {
    throw new ApiError({ code: 'conflict', message: 'The agent added commits while this file was loading.', status: 409, current: toChange(now) })
  }
  return data
}

export const changesApi: ChangesApi = {
  async getChangeSet(sessionId) {
    const c = await load(sessionId).then((x) => get(x.id))
    if (c.state === 'pending') return toChange(c)
    const { data: a } = await approvalGet({ ...ok, path: { id: c.approval_id } })
    return toChange(c, a.decided_by ? toActor(a.decided_by, a.decided_at ?? c.created_at) : undefined)
  },

  async getFilePatch(sessionId, path, headSha) {
    return readAtHead(sessionId, headSha, async (id) => {
      const { data } = await changeFileGet({ ...ok, path: { id }, query: { path } })
      const f = data.file
      const diff = f.binary || f.too_large ? null : hunksToDiff(f.old_path ?? f.path, f.path, data.hunks)
      return { path, oldPath: f.old_path ?? null, headSha, diff }
    })
  },

  async getFileText(sessionId, path, side, headSha) {
    return readAtHead(sessionId, headSha, async (id) => {
      const { data } = await changeBlobGet({ ...ok, path: { id }, query: { path, side } })
      return { path, side, headSha, text: data.text, truncated: data.truncated, binary: data.binary }
    })
  },

  async getReview(sessionId) {
    return toReview(sessionId, await get(await changeIdOf(sessionId)))
  },

  async setFileViewed(sessionId, path, headSha, viewed) {
    const id = await changeIdOf(sessionId)
    try {
      await changeViewedSet({ ...ok, path: { id }, body: { path, head_sha: headSha, viewed } })
    } catch (e) {
      withCurrent(e)
    }
    return toReview(sessionId, await get(id))
  },

  async addReviewComment(sessionId, c) {
    const id = await changeIdOf(sessionId)
    try {
      const { data } = await changeCommentAdd({ ...ok, path: { id }, body: { path: c.path, side: c.side, line: c.line, body: c.body, head_sha: c.headSha } })
      return toComment(data)
    } catch (e) {
      withCurrent(e)
    }
  },

  async removeReviewComment(sessionId, commentId) {
    const id = await changeIdOf(sessionId)
    await changeCommentDelete({ ...ok, path: { id, comment_id: commentId } })
    return toReview(sessionId, await get(id))
  },

  approveChangeSet(sessionId, input) {
    return decide(sessionId, { decision: 'approve', expected_head: input.headSha, ...(input.acknowledgeHidden ? { acknowledge_hidden: true } : {}) })
  },

  sendBackChangeSet(sessionId, input) {
    return decide(sessionId, { decision: 'reject', expected_head: input.headSha, comment: input.note })
  },
}

export const changesEvents: EventMappers = {
  'change.updated': (d) => {
    const c = d as Change
    const e: ServerEventInput[] = [{ type: 'changeset.update', changeSet: toChange(c) }, { type: 'review.update', review: toReview(c.session_id, c) }]
    return e
  },
}
