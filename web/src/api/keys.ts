/** Query keys of the data layer. Hooks, mutations and the stream reducer all use these. */
export const keys = {
  system: ['system'] as const,
  me: ['me'] as const,
  dashboard: ['dashboard'] as const,
  agents: ['agents'] as const,
  sessions: ['sessions'] as const,
  session: (id: string) => ['session', id] as const,
  transcript: (id: string) => ['transcript', id] as const,
  changeSet: (sessionId: string) => ['changeset', sessionId] as const,
  filePatch: (sessionId: string, headSha: string, path: string) => ['filepatch', sessionId, headSha, path] as const,
  fileText: (sessionId: string, headSha: string, side: string, path: string) =>
    ['filetext', sessionId, headSha, side, path] as const,
  review: (sessionId: string) => ['review', sessionId] as const,
  configKinds: ['config', 'kinds'] as const,
  configObjects: (kind: string) => ['config', 'objects', kind] as const,
  configObject: (kind: string, name: string) => ['config', 'object', kind, name] as const,
  webhooks: ['webhooks'] as const,
  webhook: (id: string) => ['webhook', id] as const,
  webhookRuns: (id: string) => ['webhook-runs', id] as const,
  schedules: ['schedules'] as const,
  schedule: (id: string) => ['schedule', id] as const,
  scheduleRuns: (id: string) => ['schedule-runs', id] as const,
}
