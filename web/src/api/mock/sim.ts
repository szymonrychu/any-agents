import type { ChangeSet, Review, Schedule, StartedRun, TranscriptItem } from '../types'
import { buildChanges, type FileVersions } from './fixtures/changes'
import { AGENT_SENTENCES, toolSample } from './fixtures/pools'
import type { Core} from './core';
import { SYSTEM_ACTOR } from './core'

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
      c.world.changeSets.set(sid, { ...cs, state: 'pending' })
      c.emit({ type: 'changeset.update', changeSet: c.world.changeSets.get(sid)! }, sys)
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

  /** The agent adds a commit: changes the notes file, moves head and bumps the version. */
  addCommit(sid: string, who: 'git' | 'agent', hiddenParts = 0): void {
    const c = this.core
    const cs = c.world.changeSets.get(sid)
    const versions = c.world.fileVersions.get(sid)
    if (!cs || !versions) return
    const path = 'docs/runbooks/registry-robot-rotation.md'
    const f = versions.get(path)
    if (f) {
      const next: FileVersions = { ...f, newText: f.newText + '\nAfter the rotation, delete the previous token in Registry so it cannot be used again.\n' }
      versions.set(path, next)
    }
    const built = buildChanges([...versions.values()])
    const sha = Array.from({ length: 40 }, () => c.rng.int(0, 15).toString(16)).join('')
    const updated: ChangeSet = {
      ...cs,
      version: cs.version + 1,
      headSha: sha,
      files: built.files,
      additions: built.additions,
      deletions: built.deletions,
      hidden: hiddenParts > 0 ? { count: hiddenParts, places: [{ kind: 'secret', characters: 40, path: 'deploy/registry/values/robot-ci.yaml', line: 12, commit: null, size: null }] } : { count: 0, places: [] },
      commits: [...cs.commits, { sha, message: 'docs(registry): say when to delete the old token', author: who === 'git' ? 'infra-coder' : 'infra-coder', at: c.iso() }],
    }
    c.world.changeSets.set(sid, updated)
    // comments on lines of a file that changed are marked outdated
    const review = c.world.reviews.get(sid)
    if (review) {
      const r: Review = { ...review, comments: review.comments.map((cm) => (cm.path === path ? { ...cm, outdated: true } : cm)) }
      c.world.reviews.set(sid, r)
      c.emit({ type: 'review.update', review: r })
    }
    c.emit({ type: 'changeset.update', changeSet: updated }, c.actor(who === 'git' ? 'git' : 'system', who === 'git' ? 'push to agents/rotate-registry-robot' : 'kagent'))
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
