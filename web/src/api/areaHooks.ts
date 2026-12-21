// Reads and actions of Matrix, alerts, queue, activity and plugins.
import { useInfiniteQuery, useMutation, useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import type { InfiniteData, QueryClient } from '@tanstack/react-query'
import { useCallback, useContext, useEffect, useRef, useSyncExternalStore } from 'react'
import type { GraphStyle } from '@/ui'
import { useApi, useMe } from './hooks'
import { GLOBAL_PROJECT, getProject, getTenant, setProject, subscribeProject, subscribeTenant } from './http/tenants'
import type { Channel, ChannelInput, ChannelMember, ChannelMessage, ChannelUnread, InviteInput, MessagePage, MessageThread, PostInput } from './http/messages'
import { ConsoleContext } from './context'
import { keys, serviceRoot } from './keys'
import type { AgentTool, AlertSettings, AllowChatInput, AuditFilter, AuditPage, ChatResult, MatrixChat, MatrixRequest, PauseInput, Quota, QueueState, RequestResult, RunLine } from './areaTypes'
import type { GlobalOverview, ProjectDetail, ProjectInput, ProjectOption, SpecApproval, SpecApprovalInput, SpecBoardColumn, SpecCard, SpecCardInput, SpecCardPatch, SpecCardPlace, SpecComment, SpecCreateInput, SpecDecideInput, SpecEdge, SpecTaskInput, SpecTaskNode, SpecTaskPatch, SpecDecision, SpecDocInput, SpecDocKind, SpecDocVersion, SpecEditInput, SpecDocument, SpecEvent, SpecHistoryInput, SpecImportInput, SpecPage, SpecPublishInput, SpecSummary, SpecsFilter, SpecTask, SpecTaskDetail, SpecTasksFilter, RagCollection, RagCollectionInput, RagLinkInput, RagMetaChange, RagUpload, RagDocument, RagGraph, RagGraphInput, RagHit, RagJob, RagJobsInput, RagMetaField, RagMetaInput, RagMetaPage, RagSearchInput, Plugin, PluginScan, PluginSource, PluginUsage, RepoImport, RepoImportInput, RepoScan, RepoScanInput, DeletedSkill, SkillCardInput, SkillCardPatch, SkillCardPlace, SkillCategory, SkillChanges, SkillCreateInput, SkillDetail, SkillDraft, SkillFileInput, SkillPublishInput, SkillSettingsInput, SkillEvent, SkillGraph, SkillSummary, SkillsFilter, SkillsHome, SkillView, SpecSubscription, SkillClosureEntry, SkillProposal, SkillTool, TemplateSkillsInput, TemplateSkillsResult } from './types'

/** True when the server lists the operation for this person. Writes and admin actions show only then. */
export function useCan(operation: string): boolean {
  return useMe().data?.operations.includes(operation) ?? false
}

export function useMatrixChats(enabled = true) {
  const api = useApi()
  return useQuery<MatrixChat[]>({ queryKey: keys.matrixChats, queryFn: () => api.listMatrixChats(), refetchOnWindowFocus: true, enabled })
}

export function useMatrixRequests(enabled = true) {
  const api = useApi()
  return useQuery<MatrixRequest[]>({ queryKey: keys.matrixRequests, queryFn: () => api.listMatrixRequests(), refetchOnWindowFocus: true, enabled })
}

function useRefreshMatrix() {
  const qc = useQueryClient()
  return () => {
    void qc.invalidateQueries({ queryKey: ['matrix'] })
    void qc.invalidateQueries({ queryKey: ['config'] })
  }
}

export function useAllowChat(roomId: string) {
  const api = useApi()
  const refresh = useRefreshMatrix()
  return useMutation<ChatResult, Error, AllowChatInput>({ mutationFn: (v) => api.allowMatrixChat(roomId, v), onSettled: refresh })
}

export function useBlockChat(roomId: string) {
  const api = useApi()
  const refresh = useRefreshMatrix()
  return useMutation<ChatResult, Error, string>({ mutationFn: (seen) => api.blockMatrixChat(roomId, seen), onSettled: refresh })
}

export function useApproveRequest(id: number) {
  const api = useApi()
  const refresh = useRefreshMatrix()
  return useMutation<RequestResult, Error, { seen: string; pick?: string }>({ mutationFn: (v) => api.approveMatrixRequest(id, v), onSettled: refresh })
}

export function useRejectRequest(id: number) {
  const api = useApi()
  const refresh = useRefreshMatrix()
  return useMutation<RequestResult, Error, string>({ mutationFn: (seen) => api.rejectMatrixRequest(id, seen), onSettled: refresh })
}

export function useAlertSettings(enabled = true) {
  const api = useApi()
  return useQuery<AlertSettings>({ queryKey: keys.alertSettings, queryFn: () => api.getAlertSettings(), enabled })
}

export function usePutAlertSettings() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<AlertSettings, Error, AlertSettings>({ mutationFn: (v) => api.putAlertSettings(v), onSuccess: (s) => qc.setQueryData(keys.alertSettings, s) })
}

