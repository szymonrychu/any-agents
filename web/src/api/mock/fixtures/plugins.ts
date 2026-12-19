import type { PluginScan } from '../../types'

export const REVIEW_PLUGIN_COMMIT = '3f1c9a7e5b2d4c6a8e0f1b3d5c7a9e2b4d6f8a0c'

export const SCANNABLE: PluginScan[] = [
  {
    name: 'review-kit',
    description: 'Review a merge request against its spec and post findings.',
    repo: 'https://github.com/example-org/review-plugins',
    ref: 'main',
    commit: REVIEW_PLUGIN_COMMIT,
    path: '',
    skills: ['review-diff', 'check-spec', 'summarise-findings'],
  },
  {
    name: 'chart-helpers',
    description: 'Bump and verify Helm chart versions.',
    repo: 'https://github.com/example-org/chart-plugins',
    ref: 'main',
    commit: '9b8a7c6d5e4f3a2b1c0d9e8f7a6b5c4d3e2f1a0b',
    path: 'charts',
    skills: ['bump-chart', 'verify-appversion', 'lint-values'],
  },
  {
    name: 'docs-writer',
    description: 'Write and proofread documentation pages.',
    repo: 'https://github.com/example-org/docs-plugins',
    ref: 'main',
    commit: '1a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d',
    path: '',
    skills: ['write-page', 'proofread'],
  },
]

export const PLUGIN_SEED_COUNT = 2
