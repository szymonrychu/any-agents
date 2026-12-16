import {
  useMutation,
  useQuery,
  useQueryClient,
  type QueryClient,
  type UseMutationResult,
} from '@tanstack/react-query'
import { useCallback, useContext, useEffect, useMemo, useState, useSyncExternalStore } from 'react'
import { ConsoleContext, type ConsoleContextValue } from './context'
import type { ConsoleApi } from './client'
import { keys } from './keys'
import {
  isApiError,
  normalizeState,
  type AgentOption,
  type ApproveInput,
  type ChangeSet,
  type ConfigKind,
  type ConfigObject,
  type ConfigSchema,
  type ConfigObjectSummary,
  type ConnectionState,
  type Dashboard,
  type FilePatch,
  type FileText,
  type NewReviewComment,
  type Person,
  type Review,
  type SaveConfigInput,
  type SaveConfigResult,
  type Schedule,
  type SystemInfo,
  type ScheduleInput,
  type SendBackInput,
  type AnswerInput,
  type SendMessageResult,
  type Session,
  type StartSessionInput,
  type StopResult,
  type TranscriptItem,
  type TranscriptPage,
  type TriggerRun,
  type Webhook,
  type WebhookInput,
  type WebhookTestResult,
} from './types'

export function useConsole(): ConsoleContextValue {
  const v = useContext(ConsoleContext)
  if (!v) throw new Error('useConsole needs a ConsoleProvider above it')
  return v
}

export function useApi(): ConsoleApi {
  return useConsole().api
}

// ---------- reads ----------

export function useSystem() {
  const api = useApi()
  return useQuery<SystemInfo>({ queryKey: keys.system, queryFn: () => api.getSystem(), staleTime: 5 * 60_000 })
}

export function useMe() {
  const api = useApi()
  return useQuery<Person>({ queryKey: keys.me, queryFn: () => api.getMe(), staleTime: 60_000 })
}

export function useMarkVisit() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<void, Error, void>({ mutationFn: () => api.markVisit(), onSuccess: () => void qc.invalidateQueries({ queryKey: keys.me }) })
}

export function useApprovalTarget(id: string) {
  const api = useApi()
  return useQuery({ queryKey: ['approval-target', id], queryFn: () => api.getApprovalTarget(id), retry: false, staleTime: 0, gcTime: 0 })
}

export function useRunTarget(id: string) {
  const api = useApi()
  return useQuery({ queryKey: ['run-target', id], queryFn: () => api.getRunTarget(id), retry: false, staleTime: 0, gcTime: 0 })
}

export function useDashboard() {
  const api = useApi()
  return useQuery<Dashboard>({ queryKey: keys.dashboard, queryFn: () => api.getDashboard() })
}

export function useAgents() {
  const api = useApi()
  return useQuery<AgentOption[]>({ queryKey: keys.agents, queryFn: () => api.listAgents(), staleTime: 60_000 })
}

export interface SessionFilter {
  /** states to keep; unknown states match 'unknown' */
  states?: string[]
  agent?: string
  /** actor kinds that started it: person, webhook, schedule, mcp */
  startedBy?: string[]
  /** text in the title, case insensitive */
  search?: string
  includeArchived?: boolean
}

export function filterSessions(list: Session[], f: SessionFilter | undefined): Session[] {
  if (!f) return list.filter((s) => !s.archived)
  const q = f.search?.trim().toLowerCase()
  return list.filter(
    (s) =>
      (f.includeArchived || !s.archived) &&
      (!f.states?.length || f.states.includes(normalizeState(s.state))) &&
      (!f.agent || s.agent === f.agent) &&
      (!f.startedBy?.length || f.startedBy.includes(s.startedBy.kind)) &&
      (!q || s.title.toLowerCase().includes(q)),
  )
}

/** All sessions, flat, with parentId. Build the tree with buildSessionTree. Filters apply on the client. */
export function useSessions(filter?: SessionFilter) {
  const api = useApi()
  return useQuery<Session[], Error, Session[]>({
    queryKey: keys.sessions,
    queryFn: () => api.listSessions(),
    select: (list) => filterSessions(list, filter),
  })
}

