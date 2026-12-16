import type {
  AgentOption,
  ApproveInput,
  ChangeSet,
  ConfigKind,
  ConfigObject,
  ConfigObjectSummary,
  Dashboard,
  FilePatch,
  FileText,
  NewReviewComment,
  Person,
  Review,
  ReviewComment,
  SaveConfigInput,
  SaveConfigResult,
  Schedule,
  ScheduleInput,
  SecretOnce,
  SendBackInput,
  SendMessageInput,
  SendMessageResult,
  ServerEvent,
  Session,
  StartSessionInput,
  StopResult,
  TranscriptPage,
  TriggerRun,
  Webhook,
  WebhookInput,
  WebhookTestResult,
  SystemInfo,
} from './types'

export { ApiError, isApiError } from './types'

/**
 * One method per operation of the console API. All promise based. Failures are
 * ApiError; a 409 carries the current object in `error.current`.
 * Every UI action is one of these methods, named like the operation it becomes.
 */
export interface ConsoleApi {
  // system
  getSystem(): Promise<SystemInfo>

  // person
  getMe(): Promise<Person>
  renewSession(): Promise<Person>

  // dashboard
  getDashboard(): Promise<Dashboard>

  // sessions
  listAgents(): Promise<AgentOption[]>
  listSessions(): Promise<Session[]>
  getSession(id: string): Promise<Session>
  startSession(input: StartSessionInput): Promise<Session>
  renameSession(id: string, title: string): Promise<Session>
  archiveSession(id: string): Promise<Session>
  /** stops running children too; the result says how many */
  stopSession(id: string): Promise<StopResult>
  pauseSession(id: string): Promise<Session>
  resumeSession(id: string): Promise<Session>

  // transcript
  /** page backwards: no cursor is the newest page, then pass `olderCursor` */
  getTranscript(sessionId: string, opts?: { before?: string; limit?: number }): Promise<TranscriptPage>
  /** carries an idempotency key; the answer says what happens to the message */
  sendMessage(sessionId: string, input: SendMessageInput): Promise<SendMessageResult>
  answerQuestion(sessionId: string, questionId: string, answer: string[]): Promise<Session>
  decideTool(sessionId: string, approvalId: string, decision: { approved: boolean; note: string }): Promise<Session>

  // changes and review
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

  // settings
  listConfigKinds(): Promise<ConfigKind[]>
  listConfigObjects(kind: string): Promise<ConfigObjectSummary[]>
  getConfigObject(kind: string, name: string): Promise<ConfigObject>
  /** 409 with the current object when resourceVersion moved; dryRun returns field errors */
  saveConfigObject(kind: string, name: string, input: SaveConfigInput): Promise<SaveConfigResult>
  /** "Copy as new" */
  createConfigObject(kind: string, yaml: string, dryRun?: boolean): Promise<SaveConfigResult>
  /** read_only error for objects that are not writable; the UI names what uses the object first */
  deleteConfigObject(kind: string, name: string): Promise<void>

  // webhooks
  listWebhooks(): Promise<Webhook[]>
  getWebhook(id: string): Promise<Webhook>
  createWebhook(input: WebhookInput): Promise<{ webhook: Webhook; secret: SecretOnce }>
  updateWebhook(id: string, input: WebhookInput): Promise<Webhook>
  deleteWebhook(id: string): Promise<void>
  setWebhookEnabled(id: string, enabled: boolean): Promise<Webhook>
  rotateWebhookSecret(id: string): Promise<{ webhook: Webhook; secret: SecretOnce }>
  testWebhook(id: string, samplePayload: string): Promise<WebhookTestResult>
  runWebhookNow(id: string): Promise<TriggerRun>
  listWebhookRuns(id: string): Promise<TriggerRun[]>

  // schedules
  listSchedules(): Promise<Schedule[]>
  getSchedule(id: string): Promise<Schedule>
  createSchedule(input: ScheduleInput): Promise<Schedule>
  updateSchedule(id: string, input: ScheduleInput): Promise<Schedule>
  deleteSchedule(id: string): Promise<void>
  setScheduleEnabled(id: string, enabled: boolean): Promise<Schedule>
  runScheduleNow(id: string): Promise<TriggerRun>
  listScheduleRuns(id: string): Promise<TriggerRun[]>
}

export interface StreamHandlers {
  onOpen(): void
  onEvent(event: ServerEvent): void
  /** the connection broke; `unauthenticated` means a 401 (signed out) */
  onError(reason: 'network' | 'unauthenticated'): void
}

/** Transport of the one event stream per page. SSE in production, in-memory in the mock. */
export interface StreamTransport {
  /** resume after `lastEventId` (Last-Event-ID); returns a closer */
  connect(lastEventId: number | null, handlers: StreamHandlers): { close(): void }
}

/** What a data source gives the app: operations and the stream. */
export interface Backend {
  api: ConsoleApi
  transport: StreamTransport
}
