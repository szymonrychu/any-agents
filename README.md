# any-agents

A console for kagent: one Go service with a JSON API, an MCP server and SSE
streams, all driven by one operation registry. The name any-agents is final and
the code is public at github.com/szymonrychu/any-agents (Apache-2.0). `scripts/rename.sh`
exists for forks: it renames module, name and API group everywhere.

## What is built

- `internal/ops`, `internal/contract`, `internal/httpapi`, `internal/mcpserver`,
  `internal/server`: the registry (71 operations), both transports, the parity
  test, the generated contract in `api/` (`openapi.json`, `operations.json`,
  `events.json`).
- `internal/store`: Postgres schema, migrations, event log and purge.
- `internal/queue`: the run queue and dispatcher. `internal/kagent`: the kagent client.
  `internal/transcript`, `internal/webhook`, `internal/schedule`, `api/v1alpha1`
  (CRDs in `charts/any-agents/files/crds`).
- `internal/gitgate`: the push gate. Agents clone, fetch and push through it; a push
  is held as a change with its diff and warnings until a person approves it, and only
  then goes to the forge. A `Repository` object lists the `agents` that may use it, as
  `namespace/name`. Without `readCredentialRef` the gate reads the repository without any
  credential (a public one); a named credential that is missing never falls back to that. A force push is refused
  unless the gate rule of the repository says `forcePush: Ask`; then it is held with the commits the branch would lose
  (those that did not come through the gate from the agent are named in its warning), `change_patch_get` with `range: true`
  shows the range diff, and approving pushes with a lease on exactly the old head. It needs the API of the forge
  (`/api/v3` of GitHub Enterprise or api.github.com, `/api/v4` of GitLab) to ask whether the branch is protected; the default branch and
  a protected one are never force pushed, whatever a rule says. Git LFS goes through it too (`<repository>.git/info/lfs`): downloads are
  fetched by the gate from the forge's storage (https and public addresses only) and checked, uploads are kept at the gate until approval
  and then sent to the forge before the branch, a push with a pointer whose object nobody has is refused, and locking answers 501.
  The reviewer sees an LFS file with its sizes, and small objects through `change_blob_get`. It needs git 2.45 or newer with git-remote-https, which the image
  has (`mise run docker:smoke` checks it), a volume, and exactly one process.
- `internal/approval`: approvals that wait for a person. `internal/asks`: the questions and tool calls of sessions as approvals.
- `internal/gatelink`: joins the two processes. `any-agents gate` is the push gate; `serve` reads the content of changes
  from it with signed requests and delivers its messages to the sessions. Lists, decisions and comments need only the database.
- `internal/webui`: serves the built web files; the build output (`web/dist`) goes into `internal/webui/dist`.
- `charts/any-agents`: the Helm chart (server and gate Deployments, RBAC, NetworkPolicies, CRDs in `templates/crds.yaml`); a tag publishes image and chart to ghcr.io.
- `internal/app` puts the areas together; `serve` runs them all: API, `/mcp`, web files, webhooks, schedules, alerts.

## Settings

Environment variables, each with the prefix `ANY_AGENTS_`. Lists are separated by commas, durations are Go
durations (`90s`). Wrong settings stop the start with exit code 78.