export function useAgentTools() {
  const api = useApi()
  return useQuery<AgentTool[]>({ queryKey: keys.agentTools, queryFn: () => api.getAgentTools() })
}

export function usePutAgentTools() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<AgentTool[], Error, string[]>({ mutationFn: (enabled) => api.putAgentTools(enabled), onSuccess: (t) => qc.setQueryData(keys.agentTools, t) })
}

export function useQueue() {
  const api = useApi()
  return useQuery<QueueState>({ queryKey: keys.queue, queryFn: () => api.getQueue() })
}

export function useActiveRuns() {
  const api = useApi()
  return useQuery<RunLine[]>({ queryKey: keys.activeRuns, queryFn: () => api.listActiveRuns() })
}

export function useQuotas() {
  const api = useApi()
  return useQuery<Quota[]>({ queryKey: keys.quotas, queryFn: () => api.listQuotas() })
}

function useRefreshQueue() {
  const qc = useQueryClient()
  return () => void qc.invalidateQueries({ queryKey: ['queue'] })
}

export function usePauseQueue() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<QueueState, Error, PauseInput>({ mutationFn: (v) => api.pauseQueue(v), onSuccess: (q) => qc.setQueryData(keys.queue, q) })
}

export function useResumeQueue() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<QueueState, Error, { agent?: { name: string; namespace: string }; reason?: string }>({ mutationFn: (v) => api.resumeQueue(v), onSuccess: (q) => qc.setQueryData(keys.queue, q) })
}

export function useMoveRun() {
  const api = useApi()
  const refresh = useRefreshQueue()
  return useMutation<void, Error, { id: string; priority: number }>({ mutationFn: (v) => api.moveRun(v.id, v.priority), onSettled: refresh })
}

export function useReleaseRun() {
  const api = useApi()
  const refresh = useRefreshQueue()
  return useMutation<void, Error, string>({ mutationFn: (id) => api.releaseRun(id), onSettled: refresh })
}

export function useFailedRuns() {
  const api = useApi()
  return useQuery<RunLine[]>({ queryKey: keys.failedRuns, queryFn: () => api.listFailedRuns() })
}

function useRefreshRuns() {
  const qc = useQueryClient()
  return () => {
    void qc.invalidateQueries({ queryKey: ['queue'] })
    void qc.invalidateQueries({ queryKey: keys.sessions })
  }
}

export function useCancelRun() {
  const api = useApi()
  const refresh = useRefreshRuns()
  return useMutation<void, Error, string>({ mutationFn: (id) => api.cancelRun(id), onSettled: refresh })
}

export function useClearQueue() {
  const api = useApi()
  const refresh = useRefreshRuns()
  return useMutation<{ cancelled: number; cancelRequested: number }, Error, string[]>({ mutationFn: (states) => api.clearQueue(states), onSettled: refresh })
}

export function useRetryQueueRun() {
  const api = useApi()
  const refresh = useRefreshRuns()
  return useMutation<void, Error, string>({ mutationFn: (id) => api.retryQueueRun(id), onSettled: refresh })
}

export function useResetQuota() {
  const api = useApi()
  const refresh = useRefreshQueue()
  return useMutation<Quota, Error, string>({ mutationFn: (key) => api.resetQuota(key), onSettled: refresh })
}

/** One page of the activity log; the screen asks for the next with the cursor. */
export function useAudit(filter: AuditFilter, cursor: string | undefined, enabled = true) {
  const api = useApi()
  return useQuery<AuditPage>({ queryKey: [...keys.audit(filter.actor ?? '', filter.operation ?? ''), cursor ?? ''], queryFn: () => api.listAudit(filter, cursor), enabled })
}

/** Names of the objects of the given kind ids, for pickers. A kind that fails to load gives no names and nothing else. */
export function useObjectNames(kindIds: readonly string[]): Record<string, string[]> {
  const api = useApi()
  const results = useQueries({
    queries: kindIds.map((id) => ({
      queryKey: keys.configObjects(id),
      queryFn: () => api.listConfigObjects(id),
      retry: false,
    })),
  })
  return Object.fromEntries(kindIds.map((id, i) => [id, results[i]?.data?.map((o) => o.name) ?? []]))
}

export function usePlugins() {
  const api = useApi()
  return useQuery<Plugin[]>({ queryKey: keys.plugins, queryFn: () => api.listPlugins() })
}

export function usePlugin(id: string | undefined) {
  const api = useApi()
  return useQuery<Plugin>({ queryKey: keys.plugin(id ?? ''), queryFn: () => api.getPlugin(id!), enabled: !!id })
}

export function usePluginUsage(id: string | undefined) {
  const api = useApi()
  return useQuery<PluginUsage>({ queryKey: keys.pluginUsage(id ?? ''), queryFn: () => api.getPluginUsage(id!), enabled: !!id })
}