export function useSession(id: string | undefined) {
  const api = useApi()
  return useQuery<Session>({ queryKey: keys.session(id ?? ''), queryFn: () => api.getSession(id!), enabled: !!id })
}

/** Streams the open session while the screen is mounted; the one event stream of the page goes on beside it. */
export function useSessionStream(sessionId: string | undefined) {
  const { controller } = useConsole()
  useEffect(() => (sessionId ? controller.watchSession(sessionId) : undefined), [controller, sessionId])
}

export interface TranscriptView {
  items: TranscriptItem[]
  isLoading: boolean
  error: Error | null
  hasOlder: boolean
  loadingOlder: boolean
  loadOlder: () => Promise<void>
  refetch: () => void
}

/** Newest page first, `loadOlder` pages backwards, live items arrive from the stream. */
export function useTranscript(sessionId: string | undefined): TranscriptView {
  const api = useApi()
  const qc = useQueryClient()
  const [loadingOlder, setLoadingOlder] = useState(false)
  const q = useQuery<TranscriptPage>({
    queryKey: keys.transcript(sessionId ?? ''),
    enabled: !!sessionId,
    queryFn: async () => {
      const fresh = await api.getTranscript(sessionId!)
      return mergeNewestPage(qc.getQueryData<TranscriptPage>(keys.transcript(sessionId!)), fresh)
    },
  })
  const olderCursor = q.data?.olderCursor ?? null
  const loadOlder = useCallback(async () => {
    if (!sessionId || !olderCursor || loadingOlder) return
    setLoadingOlder(true)
    try {
      const page = await api.getTranscript(sessionId, { before: olderCursor })
      qc.setQueryData<TranscriptPage>(keys.transcript(sessionId), (cur) => {
        if (!cur) return page
        const have = new Set(cur.items.map((i) => i.id))
        return { items: [...page.items.filter((i) => !have.has(i.id)), ...cur.items], olderCursor: page.olderCursor }
      })
    } finally {
      setLoadingOlder(false)
    }
  }, [api, qc, sessionId, olderCursor, loadingOlder])
  return {
    items: q.data?.items ?? EMPTY_ITEMS,
    isLoading: q.isLoading,
    error: q.error,
    hasOlder: olderCursor !== null,
    loadingOlder,
    loadOlder,
    refetch: () => void q.refetch(),
  }
}
const EMPTY_ITEMS: TranscriptItem[] = []

/** After a refetch keep the older pages already loaded when the new page continues them. */
export function mergeNewestPage(old: TranscriptPage | undefined, fresh: TranscriptPage): TranscriptPage {
  if (!old || old.items.length === 0) return fresh
  const firstId = fresh.items[0]?.id
  const idx = firstId ? old.items.findIndex((i) => i.id === firstId) : -1
  if (idx < 0) return fresh
  return { items: [...old.items.slice(0, idx), ...fresh.items], olderCursor: old.olderCursor }
}

export function useChangeSet(sessionId: string | undefined) {
  const api = useApi()
  return useQuery<ChangeSet>({ queryKey: keys.changeSet(sessionId ?? ''), queryFn: () => api.getChangeSet(sessionId!), enabled: !!sessionId })
}

export function useFilePatch(sessionId: string | undefined, path: string | undefined, headSha: string | undefined, opts: { enabled?: boolean } = {}) {
  const api = useApi()
  return useQuery<FilePatch>({
    queryKey: keys.filePatch(sessionId ?? '', headSha ?? '', path ?? ''),
    queryFn: () => api.getFilePatch(sessionId!, path!, headSha!),
    enabled: !!sessionId && !!path && !!headSha && (opts.enabled ?? true),
    staleTime: Infinity,
  })
}

export function useFileText(sessionId: string | undefined, path: string | undefined, side: 'old' | 'new', headSha: string | undefined, opts: { enabled?: boolean } = {}) {
  const api = useApi()
  return useQuery<FileText>({
    queryKey: keys.fileText(sessionId ?? '', headSha ?? '', side, path ?? ''),
    queryFn: () => api.getFileText(sessionId!, path!, side, headSha!),
    enabled: !!sessionId && !!path && !!headSha && (opts.enabled ?? false),
    staleTime: Infinity,
  })
}

