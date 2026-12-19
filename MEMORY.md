# Memory

Non-obvious decisions, newest last. Each entry: date, decision, why.

- 2026-12-16: the name, API group and env prefix live only in internal/brand and scripts/rename.sh rewrites them with the module path: the name any-agents is final (decided by the owner, public repository github.com/szymonrychu/any-agents), the script is for forks.
- 2026-12-16: the rename test copies the tracked and untracked files of the working tree (git ls-files) instead of git archive, so it also checks uncommitted changes.
- 2026-12-16: API group is console.szymonrychu.github.io (shared suffix with the Matrix connector's CRDs); nothing private is spelled in the repository because it will probably be public (scripts/hygiene_test.go enforces: no RFC 1918 address, no .lan host; tests use RFC 5737 ranges and example domains).
- 2026-12-16: inputs are closed (additionalProperties false) and inline; outputs and event payloads are open, never null lists (ops.Invoke fills nil slices), and share named components ($defs). A pointer to a component drops "null" from its type: every such field is omitempty.
- 2026-12-16: an agent actor passes a role check only for AllowAgent operations, whatever roles it holds; a test walks the registry with an agent that has every role. A registry refuses write operations without an Auditor.
- 2026-12-16: Loopback authentication refuses a non-loopback Host or Origin, cross-site fetches and forwarded requests, so a web page cannot act as the developer; bodies must be application/json.
- 2026-12-16: an open stream never renews a login: it asks IdentitySource.Peek at the identity's expiry plus skew and sends close (paused, ended, forbidden) before it ends. Each SSE write has a deadline of twice the heartbeat.
- 2026-12-16: test:postgres finds its packages from the import graph (users of storetest) and fails when none is found or none ran. CI has one test job with a Postgres service container and MISE_DISABLE_TOOLS=postgres, because building Postgres from source in CI takes minutes.
- 2026-12-16: scripts/ and internal/server hold tests that keep vocabularies equal: queue run states, wait reasons and causes equal the contract's; every kagent turn and actor state maps to a session state of the contract (mapping in internal/server/vocabulary_test.go). No difference found on 2026-12-16.
- 2026-12-16: gitleaks fixtures: fake curl auth headers in two transcript tests are built at run time; the allowlist for the old commits was dropped because the public repository starts from one squashed commit.
- 2026-12-19: the services proxy (internal/upstream) forwards ops.Actor.Access, the caller's access token; Matrix keeps the ID token in Actor.Credential, so the connector behaviour pinned by internal/signin/matrix_web_test.go does not move. Agents (actorJwt) are refused, and upstream outages show on the dashboard only, never on /readyz.
