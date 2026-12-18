import type { ChangeSet, ChangedFile, Commit } from '../../types'
import { unifiedDiff } from './diff'

export interface FileVersions {
  path: string
  oldPath: string | null
  oldText: string
  newText: string
  generated?: boolean
  lfs?: { oldSize: number | null; newSize: number | null }
}

const REGISTRY_OLD = `# Registry values for the homelab cluster.
# Owned by the deploy repository, applied on merge to main.
expose:
  type: ingress
  tls:
    enabled: true
    certSource: secret
    secret:
      secretName: registry-tls
  ingress:
    hosts:
      core: registry.example.com
    className: nginx
    annotations:
      cert-manager.io/cluster-issuer: letsencrypt-prod
      nginx.ingress.kubernetes.io/proxy-body-size: "0"
      nginx.ingress.kubernetes.io/proxy-read-timeout: "600"
externalURL: https://registry.example.com
persistence:
  enabled: true
  resourcePolicy: keep
  persistentVolumeClaim:
    registry:
      storageClass: ceph-block
      size: 400Gi
    jobservice:
      jobLog:
        storageClass: ceph-block
        size: 5Gi
    trivy:
      storageClass: ceph-block
      size: 10Gi
database:
  type: external
  external:
    host: registry-db-rw.registry.svc.cluster.local
    port: "5432"
    username: registry
    coreDatabase: registry
    existingSecret: registry-db-app
    sslmode: require
redis:
  type: internal
  internal:
    image:
      repository: example/redis
registry:
  replicas: 2
  credentials:
    username: registry_registry_user
    existingSecret: registry-registry-credentials
  resources:
    requests:
      cpu: 100m
      memory: 256Mi
    limits:
      memory: 1Gi
core:
  replicas: 2
  existingSecret: registry-core-secret
  existingXsrfSecret: registry-core-xsrf
  resources:
    requests:
      cpu: 200m
      memory: 512Mi
    limits:
      memory: 2Gi
jobservice:
  replicas: 1
  existingSecret: registry-jobservice-secret
  maxJobWorkers: 10
trivy:
  enabled: true
  ignoreUnfixed: true
  severity: HIGH,CRITICAL
  offlineScan: false
  timeout: 10m0s
metrics:
  enabled: true
  serviceMonitor:
    enabled: true
    interval: 30s
robotAccounts:
  - name: ci
    description: Kaniko builds in GitLab CI push images with this account
    level: project
    project: containers
    duration: -1
    secret: registry-robot-ci-old
    permissions:
      - resource: repository
        action: push
      - resource: repository
        action: pull
  - name: deploy
    description: Pulls charts and images during deploy apply
    level: system
    duration: -1
    secret: registry-robot-deploy
    permissions:
      - resource: repository
        action: pull
  - name: renovate
    description: Renovate reads tags to open bump merge requests
    level: system
    duration: -1
    secret: registry-robot-renovate
    permissions:
      - resource: repository
        action: list
      - resource: repository
        action: pull
updateStrategy:
  type: RollingUpdate
`

function registryNew(): string {
  let t = REGISTRY_OLD
  t = t.replace('    duration: -1\n    secret: registry-robot-ci-old\n', '    duration: 90\n    secretRef:\n      name: registry-robot-ci\n      key: token\n')
  t = t.replace('    duration: -1\n    secret: registry-robot-deploy\n', '    duration: 90\n    secretRef:\n      name: registry-robot-deploy\n      key: token\n')
  t = t.replace('    duration: -1\n    secret: registry-robot-renovate\n', '    duration: 90\n    secretRef:\n      name: registry-robot-renovate\n      key: token\n')
  t = t.replace('robotAccounts:\n', '# Robot tokens expire after 90 days. See docs/runbooks/registry-robot-rotation.md.\nrobotAccounts:\n')
  t = t.replace('  timeout: 10m0s\n', '  timeout: 15m0s\n')
  return t
}

