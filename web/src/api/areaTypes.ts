// Shapes of Matrix, alerts, queue and activity, as the screens use them.
import type { OpenString } from './types'

export interface AgentRef {
  name: string
  namespace: string
}

// ---------- Matrix ----------

/** Every name in `names` was chosen by a stranger: show it as plain text, isolated, never as a link or markdown. */
export interface MatrixNames {
  title?: string
  inviteName?: string
  inviter?: string
  waiting: { userId: string; name: string; messages: number; lastAt: string }[]
  notice: string
}

export interface MatrixChat {
  roomId: string
  objectName: string
  configured: boolean
  kind: OpenString<'Direct' | 'Group' | 'Matrix' | 'Infrastructure'>
  membership: OpenString<'Join' | 'Invite' | 'Leave'>
  encrypted: boolean
  messageRequest: boolean
  memberCount: number
  lastEventAt: string | null
  access: { allowed: boolean; reason: string; rule?: string }
  agent: AgentRef | null
  /** why the chat waits for the owner: Invite, MessageRequest, WaitingPeople */
  needsYou: string[]
  names: MatrixNames
  pageUrl?: string
  /** the value of the chat as it was shown; every action sends it back */
  seen: string
}

export interface MatrixCandidate {
  pick: string
  name: string
  userId?: string
  facebookId?: string
}

export interface MatrixRequest {
  id: number
  action: OpenString<'Open' | 'Invite' | 'Accept'>
  state: OpenString<'PendingConfirmation' | 'Candidates' | 'Resolving' | 'Confirmed' | 'Creating' | 'Working' | 'Done' | 'Failed' | 'Rejected'>
  reason?: string
  agent: AgentRef | null
  roomId?: string
  createdAt: string
  decidedAt?: string
  decidedBy?: string
  names: { target?: string; targetKind?: string; chatTitle?: string; candidates: MatrixCandidate[]; notice: string }
  seen: string
}

export type MatrixTrigger = 'All' | 'Mention'

export interface AllowChatInput {
  seen: string
  agent?: AgentRef
  trigger?: MatrixTrigger
}

export interface ChatResult {
  result: OpenString<'Allowed' | 'AllowedAccepting' | 'AllowedAgentNotReady' | 'StillBlocked' | 'Blocked'>
  chat: MatrixChat
}

export interface RequestResult {
  result: OpenString<'Approved' | 'Rejected'>
  request: MatrixRequest
}

// ---------- alerts ----------

export const ALERT_KINDS = ['push_held', 'approval', 'question', 'run_failed', 'stop_unconfirmed', 'kagent_away'] as const

export interface AlertSettings {
  enabled: boolean
  kinds: string[]
  delaySeconds: number
  pauseSeconds: number
  /** HH:MM in timeZone */
  quietFrom?: string
  quietTo?: string
  timeZone?: string
}

// ---------- agent tools ----------

/** An operation that kagent agents may call, and whether the settings allow it now. */
export interface AgentTool {
  name: string
  kind: string
  summary: string
  enabled: boolean
}

// ---------- queue ----------

export interface WaitReason {
  code: OpenString<string>
  message: string
  since: string
  until?: string
}

export interface QueueEntry {
  position: number
  runId: string
  title: string
  agent: AgentRef
  priority: number
  queuedAt: string
  waitReason?: WaitReason
}

export interface QueueState {
  paused: boolean
  pauseReason?: string
  pausedAgents: AgentRef[]
  counts: Record<string, number>
  waiting: QueueEntry[]
  slots: { name: string; namespace: string; slotsTotal: number; slotsUsed: number; note?: string }[]
}

export const ACTIVE_STATES: readonly string[] = ['starting', 'running', 'waiting_input', 'waiting_approval', 'recovering']
export const WAITING_STATES: readonly string[] = ['held', 'queued']

export interface RunLine {
  id: string
  title: string
  agent: AgentRef
  state: OpenString<string>
  priority: number
  startedAt?: string
  sessionId?: string
  waitReason?: WaitReason
}

export interface Quota {
  key: string
  agent?: AgentRef
  used: number
  limit: number
  window: string
  resetsAt: string
  exhausted: boolean
  /** the group (repository, branch) the quota counts for; the server may not say */
  group?: string
  /** no limit is set: runs are only counted */
  unlimited?: boolean
}

export interface AuditRecord {
  id: string
  at: string
  actor: { kind: string; name: string; subject: string; via: string }
  operation: string
  kind: string
  target: string
  outcome: OpenString<'ok' | 'error' | 'refused'>
  code?: string
}

export interface AuditFilter {
  actor?: string
  operation?: string
}

export interface AuditPage {
  items: AuditRecord[]
  /** empty at the end */
  nextCursor: string
}

export interface PauseInput {
  agent?: AgentRef
  reason: string
}
