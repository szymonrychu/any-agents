import type * as Wire from '../generated/types.gen'
import type { Condition, ManagedBy, Variable } from '../types'

export function toManagedBy(m: Wire.ManagedBy): ManagedBy {
  return {
    source: m.source,
    writable: m.writable,
    ...(m.repository ? { repository: m.repository } : {}),
    ...(m.path ? { path: m.path } : {}),
    ...(m.web_url ? { webUrl: m.web_url } : {}),
    ...(m.reason ? { reason: m.reason } : {}),
  }
}

export function toConditions(list: Wire.Condition[] | undefined): Condition[] {
  return (list ?? []).map((c) => ({
    type: c.type,
    status: c.status as Condition['status'],
    reason: c.reason ?? '',
    message: c.message ?? '',
    lastTransitionTime: c.last_transition_time,
  }))
}

export function toVariables(list: Wire.Variable[] | undefined): Variable[] {
  return (list ?? []).map((v) => ({ name: v.name, description: v.description, ...(v.example ? { example: v.example } : {}) }))
}