export function useReview(sessionId: string | undefined) {
  const api = useApi()
  return useQuery<Review>({ queryKey: keys.review(sessionId ?? ''), queryFn: () => api.getReview(sessionId!), enabled: !!sessionId })
}

export function useConfigKinds() {
  const api = useApi()
  return useQuery<ConfigKind[]>({ queryKey: keys.configKinds, queryFn: () => api.listConfigKinds(), staleTime: 5 * 60_000 })
}

export function useConfigSchema(kind: string | undefined) {
  const api = useApi()
  return useQuery<ConfigSchema>({ queryKey: keys.configSchema(kind ?? ''), queryFn: () => api.getConfigSchema(kind!), enabled: !!kind, staleTime: 5 * 60_000 })
}

export function useConfigObjects(kind: string | undefined) {
  const api = useApi()
  return useQuery<ConfigObjectSummary[]>({ queryKey: keys.configObjects(kind ?? ''), queryFn: () => api.listConfigObjects(kind!), enabled: !!kind })
}

export function useConfigObject(kind: string | undefined, namespace: string | undefined, name: string | undefined) {
  const api = useApi()
  return useQuery<ConfigObject>({
    queryKey: keys.configObject(kind ?? '', namespace ?? '', name ?? ''),
    queryFn: () => api.getConfigObject(kind!, namespace!, name!),
    enabled: !!kind && namespace !== undefined && !!name,
  })
}

export function useWebhooks() {
  const api = useApi()
  return useQuery<Webhook[]>({ queryKey: keys.webhooks, queryFn: () => api.listWebhooks() })
}
export function useWebhook(id: string | undefined) {
  const api = useApi()
  return useQuery<Webhook>({ queryKey: keys.webhook(id ?? ''), queryFn: () => api.getWebhook(id!), enabled: !!id })
}
export function useWebhookRuns(id: string | undefined) {
  const api = useApi()
  return useQuery<TriggerRun[]>({ queryKey: keys.webhookRuns(id ?? ''), queryFn: () => api.listWebhookRuns(id!), enabled: !!id })
}
export function useSchedules() {
  const api = useApi()
  return useQuery<Schedule[]>({ queryKey: keys.schedules, queryFn: () => api.listSchedules() })
}
export function useSchedule(id: string | undefined) {
  const api = useApi()
  return useQuery<Schedule>({ queryKey: keys.schedule(id ?? ''), queryFn: () => api.getSchedule(id!), enabled: !!id })
}
export function useScheduleRuns(id: string | undefined) {
  const api = useApi()
  return useQuery<TriggerRun[]>({ queryKey: keys.scheduleRuns(id ?? ''), queryFn: () => api.listScheduleRuns(id!), enabled: !!id })
}

// ---------- connection ----------

export type Connection = ConnectionState & {
  /** skip the wait and connect now */
  tryNow: () => void
}

export function useConnection(): Connection {
  const { controller } = useConsole()
  const state = useSyncExternalStore(controller.subscribe, controller.getConnection, controller.getConnection)
  return useMemo(() => ({ ...state, tryNow: () => controller.tryNow() }), [state, controller])
}

// ---------- mutations ----------

export function newIdempotencyKey(): string {
  return globalThis.crypto?.randomUUID?.() ?? `k-${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`
}

/** A 409 carries the current object. Put it in the cache so the screen shows the new version. */
function keepCurrentOnConflict<T>(qc: QueryClient, key: readonly unknown[], e: unknown, guard?: (v: unknown) => v is T) {
  if (isApiError(e) && e.code === 'conflict' && e.current && (!guard || guard(e.current))) qc.setQueryData(key, e.current)
}

const isChangeSet = (v: unknown): v is ChangeSet => typeof v === 'object' && v !== null && 'headSha' in v
const isConfigObject = (v: unknown): v is ConfigObject => typeof v === 'object' && v !== null && 'resourceVersion' in v

