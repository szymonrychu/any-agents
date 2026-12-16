import type { TriggerRun, Webhook, WebhookInput, WebhookTestResult } from '../types'
import { type EventMappers, unavailable } from './core'

export interface WebhooksApi {
  listWebhooks(): Promise<Webhook[]>
  getWebhook(id: string): Promise<Webhook>
  createWebhook(input: WebhookInput): Promise<Webhook>
  updateWebhook(id: string, input: WebhookInput): Promise<Webhook>
  deleteWebhook(id: string): Promise<void>
  setWebhookEnabled(id: string, enabled: boolean): Promise<Webhook>
  testWebhook(id: string, samplePayload: string): Promise<WebhookTestResult>
  runWebhookNow(id: string): Promise<TriggerRun>
  listWebhookRuns(id: string): Promise<TriggerRun[]>
}

export const webhooksApi: WebhooksApi = {
  listWebhooks: () => unavailable('list webhooks'),
  getWebhook: () => unavailable('get webhook'),
  createWebhook: () => unavailable('create webhook'),
  updateWebhook: () => unavailable('update webhook'),
  deleteWebhook: () => unavailable('delete webhook'),
  setWebhookEnabled: () => unavailable('set webhook enabled'),
  testWebhook: () => unavailable('test webhook'),
  runWebhookNow: () => unavailable('run webhook now'),
  listWebhookRuns: () => unavailable('list webhook runs'),
}

/** Wire events of this area on the main stream, by event name, to what the cache takes. */
export const webhooksEvents: EventMappers = {}
