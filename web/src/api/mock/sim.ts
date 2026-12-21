import type { ChangeSet, Schedule, StartedRun, TranscriptItem } from '../types'
import { buildChanges, LFS_FILES } from './fixtures/changes'
import { AGENT_SENTENCES, toolSample } from './fixtures/pools'
import type { Core} from './core';
import { SYSTEM_ACTOR } from './core'

const LOST_SUBJECTS = ['fix(deploy): pin the registry image', 'chore: bump the chart', 'docs: how to roll back']

/** The commits a force push removes: the last one was pushed by somebody else. */
function lostOf(count: number, nowMs: number): NonNullable<ChangeSet['lost']> {
  const commits = Array.from({ length: count }, (_, i) => ({
    sha: (i + 1).toString(16).repeat(40),
    subject: LOST_SUBJECTS[i % LOST_SUBJECTS.length]!,
    author: i === count - 1 ? 'Jan Example' : 'infra-coder',
    at: new Date(nowMs - (i + 2) * 3600_000).toISOString(),
    foreign: i === count - 1,
  }))
  return { count, foreign: 1, commits }
}

type Phase = 'idle' | 'text' | 'tool'

interface Sim {
  phase: Phase
  stepsLeft: number
  target: string
  pos: number
  itemId: string | null
  toolTicks: number
  toolOutput: string
  /** what happens when the steps run out */
  then: 'done' | 'review'
}

const PIECE = 14

/** The movement of the mock world: working sessions write and run tools, the queue advances, outside actors act. */
export class Simulation {
  private sims = new Map<string, Sim>()
  private counter = 0
  private outside = { git: 0, mcp: 0, schedule: 0, config: 0 }

  constructor(private readonly core: Core) {
    for (const s of core.world.sessions) {
      if (s.state === 'working') this.sims.set(s.id, this.newSim(core.rng.int(14, 34), 'done'))
    }
  }

  private newSim(steps: number, then: Sim['then']): Sim {
    return { phase: 'idle', stepsLeft: steps, target: '', pos: 0, itemId: null, toolTicks: 0, toolOutput: '', then }
  }

  /** Lets a session work for a number of steps. */
  startWork(id: string, steps: number, then: Sim['then'] = 'done'): void {
    this.sims.set(id, this.newSim(steps, then))
  }

  stopWork(id: string): void {
    this.sims.delete(id)
  }

  private newId(sid: string): string {
    return `${sid}-live${++this.counter}`
  }

  private items(sid: string): TranscriptItem[] {
    let list = this.core.world.transcripts.get(sid)
    if (!list) {
      list = []
      this.core.world.transcripts.set(sid, list)
    }
    return list
  }

  /** One step of the whole world. Deterministic for a seed and a call order. */
  tick(): void {
    const c = this.core
    for (const s of [...c.world.sessions]) {
      if (s.state === 'working') this.advance(s.id)
    }
    this.advanceQueue()
    this.outsideActors()
  }

  private advance(sid: string): void {
    const c = this.core
    const sim = this.sims.get(sid)
    if (!sim) return
    const list = this.items(sid)
    const sys = SYSTEM_ACTOR(c.iso())
    if (sim.phase === 'text') {
      const next = sim.target.slice(sim.pos, sim.pos + PIECE)
      sim.pos += next.length
      const last = sim.pos >= sim.target.length
      const item = list.find((i) => i.id === sim.itemId)
      if (item && item.kind === 'agent_text') {
        item.text += next
        item.streaming = !last
      }
      c.emit({ type: 'transcript.text', sessionId: sid, itemId: sim.itemId!, append: next, streaming: !last }, sys)
      if (last) sim.phase = 'idle'
      return
    }
    if (sim.phase === 'tool') {
      sim.toolTicks -= 1
      if (sim.toolTicks > 0) return
      const item = list.find((i) => i.id === sim.itemId)
      if (item && item.kind === 'tool_call') {
        item.state = 'done'
        item.output = sim.toolOutput
        item.endedAt = c.iso()
        c.emit({ type: 'transcript.update', sessionId: sid, item: { ...item } }, sys)
      }
      sim.phase = 'idle'
      return
    }
    // idle: finish or take the next step
    if (sim.stepsLeft <= 0) return this.finish(sid, sim)
    sim.stepsLeft -= 1
    const id = this.newId(sid)
    if (c.rng.chance(0.45)) {
      const text = c.rng.pick(AGENT_SENTENCES)
      const item: TranscriptItem = { id, at: c.iso(), kind: 'agent_text', text: '', streaming: true }
      list.push(item)
      c.emit({ type: 'transcript.append', sessionId: sid, item: { ...item } }, sys)
      Object.assign(sim, { phase: 'text', target: text, pos: 0, itemId: id })
    } else {
      const t = toolSample(c.rng)
      const item: TranscriptItem = { id, at: c.iso(), kind: 'tool_call', callId: `toolu_${id}`, name: t.name, input: t.input, output: null, state: 'running', startedAt: c.iso(), endedAt: null }
      list.push(item)
      c.emit({ type: 'transcript.append', sessionId: sid, item: { ...item } }, sys)
      Object.assign(sim, { phase: 'tool', itemId: id, toolTicks: c.rng.int(1, 3), toolOutput: t.output })
      c.touch(sid, sys, (s) => {
        s.liveLine = t.live
      })
    }
  }

