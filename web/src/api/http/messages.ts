import type { TenantList } from '../types'
import { SseParser } from './stream'
import { getTenant } from './tenants'
import { upstreamCall } from './upstream'

export interface MessagesWhoami {
  subject: string
  name: string
  roles: string[]
}

export interface Channel {
  id: string
  name: string
  topic: string
  state: 'open' | 'archived'
  kind: 'channel' | 'dm'
  createdBy: string
  createdAt: string
  archivedAt: string | null
}

export interface ChannelMessage {
  id: string
  cursor: string
  channel: string
  senderKind: string
  senderId: string
  senderName: string
  senderAdmin: boolean
  body: string
  replyTo: string | null
  mentions: string[]
  replyCount: number
  createdAt: string
}

export interface MessagePage {
  items: ChannelMessage[]
  nextCursor: string
  truncated: boolean
}

export interface MessageThread extends MessagePage {
  root: ChannelMessage
}

export interface ChannelMember {
  id: string
  name: string
  kind: string
  trigger: 'all' | 'mention'
}

export interface ChannelUnread {
  channel: string
  unread: number
  mentions: number
}

export interface ChannelInput {
  name: string
  topic: string
}

export interface InviteInput {
  session: string
  trigger: 'all' | 'mention'
}

export interface PostInput {
  body: string
  replyTo?: string
}

export interface MessagesApi {
  getMessagesWhoami(): Promise<MessagesWhoami>
  listMessagesTenants(): Promise<TenantList>
  listChannels(includeArchived: boolean): Promise<Channel[]>
  listMessages(channel: string, before?: string): Promise<MessagePage>
  getMessageThread(channel: string, messageId: string): Promise<MessageThread>
  postMessage(channel: string, input: PostInput): Promise<ChannelMessage>
  listChannelMembers(channel: string): Promise<ChannelMember[]>
  listUnread(): Promise<ChannelUnread[]>
  markChannel(channel: string, cursor: string): Promise<void>
  createChannel(input: ChannelInput): Promise<Channel>
  archiveChannel(name: string): Promise<Channel>
  unarchiveChannel(name: string): Promise<Channel>
  inviteToChannel(channel: string, input: InviteInput): Promise<ChannelMember>
  removeFromChannel(channel: string, member: string): Promise<void>
  /** New messages of the tenant as they are posted; returns a closer. */
  streamMessages(onMessage: (m: ChannelMessage) => void): () => void
}

const BASE = '/api/messages/v1'
const TENANT_HEADER = 'X-Any-Messages-Tenant'
const v1 = upstreamCall(BASE, 'messages', TENANT_HEADER)
const RECONNECT_MS = 3_000

interface WireChannel {
  id: string
  name: string
  topic: string
  state: Channel['state']
  kind: Channel['kind']
  created_by: string
  created_at: string
  archived_at?: string | null
}

interface WireMessage {
  id: string
  cursor: string
  channel: string
  sender_kind: string
  sender_id: string
  sender_name: string
  sender_admin: boolean
  body: string
  reply_to?: string | null
  mentions?: string[] | null
  reply_count?: number
  created_at: string
}

interface WirePage {
  items: WireMessage[] | null
  next_cursor: string
  truncated: boolean
}

interface WireMember {
  id: string
  name: string
  kind: string
  trigger: ChannelMember['trigger']
}

const channelOf = (c: WireChannel): Channel => ({
  id: c.id,
  name: c.name,
  topic: c.topic,
  state: c.state,
  kind: c.kind,
  createdBy: c.created_by,
  createdAt: c.created_at,
  archivedAt: c.archived_at ?? null,
})

const messageOf = (m: WireMessage): ChannelMessage => ({
  id: m.id,
  cursor: m.cursor,
  channel: m.channel,
  senderKind: m.sender_kind,
  senderId: m.sender_id,
  senderName: m.sender_name,
  senderAdmin: m.sender_admin,
  body: m.body,
  replyTo: m.reply_to ?? null,
  mentions: m.mentions ?? [],
  replyCount: m.reply_count ?? 0,
  createdAt: m.created_at,
})