function putSession(qc: QueryClient, s: Session) {
  qc.setQueryData(keys.session(s.id), s)
  qc.setQueryData<Session[]>(keys.sessions, (l) => l?.map((x) => (x.id === s.id ? s : x)))
}

export function useStartSession() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<Session, Error, StartSessionInput>({
    mutationFn: (v) => api.startSession(v),
    onSuccess: (s) => {
      qc.setQueryData(keys.session(s.id), s)
      qc.setQueryData<Session[]>(keys.sessions, (l) => (l && !l.some((x) => x.id === s.id) ? [...l, s] : l))
    },
  })
}

export function useRenameSession(id: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<Session, Error, string>({ mutationFn: (title) => api.renameSession(id, title), onSuccess: (s) => putSession(qc, s) })
}
export function useArchiveSession(id: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<Session, Error, void>({ mutationFn: () => api.archiveSession(id), onSuccess: (s) => putSession(qc, s) })
}
export function useStopSession(id: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<StopResult, Error, { includeChildren: boolean } | undefined>({
    mutationFn: (opts) => api.stopSession(id, opts),
    onSuccess: (r) => {
      putSession(qc, r.session)
      void qc.invalidateQueries({ queryKey: keys.sessions })
    },
  })
}

export function useRecoverSession(id: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<Session, Error, void>({ mutationFn: () => api.recoverSession(id), onSuccess: (s) => putSession(qc, s) })
}

export function useDeleteSession(id: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<void, Error, { force: boolean } | undefined>({
    mutationFn: (opts) => api.deleteSession(id, opts),
    onSuccess: () => {
      qc.setQueryData<Session[]>(keys.sessions, (l) => l?.filter((s) => s.id !== id))
      qc.removeQueries({ queryKey: keys.session(id) })
    },
  })
}

export function useRetryRun() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<Session, Error, string>({
    mutationFn: (runId) => api.retryRun(runId),
    onSuccess: () => void qc.invalidateQueries({ queryKey: keys.sessions }),
  })
}

export interface SendMessageVars {
  text: string
  /** keep the same key to retry the same message without sending it twice */
  idempotencyKey?: string
}

/**
 * Sends a message. The line appears at once as "sending" and is replaced by the server's answer,
 * which says what happens to it. On failure the line is removed and the text is still in the caller's hands.
 */
export function useSendMessage(sessionId: string): UseMutationResult<SendMessageResult, Error, SendMessageVars, { pendingId: string }> {
  const api = useApi()
  const qc = useQueryClient()
  const key = keys.transcript(sessionId)
  return useMutation<SendMessageResult, Error, SendMessageVars, { pendingId: string }>({
    mutationFn: (v) => api.sendMessage(sessionId, { text: v.text, idempotencyKey: v.idempotencyKey ?? newIdempotencyKey() }),
    onMutate: (v) => {
      const at = new Date().toISOString()
      const pendingId = `pending-${v.idempotencyKey ?? at}`
      const item: TranscriptItem = { id: pendingId, at, kind: 'person_message', text: v.text, delivery: 'sending', actor: { kind: 'person', name: 'you', at } }
      qc.setQueryData<TranscriptPage>(key, (p) => (p ? { ...p, items: [...p.items, item] } : p))
      return { pendingId }
    },
    onSuccess: (r, _v, ctx) => {
      qc.setQueryData<TranscriptPage>(key, (p) =>
        p ? { ...p, items: p.items.map((i) => (i.id === ctx.pendingId && i.kind === 'person_message' ? { ...i, delivery: r.delivery } : i)) } : p,
      )
      if (r.delivery === 'queued') void qc.invalidateQueries({ queryKey: keys.sessions })
    },
    onError: (_e, _v, ctx) => {
      if (ctx) qc.setQueryData<TranscriptPage>(key, (p) => (p ? { ...p, items: p.items.filter((i) => i.id !== ctx.pendingId) } : p))
    },
  })
}