  private finish(sid: string, sim: Sim): void {
    const c = this.core
    const sys = SYSTEM_ACTOR(c.iso())
    this.sims.delete(sid)
    const list = this.items(sid)
    const text = (t: string) => {
      const item: TranscriptItem = { id: this.newId(sid), at: c.iso(), kind: 'agent_text', text: t, streaming: false }
      list.push(item)
      c.emit({ type: 'transcript.append', sessionId: sid, item }, sys)
    }
    if (sim.then === 'review') {
      this.addCommit(sid, 'git')
      text('I changed what your comments asked for and added one commit. Ready to push.')
      c.touch(sid, sys, (s) => {
        s.state = 'needs_you'
        s.waitingFor = 'approve_push'
        s.liveLine = null
      })
      const cs = c.world.changeSets.get(sid)!
      const s = c.session(sid)
      c.raiseAttention({ id: `at-${sid}`, kind: 'approve_push', sessionId: sid, title: s.title, agent: s.agent, since: c.iso(), expiresAt: null, changeSetId: cs.id, approvalId: cs.approvalId, headSha: cs.headSha, repository: cs.repository, branch: cs.branch, files: cs.files.length, additions: cs.additions, deletions: cs.deletions }, sys)
    } else {
      text('Done. I wrote the result into the task and left the branch as it is.')
      c.touch(sid, sys, (s) => {
        s.state = 'done'
        s.liveLine = null
      })
    }
    c.emitQueue(sys)
  }

  /** The agent holds a push on another branch of the same session: a second pending change beside the first. */
  addBranchChange(sid: string, branch: string): ChangeSet | null {
    const c = this.core
    const cs = c.world.changeSets.get(sid)
    const versions = c.world.fileVersions.get(sid)
    if (!cs || !versions) return null
    const sha = Array.from({ length: 40 }, () => c.rng.int(0, 15).toString(16)).join('')
    const other: ChangeSet = { ...cs, id: `${cs.id}-${branch}`, approvalId: `${cs.approvalId}-${branch}`, branch, headSha: sha, state: 'pending' }
    c.world.changes.set(other.id, other)
    c.world.changeFiles.set(other.id, new Map(versions))
    c.emit({ type: 'changeset.update', changeSet: other }, c.actor('system', 'kagent'))
    return other
  }

  /** The pending change of a session gains large files kept in LFS. */
  addLfsFiles(sessionId: string): void {
    const w = this.core.world
    const cs = w.changeSets.get(sessionId)
    const files = w.fileVersions.get(sessionId)
    if (!cs || !files) return
    const built = buildChanges(LFS_FILES)
    cs.files.push(...built.files)
    cs.warnings.push({ code: 'not_scanned', message: 'this Git LFS object is too large to be searched for secrets and hidden characters', path: 'assets/registry-backup.bin', line: null, commit: null })
    for (const [p, v] of built.versions) files.set(p, v)
    this.core.emit({ type: 'changeset.update', changeSet: structuredClone(cs) }, this.core.person())
  }

