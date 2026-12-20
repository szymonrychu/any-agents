import { scheduleDelete, scheduleGet, scheduleList, schedulePreview, schedulePut, scheduleRun, scheduleSetPaused } from '../generated'
import type * as Wire from '../generated/types.gen'
import { ApiError, type Schedule, type StartedRun, type TriggerWrite } from '../types'
import { projectScope } from './tenants'
import { allPages, ok, type EventMappers } from './core'
import { toConditions, toManagedBy } from './managed'

export interface SchedulesApi {
  listSchedules(): Promise<Schedule[]>
  getSchedule(name: string): Promise<Schedule>
  /** no version creates; a stale version is a 409 with the current schedule */
  putSchedule(name: string, input: TriggerWrite): Promise<Schedule>
  deleteSchedule(name: string, version: string): Promise<void>
  setSchedulePaused(name: string, paused: boolean): Promise<Schedule>
  runScheduleNow(name: string): Promise<StartedRun>
  /** the next start times of a cron in a zone, as the server reads it */
  previewSchedule(cron: string, timeZone: string, count: number): Promise<string[]>
}

export function toSchedule(s: Wire.Schedule): Schedule {
  return {
    name: s.name,
    version: s.version,
    spec: s.spec,
    cron: s.cron,
    timeZone: s.time_zone,
    paused: s.paused,
    nextRuns: s.next_runs,
    lastRun: s.last_run ? { runId: s.last_run.run_id, at: s.last_run.at, state: s.last_run.state } : null,
    managedBy: toManagedBy(s.managed_by),
    conditions: toConditions(s.conditions),
  }
}

export const schedulesApi: SchedulesApi = {
  listSchedules: () => allPages(async (cursor) => (await scheduleList({ ...ok, query: { limit: 200, ...projectScope(), ...(cursor ? { cursor } : {}) } })).data).then((l) => l.map(toSchedule)),
  async getSchedule(name) {
    return toSchedule((await scheduleGet({ ...ok, path: { name } })).data)
  },
  async putSchedule(name, input) {
    try {
      const { data } = await schedulePut({ ...ok, path: { name }, body: { spec: input.spec, ...(input.version ? { version: input.version } : {}) } })
      return toSchedule(data)
    } catch (e) {
      if (e instanceof ApiError && e.code === 'conflict' && e.current && typeof e.current === 'object') {
        throw new ApiError({ code: e.code, message: e.message, detail: e.detail, status: e.status, retryable: e.retryable, current: toSchedule(e.current as Wire.Schedule) })
      }
      throw e
    }
  },
  async deleteSchedule(name, version) {
    await scheduleDelete({ ...ok, path: { name }, query: { version } })
  },
  async setSchedulePaused(name, paused) {
    return toSchedule((await scheduleSetPaused({ ...ok, path: { name }, body: { paused } })).data)
  },
  async runScheduleNow(name) {
    const { data } = await scheduleRun({ ...ok, path: { name } })
    return { runId: data.id, sessionId: data.session_id ?? null }
  },
  async previewSchedule(cron, timeZone, count) {
    const { data } = await schedulePreview({ ...ok, body: { cron, time_zone: timeZone, count } })
    return data.next_runs
  },
}

export const schedulesEvents: EventMappers = {
  'resource.updated': (data) => {
    const d = data as { resource?: { kind?: string; name?: string }; deleted?: boolean };
    return d.deleted && d.resource?.kind === 'schedules' && d.resource.name ? [{ type: 'schedule.removed', name: d.resource.name }] : [];
  },
  'schedule.updated': (data) => [{ type: 'schedule.upsert', schedule: toSchedule(data as Wire.Schedule) }],
}
