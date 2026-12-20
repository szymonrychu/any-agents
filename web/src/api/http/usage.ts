import { usageGet, type UsageGetResponse } from '../generated'
import type { Usage, UsageBucket, UsageRange } from '../types'
import { ok } from './core'
import { projectScope } from './tenants'

export interface UsageApi {
  getUsage(range: UsageRange): Promise<Usage>
}

const bucket = (b: UsageGetResponse['total'][number]): UsageBucket => ({
  start: b.start,
  sessions: b.sessions,
  runsSucceeded: b.runs_succeeded,
  runsFailed: b.runs_failed,
  runSeconds: b.run_seconds,
  inputTokens: b.input_tokens,
  outputTokens: b.output_tokens,
  cachedTokens: b.cached_input_tokens,
  cost: b.cost,
})

export const usageApi: UsageApi = {
  async getUsage(range) {
    const u = (await usageGet({ ...ok, query: { range, ...projectScope() } })).data
    return {
      range,
      stepSeconds: u.step_seconds,
      total: u.total.map(bucket),
      agents: u.agents.map((a) => ({ agent: a.agent, buckets: a.buckets.map(bucket) })),
      agentsWithoutUsage: u.agents_without_usage,
      unpricedModels: u.unpriced_models,
    }
  },
}
