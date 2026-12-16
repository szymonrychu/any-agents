import type { Backend, ConsoleApi } from '../client'
import { accountApi, accountEvents } from './account'
import { alertsApi, alertsEvents } from './alerts'
import { changesApi, changesEvents } from './changes'
import { onSignedOut, type EventMappers } from './core'
import { dashboardApi, dashboardEvents } from './dashboard'
import { matrixApi, matrixEvents } from './matrix'
import { queueApi, queueEvents } from './queue'
import { schedulesApi, schedulesEvents } from './schedules'
import { sessionStreamEvents, sessionsApi, sessionsEvents } from './sessions'
import { settingsApi, settingsEvents } from './settings'
import { createHttpTransport } from './stream'
import { webhooksApi, webhooksEvents } from './webhooks'

const api: ConsoleApi = {
  ...accountApi,
  ...dashboardApi,
  ...sessionsApi,
  ...changesApi,
  ...settingsApi,
  ...webhooksApi,
  ...schedulesApi,
  ...matrixApi,
  ...alertsApi,
  ...queueApi,
}

const events: EventMappers = {
  ...accountEvents,
  ...dashboardEvents,
  ...sessionsEvents,
  ...changesEvents,
  ...settingsEvents,
  ...webhooksEvents,
  ...schedulesEvents,
  ...matrixEvents,
  ...alertsEvents,
  ...queueEvents,
}

/** The data source of the shipped app: the server's own API on the same origin. */
export function createHttpBackend(): Backend {
  return { api, transport: createHttpTransport(events, sessionStreamEvents), onSignedOut }
}
