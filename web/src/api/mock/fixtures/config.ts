import { parse } from 'yaml'
import type { Condition, ConfigObject, ManagedBy, Readiness } from '../../types'
import { REVIEW_PLUGIN_COMMIT } from './plugins'

export interface ConfigSeed {
  yaml: string
  status?: Record<string, unknown>
  managedBy: ManagedBy
  readiness: Readiness
  summary: string
}

const DEPLOY_RAW = 'deploy/ai/values/kagent/raw'
const gitlabUrl = (file: string) => `https://gitlab.example.com/example-org/deploy/-/blob/main/${DEPLOY_RAW}/${file}`

const git = (file: string): ManagedBy => ({
  source: 'git',
  repository: 'deploy',
  path: `${DEPLOY_RAW}/${file}`,
  webUrl: gitlabUrl(file),
  writable: false,
  reason: 'Managed from git. The next deploy would undo an edit made here.',
})
const helm: ManagedBy = {
  source: 'helm',
  repository: 'deploy',
  path: 'deploy/ai/values/kagent/',
  webUrl: 'https://gitlab.example.com/example-org/deploy/-/tree/main/deploy/ai/values/kagent',
  writable: false,
  reason: 'Installed by the kagent Helm release. Change its values in git.',
}
const unknown: ManagedBy = {
  source: 'unknown',
  writable: true,
  reason: 'May be managed from git. The next deploy can undo an edit made here.',
}
const consoleOwned: ManagedBy = { source: 'console', writable: true }

const T0 = '2026-12-14T19:09:36Z'

function cond(type: string, status: 'True' | 'False', reason: string, message: string, at = T0, gen = 1): Record<string, unknown> {
  return { type, status, reason, message, lastTransitionTime: at, observedGeneration: gen }
}

const agentOk = (gen: number, at: string, extra: Record<string, unknown> = {}) => ({
  conditions: [
    cond('Accepted', 'True', 'Accepted', 'Agent explicitly selects its template and harness', T0, gen),
    cond('EgressPoliciesApplied', 'True', 'Applied', 'All requested egress grants are admitted', T0, gen),
    cond('ResolvedRefs', 'True', 'Resolved', 'All runtime references resolved', T0, gen),
    cond('Compatible', 'True', 'Compatible', 'Resolved configuration is compatible with the Harness', T0, gen),
    cond('Ready', 'True', 'Ready', 'ActorTemplate golden snapshot is ready', at, gen),
  ],
  observedGeneration: gen,
  ...extra,
})

const modelOk = (gen: number) => ({
  conditions: [
    cond('Accepted', 'True', 'Accepted', 'ModelConfig configuration accepted', '2026-12-14T18:12:29Z', gen),
    cond('ResolvedRefs', 'True', 'Resolved', 'All referenced secrets and config maps resolved', '2026-12-14T18:12:29Z', gen),
  ],
  observedGeneration: gen,
  secretHash: 'example',
})

