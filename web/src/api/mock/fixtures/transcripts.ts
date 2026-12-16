import type { Actor, TranscriptItem } from '../../types'
import type { Rng } from '../rng'
import { AGENT_SENTENCES, AGENT_SENTENCES_PL, toolSample } from './pools'

const PERSON: Actor = { kind: 'person', name: 'alex', at: '' }

/** Builds a transcript in time order. Ids are stable for a given session and call order. */
export class TranscriptBuilder {
  readonly items: TranscriptItem[] = []
  private n = 0
  private t: number

  constructor(private readonly sid: string, startMs: number) {
    this.t = startMs
  }

  private id(): string {
    return `${this.sid}-i${++this.n}`
  }

  private at(stepSec = 6): string {
    this.t += stepSec * 1000
    return new Date(this.t).toISOString()
  }

  get now(): number {
    return this.t
  }

  person(text: string, delivery: 'delivered' | 'after_step' | 'queued' = 'delivered'): this {
    const at = this.at(20)
    this.items.push({ id: this.id(), at, kind: 'person_message', text, delivery, actor: { ...PERSON, at } })
    return this
  }

  agent(text: string, streaming = false): this {
    this.items.push({ id: this.id(), at: this.at(4), kind: 'agent_text', text, streaming })
    return this
  }

  tool(name: string, input: Record<string, unknown>, output: string | null, state: 'running' | 'done' | 'failed' = 'done', durSec = 3): this {
    const startedAt = this.at(2)
    const endedAt = state === 'running' ? null : new Date((this.t += durSec * 1000)).toISOString()
    this.items.push({ id: this.id(), at: startedAt, kind: 'tool_call', callId: `toolu_${this.sid}_${this.n}`, name, input, output, state, startedAt, endedAt })
    return this
  }

  child(childSessionId: string, title: string, childState: string): this {
    this.items.push({ id: this.id(), at: this.at(3), kind: 'child_session', childSessionId, title, childState })
    return this
  }

  question(q: { question: string; options: string[]; multiple?: boolean; allowFreeText?: boolean; answer?: string[] | null }): this {
    const id = this.id()
    this.items.push({
      id,
      at: this.at(3),
      kind: 'question',
      question: { id: `q-${id}`, question: q.question, options: q.options, multiple: q.multiple ?? false, allowFreeText: q.allowFreeText ?? true, answer: q.answer ?? null },
    })
    return this
  }

  error(message: string): this {
    this.items.push({ id: this.id(), at: this.at(2), kind: 'error', message })
    return this
  }

  state(from: string, to: string, actor: Actor): this {
    this.items.push({ id: this.id(), at: this.at(1), kind: 'state_change', from, to, actor: { ...actor, at: new Date(this.t).toISOString() } })
    return this
  }
}

const SYSTEM: Actor = { kind: 'system', name: 'kagent', at: '' }

