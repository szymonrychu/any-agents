// Package signin authenticates the people, helpers and agents that call the
// service, by the session contract S-24 (rules 1 to 25).
//
// Wiring: signin.New(signin.Options{Settings, Sessions, Agents, Logger}) returns
// an *Auth that is both the httpapi.Authenticator and the httpapi.IdentitySource
// of server.Options. Call Auth.Mount(server.Mux) once: it adds the protected
// resource metadata and, when there is a SessionManager, /auth/login,
// /auth/callback, POST /auth/logout and GET /auth/session. Add them to the
// transport-only list of the parity test, each with its reason. There are no
// background loops: a login is renewed only by a request a person causes.
//
// Settings (embed signin.Settings in the config, koanf keys as tagged): issuer,
// client_id, public_url, audiences, clients, service_accounts, groups_claim,
// viewer_groups, operator_groups, admin_groups, trusted_origins. There is no
// setting for how long a login lasts: the issuer decides.
//
// Who is who:
//   - A bearer token of the issuer is a person (kind person, via api) or, over
//     /mcp, a helper of that person (kind helper, subject the person's, client
//     the azp), so the audit shows both. Roles come from groups; a valid token
//     with no role group is 403. Service account tokens are refused unless their
//     client is in service_accounts; a listed one is a helper.
//   - A bearer token whose subject starts with actor/ is the actorJwt of a kagent
//     session. It goes only to the AgentResolver, never to the issuer checks, and
//     gives kind agent, subject session:<id>, name <namespace>/<agent> and NO role,
//     whatever its claims say. Without a resolver every agent is refused.
//   - A request with X-Agent-Key is an agent proxy without its own identity and is refused.
//   - The cookie of a web login counts on /api only, never on /mcp. A write with
//     the cookie passes net/http CrossOriginProtection first. A 401 is JSON under
//     /api, never a redirect.
//
// The actor keeps the token it used (ops.Actor.Credential, redacting in every
// print, log and JSON) for the length of its call; only internal/matrix reveals it.
//
// Not built here, and needed before a real login works:
//   - The SessionManager. The reviewed internal/oidcsession of any-skills (PR 26)
//     is to implement it, with a Store over the service's Postgres and its
//     migration (numbers 00040 to 00049 are reserved for it). signintest.Sessions
//     is only a test double.
//   - The real AgentResolver: the lookup with the audience kagent-agent-info. Its
//     endpoint and answer are not known to this package; signintest.Agents is the fake.
//   - The Origins source of internal/matrix (how a session began), from the run and session records.
package signin