const pageOf = (p: WirePage): MessagePage => ({ items: (p.items ?? []).map(messageOf), nextCursor: p.next_cursor, truncated: p.truncated })

const name = (channel: string) => encodeURIComponent(channel)

function stream(onMessage: (m: ChannelMessage) => void): () => void {
  let since = ''
  let closed = false
  let abort: AbortController | null = null
  let timer: ReturnType<typeof setTimeout> | null = null
  const connect = async () => {
    abort = new AbortController()
    try {
      const headers: Record<string, string> = { Accept: 'text/event-stream' }
      const tenant = getTenant('messages')
      if (tenant) headers[TENANT_HEADER] = tenant
      const res = await fetch(`${BASE}/stream${since ? `?since=${encodeURIComponent(since)}` : ''}`, { headers, credentials: 'same-origin', signal: abort.signal })
      if (res.ok && res.body) {
        const reader = res.body.getReader()
        const text = new TextDecoder()
        const parser = new SseParser()
        for (;;) {
          const { value, done } = await reader.read()
          if (done) break
          for (const f of parser.push(text.decode(value, { stream: true }))) {
            if (f.event !== 'message') continue
            const m = messageOf(JSON.parse(f.data) as WireMessage)
            since = f.id ?? m.cursor
            onMessage(m)
          }
        }
      }
    } catch {
      // the connection broke: reconnect below
    }
    if (!closed) timer = setTimeout(() => void connect(), RECONNECT_MS)
  }
  void connect()
  return () => {
    closed = true
    if (timer) clearTimeout(timer)
    abort?.abort()
  }
}

export const messagesApi: MessagesApi = {
  getMessagesWhoami: () => v1.call<MessagesWhoami>('/whoami'),
  listMessagesTenants: () => v1.call<TenantList>('/tenants'),
  listChannels: async (includeArchived) => ((await v1.call<{ items: WireChannel[] | null }>(`/channels${includeArchived ? '?include_archived=true' : ''}`)).items ?? []).map(channelOf),
  listMessages: async (channel, before) => pageOf(await v1.call<WirePage>(`/channels/${name(channel)}/messages${before ? `?before=${encodeURIComponent(before)}` : ''}`)),
  getMessageThread: async (channel, messageId) => {
    const t = await v1.call<WirePage & { root: WireMessage }>(`/channels/${name(channel)}/threads/${encodeURIComponent(messageId)}`)
    return { ...pageOf(t), root: messageOf(t.root) }
  },
  postMessage: async (channel, input) => messageOf(await v1.post<WireMessage>(`/channels/${name(channel)}/messages`, { body: input.body, ...(input.replyTo ? { reply_to: input.replyTo } : {}) })),
  listChannelMembers: async (channel) => (await v1.call<{ items: WireMember[] | null }>(`/channels/${name(channel)}/members`)).items ?? [],
  listUnread: async () => (await v1.call<{ items: ChannelUnread[] | null }>('/unread')).items ?? [],
  markChannel: (channel, cursor) => v1.post<void>(`/channels/${name(channel)}/mark`, { cursor }),
  createChannel: async (input) => channelOf(await v1.post<WireChannel>('/channels', input)),
  archiveChannel: async (channel) => channelOf(await v1.post<WireChannel>(`/channels/${name(channel)}/archive`)),
  unarchiveChannel: async (channel) => channelOf(await v1.post<WireChannel>(`/channels/${name(channel)}/unarchive`)),
  inviteToChannel: (channel, input) => v1.post<ChannelMember>(`/channels/${name(channel)}/members`, input),
  removeFromChannel: (channel, member) => v1.del<void>(`/channels/${name(channel)}/members/${encodeURIComponent(member)}`),
  streamMessages: stream,
}