const ROBOT_CI_OLD = `# Robot account used by Kaniko in GitLab CI.
name: ci
level: project
project: containers
duration: -1
secret: registry-robot-ci-old
`
const ROBOT_CI_NEW = `# Robot account used by Kaniko in GitLab CI.
name: ci
level: project
project: containers
duration: 90
secretRef:
  name: registry-robot-ci
  key: token
`

const LONG_ORIGINS =
  '          allowedOrigins: "https://registry.example.com,https://registry-registry.example.com,https://registry-notary.example.com,https://gitlab.com,https://registry.gitlab.com,https://ghcr.io,https://quay.io,https://registry-1.docker.io"'

const DEPLOY_OLD = `repositories:
  - name: registry
    url: https://charts.example.com

releases:
  - name: registry
    namespace: registry
    chart: registry/registry
    version: 1.18.1
    values:
      - values/registry.yaml
      - values/legacy-robot-token.yaml
    hooks:
      - events: ["postsync"]
        showlogs: true
        command: kubectl
        args: ["-n", "registry", "rollout", "status", "deploy/registry-core", "--timeout=300s"]
    set:
      - name: proxy.components
        value: "{core,jobservice}"
    labels:
      group: registry
`
const DEPLOY_NEW = `repositories:
  - name: registry
    url: https://charts.example.com

releases:
  - name: registry
    namespace: registry
    chart: registry/registry
    version: 1.18.1
    values:
      - values/registry.yaml
      - values/robots/ci.yaml
    hooks:
      - events: ["postsync"]
        showlogs: true
        command: kubectl
        args: ["-n", "registry", "rollout", "status", "deploy/registry-core", "--timeout=300s"]
    set:
      - name: proxy.components
        value: "{core,jobservice}"
      - name: core.configureUserSettings
        value: '{"robot_token_duration": "90"}'
${LONG_ORIGINS}
    labels:
      group: registry
`

const LEGACY_OLD = `# Temporary: token kept in a plain value while the robot was created by hand.
# Replaced by secretRef values; delete once every release reads the secret.
legacyRobot:
  enabled: true
  name: robot$ci
  secretName: registry-robot-ci-old
`

const LOCK_OLD = `dependencies:
- name: registry
  repository: https://charts.example.com
  version: 1.18.1
digest: sha256:1111111111111111111111111111111111111111111111111111111111111111
generated: "2026-11-02T08:14:55.331204412Z"
`
const LOCK_NEW = `dependencies:
- name: registry
  repository: https://charts.example.com
  version: 1.18.1
digest: sha256:2222222222222222222222222222222222222222222222222222222222222222
generated: "2026-12-16T09:41:07.882113590Z"
`

const RUNBOOK_NEW = `# Rotating the Registry robot tokens

Robot tokens expire after 90 days. The pipeline warns 14 days before.

1. Run the \`registry-rotate-robots\` job in the deploy repository.
2. The job writes new tokens to the Kubernetes secrets named in \`robotAccounts[].secretRef\`.
3. Reloader restarts the consumers. Check \`kubectl -n gitlab-runner get pods\`.
4. Confirm one Kaniko build in containers pushes an image.

If a build fails with 401 after rotation, the runner still holds the old secret. Restart the runner deployment.
`

export const CHANGE_FILES: FileVersions[] = [
  { path: 'deploy/registry/values/registry.yaml', oldPath: 'deploy/registry/values/registry.yaml', oldText: REGISTRY_OLD, newText: registryNew() },
  { path: 'deploy/registry/values/robots/ci.yaml', oldPath: 'deploy/registry/values/robot-ci.yaml', oldText: ROBOT_CI_OLD, newText: ROBOT_CI_NEW },
  { path: 'deploy/registry/deploy.yaml.gotmpl', oldPath: 'deploy/registry/deploy.yaml.gotmpl', oldText: DEPLOY_OLD, newText: DEPLOY_NEW },
  { path: 'deploy/registry/values/legacy-robot-token.yaml', oldPath: 'deploy/registry/values/legacy-robot-token.yaml', oldText: LEGACY_OLD, newText: '' },
  { path: 'deploy/registry/deploy.lock', oldPath: 'deploy/registry/deploy.lock', oldText: LOCK_OLD, newText: LOCK_NEW, generated: true },
  { path: 'docs/runbooks/registry-robot-rotation.md', oldPath: null, oldText: '', newText: RUNBOOK_NEW },
]

