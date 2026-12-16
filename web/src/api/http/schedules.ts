import type { Schedule, ScheduleInput, TriggerRun } from '../types'
import { type EventMappers, unavailable } from './core'

export interface SchedulesApi {
  listSchedules(): Promise<Schedule[]>
  getSchedule(id: string): Promise<Schedule>
  createSchedule(input: ScheduleInput): Promise<Schedule>
  updateSchedule(id: string, input: ScheduleInput): Promise<Schedule>
  deleteSchedule(id: string): Promise<void>
  setScheduleEnabled(id: string, enabled: boolean): Promise<Schedule>
  runScheduleNow(id: string): Promise<TriggerRun>
  listScheduleRuns(id: string): Promise<TriggerRun[]>
}

export const schedulesApi: SchedulesApi = {
  listSchedules: () => unavailable('list schedules'),
  getSchedule: () => unavailable('get schedule'),
  createSchedule: () => unavailable('create schedule'),
  updateSchedule: () => unavailable('update schedule'),
  deleteSchedule: () => unavailable('delete schedule'),
  setScheduleEnabled: () => unavailable('set schedule enabled'),
  runScheduleNow: () => unavailable('run schedule now'),
  listScheduleRuns: () => unavailable('list schedule runs'),
}

/** Wire events of this area on the main stream, by event name, to what the cache takes. */
export const schedulesEvents: EventMappers = {}
