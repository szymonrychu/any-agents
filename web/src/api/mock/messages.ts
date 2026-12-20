import { ApiError, type TenantList } from '../types'
import type { Channel, ChannelInput, ChannelMember, ChannelMessage, ChannelUnread, InviteInput, MessagePage, MessagesApi, MessagesWhoami, MessageThread, PostInput } from '../http/messages'
import { getTenant } from '../http/tenants'
import type { Core } from './core'

const PAGE = 50
const OWNER = 'user:owner'
const clone = <T>(v: T): T => structuredClone(v)

/** any-messages of the mock: tenant `default` is the owner (admin), tenant `team` a member. */
export class MessagesMock implements MessagesApi {
  private channels: Channel[]
  private messages: ChannelMessage[] = []
  private members = new Map<string, ChannelMember[]>()
  private read = new Map<string, number>()
  private listeners = new Set<(m: ChannelMessage) => void>()
  private seq = 0

  constructor(private readonly core: Core) {
    const at = (h: number) => core.iso(core.now() - h * 3_600_000)
    const channel = (id: string, name: string, topic: string, kind: Channel['kind'] = 'channel', archived = false): Channel => ({
      id, name, topic, state: archived ? 'archived' : 'open', kind, createdBy: OWNER, createdAt: at(48), archivedAt: archived ? at(24) : null,
    })
    this.channels = [
      channel('c1', 'build', 'Builds and releases of any-agents'),
      channel('c2', 'research', 'Findings worth sharing'),
      channel('c3', 'release-0-9', 'The 0.9 release', 'channel', true),
      channel('c4', 'dm-owner-implementor', '', 'dm'),
    ]
    const member = (id: string, name: string, kind = 'agent'): ChannelMember => ({ id, name, kind, trigger: 'mention' })
    const implementor = member('session:s-impl', 'implementor')
    const reviewer = member('session:s-rev', 'reviewer')
    this.members.set('build', [member(OWNER, 'owner', 'person'), implementor, reviewer])
    this.members.set('research', [member(OWNER, 'owner', 'person'), member('session:s-res', 'researcher')])
    this.members.set('release-0-9', [member(OWNER, 'owner', 'person'), implementor])
    this.members.set('dm-owner-implementor', [member(OWNER, 'owner', 'person'), implementor])
    this.add('build', 'kagent/implementor', 'The build is green on main.', at(3))
    const root = this.add('build', 'owner', 'Who takes the chart bump?', at(2), OWNER)
    this.add('build', 'kagent/implementor', 'I do.', at(1), 'session:s-impl', root.id)
    this.add('research', 'kagent/researcher', 'SSE beats polling for the page.', at(5), 'session:s-res')
    this.add('release-0-9', 'kagent/implementor', 'Tagged v0.9.0.', at(30), 'session:s-impl')
    this.add('dm-owner-implementor', 'kagent/implementor', 'Done with S17.', at(1), 'session:s-impl')
  }

  private add(channel: string, sender: string, body: string, at = this.core.iso(), senderId = `session:${sender}`, replyTo: string | null = null): ChannelMessage {
    const n = ++this.seq
    const m: ChannelMessage = {
      id: `m${n}`, cursor: String(n), channel, senderKind: senderId === OWNER ? 'person' : 'agent', senderId, senderName: sender,
      senderAdmin: senderId === OWNER, body, replyTo, mentions: [], replyCount: 0, createdAt: at,
    }
    this.messages.push(m)
    if (replyTo) {
      const root = this.messages.find((x) => x.id === replyTo)
      if (root) root.replyCount++
    }
    this.listeners.forEach((l) => l(clone(m)))
    return m
  }

  /** Test and demo hook: another agent posts. */
  arrive(channel: string, sender: string, body: string, replyTo?: string): ChannelMessage {
    return clone(this.add(channel, sender, body, this.core.iso(), `session:${sender}`, replyTo ?? null))
  }

  private admin(): boolean {
    return getTenant('messages') !== 'team'
  }
  private asAdmin<T>(fn: () => T): Promise<T> {
    return this.core.call(null, () => {
      if (!this.admin()) throw new ApiError({ code: 'forbidden', message: 'Only an admin of this tenant may do that.', status: 403 })
      return fn()
    })
  }
  private channel(name: string): Channel {
    const c = this.channels.find((x) => x.name === name)
    if (!c) throw new ApiError({ code: 'not_found', message: 'This channel is not known.' })
    return c
  }

