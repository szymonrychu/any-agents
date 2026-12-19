import { usageGet, type UsageGetResponse } from '../generated'
import type { Usage, UsageBucket, UsageRange } from '../types'
import { ok } from './core'

export interface UsageApi {
  getUsage(range: UsageRange): Promise<Usage>
}

const bucket = (b: UsageGetResponse['total'][number]): UsageBucket => ({
  start: b.start,
  sessions: b.sessions,
  runsSucceeded: b.runs_succeeded,
  runsFailed: b.runs_failed,
  runSeconds: b.run_seconds,
})

export const usageApi: UsageApi = {
  async getUsage(range) {
    const u = (await usageGet({ ...ok, query: { range } })).data
    return {
      range,
      stepSeconds: u.step_seconds,
      total: u.total.map(bucket),
      agents: u.agents.map((a) => ({ agent: a.agent, buckets: a.buckets.map(bucket) })),
    }
  },
}
