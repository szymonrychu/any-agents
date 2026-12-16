import type { EventMappers } from './core'

/** Filled in by the screen's own step: add its operations here. */
export type MatrixApi = Record<never, never>

export const matrixApi: MatrixApi = {}

/** Wire events of this area on the main stream, by event name, to what the cache takes. */
export const matrixEvents: EventMappers = {}
