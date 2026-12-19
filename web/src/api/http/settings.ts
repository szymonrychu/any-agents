import { exposedSecretList, resourceApply, resourceDelete, resourceGet, resourceKindList, resourceList, resourceSchemaGet, type Condition as WireCondition, type Resource } from '../generated'
import { ApiError, type ConfigKind, type ConfigObject, type ConfigObjectSummary, type ConfigSchema, type ExposedSecret, type SaveConfigInput, type SaveConfigResult } from '../types'
import { allPages, ok, type EventMappers } from './core'

export interface SettingsApi {
  listConfigKinds(): Promise<ConfigKind[]>
  getConfigSchema(kind: string): Promise<ConfigSchema>
  listConfigObjects(kind: string): Promise<ConfigObjectSummary[]>
  getConfigObject(kind: string, namespace: string, name: string): Promise<ConfigObject>
  /** 409 with the current object when resourceVersion moved; dryRun returns field errors */
  saveConfigObject(kind: string, namespace: string, name: string, input: SaveConfigInput): Promise<SaveConfigResult>
  /** "Copy as new" and a new object */
  createConfigObject(kind: string, namespace: string, name: string, yaml: string, dryRun?: boolean): Promise<SaveConfigResult>
  /** Secrets marked for discovery in a namespace: names and key names only */
  exposedSecrets(namespace: string): Promise<ExposedSecret[]>
  /** read_only error for objects that are not writable; the UI names what uses the object first */
  deleteConfigObject(kind: string, namespace: string, name: string, resourceVersion?: string): Promise<void>
}

/** A cluster-scoped kind has no namespace: the API says "_", the page address says "-". */
const ns = (namespace: string): string => namespace || '_'

function readiness(conditions: WireCondition[]): ConfigObject['readiness'] {
  const ready = conditions.find((c) => c.type === 'Ready')
  return !ready ? 'unknown' : ready.status === 'True' ? 'ready' : ready.status === 'False' ? 'not_ready' : 'unknown'
}

function summaryOf(r: Resource, conditions: ConfigObject['conditions']): string {
  const spec = (r.object.spec ?? {}) as Record<string, unknown>
  if (r.kind === 'matrixrooms') return String(spec.description || spec.roomID || '')
  const ready = conditions.find((c) => c.type === 'Ready')
  return ready?.message || String(spec.description ?? '')
}

export function toObject(r: Resource): ConfigObject {
  const conditions = r.conditions.map((c): ConfigObject['conditions'][number] => ({
    type: c.type,
    status: c.status === 'True' ? 'True' : c.status === 'False' ? 'False' : 'Unknown',
    reason: c.reason ?? '',
    message: c.message ?? '',
    lastTransitionTime: c.last_transition_time,
  }))
  const m = r.managed_by
  return {
    kind: r.kind,
    name: r.name,
    namespace: r.namespace ?? '',
    object: r.object,
    yaml: r.yaml,
    resourceVersion: r.version,
    managedBy: {
      source: m.source,
      writable: m.writable,
      ...(m.repository ? { repository: m.repository } : {}),
      ...(m.path ? { path: m.path } : {}),
      ...(m.web_url ? { webUrl: m.web_url } : {}),
      ...(m.reason ? { reason: m.reason } : {}),
    },
    usedBy: r.used_by.map((u) => ({ kind: u.kind, name: u.name, ...(u.namespace ? { namespace: u.namespace } : {}) })),
    conditions,
    readiness: readiness(r.conditions),
    summary: summaryOf(r, conditions),
  }
}

/** A 409 carries the stored object in the server's shape: the screens take it in theirs. */
function reshapeConflict(e: unknown): unknown {
  if (e instanceof ApiError && e.code === 'conflict' && e.current && typeof e.current === 'object' && 'version' in e.current) {
    return new ApiError({ code: 'conflict', message: e.message, detail: e.detail, status: e.status, current: toObject(e.current as Resource) })
  }
  return e
}

async function write(kind: string, namespace: string, name: string, body: { yaml: string; resource_version?: string; dry_run?: boolean }): Promise<SaveConfigResult> {
  try {
    const { data } = await resourceApply({ ...ok, path: { kind, namespace: ns(namespace), name }, body })
    return { ok: true, fieldErrors: [], object: toObject(data) }
  } catch (e) {
    if (e instanceof ApiError && e.code === 'validation') {
      return { ok: false, fieldErrors: e.fields.length ? [...e.fields] : [{ path: '', message: e.message }], object: null }
    }
    throw reshapeConflict(e)
  }
}

export const settingsApi: SettingsApi = {
  async listConfigKinds() {
    const items = await allPages(async (cursor) => (await resourceKindList({ ...ok, query: cursor ? { cursor } : {} })).data)
    return items.map((k) => ({ id: k.id, kind: k.kind, group: k.group, version: k.version, title: k.title, section: k.section, namespaced: k.namespaced, writable: k.writable }))
  },
  async getConfigSchema(kind) {
    const { data } = await resourceSchemaGet({ ...ok, path: { kind } })
    const props = ((data.schema as { properties?: Record<string, unknown> }).properties ?? {}) as Record<string, ConfigSchema['spec']>
    return { spec: props.spec ?? { type: 'object' }, status: props.status ?? null }
  },
  async listConfigObjects(kind) {
    const items = await allPages(async (cursor) => (await resourceList({ ...ok, path: { kind }, query: cursor ? { cursor } : {} })).data)
    return items.map((r) => {
      const { object: _o, yaml: _y, ...rest } = toObject(r)
      void _o
      void _y
      return rest
    })
  },
  async getConfigObject(kind, namespace, name) {
    const { data } = await resourceGet({ ...ok, path: { kind, namespace: ns(namespace), name } })
    return toObject(data)
  },
  saveConfigObject: (kind, namespace, name, input) => write(kind, namespace, name, { yaml: input.yaml, resource_version: input.resourceVersion, ...(input.dryRun ? { dry_run: true } : {}) }),
  createConfigObject: (kind, namespace, name, yaml, dryRun) => write(kind, namespace, name, { yaml, ...(dryRun ? { dry_run: true } : {}) }),
  async exposedSecrets(namespace) {
    return allPages(async (cursor) => (await exposedSecretList({ ...ok, query: { namespace, ...(cursor ? { cursor } : {}) } })).data)
  },
  async deleteConfigObject(kind, namespace, name, resourceVersion) {
    try {
      await resourceDelete({ ...ok, path: { kind, namespace: ns(namespace), name }, ...(resourceVersion ? { query: { resource_version: resourceVersion } } : {}) })
    } catch (e) {
      throw reshapeConflict(e)
    }
  },
}

/** An object of the cluster changed: the lists and the open object are read again. */
export const settingsEvents: EventMappers = {
  'resource.updated': (data) => {
    const d = data as { resource?: { kind?: string; namespace?: string; name?: string }; deleted?: boolean }
    const r = d.resource
    if (!r?.kind || !r.name) return []
    return [{ type: 'config.changed', kind: r.kind, namespace: r.namespace ?? '', name: r.name, deleted: Boolean(d.deleted) }]
  },
}
