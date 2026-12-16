import type { ConfigKind, ConfigObject, ConfigObjectSummary, SaveConfigInput, SaveConfigResult } from '../types'
import { type EventMappers, unavailable } from './core'

export interface SettingsApi {
  listConfigKinds(): Promise<ConfigKind[]>
  listConfigObjects(kind: string): Promise<ConfigObjectSummary[]>
  getConfigObject(kind: string, name: string): Promise<ConfigObject>
  /** 409 with the current object when resourceVersion moved; dryRun returns field errors */
  saveConfigObject(kind: string, name: string, input: SaveConfigInput): Promise<SaveConfigResult>
  /** "Copy as new" */
  createConfigObject(kind: string, yaml: string, dryRun?: boolean): Promise<SaveConfigResult>
  /** read_only error for objects that are not writable; the UI names what uses the object first */
  deleteConfigObject(kind: string, name: string): Promise<void>
}

export const settingsApi: SettingsApi = {
  listConfigKinds: () => unavailable('list config kinds'),
  listConfigObjects: () => unavailable('list config objects'),
  getConfigObject: () => unavailable('get config object'),
  saveConfigObject: () => unavailable('save config object'),
  createConfigObject: () => unavailable('create config object'),
  deleteConfigObject: () => unavailable('delete config object'),
}

/** Wire events of this area on the main stream, by event name, to what the cache takes. */
export const settingsEvents: EventMappers = {}
