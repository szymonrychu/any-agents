import {
  keepPreviousData,
  useInfiniteQuery,
  useIsMutating,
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
  type Usage,
  type UsageRange,
  type ApproveInput,
  type ChangeSet,
  type ForgeApproval,
  type ForgeDecision,
  type ConfigKind,
  type ExposedSecret,
  type ConfigObject,
  type ConfigSchema,
  type ConfigObjectSummary,
  type ConnectionState,
  type Dashboard,
  type NewReviewComment,
  type Person,
  type Review,
  type SaveConfigInput,
  type SaveConfigResult,
  type Schedule,
  type SystemInfo,
  type SendBackInput,
  type AnswerInput,
  type SendMessageResult,
  type Session,
  type StartSessionInput,
  type StopResult,
  type TranscriptItem,
  type TranscriptPage,
  type Delivery,
  type JsonSchema,
  type StartedRun,
  type TriggerWrite,
  type Webhook,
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

export function useUsage(range: UsageRange) {
  const api = useApi()
  return useQuery<Usage>({
    queryKey: keys.usage(range),
    queryFn: () => api.getUsage(range),
    staleTime: 60_000,
  })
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

export function usePastSessions(archived: boolean) {
  const api = useApi()
  return useInfiniteQuery({
    queryKey: keys.pastSessions(archived),
    queryFn: ({ pageParam }) => api.listPastSessions({ cursor: pageParam, archived }),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.nextCursor || undefined,
    placeholderData: keepPreviousData,
    staleTime: Infinity,
    refetchOnWindowFocus: false,
  })
}

export function useSession(id: string | undefined) {
  const api = useApi()
  return useQuery<Session>({ queryKey: keys.session(id ?? ''), queryFn: () => api.getSession(id!), enabled: !!id })
}

/** Streams the open session while the screen is mounted; the one event stream of the page goes on beside it. */
/** `gone`: the session does not exist any more, so its stream is not kept open to retry for ever */
export function useSessionStream(sessionId: string | undefined, gone = false) {
  const { controller } = useConsole()
  useEffect(() => (sessionId && !gone ? controller.watchSession(sessionId) : undefined), [controller, sessionId, gone])
}

export function useQueuedMessages(sessionId: string | undefined) {
  const api = useApi()
  return useQuery<TranscriptItem[]>({ queryKey: keys.queuedMessages(sessionId ?? ''), queryFn: () => api.listQueuedMessages(sessionId!), enabled: !!sessionId })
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

export function useSessionChanges(sessionId: string | undefined) {
  const api = useApi()
  return useQuery<ChangeSet[]>({ queryKey: keys.sessionChanges(sessionId ?? ''), queryFn: () => api.listPending(sessionId!), enabled: !!sessionId })
}

export function useChange(changeId: string | undefined) {
  const api = useApi()
  return useQuery<ChangeSet>({ queryKey: keys.change(changeId ?? ''), queryFn: () => api.getChange(changeId!), enabled: !!changeId })
}

export function useReview(changeId: string | undefined) {
  const api = useApi()
  return useQuery<Review>({ queryKey: keys.review(changeId ?? ''), queryFn: () => api.getReview(changeId!), enabled: !!changeId })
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
  return useQuery<ConfigObjectSummary[]>({ queryKey: keys.configObjects(kind ?? ''), queryFn: () => api.listConfigObjects(kind!), enabled: !!kind, refetchOnMount: 'always' })
}

export function useExposedSecrets(namespace: string | undefined) {
  const api = useApi()
  return useQuery<ExposedSecret[]>({ queryKey: keys.exposedSecrets(namespace ?? ''), queryFn: () => api.exposedSecrets(namespace!), enabled: !!namespace, staleTime: 60_000 })
}

/** The namespace the Webhooks live in, read from the Webhook objects the server already lists. */
export function useWebhookNamespace(): string | undefined {
  return useConfigObjects('webhooks').data?.[0]?.namespace || undefined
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
export function useWebhook(name: string | undefined) {
  const api = useApi()
  return useQuery<Webhook>({ queryKey: keys.webhook(name ?? ''), queryFn: () => api.getWebhook(name!), enabled: !!name })
}
export function useDeliveries(webhook: string | undefined) {
  const api = useApi()
  return useQuery<Delivery[]>({ queryKey: keys.deliveries(webhook ?? ''), queryFn: () => api.listDeliveries(webhook!), enabled: webhook !== undefined })
}
export function useDelivery(id: string | undefined) {
  const api = useApi()
  return useQuery<Delivery>({ queryKey: keys.delivery(id ?? ''), queryFn: () => api.getDelivery(id!), enabled: !!id })
}
/** The spec schema of "webhooks" or "schedules"; null when the server gives none (the editor still works, without field help). */
export function useSpecSchema(kind: 'webhooks' | 'schedules') {
  const api = useApi()
  return useQuery<JsonSchema | null>({ queryKey: keys.specSchema(kind), queryFn: () => api.getSpecSchema(kind), staleTime: 10 * 60_000 })
}
export function useSchedules() {
  const api = useApi()
  return useQuery<Schedule[]>({ queryKey: keys.schedules, queryFn: () => api.listSchedules() })
}
export function useSchedule(name: string | undefined) {
  const api = useApi()
  return useQuery<Schedule>({ queryKey: keys.schedule(name ?? ''), queryFn: () => api.getSchedule(name!), enabled: !!name })
}
/** The next start times of a cron, as the server reads it. */
export function useSchedulePreview(cron: string, timeZone: string, enabled: boolean) {
  const api = useApi()
  return useQuery<string[]>({ queryKey: keys.schedulePreview(cron, timeZone), queryFn: () => api.previewSchedule(cron, timeZone, 3), enabled, staleTime: 60_000, retry: false })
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

const isChangeSet = (v: unknown): v is ChangeSet => typeof v === 'object' && v !== null && 'headSha' in v && 'sessionId' in v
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
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: keys.sessions })
      void qc.invalidateQueries({ queryKey: ['queue'] })
    },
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
    mutationKey: ['answer', sessionId],
    mutationFn: (v) => api.answerQuestion(v.approvalId, v.answers),
    onSuccess: (_r, v) => settleApproval(qc, sessionId, v.approvalId, null),
  })
}

