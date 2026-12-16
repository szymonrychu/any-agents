# any-agents

A console for kagent: one Go service with a JSON API, an MCP server and SSE
streams, all driven by one operation registry. The name any-agents is final and
the code is public at github.com/szymonrychu/any-agents (Apache-2.0). `scripts/rename.sh`
exists for forks: it renames module, name and API group everywhere.

## What is built

- `internal/ops`, `internal/contract`, `internal/httpapi`, `internal/mcpserver`,
  `internal/server`: the registry (70 operations), both transports, the parity
  test, the generated contract in `api/` (`openapi.json`, `operations.json`,
  `events.json`).
- `internal/store`: Postgres schema, migrations, event log and purge.
- `internal/queue`: the run queue and dispatcher. `internal/kagent`: the kagent client.
  `internal/transcript`, `internal/webhook`, `internal/schedule`, `api/v1alpha1`
  (CRDs in `charts/any-agents/files/crds`).
- `internal/gitgate`: the push gate. Agents clone, fetch and push through it; a push
  is held as a change with its diff and warnings until a person approves it, and only
  then goes to the forge. A `Repository` object lists the `agents` that may use it, as
  `namespace/name`. It needs git 2.45 or newer with git-remote-https, which the image
  has (`mise run docker:smoke` checks it), a volume, and exactly one process.
- `internal/approval`: approvals that wait for a person.
- `internal/webui`: serves the built web files; the build output (`web/dist`) goes into `internal/webui/dist`.
- `charts/any-agents`: the Helm chart (server and gate Deployments, RBAC, NetworkPolicies, CRDs in `templates/crds.yaml`); a tag publishes image and chart to ghcr.io.
- `serve` runs the API, `/mcp`, `/healthz` and `/readyz` for a loopback caller.

## What is not wired yet

Every operation still answers `unavailable` ("not built yet"): `serve` uses
`contract.Unimplemented` and no store, queue or kagent client is connected to it.
The audit trail goes to the log. Only the loopback development authenticator
exists. Nothing is deployed.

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

Run it: `go run ./cmd/any-agents serve` listens on 127.0.0.1:8080.