export const CONFIG_SEEDS: Record<string, ConfigSeed[]> = {
  Agent: [
    {
      yaml: `apiVersion: api.kagent.dev/v1alpha3
kind: Agent
metadata:
  name: implementor
  namespace: kagent
spec:
  # Runs in the claude-code worker pool.
  harnessRef:
    name: claude-code
  template:
    ref:
      name: implementor
  # Hosts this agent may reach, with credentials injected by the gateway.
  egressPolicyRefs:
    - name: claude-code-oauth
    - name: github-git
    - name: gitlab-git
    - name: toolchain-downloads
    - name: mcp-implementor
`,
      status: agentOk(4, '2026-12-16T17:26:58Z', {
        desiredRevision: '1111111111111111111111111111111111111111111111111111111111111111',
        latestSuccessfulRevision: '1111111111111111111111111111111111111111111111111111111111111111',
        workloadImage: 'registry.example.com/containers/claude-agent@sha256:2222222222222222222222222222222222222222222222222222222222222222',
        warnings: [
          'Claude RemoteMCPServer "sdd" does not support partial tool selection: exposing the whole server',
          'Claude RemoteMCPServer "skills" ignores unsupported fields timeout',
        ],
      }),
      managedBy: git('agents.yaml'),
      readiness: 'ready',
      summary: 'Ready. Runs the implementor template on claude-code.',
    },
    {
      yaml: `apiVersion: api.kagent.dev/v1alpha3
kind: Agent
metadata:
  name: chat-agent
  namespace: kagent
spec:
  harnessRef:
    name: chat-agent
  template:
    ref:
      name: chat-agent
  egressPolicyRefs:
    - name: claude-code-oauth
    - name: mcp-chat-agent
`,
      status: {
        conditions: [cond('Ready', 'False', 'ActorTemplatePending', 'waiting for the ActorTemplate golden snapshot', '2026-12-16T17:26:55Z')],
        desiredRevision: '3333333333333333333333333333333333333333333333333333333333333333',
        latestSuccessfulRevision: '4444444444444444444444444444444444444444444444444444444444444444',
        observedGeneration: 1,
        workloadImage: 'registry.example.com/containers/claude-agent@sha256:5555555555555555555555555555555555555555555555555555555555555555',
      },
      managedBy: unknown,
      readiness: 'not_ready',
      summary: 'Not ready: preparing a new revision. Sessions can still start on the last good one.',
    },
    {
      yaml: `apiVersion: api.kagent.dev/v1alpha3
kind: Agent
metadata:
  name: local-chat
  namespace: kagent
spec:
  harnessRef:
    name: kagent-16k
  template:
    # The template lives inside this agent, nothing else uses it.
    inline:
      description: Local model smoke test, no tools
      modelConfig:
        name: llama-local
      systemPrompt: Answer briefly.
`,
      status: agentOk(1, '2026-12-16T17:26:58Z', {
        desiredRevision: '6666666666666666666666666666666666666666666666666666666666666666',
        latestSuccessfulRevision: '6666666666666666666666666666666666666666666666666666666666666666',
        workloadImage: 'registry.example.com/agents/golang-adk@sha256:7777777777777777777777777777777777777777777777777777777777777777',
      }),
      managedBy: consoleOwned,
      readiness: 'ready',
      summary: 'Ready. Smoke test on the local model.',
    },
  ],
  AgentTemplate: [
    {
      yaml: `apiVersion: api.kagent.dev/v1alpha3
kind: AgentTemplate
metadata:
  name: implementor
  namespace: kagent
spec:
  description: Implements an approved spec as a PR and answers review comments
  modelConfig:
    name: claude-opus-5-5
  plugins:
    - source:
        git:
          url: https://github.com/example-org/review-plugins
          commit: ${REVIEW_PLUGIN_COMMIT}
      skills:
        - review-diff
  systemPrompt: |
    You implement an approved spec.
    1. Take the spec by name from sdd. Work on a spec whose status is approved
       or in_progress. Never approve a spec yourself.
    2. Search rag for earlier decisions before you change code.
    3. Open the PR or MR when the tests pass and say what you verified.
  tools:
    # Only these GitLab tools, the rest of the server stays hidden.
    - mcp:
        server:
          kind: RemoteMCPServer
          name: gitlab
        tools:
          - get_file_contents
          - get_merge_request
          - create_merge_request
          - create_merge_request_note
          - get_pipeline
          - get_pipeline_job_output
    - mcp:
        server:
          kind: RemoteMCPServer
          name: rag
        tools:
          - search
          - get_document
    - subAgent:
        description: Writes the code and tests for one task in the cloned repository
        name: coder
        templateRef:
          name: coder
`,
      managedBy: git('agents.yaml'),
      readiness: 'ready',
      summary: 'Implements an approved spec as a PR. Model claude-opus-5-5, 3 tools.',
    },
    {
      yaml: `apiVersion: api.kagent.dev/v1alpha3
kind: AgentTemplate
metadata:
  name: coder
  namespace: kagent
spec:
  description: Writes code and tests for one task, never commits
  modelConfig:
    name: claude-sonnet-5-5
  systemPrompt: |
    You write code and tests for the one task you were given, test first.
    Do not commit and do not push. Report which files you changed.
`,
      managedBy: unknown,
      readiness: 'ready',
      summary: 'Writes code for one task. Model claude-sonnet-5-5, no tools.',
    },
    {
      yaml: `apiVersion: api.kagent.dev/v1alpha3
kind: AgentTemplate
metadata:
  name: code-reviewer
  namespace: kagent
spec:
  description: Reviews one merge request against its spec
  modelConfig:
    name: claude-sonnet-5-5
  systemPrompt: |
    You review one merge request. Read the diff, run nothing, and post findings
    as discussion notes. Merge only when the pipeline is green and nothing is open.
  tools:
    - mcp:
        server:
          kind: RemoteMCPServer
          name: gitlab
        tools:
          - get_merge_request
          - mr_discussions
          - create_merge_request_discussion_note
`,
      managedBy: git('agents.yaml'),
      readiness: 'ready',
      summary: 'Reviews one merge request. Model claude-sonnet-5-5, 3 tools.',
    },
  ],
  Harness: [
    {
      yaml: `apiVersion: api.kagent.dev/v1alpha3
kind: Harness
metadata:
  name: claude-code
  namespace: kagent
spec:
  claude: {}
  env:
    # Placeholder only, the gateway swaps in the real token on the way out.
    - name: CLAUDE_CODE_OAUTH_TOKEN
      value: kagent-credential-injected
    - name: CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC
      value: "1"
    - name: GOPROXY
      value: https://proxy.golang.org|https://goproxy.cn
    - name: GIT_AUTHOR_NAME
      value: alex
  substrate:
    snapshotPolicy:
      location: s3://ate-snapshots/kagent/
    workerPoolRef:
      name: claude-code
  workload:
    image: registry.example.com/containers/claude-agent@sha256:2222222222222222222222222222222222222222222222222222222222222222
`,
      managedBy: git('claude-code.yaml'),
      readiness: 'ready',
      summary: 'Claude runtime on the claude-code worker pool.',
    },
    {
      yaml: `apiVersion: api.kagent.dev/v1alpha3
kind: Harness
metadata:
  name: kagent-16k
  namespace: kagent
spec:
  kagent:
    # Summarise old turns once the history passes about 10k tokens.
    compaction:
      eventRetentionSize: 10
      tokenThreshold: 10000
  substrate:
    snapshotPolicy:
      location: s3://ate-snapshots/kagent/
    workerPoolRef:
      name: kagent-default
`,
      managedBy: unknown,
      readiness: 'ready',
      summary: 'kagent runtime with history compaction at 10k tokens.',
    },
    {
      yaml: `apiVersion: api.kagent.dev/v1alpha3
kind: Harness
metadata:
  name: kagent-default
  namespace: kagent
  labels:
    app.kubernetes.io/managed-by: Helm
spec:
  kagent: {}
  substrate:
    snapshotPolicy:
      location: s3://ate-snapshots/kagent/
    workerPoolRef:
      name: kagent-default
`,
      managedBy: helm,
      readiness: 'ready',
      summary: 'Default kagent runtime, installed by Helm.',
    },
  ],
  ModelConfig: [
    {
      yaml: `apiVersion: api.kagent.dev/v1alpha3
kind: ModelConfig
metadata:
  name: claude-opus-5-5
  namespace: kagent
spec:
  provider: Anthropic
  model: claude-opus-5-5
  # The key itself lives in the secret, only its name and key are written here.
  apiKeySecret: claude-code
  apiKeySecretKey: UNUSED_API_KEY
  stream: true
`,
      status: modelOk(2),
      managedBy: git('models.common.post.yaml'),
      readiness: 'ready',
      summary: 'Ready. Anthropic claude-opus-5-5.',
    },
    {
      yaml: `apiVersion: api.kagent.dev/v1alpha3
kind: ModelConfig
metadata:
  name: llama-local
  namespace: kagent
spec:
  provider: OpenAI
  model: llm
  openAI:
    apiFormat: chatCompletions
    baseUrl: http://llama.kagent.svc.cluster.local:8080/v1
    maxTokens: 2048
  stream: true
`,
      status: modelOk(1),
      managedBy: consoleOwned,
      readiness: 'ready',
      summary: 'Ready. Local llama over the OpenAI API.',
    },
    {
      yaml: `apiVersion: api.kagent.dev/v1alpha3
kind: ModelConfig
metadata:
  name: claude-fable-5-2
  namespace: kagent
spec:
  provider: Anthropic
  model: claude-fable-5-2
  apiKeySecret: claude-code
  apiKeySecretKey: UNUSED_API_KEY
  # Not a field of the CRD. The cluster would drop it on apply.
  fallbackModel: claude-opus-5-5
  stream: true
`,
      status: modelOk(1),
      managedBy: unknown,
      readiness: 'ready',
      summary: 'Ready. Anthropic claude-fable-5-2. One field is not in the schema.',
    },
  ],
  RemoteMCPServer: [
    {
      yaml: `apiVersion: api.kagent.dev/v1alpha3
kind: RemoteMCPServer
metadata:
  name: gitlab
  namespace: kagent
spec:
  description: GitLab (deploy, containers, charts, terraform, ansible) through mcp-login, limited per agent
  url: http://mcp-login.kagent.svc.cluster.local:8080/gitlab/mcp
  protocol: STREAMABLE_HTTP
  timeout: 30s
  terminateOnClose: true
  headersFrom:
    - name: X-Agent-Key
      value: kagent-credential-injected
`,
      status: {
        conditions: [cond('Accepted', 'True', 'DiscoverySucceeded', 'Discovered 27 MCP tools', '2026-12-14T21:20:45Z', 2)],
        discoveredTools: [
          { name: 'approve_merge_request', description: 'Approve a merge request' },
          { name: 'create_branch', description: 'Create a new branch' },
          { name: 'create_merge_request', description: 'Create a new merge request' },
          { name: 'push_files', description: 'Push multiple files in a single commit' },
        ],
        observedGeneration: 2,
      },
      managedBy: git('mcp-login.yaml'),
      readiness: 'ready',
      summary: 'Ready. 27 tools discovered.',
    },
    {
      yaml: `apiVersion: api.kagent.dev/v1alpha3
kind: RemoteMCPServer
metadata:
  name: chat
  namespace: kagent
spec:
  description: Chat rooms of the connector; the session's token says which room
  url: http://chat-connector.kagent.svc.cluster.local:8080/mcp
  protocol: STREAMABLE_HTTP
  timeout: 30s
  terminateOnClose: true
  # The token is minted per session, so tools are found at run time.
  actorJwt:
    audiences:
      - chat-connector
      - kagent-agent-info
    expirationSeconds: 900
`,
      status: {
        conditions: [
          cond('Accepted', 'True', 'DiscoveryDisabled', 'Global tool discovery requires an executing Actor because actorJwt is enabled; agents resolve the tool list at run time', '2026-12-15T06:39:42Z'),
        ],
        observedGeneration: 1,
      },
      managedBy: unknown,
      readiness: 'ready',
      summary: 'Ready. Tools are found when a session runs.',
    },
    {
      yaml: `apiVersion: api.kagent.dev/v1alpha3
kind: RemoteMCPServer
metadata:
  name: kagent-api
  namespace: kagent
  labels:
    app.kubernetes.io/managed-by: Helm
spec:
  description: Kagent API tools for Sessions, checkpoints, and sandboxes
  url: http://kagent-controller.kagent.svc.cluster.local:8083/mcp
  protocol: STREAMABLE_HTTP
  timeout: 30s
  sseReadTimeout: 5m0s
  terminateOnClose: true
`,
      status: {
        conditions: [
          cond('Accepted', 'False', 'DiscoveryFailed', 'Failed to connect to MCP server: failed to connect MCP client: calling "initialize": sending "initialize": Unauthorized', '2026-12-14T01:05:29Z'),
        ],
        observedGeneration: 1,
      },
      managedBy: helm,
      readiness: 'not_ready',
      summary: 'Not ready: the server answered Unauthorized.',
    },
  ],
  EgressPolicy: [
    {
      yaml: `apiVersion: api.kagent.dev/v1alpha3
kind: EgressPolicy
metadata:
  name: github-git
  namespace: kagent
spec:
  destinations:
    - origin: https://github.com
      authentication:
        header: Authorization
        prefix: "Basic "
        secretKeyRef:
          name: github-agents
          key: GIT_BASIC
`,
      managedBy: git('github-git.yaml'),
      readiness: 'ready',
      summary: 'Git over https to github.com, credential injected.',
    },
    {
      yaml: `apiVersion: api.kagent.dev/v1alpha3
kind: EgressPolicy
metadata:
  name: mcp-reporter
  namespace: kagent
spec:
  destinations:
    - origin: http://mcp-login.kagent.svc.cluster.local:8080
      authentication:
        header: X-Agent-Key
        secretKeyRef:
          name: mcp-agent-keys
          key: reporter
    - origin: http://report-login.kagent.svc.cluster.local:8080
      authentication:
        header: X-Agent-Key
        secretKeyRef:
          name: mcp-agent-keys
          key: report-login-reporter
`,
      managedBy: unknown,
      readiness: 'ready',
      summary: 'Two internal servers for the reporter, key injected.',
    },
    {
      yaml: `apiVersion: api.kagent.dev/v1alpha3
kind: EgressPolicy
metadata:
  name: claude-code-oauth
  namespace: kagent
spec:
  destinations:
    - origin: https://api.anthropic.com
      authentication:
        header: Authorization
        prefix: "Bearer "
        secretKeyRef:
          name: claude-code-oauth
          key: token
    # Telemetry and updates go nowhere, so only the API host is listed.
`,
      managedBy: consoleOwned,
      readiness: 'ready',
      summary: 'api.anthropic.com with the OAuth token injected.',
    },
  ],
}

