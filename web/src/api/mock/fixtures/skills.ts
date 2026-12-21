import type { GraphStyle } from '@/ui'
import type { DeletedSkill, RepoScan, RepoSkillStatus, SkillDetail, SkillEvent, SkillProposal, SkillProvenance, SkillTool, SkillVersion } from '../../types'

export const SKILLS_REPO = 'example-org/agent-skills'
export const SKILLS_SHA = '7d2e4f6a8b0c1d3e5f7a9b1c3d5e7f90a2b4c6d8'

const from = (path: string): SkillProvenance => ({
  repo: SKILLS_REPO,
  path,
  version: 'main',
  sha: SKILLS_SHA,
  modified: false,
  url: `https://github.com/${SKILLS_REPO}/tree/${SKILLS_SHA}/${path}`,
})

const artifact = () => `harbor.example.com/skills/default/categories/eng@sha256:${'a'.repeat(64)}`

const skill = (name: string, category: string, description: string, source: SkillProvenance | null, publishedAt: string, published = false): SkillDetail => ({
  name,
  description,
  category,
  version: 1,
  manualOnly: false,
  publishedAt,
  publishedBy: 'ada',
  source,
  ...(published ? { artifact: artifact(), artifactPath: name } : {}),
  markdown: `# ${name}\n\n${description}\n\n## Steps\n\n1. Read the request.\n2. Do the work.\n3. Report what changed.\n\n\`\`\`mermaid\nflowchart TD\n  A-->B\n\`\`\`\n`,
  files: [],
})

export const DIAGRAM_SKILL = 'triage-flow'

export const diagramSkill = (): SkillDetail => ({
  ...skill(DIAGRAM_SKILL, 'diagrams', 'Native skill: search the sessions, then triage.', null, '2026-12-06T10:00:00Z', true),
  markdown: '# triage-flow\n\n```mermaid\nflowchart TD\n  T["{{tool:2}}"]:::tool\n  S("triage-alert"):::skill\n  T-->S\nclassDef tool fill:#e8f0fe,stroke:#1a56db,color:#111\nclassDef skill fill:#e6f4ea,stroke:#1e7e34,color:#111\n```\n',
})

export const SKILL_SEED: SkillDetail[] = [
  { ...skill('review-diff', 'review', 'Review a merge request diff against its spec.', from('skills/review-diff'), '2026-12-05T10:00:00Z', true), files: [{ path: 'scripts/diff-stats.sh', size: 31 }] },
  skill('check-spec', 'review', 'Check that a change covers every item of its spec.', from('skills/check-spec'), '2026-12-04T10:00:00Z', true),
  skill('bump-chart', 'charts', 'Bump a Helm chart and its appVersion together.', from('skills/bump-chart'), '2026-12-03T10:00:00Z', true),
  skill('triage-alert', 'ops', 'Native skill: triage a firing alert. Authored in any-skills.', null, '2026-12-02T10:00:00Z'),
  skill('write-runbook', 'ops', 'Native skill: write a runbook for a recurring failure.', null, '2026-12-01T10:00:00Z'),
  diagramSkill(),
]

export const LIVE_TEST_SEED: SkillDetail[] = [
  skill('live-probe', 'live', 'Probe the live environment.', null, '2026-12-01T10:00:00Z'),
  skill('live-check', 'live', 'Check the live environment after a release.', null, '2026-12-01T10:00:00Z'),
]

export const SKILL_VERSIONS = (source: SkillProvenance | null): SkillVersion[] => [
  { version: 1, note: source ? 'Imported from GitHub' : 'First publish', by: 'ada', at: '2026-12-01T10:00:00Z', override: false },
]

export const SKILL_FILES: Record<string, Record<string, string>> = {
  'review-diff': { 'scripts/diff-stats.sh': '#!/bin/sh\ngit diff --stat "$1"\n' },
}

export const SKILL_MENTIONS: Record<string, string[]> = {
  'review-diff': ['check-spec'],
  'check-spec': ['review-diff'],
  'triage-alert': ['write-runbook'],
}

