import { meGet, systemGet } from '../generated'
import type { Person, SystemInfo } from '../types'
import { ok, request, type EventMappers } from './core'

export interface AccountApi {
  getSystem(): Promise<SystemInfo>
  getMe(): Promise<Person>
  /** GET /auth/session: renews the login when it is due; call it from a visible page only */
  renewSession(): Promise<Person>
}

async function getMe(): Promise<Person> {
  const { data } = await meGet(ok)
  return { id: data.actor.subject, name: data.actor.name, roles: data.roles, sessionExpiresAt: data.session.expires_at ?? null, operations: data.operations, lastVisitAt: data.last_visit_at ?? null }
}

export const accountApi: AccountApi = {
  async getSystem() {
    const { data } = await systemGet(ok)
    return {
      name: data.name,
      version: data.version,
      kagent: data.kagent,
      features: data.features,
      modules: data.modules.map((m) => ({ id: m.id, title: m.title, status: m.status, ...(m.url ? { url: m.url } : {}) })),
    }
  },
  getMe,
  async renewSession() {
    await request(new Request('/auth/session', { credentials: 'same-origin', headers: { Accept: 'application/json' } }))
    return getMe()
  },
}

export const accountEvents: EventMappers = {}