export function conditionsOf(status: Record<string, unknown> | undefined): Condition[] {
  const list = (status?.conditions ?? []) as Condition[]
  return list.map((c) => ({ type: c.type, status: c.status, reason: c.reason, message: c.message, lastTransitionTime: c.lastTransitionTime }))
}

let rv = 41000
export function nextResourceVersion(): string {
  rv += 1 + (rv % 7)
  return String(rv)
}

export function seedToObject(kind: string, seed: ConfigSeed): ConfigObject {
  const doc = parse(seed.yaml) as Record<string, unknown>
  const meta = doc.metadata as { name: string; namespace: string }
  const object = { ...doc, ...(seed.status ? { status: seed.status } : {}) }
  return {
    kind,
    name: meta.name,
    namespace: meta.namespace,
    object,
    yaml: seed.yaml,
    resourceVersion: nextResourceVersion(),
    managedBy: seed.managedBy,
    usedBy: [],
    conditions: conditionsOf(seed.status),
    readiness: seed.readiness,
    summary: seed.summary,
  }
}

export const KIND_META: { kind: string; id: string; title: string; section: string; group: string }[] = [
  { kind: 'Agent', id: 'agents', title: 'Agents', section: 'agents', group: 'api.kagent.dev' },
  { kind: 'AgentTemplate', id: 'agenttemplates', title: 'Agent templates', section: 'agents', group: 'api.kagent.dev' },
  { kind: 'Harness', id: 'harnesses', title: 'Harnesses', section: 'runtime', group: 'api.kagent.dev' },
  { kind: 'ModelConfig', id: 'modelconfigs', title: 'Model configs', section: 'models', group: 'api.kagent.dev' },
  { kind: 'RemoteMCPServer', id: 'remotemcpservers', title: 'MCP servers', section: 'tools', group: 'api.kagent.dev' },
  { kind: 'EgressPolicy', id: 'egresspolicies', title: 'Egress policies', section: 'network', group: 'api.kagent.dev' },
  { kind: 'Repository', id: 'repositories', title: 'Repositories', section: 'console', group: 'console.example.com' },
  { kind: 'RunPolicy', id: 'runpolicies', title: 'Run policies', section: 'console', group: 'console.example.com' },
  { kind: 'MatrixConnector', id: 'matrixconnectors', title: 'Matrix connector', section: 'matrix', group: 'matrix.example.com' },
  { kind: 'MatrixRoom', id: 'matrixrooms', title: 'Matrix rooms', section: 'matrix', group: 'matrix.example.com' },
  { kind: 'MatrixAccessRule', id: 'matrixaccessrules', title: 'Matrix access rules', section: 'matrix', group: 'matrix.example.com' },
]