export const SKILL_TOOLS: Record<string, string[]> = {
  'review-diff': ['any-agents/session_get'],
}

export const SKILL_TOOL_LIST: SkillTool[] = [
  { id: 1, server: 'any-agents', name: 'session_get', description: 'Read one session.', gone: false, usedBy: ['review-diff'] },
  { id: 2, server: 'any-agents', name: 'session_search', description: 'Search the sessions of the project.', gone: false, usedBy: ['triage-flow'] },
  { id: 3, server: 'any-agents', name: 'session_old', description: 'Removed in an earlier release.', gone: true, usedBy: ['triage-alert'] },
]

export const SKILL_PROPOSALS: SkillProposal[] = [{ skill: 'bump-chart', by: 'dreamer', at: '2026-12-19T04:00:00Z' }]

export const SKILL_WRITER_DRAFTS = ['bump-chart']

export const SKILL_ROLES = ['reader', 'writer', 'admin']

export const DELETED_SKILLS: DeletedSkill[] = [{ id: 7, name: 'old-triage', category: 'ops', version: 3, deletedAt: '2026-11-20T09:00:00Z', by: 'ada' }]

const EVENT_TEXT = ['published', 'saved a file of', 'changed the settings of']
const EVENT_SKILLS = ['review-diff', 'check-spec', 'bump-chart', 'triage-alert', 'write-runbook']

export const SKILL_EVENTS: SkillEvent[] = Array.from({ length: 25 }, (_, i) => ({
  seq: 25 - i,
  skill: EVENT_SKILLS[i % EVENT_SKILLS.length]!,
  what: EVENT_TEXT[i % EVENT_TEXT.length]!,
  by: 'ada',
  at: `2026-12-01T${String(10 + Math.floor((24 - i) / 6)).padStart(2, '0')}:${String(((24 - i) % 6) * 10).padStart(2, '0')}:00Z`,
  detail: '',
}))

const categoryRoles = ['primary', 'secondary', 'tertiary', 'error', 'primary-container', 'secondary-container', 'tertiary-container', 'error-container']

export const SKILLS_GRAPH_STYLE: GraphStyle = {
  layout: { name: 'fcose', quality: 'default', randomize: true, animate: false, packComponents: true, tile: true, nodeRepulsion: 20000, idealEdgeLength: 90, edgeElasticity: 0.4, gravity: 0.3, numIter: 2500, padding: 24 },
  slots: {
    'cat-other': { fill: 'outline', border: 'surface' },
    ...Object.fromEntries(categoryRoles.map((role, i) => [`cat-${i}`, { fill: role, border: 'surface' }])),
  },
  selectors: [
    { selector: 'node', style: { width: 'mapData(links, 0, 20, 10, 36)', height: 'mapData(links, 0, 20, 10, 36)', color: 'on-surface', 'text-outline-color': 'surface' } },
    { selector: 'node[!published]', style: { 'border-style': 'dashed', 'border-width': 2, 'border-color': 'on-surface' } },
    { selector: 'edge', style: { width: 1, 'line-color': 'outline-variant', 'target-arrow-color': 'outline-variant', 'target-arrow-shape': 'triangle', opacity: 0.55 } },
    { selector: 'edge.hl', style: { width: 2, 'line-color': 'primary', 'target-arrow-color': 'primary', opacity: 1 } },
  ],
}

export const categorySlots = (counts: Record<string, number>): Record<string, string> => {
  const order = Object.keys(counts).sort((a, b) => counts[b]! - counts[a]! || (a < b ? -1 : 1))
  return Object.fromEntries(order.map((c, i) => [c, i < categoryRoles.length ? `cat-${i}` : 'cat-other']))
}