| Name | What | Default |
|---|---|---|
| `DATABASE_URL`, `DATABASE_FILE` | the Postgres URL, or a file that holds it; one is required. A direct connection, no transaction pooler |  |
| `KAGENT_URL`, `KAGENT_CA` | the kagent controller, required; a CA bundle for it |  |
| `OWNER_ISSUER`, `OWNER_SUBJECT` | who the service acts as in kagent, required |  |
| `AGENTS`, `AGENTSFILE` | JSON map of agent (namespace/name) to `{template, pool}`, or a file that holds it |  |
| `LISTEN` | API, MCP, web files and probes | 127.0.0.1:8080 |
| `AGENTS_LISTEN` | API and MCP for the agents, the only listener that accepts an agent identity (LISTEN refuses it); empty switches it off |  |
| `METRICS_LISTEN` | `/metrics`; empty switches it off | 127.0.0.1:9090 |
| `WEBHOOK_LISTEN` | only `/hooks/{name}` and `/healthz`; empty switches it off |  |
| `PUBLIC_URL` | where browsers, MCP clients and links in alerts reach the service; required with oidc | http:// and LISTEN |
| `WEBHOOK_PUBLIC_URL` | the base of `/hooks/{name}` | PUBLIC_URL |
| `LOG_LEVEL`, `LOG_FORMAT` | debug, info, warn or error; text or json | info, text |
| `AUTH_MODE` | `loopback`: every caller on this host is an administrator, so LISTEN must be loopback. `oidc`: sign-in, any address | loopback |
| `AUTH_ISSUER`, `AUTH_CLIENT_ID` | the OIDC provider and the client of the web login; required with oidc |  |
| `AUTH_AUDIENCES`, `AUTH_CLIENTS` | a bearer token passes with one of these audiences or clients (azp); one list is required with oidc |  |
| `AUTH_SERVICE_ACCOUNTS` | clients whose service account tokens pass |  |
| `AUTH_GROUPS_CLAIM` | the token claim with the groups | groups |
| `AUTH_VIEWER_GROUPS`, `AUTH_OPERATOR_GROUPS`, `AUTH_ADMIN_GROUPS` | the groups of each role; one is required with oidc |  |
| `AUTH_AGENT_AUDIENCE` | the audience of the tokens of agents; never `kagent-agent-info` | any-agents |
| `AUTH_TRUSTED_ORIGINS` | more origins that may send writes with the login cookie |  |
| `AUTH_SESSION_KEY`, `AUTH_SESSION_KEY_FILE` | 32 random characters or more that seal the logins, or a file that holds them; required with oidc |  |
| `KUBECONFIG` | a kubeconfig for development; without it the ServiceAccount of the pod is used |  |
| `NAMESPACE`, `AGENT_NAMESPACE` | where the objects of this service live, and where the Agents live | any-agents, kagent |
| `MATRIX_URL`, `MATRIX_TOKEN_FILE` | the API of kagent-matrix-connector (with `/api/v1`) and the ServiceAccount token for it; no address: no Matrix area and no alerts |  |
| `AGENT_STARTS` | JSON map of agent (namespace/name) to the agents it may start, `*` for all; empty lets no agent start one |  |
| `AGENT_READS` | JSON map of agent (namespace/name) to the agents whose sessions it may also read, `*` for all; empty widens nothing. Reading only: every write stays as narrow as before. A session that serves a Matrix chat is not set apart, so an agent listed for the chat agent reads the words of the people in that chat |  |
| `AGENT_STARTS_DEPTH` | how many agents may start one another in a chain | 3 |
| `INBOX_DELIVER_TIMEOUT` | how long `session_send` waits for the harness of a running session to take a message (a poll claims it) before it queues it; a pending message older than this is never handed out. Once the harness claimed it, the send answers `delivered` (reason `no ack`) as soon as the harness polls again, keeps waiting while the turn runs and the harness polled lately (up to 2 minutes from the send), and otherwise expires the row and queues the message. A session waiting for a tool approval whose harness ever polled answers a 409 notice at once; a lane applies to live delivery only | 20s |
| `MATRIX_AGENTS` | agents (namespace/name) that may use the Matrix operations |  |
| `START_PAUSED` | `true` pauses everything on the very first start of an empty database | false |
| `LIMITS_QUIET`, `LIMITS_MAX`, `LIMITS_SILENT`, `LIMITS_BACKOFF`, `LIMITS_ATTEMPTS`, `LIMITS_LEASE`, `LIMITS_START`, `LIMITS_POLL` | limits of the queue and the watcher; the RunPolicy objects go over them |  |
| `GATE_KEY` | 32 random characters or more, the same for `serve` and `gate`: signs the reads between them |  |
| `GATE_URL` | `serve`: the internal address of the gate; without it the content of changes answers `unavailable` |  |
| `GATE_LISTEN`, `GATE_INTERNAL_LISTEN` | `gate`: git for the agents, and the signed reads | 127.0.0.1:8082, 127.0.0.1:8084 |
| `FORGE_SERVICE_ACCOUNTS` | the ServiceAccounts (namespace/name) of the tool proxy that may ask `POST /forge/check` before it forwards the opening or the merge of a pull request or merge request; their tokens have the audience `any-agents-forge`. Empty switches the operation off. Needs `GATE_URL` |  |
| `FORGE_LISTEN` | the listener of that operation; never the public one or the agents one | 127.0.0.1:8086 |
| `FORGE_TOOLS` | the tools that are held for approval; others answer allow | create_pull_request, merge_pull_request, create_merge_request, merge_merge_request |
| `FORGE_EXPIRE` | how long an approval that nobody used, and a refusal, counts | 24h |
| `GATE_DIR`, `GATE_CA` | `gate`: the data directory, required; a CA bundle for the forges |  |
| `GATE_LFS_OBJECT_BYTES`, `GATE_LFS_PUSH_BYTES`, `GATE_LFS_REPO_BYTES` | `gate`: the size limits of Git LFS, in bytes: one object, the objects of one push, all the objects held for one repository | 1073741824, 2147483648, 4294967296 |
| `LIMITS_AGENT`, `LIMITS_QUOTA` | JSON: agent to a number of runs at once, and to `{max, window}` |  |
| `RETENTION_EVENTS`, `RETENTION_AUDIT`, `RETENTION_KEYS`, `RETENTION_VISITS`, `RETENTION_QUOTAS`, `RETENTION_TRANSCRIPTS`, `RETENTION_DELIVERIES` | how long rows are kept; the turns of a session this service did not start are fetched from kagent once, when it is first read or run | 720h, 8760h, 24h, 2160h, 168h, 720h, 720h |