export function useScanPlugin() {
  const api = useApi()
  return useMutation<PluginScan, Error, PluginSource>({ mutationFn: (v) => api.scanPlugin(v) })
}

export function useAddPlugin() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<Plugin, Error, PluginSource>({
    mutationFn: (v) => api.addPlugin(v),
    onSuccess: (p) => {
      qc.setQueryData(keys.plugin(p.id), p)
      qc.setQueryData<Plugin[]>(keys.plugins, (l) => (l ? [...l.filter((x) => x.id !== p.id), p] : l))
    },
  })
}

export function useDeletePlugin(id: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<void, Error, void>({
    mutationFn: () => api.deletePlugin(id),
    onSuccess: () => {
      qc.setQueryData<Plugin[]>(keys.plugins, (l) => l?.filter((p) => p.id !== id))
      qc.removeQueries({ queryKey: keys.plugin(id) })
      qc.removeQueries({ queryKey: keys.pluginUsage(id) })
    },
  })
}

export function useSkillCategories() {
  const api = useApi()
  return useQuery<SkillCategory[]>({ queryKey: keys.skillCategories, queryFn: () => api.listSkillCategories() })
}

export function useSkills(filter: SkillsFilter = {}) {
  const api = useApi()
  return useQuery<SkillSummary[]>({ queryKey: keys.skills(filter.category ?? '', filter.q ?? ''), queryFn: () => api.listSkills(filter) })
}

export function useSkillsHome(filter: SkillsFilter = {}) {
  const api = useApi()
  return useQuery<SkillsHome>({ queryKey: keys.skillsHome(filter.category ?? '', filter.q ?? ''), queryFn: () => api.getSkillsHome(filter) })
}

export function useSkillText(name: string | undefined, version = 0) {
  const api = useApi()
  return useQuery<SkillDetail>({ queryKey: keys.skillVersion(name ?? '', version), queryFn: () => api.getSkill(name!, version || undefined), enabled: !!name })
}

export function useSkillFile(name: string, path: string | null, version = 0) {
  const api = useApi()
  return useQuery<string>({ queryKey: keys.skillFile(name, path ?? '', version), queryFn: () => api.getSkillFile(name, path!, version || undefined), enabled: path !== null })
}

export function useSkillView(name: string | undefined) {
  const api = useApi()
  return useQuery<SkillView>({ queryKey: keys.skillView(name ?? ''), queryFn: () => api.getSkillView(name!), enabled: !!name })
}

export function useSkillsClosure(names: string[]) {
  const api = useApi()
  return useQuery<SkillClosureEntry[]>({ queryKey: keys.skillsClosure(names), queryFn: () => api.getSkillsClosure(names), enabled: names.length > 0, retry: false })
}

export function useSkillsGraph(drafts: boolean) {
  const api = useApi()
  return useQuery<SkillGraph>({ queryKey: keys.skillsGraph(drafts), queryFn: () => api.getSkillsGraph(drafts) })
}

export function useSkillsGraphStyle() {
  const api = useApi()
  return useQuery<GraphStyle>({ queryKey: keys.skillsGraphStyle, queryFn: () => api.getSkillsGraphStyle(), staleTime: Infinity })
}

export function useSkillsRoles() {
  const api = useApi()
  const roles = useQuery<string[]>({ queryKey: keys.skillsRoles, queryFn: () => api.getSkillsRoles() }).data ?? []
  return { write: roles.includes('writer'), admin: roles.includes('admin') }
}

export function useSkillsHistory(before = 0) {
  const api = useApi()
  return useQuery<SkillEvent[]>({ queryKey: keys.skillsHistory(before), queryFn: () => api.listSkillsHistory(before || undefined) })
}

export function useDeletedSkills(enabled = true) {
  const api = useApi()
  return useQuery<DeletedSkill[]>({ queryKey: keys.skillsDeleted, queryFn: () => api.listDeletedSkills(), enabled })
}

export function useScanSkillRepo() {
  const api = useApi()
  return useMutation<RepoScan, Error, RepoScanInput>({ mutationFn: (v) => api.scanSkillRepo(v) })
}

export function useImportSkills() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<RepoImport, Error, RepoImportInput>({
    mutationFn: (v) => api.importSkills(v),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: serviceRoot('skills') })
    },
  })
}

export function useSkillDraft(name: string, enabled = true) {
  const api = useApi()
  return useQuery<SkillDraft>({ queryKey: keys.skillDraft(name), queryFn: () => api.getSkillDraft(name), enabled })
}

export function useSkillChanges(name: string, enabled = true) {
  const api = useApi()
  return useQuery<SkillChanges>({ queryKey: keys.skillChanges(name), queryFn: () => api.getSkillChanges(name), enabled })
}

function useSkillsWrite<V, R = void>(fn: (v: V) => Promise<R>) {
  const qc = useQueryClient()
  return useMutation<R, Error, V>({
    mutationFn: fn,
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: serviceRoot('skills') })
    },
  })
}