/** An answer to a question of this session is on its way: the block and the message field both wait. */
export function useAnswering(sessionId: string): boolean {
  return useIsMutating({ mutationKey: ['answer', sessionId] }) > 0
}

export function useDecideTool(sessionId: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<void, Error, { approvalId: string; approved: boolean; note: string }>({
    mutationFn: (v) => api.decideTool(v.approvalId, { approved: v.approved, note: v.note }),
    onSuccess: (_r, v) => settleApproval(qc, sessionId, v.approvalId, { approved: v.approved, note: v.note }),
  })
}

/** A refusal about a change carries the current one: it goes under its own id, so a superseded change says so and stays on screen. */
function keepChange(qc: QueryClient, e: unknown) {
  if (isApiError(e) && e.code === 'conflict' && isChangeSet(e.current)) qc.setQueryData(keys.change(e.current.id), e.current)
}

export function useSetFileViewed(changeId: string) {
  const api = useApi()
  const qc = useQueryClient()
  const key = keys.review(changeId)
  return useMutation<Review, Error, { path: string; headSha: string; viewed: boolean }, { before?: Review }>({
    mutationFn: (v) => api.setFileViewed(changeId, v.path, v.headSha, v.viewed),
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
      keepChange(qc, e)
    },
    onSuccess: (r) => qc.setQueryData(key, r),
  })
}

export function useAddReviewComment(changeId: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (c: NewReviewComment) => api.addReviewComment(changeId, c),
    onSuccess: (c) => qc.setQueryData<Review>(keys.review(changeId), (r) => (r ? { ...r, comments: [...r.comments.filter((x) => x.id !== c.id), c] } : r)),
    onError: (e) => keepChange(qc, e),
  })
}

export function useRemoveReviewComment(changeId: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<Review, Error, string>({ mutationFn: (id) => api.removeReviewComment(changeId, id), onSuccess: (r) => qc.setQueryData(keys.review(changeId), r) })
}

function decided(qc: QueryClient, cs: ChangeSet) {
  qc.setQueryData(keys.change(cs.id), cs)
  qc.setQueryData<ChangeSet>(keys.changeSet(cs.sessionId), (cur) => (!cur || cur.id === cs.id ? cs : cur))
}

export function useApproveChangeSet(changeId: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<ChangeSet, Error, ApproveInput>({
    mutationFn: (v) => api.approveChangeSet(changeId, v),
    onSuccess: (cs) => decided(qc, cs),
    onError: (e) => keepChange(qc, e),
  })
}

export function useSendBackChangeSet(changeId: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<ChangeSet, Error, SendBackInput>({
    mutationFn: (v) => api.sendBackChangeSet(changeId, v),
    onSuccess: (cs) => decided(qc, cs),
    onError: (e) => keepChange(qc, e),
  })
}

export function useForgeApproval(id: string) {
  const api = useApi()
  return useQuery<ForgeApproval>({ queryKey: keys.forge(id), queryFn: () => api.getForgeApproval(id), retry: false, staleTime: 0 })
}

