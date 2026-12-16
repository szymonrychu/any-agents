import type { ConfigSeed } from './config'

const T = '2026-12-16T10:00:00Z'
const cond = (type: string, status: 'True' | 'False', reason: string, message: string) => ({ type, status, reason, message, lastTransitionTime: T, observedGeneration: 1 })

const unknown = { source: 'unknown', writable: true, reason: 'May be managed from git. The next deploy can undo an edit made here.' } as const
const consoleOwned = { source: 'console', writable: true } as const
const git = {
  source: 'git',
  repository: 'deploy',
  path: 'deploy/ai/values/matrix/rules.yaml',
  webUrl: 'https://gitlab.example.com/example-org/deploy/-/blob/main/deploy/ai/values/matrix/rules.yaml',
  writable: false,
  reason: 'Managed from git. The next deploy would undo an edit made here.',
} as const

/** Objects of the Matrix connector and of this service. Names of chats and people are never in them. */
export const MATRIX_SEEDS: Record<string, ConfigSeed[]> = {
  MatrixConnector: [
    {
      yaml: `apiVersion: matrix.example.com/v1alpha1
kind: MatrixConnector
metadata:
  name: kagent-matrix-connector
  namespace: kagent
spec:
  defaultPolicy: Deny
  groupTrigger: Mention
  turns:
    runTimeout: 30m
    maxNewSessions: 3
  agents:
    - namespace: kagent
      name: chat-agent
      mayRequestRooms: true
`,
      status: {
        observedGeneration: 1,
        version: '0.2.0',
        pageURL: 'https://matrix.example.com/',
        conditions: [cond('Ready', 'True', 'Ready', 'Connected to Matrix and kagent.')],
      },
      managedBy: unknown,
      readiness: 'ready',
      summary: 'Connected to Matrix and kagent.',
    },
  ],
  MatrixRoom: [
    {
      yaml: `apiVersion: matrix.example.com/v1alpha1
kind: MatrixRoom
metadata:
  name: room-3f9a1c07be52
  namespace: kagent
spec:
  roomID: "!abcdefg:example.com"
  description: My own chat
  agentRef:
    namespace: kagent
    name: chat-agent
  trigger: All
  agentsMaySendFiles: true
`,
      status: {
        observedGeneration: 1,
        pageURL: 'https://matrix.example.com/rooms/%21abcdefg:example.com',
        conditions: [cond('Ready', 'True', 'Ready', 'Messages are answered by kagent/chat-agent.')],
      },
      managedBy: consoleOwned,
      readiness: 'ready',
      summary: 'My own chat',
    },
    {
      yaml: `apiVersion: matrix.example.com/v1alpha1
kind: MatrixRoom
metadata:
  name: room-9b2d4e61a0c3
  namespace: kagent
spec:
  roomID: "!hijklmn:example.com"
  paused: true
`,
      status: {
        observedGeneration: 1,
        pageURL: 'javascript:alert(1)',
        conditions: [cond('Ready', 'False', 'Paused', 'The chat is paused. Messages are kept and nothing is answered.')],
      },
      managedBy: consoleOwned,
      readiness: 'not_ready',
      summary: '!hijklmn:example.com',
    },
  ],
  MatrixAccessRule: [
    {
      yaml: `apiVersion: matrix.example.com/v1alpha1
kind: MatrixAccessRule
metadata:
  name: allow-room-3f9a1c07be52
  namespace: kagent
spec:
  list: Allow
  kind: Room
  value: "!abcdefg:example.com"
  note: allowed on the page
`,
      status: { observedGeneration: 1, ruleID: 1, conditions: [cond('Ready', 'True', 'Active', 'The rule is in use.')] },
      managedBy: git,
      readiness: 'ready',
      summary: 'The rule is in use.',
    },
    {
      yaml: `apiVersion: matrix.example.com/v1alpha1
kind: MatrixAccessRule
metadata:
  name: deny-displayname-4a7c1e90b3d2
  namespace: kagent
spec:
  list: Deny
  kind: DisplayName
  value: Support Team
  note: pretends to be support
`,
      status: { observedGeneration: 1, ruleID: 2, conditions: [cond('Ready', 'True', 'Active', 'The rule is in use.')] },
      managedBy: consoleOwned,
      readiness: 'ready',
      summary: 'The rule is in use.',
    },
  ],
  Repository: [
    {
      yaml: `apiVersion: console.example.com/v1alpha1
kind: Repository
metadata:
  name: deploy
  namespace: kagent
spec:
  url: https://gitlab.example.com/example-org/deploy.git
  defaultBranch: main
`,
      managedBy: consoleOwned,
      readiness: 'unknown',
      summary: 'example-org/deploy',
    },
  ],
  RunPolicy: [
    {
      yaml: `apiVersion: console.example.com/v1alpha1
kind: RunPolicy
metadata:
  name: default
  namespace: kagent
spec:
  maxRunning: 3
`,
      managedBy: consoleOwned,
      readiness: 'unknown',
      summary: 'Three runs at the same time.',
    },
  ],
}
