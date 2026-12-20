import type { Backend, ConsoleApi } from '../client'
import { accountApi, accountEvents } from './account'
import { agentToolsApi } from './agenttools'
import { alertsApi, alertsEvents } from './alerts'
import { projectsEvents } from './projects'
import { changesApi, changesEvents } from './changes'
import { mergeMappers, onSignedOut, type EventMappers } from './core'
import { dashboardApi, dashboardEvents } from './dashboard'
import { forgeApi } from './forge'
import { matrixApi, matrixEvents } from './matrix'
import { messagesApi } from './messages'
import { pluginsApi } from './plugins'
import { projectsApi } from './projects'
import { ragApi } from './rag'
import { skillsApi } from './skills'
import { specsApi } from './specs'
import { queueApi, queueEvents } from './queue'
import { schedulesApi, schedulesEvents } from './schedules'
import { sessionStreamEvents, sessionsApi, sessionsEvents } from './sessions'
import { settingsApi, settingsEvents } from './settings'
import { createHttpTransport } from './stream'
import { usageApi } from './usage'
import { webhooksApi, webhooksEvents } from './webhooks'

const api: ConsoleApi = {
  ...accountApi,
  ...dashboardApi,
  ...sessionsApi,
  ...changesApi,
  ...forgeApi,
  ...settingsApi,
  ...webhooksApi,
  ...schedulesApi,
  ...matrixApi,
  ...alertsApi,
  ...agentToolsApi,
  ...queueApi,
  ...usageApi,
  ...pluginsApi,
  ...projectsApi,
  ...skillsApi,
  ...ragApi,
  ...specsApi,
  ...messagesApi,
}

const events: EventMappers = mergeMappers(
  accountEvents,
  dashboardEvents,
  sessionsEvents,
  changesEvents,
  settingsEvents,
  webhooksEvents,
  schedulesEvents,
  matrixEvents,
  alertsEvents,
  projectsEvents,
  queueEvents,
)

/** The data source of the shipped app: the server's own API on the same origin. */
export function createHttpBackend(): Backend {
  return { api, transport: createHttpTransport(events, sessionStreamEvents), onSignedOut }
}