export function useSkillProposals(enabled: boolean) {
  const api = useApi()
  return useQuery<SkillProposal[]>({ queryKey: keys.skillProposals, queryFn: () => api.listSkillProposals(), enabled })
}

export function useSkillTools() {
  const api = useApi()
  return useQuery<SkillTool[]>({ queryKey: keys.skillTools, queryFn: () => api.listSkillTools() })
}

export function useAddTemplateSkills() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<TemplateSkillsResult, Error, TemplateSkillsInput>({
    mutationFn: (v) => api.addTemplateSkills(v),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['config'] })
    },
  })
}

export function useCreateSkill() {
  const api = useApi()
  return useSkillsWrite<SkillCreateInput>((v) => api.createSkill(v))
}

export function useAddSkillCard(name: string) {
  const api = useApi()
  return useSkillsWrite<SkillCardInput>((v) => api.addSkillCard(name, v))
}

export function useUpdateSkillCard() {
  const api = useApi()
  return useSkillsWrite<{ id: number; patch: SkillCardPatch }>((v) => api.updateSkillCard(v.id, v.patch))
}

export function useDeleteSkillCard() {
  const api = useApi()
  return useSkillsWrite<{ id: number; rev: number }>((v) => api.deleteSkillCard(v.id, v.rev))
}

export function useMoveSkillCard() {
  const api = useApi()
  return useSkillsWrite<{ id: number; place: SkillCardPlace }>((v) => api.moveSkillCard(v.id, v.place))
}

export function useSplitSkillCard() {
  const api = useApi()
  return useSkillsWrite<{ id: number; rev: number; offset: number; title: string }>((v) => api.splitSkillCard(v.id, v.rev, v.offset, v.title))
}

export function useJoinSkillCard() {
  const api = useApi()
  return useSkillsWrite<{ id: number; rev: number }>((v) => api.joinSkillCard(v.id, v.rev))
}

export function useExplodeSkillCard() {
  const api = useApi()
  return useSkillsWrite<{ id: number; rev: number }>((v) => api.explodeSkillCard(v.id, v.rev))
}

export function useUpdateSkill(name: string) {
  const api = useApi()
  return useSkillsWrite<SkillSettingsInput>((v) => api.updateSkill(name, v))
}

export function useImportSkillOutline(name: string) {
  const api = useApi()
  return useSkillsWrite<{ markdown: string; draftRev: number }>((v) => api.importSkillOutline(name, v.markdown, v.draftRev))
}

export function usePutSkillFile(name: string) {
  const api = useApi()
  return useSkillsWrite<SkillFileInput>((v) => api.putSkillFile(name, v))
}

export function useDeleteSkillFile(name: string) {
  const api = useApi()
  return useSkillsWrite<{ path: string; draftRev: number }>((v) => api.deleteSkillFile(name, v.path, v.draftRev))
}

export function usePublishSkill(name: string) {
  const api = useApi()
  return useSkillsWrite<SkillPublishInput>((v) => api.publishSkill(name, v))
}

export function useRestoreSkillVersion(name: string) {
  const api = useApi()
  return useSkillsWrite<{ version: number; draftRev: number }>((v) => api.restoreSkillVersion(name, v.version, v.draftRev))
}

export function useDeleteSkill() {
  const api = useApi()
  return useSkillsWrite<{ name: string; rev: number }>((v) => api.deleteSkill(v.name, v.rev))
}

export function useUndeleteSkill() {
  const api = useApi()
  return useSkillsWrite<{ id: number; name: string; category: string }>((v) => api.undeleteSkill(v.id, v.name, v.category))
}

export function useCreateSkillCategory() {
  const api = useApi()
  return useSkillsWrite<string>((name) => api.createSkillCategory(name))
}

export function useRenameSkillCategory() {
  const api = useApi()
  return useSkillsWrite<{ name: string; to: string; rev: number }>((v) => api.renameSkillCategory(v.name, v.to, v.rev))
}

export function useDeleteSkillCategory() {
  const api = useApi()
  return useSkillsWrite<{ name: string; rev: number }>((v) => api.deleteSkillCategory(v.name, v.rev))
}

export function useRagCollections() {
  const api = useApi()
  return useQuery<RagCollection[]>({ queryKey: keys.ragCollections, queryFn: () => api.listCollections() })
}

export function useRagSearch(input: RagSearchInput) {
  const api = useApi()
  const query = input.query.trim()
  const methods = input.methods ?? []
  return useQuery<RagHit[]>({
    queryKey: keys.ragSearch(query, input.collections ?? [], methods),
    queryFn: () => api.searchRag({ ...input, query }),
    enabled: query !== '',
  })
}

