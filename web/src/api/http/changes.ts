import type { ApproveInput, ChangeSet, FilePatch, FileText, NewReviewComment, Review, ReviewComment, SendBackInput } from '../types'
import { type EventMappers, unavailable } from './core'

export interface ChangesApi {
  getChangeSet(sessionId: string): Promise<ChangeSet>
  getFilePatch(sessionId: string, path: string, headSha: string): Promise<FilePatch>
  getFileText(sessionId: string, path: string, side: 'old' | 'new', headSha: string): Promise<FileText>
  getReview(sessionId: string): Promise<Review>
  setFileViewed(sessionId: string, path: string, headSha: string, viewed: boolean): Promise<Review>
  addReviewComment(sessionId: string, comment: NewReviewComment): Promise<ReviewComment>
  removeReviewComment(sessionId: string, commentId: string): Promise<Review>
  /** 409 with the current ChangeSet when the head commit or version moved */
  approveChangeSet(sessionId: string, input: ApproveInput): Promise<ChangeSet>
  /** 409 as approve; the agent works again and may add commits */
  sendBackChangeSet(sessionId: string, input: SendBackInput): Promise<ChangeSet>
}

export const changesApi: ChangesApi = {
  getChangeSet: () => unavailable('get change set'),
  getFilePatch: () => unavailable('get file patch'),
  getFileText: () => unavailable('get file text'),
  getReview: () => unavailable('get review'),
  setFileViewed: () => unavailable('set file viewed'),
  addReviewComment: () => unavailable('add review comment'),
  removeReviewComment: () => unavailable('remove review comment'),
  approveChangeSet: () => unavailable('approve change set'),
  sendBackChangeSet: () => unavailable('send back change set'),
}

/** Wire events of this area on the main stream, by event name, to what the cache takes. */
export const changesEvents: EventMappers = {}
