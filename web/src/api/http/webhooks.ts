import {
  deliveryGet,
  deliveryList,
  deliveryReplay,
  resourceSchemaGet,
  webhookDelete,
  webhookGet,
  webhookList,
  webhookPut,
  webhookTest,
} from '../generated'
import type * as Wire from '../generated/types.gen'
import { ApiError, type Delivery, type JsonSchema, type Webhook, type WebhookTestResult, type TriggerWrite } from '../types'
import { projectScope } from './tenants'
import { allPages, ok, type EventMappers } from './core'
import { toConditions, toManagedBy, toVariables } from './managed'

export interface WebhooksApi {
  listWebhooks(): Promise<Webhook[]>
  getWebhook(name: string): Promise<Webhook>
  /** no version creates; a stale version is a 409 with the current webhook */
  putWebhook(name: string, input: TriggerWrite): Promise<Webhook>
  deleteWebhook(name: string, version: string): Promise<void>
  /** starts nothing: it only says what a delivery of this event would do */
  testWebhook(name: string, event: string, payload: Record<string, unknown>): Promise<WebhookTestResult>
  /** newest first, the last page the server gives for one request */
  listDeliveries(webhook: string): Promise<Delivery[]>
  getDelivery(id: string): Promise<Delivery>
  replayDelivery(id: string): Promise<Delivery>
  /** the spec schema of a console kind ("webhooks", "schedules"), or null when the server does not give one */
  getSpecSchema(kind: 'webhooks' | 'schedules'): Promise<JsonSchema | null>
}

export function toWebhook(w: Wire.Webhook): Webhook {
  return {
    name: w.name,
    version: w.version,
    spec: w.spec,
    url: w.url,
    enabled: w.enabled,
    signature: { type: w.signature.type, secretName: w.signature.secret_ref.name, secretKey: w.signature.secret_ref.key, configured: w.signature.configured },
    variables: toVariables(w.variables),
    lastDelivery: w.last_delivery ? { id: w.last_delivery.id, at: w.last_delivery.at, outcome: w.last_delivery.outcome } : null,
    managedBy: toManagedBy(w.managed_by),
    conditions: toConditions(w.conditions),
  }
}

export function toDelivery(d: Wire.Delivery): Delivery {
  return {
    id: d.id,
    webhook: d.webhook,
    receivedAt: d.received_at,
    event: d.event,
    outcome: d.outcome,
    ...(d.reason ? { reason: d.reason } : {}),
    ...(d.group_key ? { groupKey: d.group_key } : {}),
    ...(d.run_id ? { runId: d.run_id } : {}),
    ...(d.replay_of ? { replayOf: d.replay_of } : {}),
    ...(d.replayed_by ? { replayedBy: d.replayed_by.name } : {}),
    ...(d.payload ? { payload: d.payload } : {}),
  }
}

/** A 409 carries the current object in the wire shape; the screens read it in the UI shape. */
async function withCurrent<T>(call: Promise<T>, read: (wire: never) => unknown): Promise<T> {
  try {
    return await call
  } catch (e) {
    if (e instanceof ApiError && e.code === 'conflict' && e.current && typeof e.current === 'object') {
      throw new ApiError({ code: e.code, message: e.message, detail: e.detail, status: e.status, retryable: e.retryable, current: read(e.current as never) })
    }
    throw e
  }
}

export const webhooksApi: WebhooksApi = {
  listWebhooks: () => allPages(async (cursor) => (await webhookList({ ...ok, query: { limit: 200, ...projectScope(), ...(cursor ? { cursor } : {}) } })).data).then((l) => l.map(toWebhook)),
  async getWebhook(name) {
    return toWebhook((await webhookGet({ ...ok, path: { name } })).data)
  },
  putWebhook: (name, input) =>
    withCurrent(
      webhookPut({ ...ok, path: { name }, body: { spec: input.spec, ...(input.version ? { version: input.version } : {}) } }).then((r) => toWebhook(r.data)),
      (w: Wire.Webhook) => toWebhook(w),
    ),
  async deleteWebhook(name, version) {
    await webhookDelete({ ...ok, path: { name }, query: { version } })
  },
  async testWebhook(name, event, payload) {
    const { data } = await webhookTest({ ...ok, path: { name }, body: { event, payload } })
    return {
      matched: data.matched,
      ...(data.rule ? { rule: data.rule } : {}),
      ...(data.agent ? { agent: { namespace: data.agent.namespace, name: data.agent.name } } : {}),
      ...(data.group_key ? { groupKey: data.group_key } : {}),
      ...(data.title ? { title: data.title } : {}),
      ...(data.prompt ? { prompt: data.prompt } : {}),
      problems: data.problems,
      used: toVariables(data.used),
    }
  },
  async listDeliveries(webhook) {
    const { data } = await deliveryList({ ...ok, query: { webhook, limit: 30, ...projectScope() } })
    return data.items.map(toDelivery)
  },
  async getDelivery(id) {
    return toDelivery((await deliveryGet({ ...ok, path: { id } })).data)
  },
  async replayDelivery(id) {
    return toDelivery((await deliveryReplay({ ...ok, path: { id } })).data)
  },
  async getSpecSchema(kind) {
    try {
      const { data } = await resourceSchemaGet({ ...ok, path: { kind } })
      const root = data.schema as JsonSchema
      const spec = (root.properties as Record<string, JsonSchema> | undefined)?.spec
      return spec ?? root
    } catch {
      return null
    }
  },
}

export const webhooksEvents: EventMappers = {
  'webhook.updated': (data) => [{ type: 'webhook.upsert', webhook: toWebhook(data as Wire.Webhook) }],
  'resource.updated': (data) => {
    const d = data as { resource?: { kind?: string; name?: string }; deleted?: boolean };
    return d.deleted && d.resource?.kind === 'webhooks' && d.resource.name ? [{ type: 'webhook.removed', name: d.resource.name }] : [];
  },
  'delivery.received': (data) => [{ type: 'delivery.append', delivery: toDelivery(data as Wire.Delivery) }],
}