/** The long transcript of the session that waits for a push approval (more than 60 items). */
export function registryTranscript(sid: string, childId: string, startMs: number): TranscriptItem[] {
  const b = new TranscriptBuilder(sid, startMs)
  b.state('queued', 'working', SYSTEM)
  b.person('Rotate the Registry robot token. The ci robot expires on the 20th and Kaniko builds fail after that. Keep the other two robots working, and write down how to do it again.')
  b.agent('I will start with where the robot accounts are defined and who reads their secrets.')
  b.tool('mcp__rag__search', { query: 'registry robot account rotation', limit: 5 }, '3 results. Best match: "Registry robot tokens expire, rotate with the deploy job" (score 0.82)')
  b.tool('mcp__gitlab__get_file_contents', { project: 'example-org/deploy', path: 'deploy/registry/values/registry.yaml' }, '104 lines, robotAccounts block starts at line 78')
  b.tool('Bash', { command: 'git clone --depth 1 https://gitlab.example.com/example-org/deploy.git && cd deploy && git switch -c agents/rotate-registry-robot', description: 'Clone and branch' }, "Switched to a new branch 'agents/rotate-registry-robot'", 'done', 9)
  b.agent('The ci robot has duration -1 and a plain secret name. The other two robots look the same. A token that never expires is the actual risk here, so I want all three on 90 days.')
  b.tool('Bash', { command: 'grep -rn "registry-robot" deploys | head -20', description: 'Find users of the robot secret' }, 'deploy/registry/values/registry.yaml:82:    secret: registry-robot-ci-old\ndeploy/gitlab-runner/values.yaml:41:  name: registry-robot-ci\ndeploy/registry/values/legacy-robot-token.yaml:6:  secretName: registry-robot-ci-old')
  b.tool('Read', { file_path: 'deploy/registry/deploy.yaml.gotmpl' }, '24 lines read')
  b.tool('Read', { file_path: 'deploy/gitlab-runner/values.yaml' }, '118 lines read')
  b.child(childId, 'Check chart consumers', 'done')
  b.agent('The consumer check is back: only the GitLab runner and one Renovate job read these secrets, and both take them by name, so a new secret name is safe if I update the references together.')
  b.person('Good. Do not touch the runner values, only the Registry side. The runner reads the secret by name and Reloader restarts it.')
  b.agent('Understood. I keep the secret names stable for the runner and change only how Registry reads the tokens.')
  const steps: [string, [string, Record<string, unknown>, string][]][] = [
    ['Changing the three robot accounts to expire after 90 days and to read their token from a secret reference.', [
      ['Edit', { file_path: 'deploy/registry/values/registry.yaml', old_string: 'duration: -1', new_string: 'duration: 90' }, 'The file has been updated.'],
      ['Edit', { file_path: 'deploy/registry/values/registry.yaml', old_string: 'secret: registry-robot-ci-old', new_string: 'secretRef:\n      name: registry-robot-ci' }, 'The file has been updated.'],
      ['Bash', { command: 'yamllint deploy/registry/values/registry.yaml', description: 'Lint the values' }, 'No problems found.'],
    ]],
    ['The standalone robot file now duplicates the main values. I move it into a robots folder so the ci robot has one place.', [
      ['Bash', { command: 'git mv deploy/registry/values/robot-ci.yaml deploy/registry/values/robots/ci.yaml', description: 'Move the file' }, ''],
      ['Edit', { file_path: 'deploy/registry/values/robots/ci.yaml', old_string: 'secret: registry-robot-ci-old', new_string: 'secretRef:\n  name: registry-robot-ci\n  key: token' }, 'The file has been updated.'],
    ]],
    ['The legacy token file is the last reader of the old secret name. Nothing else references it, so I delete it and drop it from the release.', [
      ['Bash', { command: 'git rm deploy/registry/values/legacy-robot-token.yaml', description: 'Delete the legacy file' }, "rm 'deploy/registry/values/legacy-robot-token.yaml'"],
      ['Edit', { file_path: 'deploy/registry/deploy.yaml.gotmpl', old_string: '- values/legacy-robot-token.yaml', new_string: '- values/robots/ci.yaml' }, 'The file has been updated.'],
    ]],
    ['Registry must accept a 90 day duration. I check the chart version in use and render the release locally.', [
      ['Bash', { command: 'deploy -f deploy/registry/deploy.yaml.gotmpl template > /tmp/registry.yaml', description: 'Render the release' }, 'Rendered 61 resources, 0 errors.'],
      ['Bash', { command: 'grep -c "robot" /tmp/registry.yaml', description: 'Count robot resources' }, '3'],
    ]],
    ['The lock file changed because the chart index was refreshed. It is generated, so I only regenerate it and do not edit it by hand.', [
      ['Bash', { command: 'deploy -f deploy/registry/deploy.yaml.gotmpl deps', description: 'Refresh the lock file' }, 'Saving 1 charts\nDeleting outdated charts'],
    ]],
    ['I ran the whole diff through the linter and the secret scanner. Both are clean, and no secret value appears in any file.', [
      ['Bash', { command: 'gitleaks detect --no-banner', description: 'Scan for secrets' }, 'no leaks found'],
      ['Bash', { command: 'pre-commit run --all-files', description: 'Run the hooks' }, 'yamllint....Passed\nend-of-file-fixer....Passed\ncheck-added-large-files....Passed'],
    ]],
    ['Now the runbook, so the next rotation is a checklist and not an investigation.', [
      ['Write', { file_path: 'docs/runbooks/registry-robot-rotation.md' }, 'File created, 9 lines.'],
    ]],
    ['Before the diff goes to you, I check what the runner would see after the deploy, using the rendered release and not my memory of it.', [
      ['Bash', { command: 'deploy -f deploy/gitlab-runner/deploy.yaml.gotmpl template | grep -n registry-robot', description: 'Render the runner release' }, '41:          name: registry-robot-ci'],
      ['Read', { file_path: 'deploy/gitlab-runner/values.yaml' }, '118 lines read'],
    ]],
    ['The Renovate job reads its token the same way, so it needs no change. I confirm that from its values.', [
      ['mcp__gitlab__get_file_contents', { project: 'example-org/deploy', path: 'deploy/renovate/values.yaml' }, 'envFrom secretRef name: registry-robot-renovate at line 22'],
    ]],
    ['I looked for anything that pins the old duration of -1, such as an alert on expiry, and found one rule that now fires 14 days before.', [
      ['Bash', { command: 'grep -rn "robot" deploy/monitoring', description: 'Search alert rules' }, 'deploy/monitoring/values/rules.yaml:57:  - alert: RegistryRobotExpiresSoon'],
      ['Read', { file_path: 'deploy/monitoring/values/rules.yaml' }, '212 lines read'],
    ]],
    ['One more pass over the diff for anything I did not mean to change, for example whitespace in the values file.', [
      ['Bash', { command: 'git diff --stat main...HEAD', description: 'Summarise the branch' }, ' deploy/registry/deploy.lock | 4 ++--\n deploy/registry/deploy.yaml.gotmpl | 5 +++--\n 6 files changed, 38 insertions(+), 17 deletions(-)'],
      ['Bash', { command: 'git diff --check main...HEAD', description: 'Check whitespace' }, ''],
    ]],
    ['The runbook mentions the pipeline warning, so I check that the warning rule really exists and is not only in my notes.', [
      ['mcp__rag__search', { query: 'RegistryRobotExpiresSoon alert', limit: 3 }, '1 result. "Alert fires 14 days before a robot token expires" (score 0.77)'],
      ['Read', { file_path: 'docs/runbooks/registry-robot-rotation.md' }, '9 lines read'],
      ['Bash', { command: 'markdownlint docs/runbooks/registry-robot-rotation.md', description: 'Lint the runbook' }, 'No problems found.'],
    ]],
    ['I commit in two steps: the change itself, then the runbook.', [
      ['Bash', { command: 'git commit -am "feat(registry): robot tokens come from secrets and expire after 90 days"', description: 'Commit the change' }, '[agents/rotate-registry-robot 3f9c2a7] feat(registry): robot tokens come from secrets and expire after 90 days\n 5 files changed, 38 insertions(+), 17 deletions(-)'],
      ['Bash', { command: 'git add docs && git commit -m "docs(registry): runbook for rotating robot tokens"', description: 'Commit the runbook' }, '[agents/rotate-registry-robot b81e5d0] docs(registry): runbook for rotating robot tokens\n 1 file changed, 9 insertions(+)'],
    ]],
    ['One check is left. The runner must still find the secret by its old name, otherwise builds fail with 401 after the deploy.', [
      ['mcp__gitlab__get_file_contents', { project: 'example-org/deploy', path: 'deploy/gitlab-runner/values.yaml' }, 'envFrom secretRef name: registry-robot-ci at line 41'],
      ['Bash', { command: 'kubectl -n gitlab-runner get secret registry-robot-ci -o jsonpath="{.metadata.name}"', description: 'Check the secret exists' }, 'registry-robot-ci'],
    ]],
    ['The token job writes the new tokens to the same secret names, so the runner keeps working. I am ready to push.', [
      ['mcp__sdd__task_update', { task: 'S-31/1', status: 'in_review' }, 'Task S-31/1 is now in_review'],
    ]],
  ]
  for (const [text, tools] of steps) {
    b.agent(text)
    for (const [n, i, o] of tools) b.tool(n, i, o)
  }
  b.agent('Everything is committed on agents/rotate-registry-robot. The change moves three robots to 90 day tokens, moves the ci robot file, deletes the legacy file and adds a runbook. I did not run the rotation itself: that happens on the next deploy.')
  b.person('Show me the diff before anything is pushed.')
  b.agent('Ready to push. Two commits are waiting for your approval in example-org/deploy.')
  b.state('working', 'needs_you', SYSTEM)
  return b.items
}

