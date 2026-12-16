import type { Dashboard } from '../types'
import { type EventMappers, unavailable } from './core'

export interface DashboardApi {
  getDashboard(): Promise<Dashboard>
}

export const dashboardApi: DashboardApi = {
  getDashboard: () => unavailable('get dashboard'),
}

/** Wire events of this area on the main stream, by event name, to what the cache takes. */
export const dashboardEvents: EventMappers = {}
