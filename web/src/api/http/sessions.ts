import type { AgentOption, SendMessageInput, SendMessageResult, Session, StartSessionInput, StopResult, TranscriptPage } from '../types'
import { type EventMappers, unavailable } from './core'

export interface SessionsApi {
  listAgents(): Promise<AgentOption[]>
  listSessions(): Promise<Session[]>
  getSession(id: string): Promise<Session>
  startSession(input: StartSessionInput): Promise<Session>
  renameSession(id: string, title: string): Promise<Session>
  archiveSession(id: string): Promise<Session>
  /** stops running children too; the result says how many */
  stopSession(id: string): Promise<StopResult>
  /** page backwards: no cursor is the newest page, then pass `olderCursor` */
  getTranscript(sessionId: string, opts?: { before?: string; limit?: number }): Promise<TranscriptPage>
  /** carries an idempotency key; the answer says what happens to the message */
  sendMessage(sessionId: string, input: SendMessageInput): Promise<SendMessageResult>
  answerQuestion(sessionId: string, questionId: string, answer: string[]): Promise<Session>
  decideTool(sessionId: string, approvalId: string, decision: { approved: boolean; note: string }): Promise<Session>
}

export const sessionsApi: SessionsApi = {
  listAgents: () => unavailable('list agents'),
  listSessions: () => unavailable('list sessions'),
  getSession: () => unavailable('get session'),
  startSession: () => unavailable('start session'),
  renameSession: () => unavailable('rename session'),
  archiveSession: () => unavailable('archive session'),
  stopSession: () => unavailable('stop session'),
  getTranscript: () => unavailable('get transcript'),
  sendMessage: () => unavailable('send message'),
  answerQuestion: () => unavailable('answer question'),
  decideTool: () => unavailable('decide tool'),
}

/** Wire events of this area on the main stream, by event name, to what the cache takes. */
export const sessionsEvents: EventMappers = {}

/** Wire events of the stream of one open session (item, delta, state, end). */
export const sessionStreamEvents: EventMappers = {}
