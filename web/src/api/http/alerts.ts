import { alertSettingsGet, alertSettingsPut } from '../generated'
import type { AlertSettings } from '../areaTypes'
import { ok, type EventMappers } from './core'

export interface AlertsApi {
  getAlertSettings(): Promise<AlertSettings>
  putAlertSettings(input: AlertSettings): Promise<AlertSettings>
}

type Wire = Awaited<ReturnType<typeof alertSettingsGet<true>>>['data']

function fromWire(w: Wire): AlertSettings {
  return {
    enabled: w.enabled,
    kinds: w.kinds ?? [],
    delaySeconds: w.delay_seconds,
    pauseSeconds: w.pause_seconds,
    ...(w.quiet_from ? { quietFrom: w.quiet_from } : {}),
    ...(w.quiet_to ? { quietTo: w.quiet_to } : {}),
    ...(w.time_zone ? { timeZone: w.time_zone } : {}),
  }
}

export const alertsApi: AlertsApi = {
  async getAlertSettings() {
    return fromWire((await alertSettingsGet(ok)).data)
  },
  async putAlertSettings(s) {
    const quiet = s.quietFrom && s.quietTo
    const { data } = await alertSettingsPut({
      ...ok,
      body: {
        enabled: s.enabled,
        kinds: s.kinds,
        delay_seconds: s.delaySeconds,
        pause_seconds: s.pauseSeconds,
        ...(quiet ? { quiet_from: s.quietFrom, quiet_to: s.quietTo, time_zone: s.timeZone } : {}),
      },
    })
    return fromWire(data)
  },
}

export const alertsEvents: EventMappers = {
  'alerts.updated': () => [{ type: 'invalidate', key: ['alerts'] }],
}
