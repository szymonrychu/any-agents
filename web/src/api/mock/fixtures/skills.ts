import type { RepoScan, SkillDetail, SkillProvenance, SkillVersion } from '../../types'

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

const skill = (name: string, category: string, description: string, source: SkillProvenance | null): SkillDetail => ({
  name,
  description,
  category,
  version: 1,
  manualOnly: false,
  source,
  markdown: `# ${name}\n\n${description}\n\n## Steps\n\n1. Read the request.\n2. Do the work.\n3. Report what changed.\n`,
  files: [],
})

export const SKILL_SEED: SkillDetail[] = [
  skill('review-diff', 'review', 'Review a merge request diff against its spec.', from('skills/review-diff')),
  skill('check-spec', 'review', 'Check that a change covers every item of its spec.', from('skills/check-spec')),
  skill('bump-chart', 'charts', 'Bump a Helm chart and its appVersion together.', from('skills/bump-chart')),
  skill('triage-alert', 'ops', 'Native skill: triage a firing alert. Authored in any-skills.', null),
  skill('write-runbook', 'ops', 'Native skill: write a runbook for a recurring failure.', null),
]

export const LIVE_TEST_SEED: SkillDetail[] = [
  skill('live-probe', 'live', 'Probe the live environment.', null),
  skill('live-check', 'live', 'Check the live environment after a release.', null),
]

export const SKILL_VERSIONS = (source: SkillProvenance | null): SkillVersion[] => [
  { version: 1, note: source ? 'Imported from GitHub' : 'First publish', by: 'ada', at: '2026-12-01T10:00:00Z', source },
]

export const SCANNABLE_REPO: RepoScan = {
  repo: SKILLS_REPO,
  version: 'main',
  sha: SKILLS_SHA,
  folder: 'skills',
  problems: [],
  skills: [
    { path: 'skills/review-diff', name: 'review-diff', description: 'Review a merge request diff against its spec.', category: 'review', status: 'unchanged', skill: 'review-diff', problems: [] },
    { path: 'skills/lint-values', name: 'lint-values', description: 'Lint Helm values against the chart schema.', category: 'charts', status: 'new', skill: '', problems: [] },
    { path: 'skills/summarise-findings', name: 'summarise-findings', description: 'Summarise review findings for a human.', category: 'review', status: 'new', skill: '', problems: [] },
    { path: 'skills/bump-chart', name: 'bump-chart', description: 'Bump a Helm chart and its appVersion together.', category: 'charts', status: 'update', skill: 'bump-chart', problems: [] },
    { path: 'skills/triage-alert', name: 'triage-alert', description: 'Triage a firing alert.', category: 'ops', status: 'taken', skill: 'triage-alert', problems: ['The name belongs to a skill written in any-skills.'] },
    { path: 'skills/broken', name: 'broken', description: '', category: '', status: 'blocked', skill: '', problems: ['SKILL.md has no description.'] },
  ],
}