/** A short transcript for the other fixture sessions. */
export function shortTranscript(sid: string, startMs: number, rng: Rng, opts: { prompt: string; end?: 'working' | 'done' | 'failed' | 'question'; errorText?: string }): TranscriptItem[] {
  const b = new TranscriptBuilder(sid, startMs)
  b.state('queued', 'working', SYSTEM)
  b.person(opts.prompt)
  const rounds = rng.int(2, 4)
  for (let i = 0; i < rounds; i++) {
    b.agent(rng.pick(AGENT_SENTENCES))
    const calls = rng.int(1, 3)
    for (let c = 0; c < calls; c++) {
      const t = toolSample(rng)
      b.tool(t.name, t.input, t.output)
    }
  }
  if (opts.end === 'failed') {
    b.error(opts.errorText ?? 'The worker stopped unexpectedly.')
    b.state('working', 'failed', SYSTEM)
  } else if (opts.end === 'done') {
    b.agent('Done. I wrote the result into the task and left the branch as it is.')
    b.state('working', 'done', SYSTEM)
  }
  return b.items
}

/** Many items for the long scenario: 2,000 items mixing every kind except unknown. */
export function generateTranscript(n: number, rng: Rng, sid: string, startMs: number, polish = false): TranscriptItem[] {
  const b = new TranscriptBuilder(sid, startMs)
  const pool = polish ? [...AGENT_SENTENCES_PL, ...AGENT_SENTENCES] : AGENT_SENTENCES
  while (b.items.length < n) {
    const roll = rng.next()
    if (roll < 0.04) b.person(rng.pick(['Continue, but keep the diff small.', 'Why did you change that file?', 'Skip the docs for now and finish the tests first.', 'Dobrze, ale nie ruszaj wartości produkcyjnych.']))
    else if (roll < 0.5) b.agent(rng.pick(pool))
    else if (roll < 0.98) {
      const t = toolSample(rng)
      b.tool(t.name, t.input, t.output, rng.chance(0.04) ? 'failed' : 'done')
    } else if (roll < 0.99) b.child(`${sid}-child-${b.items.length}`, 'Check one consumer of the changed value', rng.pick(['done', 'working', 'failed']))
    else b.error('The tool call timed out after 30 seconds. I will try once more.')
  }
  return b.items.slice(0, n)
}
