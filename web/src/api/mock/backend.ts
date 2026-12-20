import { parse } from 'yaml'
import type { Backend, ConsoleApi, StreamTransport } from '../client'
import { KIND_META, nextResourceVersion } from './fixtures/config'
import { Core, type Area, type MockOptions } from './core'
import { MockApi } from './api'
import { Simulation } from './sim'
import { SCENARIOS, type Scenario } from './world'

/** Looked for in the production bundle by `npm run check`: it must not be there. */
export const MOCK_MARKER = 'any-agents-mock-backend-marker'

/** In-memory backend: the whole ConsoleApi, the event stream and a world that moves on its own. */
export class MockBackend implements Backend {
  readonly core: Core
  readonly sim: Simulation
  readonly api: ConsoleApi
  readonly transport: StreamTransport
  private timer: ReturnType<typeof setInterval> | null = null
  private offlineTimer: ReturnType<typeof setTimeout> | null = null

  constructor(opts: MockOptions = {}) {
    this.core = new Core(opts)
    this.sim = new Simulation(this.core)
    this.api = new MockApi(this.core, this.sim)
    this.transport = { connect: (last, handlers) => this.core.subscribe(last, handlers) }
  }

  get scenario(): Scenario {
    return this.core.opts.scenario
  }

  /** Starts the movement. Frozen worlds do not move; the offline scenario loses the connection after 2 s, frozen or not. */
  start(): void {
    if (this.timer || this.offlineTimer) return
    if (this.core.opts.scenario === 'offline') {
      this.offlineTimer = setTimeout(() => this.setOffline(true), 2000)
    }
    if (!this.core.opts.frozen) this.timer = setInterval(() => this.sim.tick(), this.core.opts.tickMs)
  }

  stop(): void {
    if (this.timer) clearInterval(this.timer)
    if (this.offlineTimer) clearTimeout(this.offlineTimer)
    this.timer = this.offlineTimer = null
  }

  /** Test hook: a helper session changes a webhook or a schedule over MCP, and the event stream says so. */
  editTriggerOutside(kind: 'webhook' | 'schedule', name: string, patch: Record<string, unknown>, _who?: string, announce?: boolean): void {
    ;(this.api as MockApi).triggers.editOutside(kind, name, patch, announce)
  }

  /** Test hook: a tool of a tool server is renamed, and every skill that references it reads the new name. */
  renameSkillTool(server: string, name: string, to: string): void {
    ;(this.api as MockApi).renameTool(server, name, to)
  }

  /** One step of the world, by hand (tests, or a frozen page that needs a nudge). */
  tick(): void {
    this.sim.tick()
  }

  setOffline(offline: boolean): void {
    this.core.offline = offline
    if (offline) this.core.dropStreams('network')
  }

  signOut(): void {
    this.core.signedOut = true
    this.core.dropStreams('unauthenticated')
  }

  /** Test hook: a helper session changes a config object over MCP, and the event stream says so. */
  editConfigOutside(kind: string, name: string, edit: (yaml: string) => string, who = 'helper session'): void {
    const o = this.core.world.config.get(kind)?.find((x) => x.name === name)
    if (!o) throw new Error(`no ${kind} ${name}`)
    o.yaml = edit(o.yaml)
    o.object = { ...(parse(o.yaml) as Record<string, unknown>), ...(o.object.status ? { status: o.object.status } : {}) }
    o.resourceVersion = nextResourceVersion()
    const actor = this.core.actor('mcp', who)
    o.changedBy = actor
    const id = KIND_META.find((m) => m.kind === kind)?.id ?? kind
    this.core.emit({ type: 'config.changed', kind: id, namespace: o.namespace, name, deleted: false }, actor)
  }

  setFailing(areas: Iterable<Area>): void {
    this.core.failing = new Set(areas)
  }
}

export function parseScenario(value: string | null | undefined): Scenario {
  return (SCENARIOS as readonly string[]).includes(value ?? '') ? (value as Scenario) : 'busy'
}

export function optionsFromSearch(search: string): MockOptions {
  const q = new URLSearchParams(search)
  const seed = Number(q.get('seed'))
  return {
    scenario: parseScenario(q.get('scenario')),
    frozen: q.get('clock') === 'frozen',
    ...(Number.isFinite(seed) && q.get('seed') ? { seed } : {}),
  }
}

let instance: { key: string; backend: MockBackend } | null = null

/**
 * The mock for the current URL. One instance per scenario, kept for the life of the page, so state
 * survives client-side navigation. A reload starts again.
 */
export function getMockBackend(search = typeof window === 'undefined' ? '' : window.location.search): MockBackend {
  const opts = optionsFromSearch(search)
  const key = JSON.stringify(opts)
  if (instance && instance.key === key) return instance.backend
  instance?.backend.stop()
  const backend = new MockBackend(opts)
  backend.start()
  instance = { key, backend }
  return backend
}

export function resetMockBackend(): void {
  instance?.backend.stop()
  instance = null
}