type Ref = { kind: string; name: string }

/** Which objects point at which. Computed from the specs, so edits keep it right. */
export function computeUsedBy(objects: ConfigObject[]): Map<string, { kind: string; name: string }[]> {
  const used = new Map<string, { kind: string; name: string }[]>()
  const add = (to: Ref, by: ConfigObject) => {
    const key = `${to.kind}/${to.name}`
    const list = used.get(key) ?? []
    if (!list.some((u) => u.kind === by.kind && u.name === by.name)) list.push({ kind: by.kind, name: by.name })
    used.set(key, list)
  }
  const templateRefs = (spec: Record<string, unknown>, by: ConfigObject) => {
    const mc = (spec.modelConfig as { name?: string } | undefined)?.name
    if (mc) add({ kind: 'ModelConfig', name: mc }, by)
    for (const t of (spec.tools as Record<string, unknown>[] | undefined) ?? []) {
      const mcp = t.mcp as { server?: { name?: string } } | undefined
      if (mcp?.server?.name) add({ kind: 'RemoteMCPServer', name: mcp.server.name }, by)
      const sub = t.subAgent as { templateRef?: { name?: string } } | undefined
      if (sub?.templateRef?.name) add({ kind: 'AgentTemplate', name: sub.templateRef.name }, by)
    }
  }
  for (const o of objects) {
    const spec = (o.object.spec ?? {}) as Record<string, unknown>
    if (o.kind === 'Agent') {
      const h = (spec.harnessRef as { name?: string } | undefined)?.name
      if (h) add({ kind: 'Harness', name: h }, o)
      for (const e of (spec.egressPolicyRefs as { name: string }[] | undefined) ?? []) add({ kind: 'EgressPolicy', name: e.name }, o)
      const tpl = spec.template as { ref?: { name?: string }; inline?: Record<string, unknown> } | undefined
      if (tpl?.ref?.name) add({ kind: 'AgentTemplate', name: tpl.ref.name }, o)
      if (tpl?.inline) templateRefs(tpl.inline, o)
    } else if (o.kind === 'AgentTemplate') {
      templateRefs(spec, o)
    }
  }
  return used
}