/** Large files kept in LFS: one grown, one new, one moved out of LFS. Added to a session's change by sim.addLfsFiles. */
export const LFS_FILES: FileVersions[] = [
  { path: 'assets/registry-dashboard.psd', oldPath: 'assets/registry-dashboard.psd', oldText: 'old', newText: 'new', lfs: { oldSize: 10_000_000, newSize: 12_000_000 } },
  { path: 'assets/registry-backup.bin', oldPath: null, oldText: '', newText: 'x', lfs: { oldSize: null, newSize: 48_000_000 } },
  { path: 'docs/logo.svg', oldPath: 'docs/logo.svg', oldText: '<svg/>', newText: '<svg width="1"/>', lfs: { oldSize: 12_000_000, newSize: null } },
]

export interface BuiltChanges {
  files: ChangedFile[]
  versions: Map<string, FileVersions>
  additions: number
  deletions: number
}

export function diffFor(f: FileVersions): string {
  return unifiedDiff(f.oldText === '' ? null : f.oldPath, f.newText === '' ? null : f.path, f.oldText, f.newText).diff
}

export function buildChanges(files: FileVersions[]): BuiltChanges {
  const versions = new Map<string, FileVersions>()
  let additions = 0
  let deletions = 0
  const out: ChangedFile[] = files.map((f) => {
    const d = unifiedDiff(f.oldText === '' ? null : f.oldPath, f.newText === '' ? null : f.path, f.oldText, f.newText)
    versions.set(f.path, f)
    additions += d.additions
    deletions += d.deletions
    const status = f.oldText === '' ? 'added' : f.newText === '' ? 'deleted' : f.oldPath !== f.path ? 'renamed' : 'modified'
    return { path: f.path, oldPath: status === 'added' ? null : f.oldPath, status, additions: d.additions, deletions: d.deletions, binary: f.lfs !== undefined, generated: f.generated === true, tooLarge: false, lfs: f.lfs ?? null }
  })
  return { files: out, versions, additions, deletions }
}

export function rotateChangeSet(sessionId: string, nowMs: number): { changeSet: ChangeSet; built: BuiltChanges } {
  const built = buildChanges(CHANGE_FILES)
  const commits: Commit[] = [
    { sha: '3333333333333333333333333333333333333333', message: 'feat(registry): robot tokens come from secrets and expire after 90 days', author: 'infra-coder', at: new Date(nowMs - 31 * 60000).toISOString() },
    { sha: '4444444444444444444444444444444444444444', message: 'docs(registry): runbook for rotating robot tokens', author: 'infra-coder', at: new Date(nowMs - 24 * 60000).toISOString() },
  ]
  const changeSet: ChangeSet = {
    id: `cs-${sessionId}`,
    sessionId,
    version: 2,
    repository: 'example-org/deploy',
    branch: 'agents/rotate-registry-robot',
    targetBranch: 'main',
    title: 'Rotate Registry robot token',
    commits,
    headSha: commits[1]!.sha,
    baseSha: '5555555555555555555555555555555555555555',
    files: built.files,
    additions: built.additions,
    deletions: built.deletions,
    state: 'pending',
    approvalId: `ap-${sessionId}-push`,
    upstreamSha: '5555555555555555555555555555555555555555',
    forge: false,
    force: false,
    lost: null,
    pushError: null,
    checks: [],
    hidden: { count: 0, places: [] },
    warnings: [],
    warningTotals: [],
  }
  return { changeSet, built }
}