export function useRagDocument(collection: string | undefined, path: string | undefined, chunk?: string) {
  const api = useApi()
  return useQuery<RagDocument>({
    queryKey: keys.ragDocument(collection ?? '', path ?? '', chunk ?? ''),
    queryFn: () => api.getRagDocument(collection!, path!, chunk),
    enabled: !!collection && !!path,
  })
}

export function useRagGraph(input: RagGraphInput) {
  const api = useApi()
  const query = input.query?.trim() ?? ''
  return useQuery<RagGraph>({
    queryKey: keys.ragGraph(input.collection ?? '', input.limit, query, input.methods ?? []),
    queryFn: () => api.getRagGraph({ ...input, query }),
  })
}

export function useRagGraphStyle() {
  const api = useApi()
  return useQuery<GraphStyle>({ queryKey: keys.ragGraphStyle, queryFn: () => api.getRagGraphStyle(), staleTime: Infinity })
}

export function useRagMetaFields() {
  const api = useApi()
  return useQuery<RagMetaField[]>({ queryKey: keys.ragMetaFields, queryFn: () => api.listRagMetaFields() })
}

export function useRagMeta(input: RagMetaInput) {
  const api = useApi()
  return useQuery<RagMetaPage>({
    queryKey: keys.ragMeta(input.scope, input.key, input.value ?? '', input.cursor ?? ''),
    queryFn: () => api.findRagByMeta(input),
    enabled: input.key !== '',
  })
}

export function useRagJobs(input: RagJobsInput = {}) {
  const api = useApi()
  return useQuery<RagJob[]>({ queryKey: keys.ragJobs(input.status ?? '', input.kind ?? ''), queryFn: () => api.listRagJobs(input) })
}

export function useRagJob(id: string | undefined) {
  const api = useApi()
  return useQuery<RagJob>({
    queryKey: keys.ragJob(id ?? ''),
    queryFn: () => api.getRagJob(id!),
    enabled: !!id,
    refetchInterval: (q) => (q.state.data?.status === 'queued' || q.state.data?.status === 'running' ? 2000 : false),
  })
}

function useRagWrite<V, R = void>(fn: (v: V) => Promise<R>) {
  const qc = useQueryClient()
  return useMutation<R, Error, V>({
    mutationFn: fn,
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: serviceRoot('rag') })
    },
  })
}

export function useCreateRagCollection() {
  const api = useApi()
  return useRagWrite<RagCollectionInput, RagCollection>((v) => api.createRagCollection(v))
}

export function useDeleteRagCollection() {
  const api = useApi()
  return useRagWrite<string>((name) => api.deleteRagCollection(name))
}

export function useUploadRagDocuments(collection: string) {
  const api = useApi()
  return useRagWrite<File[], RagUpload>((files) => api.uploadRagDocuments(collection, files))
}

export function useSetRagMeta(collection: string, path: string) {
  const api = useApi()
  return useRagWrite<RagMetaChange>((change) => api.setRagMeta(collection, path, change))
}

export function useLinkRagDocuments() {
  const api = useApi()
  return useRagWrite<RagLinkInput>((v) => api.linkRagDocuments(v))
}

export function useUnlinkRagDocuments() {
  const api = useApi()
  return useRagWrite<RagLinkInput>((v) => api.unlinkRagDocuments(v))
}

export function useDeleteRagDocument(collection: string, path: string) {
  const api = useApi()
  return useRagWrite<void>(() => api.deleteRagDocument(collection, path))
}

export function useSpecs(filter: SpecsFilter = {}) {
  const api = useApi()
  return useQuery<SpecSummary[]>({ queryKey: keys.specs(filter.status ?? '', filter.label ?? '', filter.externalRef ?? ''), queryFn: () => api.listSpecs(filter) })
}

export function useSpecBoard(label = '') {
  const api = useApi()
  return useQuery<SpecBoardColumn[]>({ queryKey: keys.specBoard(label), queryFn: () => api.getSpecBoard(label || undefined) })
}

export function useSpecPage(name: string | undefined) {
  const api = useApi()
  return useQuery<SpecPage>({ queryKey: keys.specPage(name ?? ''), queryFn: () => api.getSpecPage(name!), enabled: !!name })
}

export function useSpecGraphStyle() {
  const api = useApi()
  return useQuery<GraphStyle>({ queryKey: keys.specGraphStyle, queryFn: () => api.getSpecGraphStyle(), staleTime: Infinity })
}

export function useSpecDoc(name: string | undefined, kind: SpecDocKind, version = 0) {
  const api = useApi()
  return useQuery<SpecDocument | null>({ queryKey: keys.specDoc(name ?? '', kind, version), queryFn: () => api.getSpecDoc(name!, kind, version || undefined), enabled: !!name })
}

export function useSpecOutline(name: string | undefined, kind: SpecDocKind, topic = '') {
  const api = useApi()
  return useQuery<SpecCard[]>({ queryKey: keys.specOutline(name ?? '', kind, topic), queryFn: () => api.getSpecOutline(name!, kind, topic || undefined), enabled: !!name })
}