export const SCANNABLE_REPO: RepoScan = {
  repo: SKILLS_REPO,
  version: 'main',
  sha: SKILLS_SHA,
  folder: 'skills',
  problems: [],
  skills: [
    { path: 'skills/review-diff', name: 'review-diff', description: 'Review a merge request diff against its spec.', category: 'review', status: 'unchanged', skill: 'review-diff', manual_only: false, problems: [] },
    { path: 'skills/lint-values', name: 'lint-values', description: 'Lint Helm values against the chart schema.', category: 'charts', status: 'new', skill: '', manual_only: false, problems: [] },
    { path: 'skills/summarise-findings', name: 'summarise-findings', description: 'Summarise review findings for a human.', category: 'review', status: 'new', skill: '', manual_only: false, problems: [] },
    { path: 'skills/bump-chart', name: 'bump-chart', description: 'Bump a Helm chart and its appVersion together.', category: 'charts', status: 'update', skill: 'bump-chart', manual_only: false, problems: [] },
    { path: 'skills/triage-alert', name: 'triage-alert', description: 'Triage a firing alert.', category: 'ops', status: 'taken', skill: 'triage-alert', manual_only: false, problems: ['The name belongs to a skill written in any-skills.'] },
    { path: 'skills/broken', name: 'broken', description: '', category: '', status: 'blocked', skill: '', manual_only: false, problems: ['SKILL.md has no description.'] },
  ],
}

const FOLDED = Array.from({ length: 6 }, (_, i) => `Folded line ${i + 1} of a deliberately long description that keeps going.`).join(' ')

export const PLUGIN_REPO: RepoScan = {
  repo: 'example-org/agent-plugins',
  version: 'main',
  sha: 'b3f1c9e2a47d58106fe3a9c2d4b7e815f0a6c3d9',
  folder: '',
  problems: [],
  skills: [
    { path: 'pstack/skills/review', name: 'review', description: 'Review a change set.', category: '', status: 'new', skill: '', manual_only: false, problems: [] },
    { path: 'pstack/skills/plan', name: 'plan', description: 'Plan the work before touching code.', category: '', status: 'new', skill: '', manual_only: true, problems: [] },
    { path: 'harness/pstack/claude-code/skills/review', name: 'review', description: 'Review a change set in Claude Code.', category: '', status: 'new', skill: '', manual_only: false, problems: [] },
    { path: 'harness/pstack/claude-code/skills/long-notes', name: 'long-notes', description: FOLDED, category: '', status: 'new', skill: '', manual_only: false, problems: [] },
    { path: 'tools/format-diff', name: 'format-diff', description: 'Format a diff for a human.', category: '', status: 'edited', skill: 'check-spec', manual_only: false, problems: [] },
    { path: 'tools/triage-alert', name: 'triage-alert', description: 'Triage a firing alert.', category: '', status: 'taken', skill: 'triage-alert', manual_only: false, problems: ['The name belongs to a skill written in any-skills.'] },
    { path: 'tools/review-diff', name: 'review-diff', description: 'Review a merge request diff against its spec.', category: '', status: 'unchanged', skill: 'review-diff', manual_only: false, problems: [] },
    { path: 'tools/cursor-sdk', name: '', description: '', category: '', status: 'blocked', skill: '', manual_only: false, problems: ['the description must be 1 to 1024 characters'] },
  ],
}

const BIG_STATUS: RepoSkillStatus[] = ['unchanged', 'update', 'blocked', 'taken', 'new', 'new', 'new', 'new', 'new', 'new']

export const BIG_REPO: RepoScan = {
  repo: 'example-org/big-plugins',
  version: 'main',
  sha: '6e5454d0a1b2c3d4e5f60718293a4b5c6d7e8f90',
  folder: '',
  problems: [],
  skills: Array.from({ length: 160 }, (_, i) => ({
    path: `plug-${String(Math.floor(i / 8)).padStart(2, '0')}/skills/skill-${i}`,
    name: `skill-${i}`,
    description: `Does the work of skill ${i}.`,
    category: '',
    status: BIG_STATUS[i % 10]!,
    skill: '',
    manual_only: false,
    problems: [],
  })),
}