function settleApproval(qc: QueryClient, sessionId: string, approvalId: string, decision: { approved: boolean; note: string } | null) {
  qc.setQueryData<TranscriptPage>(keys.transcript(sessionId), (p) =>
    p
      ? {
          ...p,
          items: p.items.map((i) =>
            i.kind === 'question' && i.approvalId === approvalId ? { ...i, answered: true } : i.kind === 'approval_request' && i.approvalId === approvalId ? { ...i, decision: decision ?? { approved: true, note: '' } } : i,
          ),
        }
      : p,
  )
  void qc.invalidateQueries({ queryKey: keys.session(sessionId) })
}

export function useAnswerQuestion(sessionId: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<void, Error, { approvalId: string; answers: AnswerInput[] }>({
    mutationFn: (v) => api.answerQuestion(v.approvalId, v.answers),
    onSuccess: (_r, v) => settleApproval(qc, sessionId, v.approvalId, null),
  })
}

export function useDecideTool(sessionId: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<void, Error, { approvalId: string; approved: boolean; note: string }>({
    mutationFn: (v) => api.decideTool(v.approvalId, { approved: v.approved, note: v.note }),
    onSuccess: (_r, v) => settleApproval(qc, sessionId, v.approvalId, { approved: v.approved, note: v.note }),
  })
}

export function useSetFileViewed(sessionId: string) {
  const api = useApi()
  const qc = useQueryClient()
  const key = keys.review(sessionId)
  return useMutation<Review, Error, { path: string; headSha: string; viewed: boolean }, { before?: Review }>({
    mutationFn: (v) => api.setFileViewed(sessionId, v.path, v.headSha, v.viewed),
    onMutate: (v) => {
      const before = qc.getQueryData<Review>(key)
      qc.setQueryData<Review>(key, (r) => {
        if (!r) return r
        const rest = r.viewed.filter((x) => !(x.path === v.path && x.headSha === v.headSha))
        return { ...r, viewed: v.viewed ? [...rest, { path: v.path, headSha: v.headSha }] : rest }
      })
      return { before }
    },
    onError: (e, _v, ctx) => {
      if (ctx?.before) qc.setQueryData(key, ctx.before)
      keepCurrentOnConflict(qc, keys.changeSet(sessionId), e, isChangeSet)
    },
    onSuccess: (r) => qc.setQueryData(key, r),
  })
}

export function useAddReviewComment(sessionId: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (c: NewReviewComment) => api.addReviewComment(sessionId, c),
    onSuccess: (c) => qc.setQueryData<Review>(keys.review(sessionId), (r) => (r ? { ...r, comments: [...r.comments.filter((x) => x.id !== c.id), c] } : r)),
    onError: (e) => keepCurrentOnConflict(qc, keys.changeSet(sessionId), e, isChangeSet),
  })
}

export function useRemoveReviewComment(sessionId: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<Review, Error, string>({ mutationFn: (id) => api.removeReviewComment(sessionId, id), onSuccess: (r) => qc.setQueryData(keys.review(sessionId), r) })
}

export function useApproveChangeSet(sessionId: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<ChangeSet, Error, ApproveInput>({
    mutationFn: (v) => api.approveChangeSet(sessionId, v),
    onSuccess: (cs) => qc.setQueryData(keys.changeSet(sessionId), cs),
    onError: (e) => keepCurrentOnConflict(qc, keys.changeSet(sessionId), e, isChangeSet),
  })
}

export function useSendBackChangeSet(sessionId: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<ChangeSet, Error, SendBackInput>({
    mutationFn: (v) => api.sendBackChangeSet(sessionId, v),
    onSuccess: (cs) => qc.setQueryData(keys.changeSet(sessionId), cs),
    onError: (e) => keepCurrentOnConflict(qc, keys.changeSet(sessionId), e, isChangeSet),
  })
}

export function useSaveConfigObject(kind: string, namespace: string, name: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<SaveConfigResult, Error, SaveConfigInput>({
    mutationFn: (v) => api.saveConfigObject(kind, namespace, name, v),
    onSuccess: (r, v) => {
      if (r.ok && !v.dryRun) {
        qc.setQueryData(keys.configObject(kind, namespace, name), r.object)
        void qc.invalidateQueries({ queryKey: keys.configObjects(kind) })
      }
    },
    onError: (e) => keepCurrentOnConflict(qc, keys.configObject(kind, namespace, name), e, isConfigObject),
  })
}