Without Kubernetes, kagent, the OIDC provider or the Matrix connector the service starts and stays ready; what
needs them answers `unavailable` until they are back. `gate` needs `DATABASE_URL`, `KAGENT_URL`, `GATE_KEY`, `GATE_DIR` and
access to Kubernetes; it serves `/metrics`, `/healthz` and `/readyz` on `METRICS_LISTEN` and ends with exit code 1 when
another gate has taken over. Agents show it the token of their session with the audience `any-agents-git`. `queue_pause` without an agent stops every start; deliveries
and schedules are still recorded and wait.

Forge calls: the tool proxy that holds the forge credentials asks `POST /forge/check` (own listener, `Authorization: Bearer` with a
ServiceAccount token of audience `any-agents-forge`, checked with TokenReview) before it forwards `create_pull_request`,
`merge_pull_request`, `create_merge_request` or `merge_merge_request`: `{"agent": "namespace/name", "server": "github", "tool": "...", "arguments": {...}}`,
answer `{"result": "allow"}`, `{"result": "held", "id": "42", "text": "..."}` or `{"result": "refused", "text": "..."}`. A held call is an approval of kind
`forge` with the content of the pull request (commits, files, warnings, hidden parts, as for a push); after a person approved it the agent repeats exactly
the call and one call passes. A merge must carry the head commit it merges (`expectedHeadSha` at GitHub, `sha` at GitLab); a moved head commit or a retargeted request at the forge voids the approval. A global agent also sends the header `X-Actor-Token` with the actorJwt of its session (audience `any-agents`); the project is the binding of that session, and without the header a global agent finds no repository. Arguments outside the list of each tool are refused. Call the tool only on HTTP 200 with `result` `allow`: every other answer, also every error (which carries `result` `refused`), means do not call.

## Agent tool exposure

Agents reach `/mcp` on the agents listener (`AGENTS_LISTEN`, 8085 in the chart) with the kagent `actorJwt`, whose audience must include `any-agents`. `tools/list` is not filtered: every agent sees every tool. `tools/call` passes three gates in order: `AllowAgent` (the operation is flagged as callable by agents), the Settings > Agent tools switches (kept in the database, only an administrator may change them; on by default are `run_list`, `run_get`, `run_create`, `session_list`, `session_search`, `session_get`, `session_items`, `agent_list` and `session_send`), then the gate of the operation: `AGENT_STARTS` for `run_create`, `AGENT_READS` for the reach of session reads and `session_send`, `MATRIX_AGENTS` for the `matrix_*` tools. A kagent Claude-harness binding cannot filter tools or ask for approval per tool, so these gates are the only control.

## Run the tests

    mise install
    env -u GOROOT mise run check     # test, lint, generate drift
    env -u GOROOT mise run test:postgres

The store tests need a Postgres: `mise install` provides one (tool `postgres`),
or set `ANY_AGENTS_TEST_POSTGRES_URL`. `test:postgres` finds the packages that
use `internal/store/storetest` from the import graph and fails when it finds none
or when no test ran. Run the plain Go tool the same way: `env -u GOROOT go test ./...`.

**GOROOT trap:** a shell that exports an old `GOROOT` breaks the toolchain
(`mise exec go@1.27.4 -- sh -c 'unset GOROOT; go ...'` or `env -u GOROOT`).
Run the linter through mise too: `mise exec golangci-lint -- golangci-lint run ./...`.

Run it: `mise run dev` starts the service on 127.0.0.1:8080 with a fake kagent, a throwaway Postgres, a local
Kubernetes API server, the push gate with a local forge, and examples in each area; nothing else is needed. `ANY_AGENTS_DATABASE_URL` gives it an
empty database instead. `go run ./cmd/any-agents serve` is the real thing and needs the settings above.