  /** An agent's call to open or merge a pull request is waiting: it shows on the dashboard. */
  announceForge(id: string): void {
    const c = this.core
    const call = c.world.forgeCalls.get(id)
    if (!call) return
    c.raiseAttention({ id: `at-${id}`, kind: 'approve_forge', sessionId: call.sessionId, title: call.title, agent: call.agent, since: c.iso(), expiresAt: call.expiresAt, approvalId: id, action: call.action, repository: call.repository, number: call.number }, c.actor('system', 'kagent'))
  }

  /** A new push to the same branch: a new change (new id, version + 1); a pending one before it is superseded. */
  addCommit(sid: string, who: 'git' | 'agent', hiddenParts = 0, lost = 0): void {
    const c = this.core
    const cs = c.world.changeSets.get(sid)
    const versions = c.world.fileVersions.get(sid)
    if (!cs || !versions) return
    const path = 'docs/runbooks/registry-robot-rotation.md'
    // what the old change shows stays as it was
    c.world.changeFiles.set(cs.id, new Map(versions))
    const next = new Map(versions)
    const f = versions.get(path)
    if (f) next.set(path, { ...f, newText: f.newText + '\nAfter the rotation, delete the previous token in Registry so it cannot be used again.\n' })
    const built = buildChanges([...next.values()])
    const sha = Array.from({ length: 40 }, () => c.rng.int(0, 15).toString(16)).join('')
    const n = cs.version
    const base = cs.id.replace(/-v\d+$/, '')
    const updated: ChangeSet = {
      ...cs,
      id: `${base}-v${n + 1}`,
      approvalId: `${cs.approvalId.replace(/-v\d+$/, '')}-v${n + 1}`,
      state: 'pending',
      version: n + 1,
      headSha: sha,
      files: built.files,
      additions: built.additions,
      deletions: built.deletions,
      hidden: hiddenParts > 0 ? { count: hiddenParts, places: [{ kind: 'secret', characters: 40, path: 'deploy/registry/values/robot-ci.yaml', line: 12, commit: null, size: null }] } : { count: 0, places: [] },
      commits: [...cs.commits, { sha, message: 'docs(registry): say when to delete the old token', author: 'infra-coder', at: c.iso() }],
      force: lost > 0,
      lost: lost > 0 ? lostOf(lost, Date.parse(c.iso())) : null,
    }
    const actor = c.actor(who === 'git' ? 'git' : 'system', who === 'git' ? 'push to agents/rotate-registry-robot' : 'kagent')
    if (cs.state === 'pending') {
      const old: ChangeSet = { ...cs, state: 'superseded' }
      c.world.changes.set(old.id, old)
      c.emit({ type: 'changeset.update', changeSet: old }, actor)
    } else {
      c.world.changes.set(cs.id, cs)
    }
    c.world.fileVersions.set(sid, next)
    c.world.changeSets.set(sid, updated)
    c.world.reviews.set(updated.id, { sessionId: sid, changeSetId: updated.id, comments: [], viewed: [] })
    const existing = c.world.attention.find((a) => a.kind === 'approve_push' && a.sessionId === sid)
    if (existing && existing.kind === 'approve_push') c.raiseAttention({ ...existing, changeSetId: updated.id, approvalId: updated.approvalId, headSha: sha }, actor)
    c.emit({ type: 'changeset.update', changeSet: updated }, actor)
  }

  private advanceQueue(): void {
    const c = this.core
    const running = c.world.sessions.filter((s) => s.state === 'working').length
    if (running >= c.world.limit) return
    const next = c.world.sessions.filter((s) => s.state === 'queued').sort((a, b) => a.createdAt.localeCompare(b.createdAt))[0]
    if (!next) return
    const sys = SYSTEM_ACTOR(c.iso())
    c.touch(next.id, sys, (s) => {
      s.state = 'working'
      s.liveLine = 'Starting up'
    })
    const waiting = c.world.queuedMessages.get(next.id) ?? []
    c.world.queuedMessages.delete(next.id)
    const list = this.items(next.id)
    for (const m of waiting) {
      const item: TranscriptItem = { id: `${next.id}-q${m.runId}`, at: c.iso(), kind: 'person_message', text: m.text, delivery: 'delivered', actor: m.actor }
      list.push(item)
      c.emit({ type: 'transcript.append', sessionId: next.id, item }, sys)
    }
    this.startWork(next.id, c.rng.int(10, 24))
    c.emitQueue(sys)
  }