export function useSpecApprovals(name: string | undefined) {
  const api = useApi()
  return useQuery<SpecApproval[]>({ queryKey: keys.specApprovals(name ?? ''), queryFn: () => api.listSpecApprovals(name!), enabled: !!name })
}

export function useApproveSpec(name: string) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<SpecApproval, Error, SpecApprovalInput>({
    mutationFn: (v) => api.approveSpec(name, v),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: serviceRoot('sdd') })
    },
  })
}

function useSddWrite<V, R = void>(fn: (v: V) => Promise<R>) {
  const qc = useQueryClient()
  return useMutation<R, Error, V>({
    mutationFn: fn,
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: serviceRoot('sdd') })
    },
  })
}

export function useCreateSpec() {
  const api = useApi()
  return useSddWrite<SpecCreateInput, SpecSummary>((v) => api.createSpec(v))
}

export function useUpdateSpec() {
  const api = useApi()
  return useSddWrite<{ name: string; patch: SpecEditInput }, SpecSummary>((v) => api.updateSpec(v.name, v.patch))
}

export function useMoveSpec() {
  const api = useApi()
  return useSddWrite<{ name: string; relativeTo: string; position: 'before' | 'after' }>((v) => api.moveSpec(v.name, v.relativeTo, v.position))
}

export function usePutSpecDoc(name: string) {
  const api = useApi()
  return useSddWrite<SpecDocInput, SpecDocVersion>((v) => api.putSpecDoc(name, v))
}

export function useAddSpecCard(name: string) {
  const api = useApi()
  return useSddWrite<SpecCardInput>((v) => api.addSpecCard(name, v))
}

export function useUpdateSpecCard(name: string) {
  const api = useApi()
  return useSddWrite<{ id: number; patch: SpecCardPatch }>((v) => api.updateSpecCard(name, v.id, v.patch))
}

export function useDeleteSpecCard(name: string) {
  const api = useApi()
  return useSddWrite<number>((id) => api.deleteSpecCard(name, id))
}

export function useMoveSpecCard(name: string) {
  const api = useApi()
  return useSddWrite<{ id: number; place: SpecCardPlace }>((v) => api.moveSpecCard(name, v.id, v.place))
}

export function useSplitSpecCard(name: string) {
  const api = useApi()
  return useSddWrite<{ id: number; at: number; title: string }>((v) => api.splitSpecCard(name, v.id, v.at, v.title))
}

export function useJoinSpecCard(name: string) {
  const api = useApi()
  return useSddWrite<number>((id) => api.joinSpecCard(name, id))
}

export function useExplodeSpecCard(name: string) {
  const api = useApi()
  return useSddWrite<number>((id) => api.explodeSpecCard(name, id, 0))
}

export function useImportSpecOutline(name: string) {
  const api = useApi()
  return useSddWrite<SpecImportInput>((v) => api.importSpecOutline(name, v))
}

export function usePublishSpecOutline(name: string) {
  const api = useApi()
  return useSddWrite<SpecPublishInput, SpecDocVersion>((v) => api.publishSpecOutline(name, v))
}

export function useCreateSpecTask() {
  const api = useApi()
  return useSddWrite<SpecTaskInput, SpecTask>((v) => api.createSpecTask(v))
}

export function useUpdateSpecTask(id: number) {
  const api = useApi()
  return useSddWrite<SpecTaskPatch, SpecTask>((v) => api.updateSpecTask(id, v))
}

export function useCreateSpecTaskTree(spec: string) {
  const api = useApi()
  return useSddWrite<SpecTaskNode[]>((nodes) => api.createSpecTaskTree(spec, 0, nodes))
}

export function useAddSpecEdge() {
  const api = useApi()
  return useSddWrite<SpecEdge>((v) => api.addSpecEdge(v))
}

export function useRemoveSpecEdge() {
  const api = useApi()
  return useSddWrite<SpecEdge>((v) => api.removeSpecEdge(v))
}

export function useSpecComments(target: string) {
  const api = useApi()
  return useQuery<SpecComment[]>({ queryKey: keys.specComments(target), queryFn: () => api.listSpecComments(target) })
}

export function useAddSpecComment(target: string) {
  const api = useApi()
  return useSddWrite<string, SpecComment>((body) => api.addSpecComment(target, body))
}

export function useSpecDecisions(name: string | undefined) {
  const api = useApi()
  return useQuery<SpecDecision[]>({ queryKey: keys.specDecisions(name ?? ''), queryFn: () => api.listSpecDecisions(name!), enabled: !!name })
}

export function useSpecSubscriptions(name: string | undefined) {
  const api = useApi()
  return useQuery<SpecSubscription[]>({ queryKey: keys.specSubscriptions(name ?? ''), queryFn: () => api.listSpecSubscriptions(name!), enabled: !!name })
}