/** Approves or rejects an agent's call to open or merge a pull request. The agent repeats the call afterwards. */
export function useDecideForge(id: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<ForgeApproval, Error, ForgeDecision>({
    mutationFn: (v) => api.decideForge(id, v),
    onSuccess: (a) => {
      qc.setQueryData(keys.forge(id), a)
      void qc.invalidateQueries({ queryKey: keys.dashboard })
    },
    onError: () => void qc.invalidateQueries({ queryKey: keys.forge(id) }),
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

/** Creates a webhook: a write with no version. A name that exists is a conflict. */
export function useCreateWebhook() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<Webhook, Error, { name: string; spec: Record<string, unknown> }>({
    mutationFn: (v) => api.putWebhook(v.name, { spec: v.spec }),
    onSuccess: (w) => {
      qc.setQueryData(keys.webhook(w.name), w)
      qc.setQueryData<Webhook[]>(keys.webhooks, (l) => (l ? [...l.filter((x) => x.name !== w.name), w] : l))
    },
  })
}
export function usePutWebhook(name: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<Webhook, Error, TriggerWrite>({
    mutationFn: (v) => api.putWebhook(name, v),
    onSuccess: (w) => {
      qc.setQueryData(keys.webhook(name), w)
      qc.setQueryData<Webhook[]>(keys.webhooks, (l) => (l ? [...l.filter((x) => x.name !== name), w] : l))
    },
  })
}
export function useDeleteWebhook(name: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<void, Error, string>({
    mutationFn: (version) => api.deleteWebhook(name, version),
    onSuccess: () => {
      qc.setQueryData<Webhook[]>(keys.webhooks, (l) => l?.filter((w) => w.name !== name))
      qc.removeQueries({ queryKey: keys.webhook(name) })
    },
  })
}
/** Turning a webhook on or off is a write of spec.enabled against the version the person saw. */
export function useSetWebhookEnabled(name: string) {
  const put = usePutWebhook(name)
  return useMutation<Webhook, Error, { webhook: Webhook; enabled: boolean }>({
    mutationFn: ({ webhook, enabled }) => put.mutateAsync({ spec: { ...webhook.spec, enabled }, version: webhook.version }),
  })
}
export function useTestWebhook(name: string) {
  const api = useApi()
  return useMutation<WebhookTestResult, Error, { event: string; payload: Record<string, unknown> }>({ mutationFn: (v) => api.testWebhook(name, v.event, v.payload) })
}
export function useReplayDelivery(webhook: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<Delivery, Error, string>({
    mutationFn: (id) => api.replayDelivery(id),
    onSuccess: () => void qc.invalidateQueries({ queryKey: keys.deliveries(webhook) }),
  })
}

export function useCreateSchedule() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<Schedule, Error, { name: string; spec: Record<string, unknown> }>({
    mutationFn: (v) => api.putSchedule(v.name, { spec: v.spec }),
    onSuccess: (s) => {
      qc.setQueryData(keys.schedule(s.name), s)
      qc.setQueryData<Schedule[]>(keys.schedules, (l) => (l ? [...l.filter((x) => x.name !== s.name), s] : l))
    },
  })
}
export function usePutSchedule(name: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<Schedule, Error, TriggerWrite>({
    mutationFn: (v) => api.putSchedule(name, v),
    onSuccess: (s) => {
      qc.setQueryData(keys.schedule(name), s)
      qc.setQueryData<Schedule[]>(keys.schedules, (l) => (l ? [...l.filter((x) => x.name !== name), s] : l))
    },
  })
}
export function useDeleteSchedule(name: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<void, Error, string>({
    mutationFn: (version) => api.deleteSchedule(name, version),
    onSuccess: () => {
      qc.setQueryData<Schedule[]>(keys.schedules, (l) => l?.filter((s) => s.name !== name))
      qc.removeQueries({ queryKey: keys.schedule(name) })
    },
  })
}
export function useSetSchedulePaused(name: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<Schedule, Error, boolean>({
    mutationFn: (paused) => api.setSchedulePaused(name, paused),
    onSuccess: (s) => {
      qc.setQueryData(keys.schedule(name), s)
      qc.setQueryData<Schedule[]>(keys.schedules, (l) => l?.map((x) => (x.name === name ? s : x)))
    },
  })
}
export function useRunScheduleNow(name: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<StartedRun, Error, void>({
    mutationFn: () => api.runScheduleNow(name),
    onSuccess: (r) => {
      const last = { runId: r.runId, at: new Date().toISOString(), state: 'running' }
      qc.setQueryData<Schedule>(keys.schedule(name), (s) => (s ? { ...s, lastRun: last } : s))
      qc.setQueryData<Schedule[]>(keys.schedules, (l) => l?.map((x) => (x.name === name ? { ...x, lastRun: last } : x)))
      void qc.invalidateQueries({ queryKey: keys.schedule(name) })
    },
  })
}

export function useRenewSession() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<Person, Error, void>({ mutationFn: () => api.renewSession(), onSuccess: (p) => qc.setQueryData(keys.me, p) })
}
