import type { AccountApi } from './http/account'
import type { AgentToolsApi } from './http/agenttools'
import type { AlertsApi } from './http/alerts'
import type { ChangesApi } from './http/changes'
import type { DashboardApi } from './http/dashboard'
import type { ForgeApi } from './http/forge'
import type { MatrixApi } from './http/matrix'
import type { MessagesApi } from './http/messages'
import type { PluginsApi } from './http/plugins'
import type { ProjectsApi } from './http/projects'
import type { RagApi } from './http/rag'
import type { SkillsApi } from './http/skills'
import type { SpecsApi } from './http/specs'
import type { QueueApi } from './http/queue'
import type { SchedulesApi } from './http/schedules'
import type { SessionsApi } from './http/sessions'
import type { SettingsApi } from './http/settings'
import type { UsageApi } from './http/usage'
import type { WebhooksApi } from './http/webhooks'
import type { ServerEvent } from './types'

export { ApiError, isApiError } from './types'

/**
 * One method per operation of the console API. All promise based. Failures are
 * ApiError; a 409 carries the current object in `error.current`.
 * Every UI action is one of these methods. Each area declares its own methods in src/api/http/<area>.ts.
 */
export type ConsoleApi = AccountApi &
  DashboardApi &
  SessionsApi &
  ChangesApi &
  ForgeApi &
  SettingsApi &
  WebhooksApi &
  SchedulesApi &
  MatrixApi &
  AlertsApi &
  AgentToolsApi &
  QueueApi &
  UsageApi &
  PluginsApi &
  ProjectsApi &
  SkillsApi &
  RagApi &
  SpecsApi &
  MessagesApi

export interface StreamHandlers {
  onOpen(): void
  /** `cursor` is where to resume after this event; null for an event that is not stored (a delta) */
  onEvent(event: ServerEvent, cursor: string | null): void
  /** the position is too old: reload the snapshot and start again from now */
  onReset(): void
  /** the server ends the stream on purpose: nobody renewed the login, it ended, or the role is gone */
  onClose(reason: 'paused' | 'ended' | 'forbidden'): void
  /** the login lasts this many more seconds (0: no known end) */
  onSession(expiresIn: number): void
  /** the connection broke; `unauthenticated` means a 401 (signed out), `unavailable` a 503 (retryAfterMs from Retry-After) */
  onError(reason: 'network' | 'unauthenticated' | 'unavailable', retryAfterMs?: number | null): void
}

/** Transport of the event streams. Streaming HTTP in production, in-memory in the mock. */
export interface StreamTransport {
  /** resume after the cursor (Last-Event-ID); returns a closer */
  connect(after: string | null, handlers: StreamHandlers): { close(): void }
  /** the stream of one open session; the mock has none, its events come on the main stream */
  connectSession?(sessionId: string, after: string | null, handlers: StreamHandlers): { close(): void }
}

/** What a data source gives the app: operations and the streams. */
export interface Backend {
  api: ConsoleApi
  transport: StreamTransport
  /** called when any request finds the login over */
  onSignedOut?(fn: () => void): () => void
}
