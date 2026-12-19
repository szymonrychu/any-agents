import type { SpecDecision, SpecSummary, SpecTask } from '../../types'

const spec = (name: string, title: string, status: SpecSummary['status'], done: number, total: number, labels: string[] = []): SpecSummary => ({
  name,
  title,
  status,
  labels,
  progress: { done, total, percent: total ? Math.round((done * 100) / total) : 0 },
  blocked: false,
})

export const SPECS: SpecSummary[] = [
  spec('queue-limits', 'Queue limits per pool', 'in_progress', 2, 5, ['queue']),
  spec('session-store', 'Keep session usage in the store', 'done', 3, 3, ['usage']),
  spec('plugin-catalogue', 'Plugin catalogue', 'draft', 0, 0),
]

export const SPEC_DOCS: Record<string, string> = {
  'queue-limits/plan': '# Queue limits\n\nCap how many runs a pool takes at once so one template cannot starve the rest.\n\n```mermaid\nflowchart TD\n  A-->B\n```\n',
  'queue-limits/impl_plan': '# Implementation\n\n1. Add the limit to the pool.\n2. Enforce it in the queue.\n',
  'session-store/plan': '# Session store\n\nKeep usage in the any-agents store.\n',
  'session-store/retro': '# Retro\n\nThe store migration went smoothly.\n',
}

const task = (id: number, title: string, status: SpecTask['status'], assignee = ''): SpecTask => ({ id, title, status, assignee, blocked: false })

export const SPEC_TASKS: Record<string, SpecTask[]> = {
  'queue-limits': [
    task(1, 'Add the pool limit field', 'done', 'agent'),
    task(2, 'Enforce the limit in the queue', 'in_progress', 'agent'),
    task(3, 'Show the limit in settings', 'todo'),
    task(4, 'Write the migration', 'todo'),
    task(5, 'Document the limit', 'done'),
  ],
  'session-store': [task(6, 'Move usage rows', 'done'), task(7, 'Drop the old table', 'done'), task(8, 'Verify the totals', 'done')],
}

const decision = (id: number, question: string, chosen: number, state: SpecDecision['state']): SpecDecision => ({
  id,
  question,
  options: ['Per pool', 'Global'],
  recommended: 0,
  chosen,
  note: '',
  state,
})

export const SPEC_DECISIONS: Record<string, SpecDecision[]> = {
  'queue-limits': [decision(12, 'Where does the limit apply?', -1, 'open'), decision(9, 'Count queued runs too?', 0, 'decided')],
}