export function useSessionSpecs(sessionId: string | undefined) {
  const api = useApi()
  return useQuery<SpecSubscription[]>({ queryKey: keys.sessionSpecs(sessionId ?? ''), queryFn: () => api.listSessionSubscriptions(sessionId!), enabled: !!sessionId })
}

export function useEndSpecSubscription() {
  const api = useApi()
  return useSddWrite<number>((id) => api.endSpecSubscription(id))
}

export function useDecideSpec() {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<SpecDecision, Error, SpecDecideInput>({
    mutationFn: (v) => api.decideSpec(v),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: serviceRoot('sdd') })
    },
  })
}

export function useSpecTasks(filter: SpecTasksFilter = {}) {
  const api = useApi()
  const blocked = filter.blocked === undefined ? '' : String(filter.blocked)
  return useQuery<SpecTask[]>({
    queryKey: keys.specTasks(filter.spec ?? '', filter.status ?? '', filter.assignee ?? '', blocked, filter.label ?? ''),
    queryFn: () => api.listSpecTasks(filter),
  })
}

export function useSpecTask(id: number | undefined) {
  const api = useApi()
  return useQuery<SpecTaskDetail>({ queryKey: keys.specTask(id ?? 0), queryFn: () => api.getSpecTask(id!), enabled: !!id })
}

export function useSpecHistory(input: SpecHistoryInput = {}) {
  const api = useApi()
  return useQuery<SpecEvent[]>({ queryKey: keys.specHistory(input.spec ?? '', input.task ?? 0, input.after ?? 0), queryFn: () => api.listSpecHistory(input) })
}

export function useProjectDetails() {
  const api = useApi()
  return useQuery<ProjectDetail[]>({ queryKey: keys.projectDetails, queryFn: () => api.listProjectDetails() })
}

function useProjectMutation(call: (api: ReturnType<typeof useApi>, input: ProjectInput) => Promise<void>) {
  const api = useApi()
  const qc = useQueryClient()
  return useMutation<void, Error, ProjectInput>({ mutationFn: (i) => call(api, i), onSuccess: () => qc.invalidateQueries({ queryKey: keys.projects }) })
}

export const useCreateProject = () => useProjectMutation((api, i) => api.createProject(i))
export const useUpdateProject = () => useProjectMutation((api, i) => api.updateProject(i))
export const useDeleteProject = () => useProjectMutation((api, i) => api.deleteProject(i.id))

export function useProjects() {
  const api = useApi()
  const { queryClient: qc, controller } = useContext(ConsoleContext)!
  const query = useQuery<ProjectOption[]>({ queryKey: keys.projects, queryFn: () => api.listProjects(), staleTime: 60_000 })
  const stored = useSyncExternalStore(subscribeProject, getProject)
  const projects = query.data ?? []
  const known = stored === GLOBAL_PROJECT || projects.some((p) => p.id === stored)
  const chosen = !query.data ? stored : known ? stored : projects.some((p) => p.id === 'default') ? 'default' : (projects[0]?.id ?? '')
  const choose = useCallback(
    (id: string) => {
      setProject(id)
      void qc.resetQueries({ predicate: (q) => q.queryKey[0] !== keys.projects[0] })
      controller.restart()
    },
    [qc, controller],
  )
  useEffect(() => {
    if (chosen && chosen !== stored) choose(chosen)
  }, [chosen, stored, choose])
  return { projects, chosen, choose }
}

export function useGlobalOverview() {
  const api = useApi()
  return useQuery<GlobalOverview>({ queryKey: keys.globalOverview, queryFn: () => api.getGlobalOverview() })
}

export function useMessagesRoles() {
  const api = useApi()
  const me = useQuery({ queryKey: keys.messagesWhoami, queryFn: () => api.getMessagesWhoami() }).data
  return { admin: me?.roles.includes('admin') ?? false, member: me?.roles.includes('member') ?? false, subject: me?.subject ?? '' }
}

export function useChannels(archived: boolean) {
  const api = useApi()
  return useQuery<Channel[]>({ queryKey: keys.messageChannels(archived), queryFn: () => api.listChannels(archived) })
}

type History = InfiniteData<MessagePage, string | undefined>

export function useChannelHistory(channel: string) {
  const api = useApi()
  return useInfiniteQuery<MessagePage, Error, History, readonly unknown[], string | undefined>({
    queryKey: keys.messageHistory(channel),
    queryFn: ({ pageParam }) => api.listMessages(channel, pageParam),
    initialPageParam: undefined,
    getNextPageParam: (last) => (last.truncated ? last.items[0]?.cursor : undefined),
    enabled: channel !== '',
  })
}

export function useMessageThread(channel: string, id: string) {
  const api = useApi()
  return useQuery<MessageThread>({ queryKey: keys.messageThread(channel, id), queryFn: () => api.getMessageThread(channel, id), enabled: channel !== '' && id !== '' })
}

export function useChannelMembers(channel: string) {
  const api = useApi()
  return useQuery<ChannelMember[]>({ queryKey: keys.messageMembers(channel), queryFn: () => api.listChannelMembers(channel), enabled: channel !== '' })
}