  /** Now and then something outside the page changes things: an MCP helper, git, a schedule. */
  private outsideActors(): void {
    const c = this.core
    const w = c.world
    if (!c.rng.chance(0.06)) return
    const roll = c.rng.next()
    if (roll < 0.3 && this.outside.mcp < 6) {
      const target = w.sessions.find((s) => s.id === 's-reporter')
      if (!target) return
      this.outside.mcp += 1
      const actor = c.actor('mcp', 'helper session')
      if (target.state === 'done') {
        c.touch(target.id, actor, (s) => {
          s.state = 'working'
          s.liveLine = 'Resumed over MCP'
        })
        this.startWork(target.id, 12)
      } else if (target.state === 'working') {
        c.touch(target.id, actor, (s) => {
          s.state = 'done'
          s.liveLine = null
        })
        this.stopWork(target.id)
      }
    } else if (roll < 0.5 && this.outside.git < 1) {
      const cs = w.changeSets.get('s-registry')
      if (cs && cs.state === 'pending' && w.scenario !== 'empty') {
        this.outside.git += 1
        this.addCommit('s-registry', 'git')
        const s = c.session('s-registry')
        const after = w.changeSets.get('s-registry')!
        c.raiseAttention({ id: 'at-registry', kind: 'approve_push', sessionId: s.id, title: s.title, agent: s.agent, since: c.iso(), expiresAt: null, changeSetId: after.id, approvalId: after.approvalId, headSha: after.headSha, repository: after.repository, branch: after.branch, files: after.files.length, additions: after.additions, deletions: after.deletions }, c.actor('git', 'push to agents/rotate-registry-robot'))
      }
    } else if (roll < 0.8 && this.outside.schedule < 3 && w.sessions.length > 0) {
      this.outside.schedule += 1
      this.spawnFromSchedule()
    } else if (this.outside.config < 2) {
      const obj = w.config.get('ModelConfig')?.find((o) => o.managedBy.writable && o.name === 'llama-local')
      if (!obj) return
      this.outside.config += 1
      obj.resourceVersion = String(Number(obj.resourceVersion) + 3)
      obj.yaml = obj.yaml.replace('maxTokens: 2048', 'maxTokens: 4096')
      const spec = obj.object.spec as { openAI?: { maxTokens?: number } }
      if (spec.openAI) spec.openAI.maxTokens = 4096
      obj.changedBy = c.actor('mcp', 'helper session')
      c.emit({ type: 'config.changed', kind: 'modelconfigs', namespace: obj.namespace, name: obj.name, deleted: false }, obj.changedBy)
    }
  }

  spawnFromSchedule(): void {
    const sc = this.core.world.schedules.find((s) => s.name === 'weekly-drift') ?? this.core.world.schedules[0]
    if (sc) this.startFromSchedule(sc)
  }

  /** A schedule fires: a queued session and its run. */
  startFromSchedule(sc: Schedule): StartedRun {
    const c = this.core
    const id = `s-sched-${++this.counter}`
    const at = c.iso()
    const actor = c.actor('schedule', sc.name)
    const prompt = String(sc.spec.prompt ?? '')
    const session = {
      id, parentId: null, title: prompt.slice(0, 60), agent: String(sc.spec.agent ?? ''), state: 'queued', startedBy: actor, createdAt: at, updatedAt: at,
      liveLine: null, queuePosition: null, waitingFor: null, childCount: 0, archived: false, failure: null, project: null, runId: null, subagents: [],
    }
    c.world.sessions.push(session)
    c.world.transcripts.set(id, [{ id: `${id}-i1`, at, kind: 'person_message', text: prompt, delivery: 'delivered', actor }])
    c.touch(id, actor, () => {})
    c.emitQueue(actor)
    return { runId: `r-${id}`, sessionId: id }
  }
}
