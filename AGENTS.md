# any-agents agent instructions

Go service: JSON API under /api/v1, MCP server, SSE streams. Read `MEMORY.md` before working. `ROADMAP.md` is human-owned.

## Layout

- `cmd/any-agents`: cobra `serve`, `gate` and `version`
- `internal/brand`: the only place for the name, API group, version and env prefix
- `internal/ops`: operation registry, typed errors, actor, role check, audit hook
- `internal/contract`: every operation, its types and the `Service` interfaces
- `internal/httpapi`, `internal/mcpserver`: the two transports over the registry
- `internal/server`: assembly of both transports, health and the parity test
- `internal/auth`: the `Authenticator` implementations
- `internal/store` (+ `storetest`), `internal/queue`, `internal/kagent`, `internal/transcript`, `internal/webhook`, `internal/schedule`, `api/v1alpha1`: the parts behind the contract
- `internal/gitgate`: the push gate, a git server between the agents and the forges that holds each push as a change until a person approves it; exactly one process per database and volume. `internal/app` runs it as `any-agents gate`
- `internal/approval`: the approvals table and `contract.Approvals`, with one `Decider` per kind
- `internal/asks`: questions and tool calls of sessions as approvals
- `internal/gatelink`: joins `gate` and `serve`: who pushes, the signed reads of git data, the messages to sessions
- `internal/repourl`: when two URLs are one repository, for the push gate and the controller
- `tools/gen`: writes `api/` from the registry
- `scripts/rename.sh`: renames module, name and API group (the name any-agents is final; the script is for forks)

## Rules

- The registry is the only way to add an API operation. Never add a route or an MCP tool by hand; the parity test fails on one.
- Files under `api/` are generated and never edited by hand: `mise run generate`.
- Secret values are never returned, not even once, and never audited; only Secrets labelled any-agents/exposed in opted-in namespaces are listed, by name and key names.
- TDD; test observable behaviour. No em dashes, smart quotes, arrows or decorative Unicode.
- Conventional commit titles. GitHub Actions are pinned by commit SHA.

## Commands

    mise run test | lint | fmt | generate | check | test:postgres | docker:build | docker:smoke