export function useUnread() {
  const api = useApi()
  return useQuery<ChannelUnread[]>({ queryKey: keys.messageUnread, queryFn: () => api.listUnread() })
}

const applied = new WeakMap<QueryClient, Set<string>>()

/** Puts one new message into the cached history, thread and unread counts; a message seen twice changes nothing. */
function applyMessage(qc: QueryClient, m: ChannelMessage, open: string, me: string) {
  const seen = applied.get(qc) ?? new Set<string>()
  applied.set(qc, seen)
  const key = `${getTenant('messages')}/${m.channel}/${m.id}`
  if (seen.has(key)) return
  seen.add(key)
  const known = qc.getQueryData<Channel[]>(keys.messageChannels(false))
  if (known && !known.some((c) => c.name === m.channel)) void qc.invalidateQueries({ queryKey: ['svc', 'messages', 'channels'] })
  if (m.replyTo) {
    qc.setQueryData<History>(keys.messageHistory(m.channel), (h) =>
      h && { ...h, pages: h.pages.map((p) => ({ ...p, items: p.items.map((x) => (x.id === m.replyTo ? { ...x, replyCount: x.replyCount + 1 } : x)) })) },
    )
    qc.setQueryData<MessageThread>(keys.messageThread(m.channel, m.replyTo), (t) => t && { ...t, items: [...t.items, m] })
  } else {
    qc.setQueryData<History>(keys.messageHistory(m.channel), (h) => {
      if (!h || h.pages.length === 0) return h
      const [first, ...rest] = h.pages
      return { ...h, pages: [{ ...first!, items: [...first!.items, m] }, ...rest] }
    })
  }
  if (m.channel === open || m.senderId === me) return
  const mention = m.mentions.includes(me)
  qc.setQueryData<ChannelUnread[]>(keys.messageUnread, (u) => {
    if (!u) return u
    const has = u.some((x) => x.channel === m.channel)
    const one = { channel: m.channel, unread: 1, mentions: mention ? 1 : 0 }
    return has ? u.map((x) => (x.channel === m.channel ? { ...x, unread: x.unread + 1, mentions: x.mentions + one.mentions } : x)) : [...u, one]
  })
}

/** Live messages of the tenant into the cache, while the page is open. No polling. */
export function useMessageStream(open: string) {
  const api = useApi()
  const qc = useQueryClient()
  const { subject } = useMessagesRoles()
  const at = useRef({ open, me: '' })
  useEffect(() => {
    at.current = { open, me: subject ? `user:${subject}` : '' }
  }, [open, subject])
  const subscribe = useCallback((notify: () => void) => subscribeTenant((s) => s === 'messages' && notify()), [])
  const tenant = useSyncExternalStore(subscribe, () => getTenant('messages'))
  useEffect(() => api.streamMessages((m) => applyMessage(qc, m, at.current.open, at.current.me)), [api, qc, tenant])
}

export function usePostMessage(channel: string) {
  const api = useApi()
  const qc = useQueryClient()
  const { subject } = useMessagesRoles()
  return useMutation<ChannelMessage, Error, PostInput>({
    mutationFn: (v) => api.postMessage(channel, v),
    onSuccess: (m) => applyMessage(qc, m, channel, `user:${subject}`),
  })
}

/** Marks the open channel read up to its newest message. */
export function useMarkRead(channel: string, cursor: string) {
  const api = useApi()
  const qc = useQueryClient()
  useEffect(() => {
    if (!channel || !cursor) return
    void api.markChannel(channel, cursor).then(() =>
      qc.setQueryData<ChannelUnread[]>(keys.messageUnread, (u) => u?.map((x) => (x.channel === channel ? { ...x, unread: 0, mentions: 0 } : x))),
    )
  }, [api, qc, channel, cursor])
}

function useMessagesWrite<V, R = void>(fn: (v: V) => Promise<R>) {
  const qc = useQueryClient()
  return useMutation<R, Error, V>({ mutationFn: fn, onSuccess: () => void qc.invalidateQueries({ queryKey: serviceRoot('messages') }) })
}

export function useCreateChannel() {
  const api = useApi()
  return useMessagesWrite<ChannelInput, Channel>((v) => api.createChannel(v))
}

export function useArchiveChannel() {
  const api = useApi()
  return useMessagesWrite<string, Channel>((name) => api.archiveChannel(name))
}

export function useUnarchiveChannel() {
  const api = useApi()
  return useMessagesWrite<string, Channel>((name) => api.unarchiveChannel(name))
}

export function useInviteToChannel(channel: string) {
  const api = useApi()
  return useMessagesWrite<InviteInput, ChannelMember>((v) => api.inviteToChannel(channel, v))
}

export function useRemoveFromChannel(channel: string) {
  const api = useApi()
  return useMessagesWrite<string>((member) => api.removeFromChannel(channel, member))
}
