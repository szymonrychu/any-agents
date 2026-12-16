import type { EventMappers } from './core'

/** Filled in by the screen's own step: add its operations here. */
export type QueueApi = Record<never, never>

export const queueApi: QueueApi = {}

/** Wire events of this area on the main stream, by event name, to what the cache takes. */
export const queueEvents: EventMappers = {}