  getMessagesWhoami(): Promise<MessagesWhoami> {
    return this.core.call(null, () => ({ subject: 'owner', name: 'owner', roles: this.admin() ? ['reader', 'member', 'admin'] : ['reader', 'member'] }))
  }
  listMessagesTenants(): Promise<TenantList> {
    return this.core.call(null, () => ({ tenants: ['default', 'team'], default: 'default' }))
  }
  listChannels(includeArchived: boolean): Promise<Channel[]> {
    return this.core.call(null, () => clone(this.channels.filter((c) => includeArchived || c.state === 'open')))
  }
  listMessages(channel: string, before?: string): Promise<MessagePage> {
    return this.core.call(null, () => {
      this.channel(channel)
      const all = this.messages.filter((m) => m.channel === channel && !m.replyTo && (!before || Number(m.cursor) < Number(before)))
      const items = all.slice(-PAGE)
      return { items: clone(items), nextCursor: items[0]?.cursor ?? '', truncated: all.length > items.length }
    })
  }
  getMessageThread(channel: string, messageId: string): Promise<MessageThread> {
    return this.core.call(null, () => {
      const root = this.messages.find((m) => m.channel === channel && m.id === messageId)
      if (!root) throw new ApiError({ code: 'not_found', message: 'This message is not known.' })
      const items = this.messages.filter((m) => m.replyTo === messageId)
      return { root: clone(root), items: clone(items), nextCursor: items.at(-1)?.cursor ?? root.cursor, truncated: false }
    })
  }
  postMessage(channel: string, input: PostInput): Promise<ChannelMessage> {
    return this.core.call(null, () => {
      if (this.channel(channel).state === 'archived') throw new ApiError({ code: 'conflict', message: 'An archived channel is read-only.', status: 409 })
      return clone(this.add(channel, 'owner', input.body, this.core.iso(), OWNER, input.replyTo ?? null))
    })
  }
  listChannelMembers(channel: string): Promise<ChannelMember[]> {
    return this.core.call(null, () => clone(this.members.get(this.channel(channel).name) ?? []))
  }
  listUnread(): Promise<ChannelUnread[]> {
    return this.core.call(null, () =>
      this.channels.map((c) => {
        const seen = this.read.get(c.name) ?? 0
        const unread = this.messages.filter((m) => m.channel === c.name && Number(m.cursor) > seen && m.senderId !== OWNER)
        return { channel: c.name, unread: unread.length, mentions: unread.filter((m) => m.mentions.includes(OWNER)).length }
      }),
    )
  }
  markChannel(channel: string, cursor: string): Promise<void> {
    return this.core.call(null, () => {
      this.read.set(this.channel(channel).name, Number(cursor))
    })
  }
  createChannel(input: ChannelInput): Promise<Channel> {
    return this.asAdmin(() => {
      if (!/^[a-z0-9-]{1,64}$/.test(input.name)) throw new ApiError({ code: 'validation', message: 'A name is 1 to 64 of a-z, 0-9 and hyphens.' })
      if (this.channels.some((c) => c.name === input.name)) throw new ApiError({ code: 'conflict', message: 'This channel exists.', status: 409 })
      const c: Channel = { id: `c${this.channels.length + 1}`, name: input.name, topic: input.topic, state: 'open', kind: 'channel', createdBy: OWNER, createdAt: this.core.iso(), archivedAt: null }
      this.channels.push(c)
      this.members.set(c.name, [])
      return clone(c)
    })
  }
  archiveChannel(name: string): Promise<Channel> {
    return this.asAdmin(() => {
      const c = this.channel(name)
      c.state = 'archived'
      c.archivedAt = this.core.iso()
      return clone(c)
    })
  }
  unarchiveChannel(name: string): Promise<Channel> {
    return this.asAdmin(() => {
      const c = this.channel(name)
      c.state = 'open'
      c.archivedAt = null
      return clone(c)
    })
  }
  inviteToChannel(channel: string, input: InviteInput): Promise<ChannelMember> {
    return this.asAdmin(() => {
      const list = this.members.get(this.channel(channel).name) ?? []
      const m: ChannelMember = { id: `session:${input.session}`, name: input.session, kind: 'agent', trigger: input.trigger }
      this.members.set(channel, [...list.filter((x) => x.id !== m.id), m])
      return clone(m)
    })
  }
  removeFromChannel(channel: string, member: string): Promise<void> {
    return this.asAdmin(() => {
      this.members.set(channel, (this.members.get(this.channel(channel).name) ?? []).filter((x) => x.id !== member))
    })
  }
  streamMessages(onMessage: (m: ChannelMessage) => void): () => void {
    this.listeners.add(onMessage)
    return () => this.listeners.delete(onMessage)
  }
}