export function useCreateConfigObject(kind: string, namespace: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<SaveConfigResult, Error, { name: string; yaml: string; dryRun?: boolean }>({
    mutationFn: (v) => api.createConfigObject(kind, namespace, v.name, v.yaml, v.dryRun),
    onSuccess: (r, v) => {
      if (r.ok && !v.dryRun) void qc.invalidateQueries({ queryKey: keys.configObjects(kind) })
    },
  })
}

export function useDeleteConfigObject(kind: string, namespace: string, name: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<void, Error, string | undefined>({
    mutationFn: (resourceVersion) => api.deleteConfigObject(kind, namespace, name, resourceVersion),
    onSuccess: () => {
      qc.setQueryData<ConfigObjectSummary[]>(keys.configObjects(kind), (l) => l?.filter((x) => !(x.name === name && x.namespace === namespace)))
      qc.removeQueries({ queryKey: keys.configObject(kind, namespace, name) })
    },
  })
}

export function useCreateWebhook() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<Webhook, Error, WebhookInput>({
    mutationFn: (v) => api.createWebhook(v),
    onSuccess: (r) => qc.setQueryData<Webhook[]>(keys.webhooks, (l) => (l ? [...l.filter((w) => w.id !== r.id), r] : l)),
  })
}
export function useUpdateWebhook(id: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<Webhook, Error, WebhookInput>({ mutationFn: (v) => api.updateWebhook(id, v), onSuccess: (w) => qc.setQueryData(keys.webhook(id), w) })
}
export function useDeleteWebhook(id: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<void, Error, void>({
    mutationFn: () => api.deleteWebhook(id),
    onSuccess: () => qc.setQueryData<Webhook[]>(keys.webhooks, (l) => l?.filter((w) => w.id !== id)),
  })
}
export function useSetWebhookEnabled(id: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<Webhook, Error, boolean>({ mutationFn: (on) => api.setWebhookEnabled(id, on), onSuccess: (w) => qc.setQueryData(keys.webhook(id), w) })
}
export function useTestWebhook(id: string) {
  const api = useApi()
  return useMutation<WebhookTestResult, Error, string>({ mutationFn: (payload) => api.testWebhook(id, payload) })
}
export function useRunWebhookNow(id: string) {
  const api = useApi()
  return useMutation<TriggerRun, Error, void>({ mutationFn: () => api.runWebhookNow(id) })
}

export function useCreateSchedule() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<Schedule, Error, ScheduleInput>({
    mutationFn: (v) => api.createSchedule(v),
    onSuccess: (s) => qc.setQueryData<Schedule[]>(keys.schedules, (l) => (l ? [...l.filter((x) => x.id !== s.id), s] : l)),
  })
}
export function useUpdateSchedule(id: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<Schedule, Error, ScheduleInput>({ mutationFn: (v) => api.updateSchedule(id, v), onSuccess: (s) => qc.setQueryData(keys.schedule(id), s) })
}
export function useDeleteSchedule(id: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<void, Error, void>({
    mutationFn: () => api.deleteSchedule(id),
    onSuccess: () => qc.setQueryData<Schedule[]>(keys.schedules, (l) => l?.filter((s) => s.id !== id)),
  })
}
export function useSetScheduleEnabled(id: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<Schedule, Error, boolean>({ mutationFn: (on) => api.setScheduleEnabled(id, on), onSuccess: (s) => qc.setQueryData(keys.schedule(id), s) })
}
export function useRunScheduleNow(id: string) {
  const api = useApi()
  return useMutation<TriggerRun, Error, void>({ mutationFn: () => api.runScheduleNow(id) })
}

export function useRenewSession() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<Person, Error, void>({ mutationFn: () => api.renewSession(), onSuccess: (p) => qc.setQueryData(keys.me, p) })
}
