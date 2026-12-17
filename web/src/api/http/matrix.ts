import { matrixChatAllow, matrixChatBlock, matrixChatList, matrixRequestApprove, matrixRequestList, matrixRequestReject, type MatrixChat as WireChat, type MatrixRequest as WireRequest } from '../generated'
import type { AllowChatInput, ChatResult, MatrixChat, MatrixRequest, RequestResult } from '../areaTypes'
import { allPages, ok, type EventMappers } from './core'

export interface MatrixApi {
  /** every chat the connector knows; the screen sorts them into waiting, allowed and blocked */
  listMatrixChats(): Promise<MatrixChat[]>
  /** the requests that wait, then the ones decided lately */
  listMatrixRequests(): Promise<MatrixRequest[]>
  allowMatrixChat(roomId: string, input: AllowChatInput): Promise<ChatResult>
  blockMatrixChat(roomId: string, seen: string): Promise<ChatResult>
  approveMatrixRequest(id: number, input: { seen: string; pick?: string }): Promise<RequestResult>
  rejectMatrixRequest(id: number, seen: string): Promise<RequestResult>
}

const nullable = <T>(v: T | null | undefined): T | undefined => v ?? undefined

function chatFromWire(c: WireChat): MatrixChat {
  return {
    roomId: c.room_id,
    objectName: c.object_name,
    configured: c.configured,
    kind: c.kind,
    membership: c.membership,
    encrypted: c.encrypted,
    messageRequest: c.message_request,
    memberCount: c.member_count,
    lastEventAt: c.last_event_at ?? null,
    access: { allowed: c.access.allowed, reason: c.access.reason, ...(c.access.rule ? { rule: c.access.rule } : {}) },
    agent: c.agent_ref ?? null,
    needsYou: c.needs_you ?? [],
    names: {
      ...(c.names.title ? { title: c.names.title } : {}),
      ...(c.names.invite_name ? { inviteName: c.names.invite_name } : {}),
      ...(c.names.inviter ? { inviter: c.names.inviter } : {}),
      waiting: (c.names.waiting ?? []).map((w) => ({ userId: w.user_id, name: w.name, messages: w.messages, lastAt: w.last_at })),
      notice: c.names.notice,
    },
    ...(c.page_url ? { pageUrl: c.page_url } : {}),
    seen: c.seen,
  }
}

function requestFromWire(r: WireRequest): MatrixRequest {
  return {
    id: r.id,
    action: r.action,
    state: r.state,
    ...(r.reason ? { reason: r.reason } : {}),
    agent: r.agent_ref ?? null,
    ...(r.room_id ? { roomId: r.room_id } : {}),
    createdAt: r.created_at,
    ...(nullable(r.decided_at) ? { decidedAt: r.decided_at! } : {}),
    ...(r.decided_by ? { decidedBy: r.decided_by } : {}),
    names: {
      ...(r.names.target ? { target: r.names.target } : {}),
      ...(r.names.target_kind ? { targetKind: r.names.target_kind } : {}),
      ...(r.names.chat_title ? { chatTitle: r.names.chat_title } : {}),
      candidates: (r.names.candidates ?? []).map((c) => ({
        pick: c.pick,
        name: c.name,
        ...(c.user_id ? { userId: c.user_id } : {}),
        ...(c.facebook_id ? { facebookId: c.facebook_id } : {}),
      })),
      notice: r.names.notice,
    },
    seen: r.seen,
  }
}

export const matrixApi: MatrixApi = {
  async listMatrixChats() {
    const items = await allPages(async (cursor) => (await matrixChatList({ ...ok, query: { state: 'all', limit: 200, ...(cursor ? { cursor } : {}) } })).data)
    return items.map(chatFromWire)
  },
  async listMatrixRequests() {
    const items = await allPages(async (cursor) => (await matrixRequestList({ ...ok, query: { state: 'all', limit: 100, ...(cursor ? { cursor } : {}) } })).data)
    return items.map(requestFromWire)
  },
  async allowMatrixChat(roomId, input) {
    const { data } = await matrixChatAllow({
      ...ok,
      path: { room_id: roomId },
      body: { seen: input.seen, ...(input.agent ? { agent_ref: input.agent } : {}), ...(input.trigger ? { trigger: input.trigger } : {}) },
    })
    return { result: data.result, chat: chatFromWire(data.item) }
  },
  async blockMatrixChat(roomId, seen) {
    const { data } = await matrixChatBlock({ ...ok, path: { room_id: roomId }, body: { seen } })
    return { result: data.result, chat: chatFromWire(data.item) }
  },
  async approveMatrixRequest(id, input) {
    const { data } = await matrixRequestApprove({ ...ok, path: { id }, body: { seen: input.seen, ...(input.pick ? { pick: input.pick } : {}) } })
    return { result: data.result, request: requestFromWire(data.item) }
  },
  async rejectMatrixRequest(id, seen) {
    const { data } = await matrixRequestReject({ ...ok, path: { id }, body: { seen } })
    return { result: data.result, request: requestFromWire(data.item) }
  },
}

export const matrixEvents: EventMappers = {}
