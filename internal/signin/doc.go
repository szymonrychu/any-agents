// Package signin authenticates the people, helpers and agents that call the
// service, by the session contract S-24 (rules 1 to 25).
//
// Wiring: signin.New(ctx, signin.Options{Settings, Store, SessionKey, Agents, Logger}) returns
// an *Auth that is both the httpapi.Authenticator and the httpapi.IdentitySource
// of server.Options. Call Auth.Mount(server.Mux) once: it adds the protected
// resource metadata and, when there is a Store, /auth/login, /auth/callback,
// POST /auth/logout and GET /auth/session. Add them to the transport-only list of
// the parity test, each with its reason. Wrap the mux in Auth.Middleware so that a
// request resolves its login once. There are no background loops: a login is
// renewed only by a request a person causes (internal/oidcsession, S-24).
//
// The web login is internal/oidcsession over store.NewLogins(pool) (migration
// 00040). With a Store, New starts reading the issuer's discovery document in the
// background (a pause of 1 s growing to 1 min, until ctx ends), so the service starts
// while the issuer is away: until it is read, the web login routes and every request
// with a session cookie answer 503 with Retry-After, the cookie is kept, and bearer and
// agent requests are not affected. SessionKey (a secret) seals the
// rows and the cookies; it is never logged. The cookies are named after brand.Name.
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
// A bearer call keeps its token. A web login keeps its ID token (Session.IDToken of
// internal/oidcsession), from Current only: an open stream (Peek) has none. The token is
// never logged and never sent to the browser. It may be up to 30 s past its end while the
// issuer is slow; the credential is then marked stale and the Matrix client answers 503 with
// Retry-After, not 401 and not a logout.
//
// Not built here, and needed before a real login works:
//   - The real AgentResolver: the lookup with the audience kagent-agent-info. Its
//     endpoint and answer are not known to this package; signintest.Agents is the fake.
//   - The Origins source of internal/matrix (how a session began), from the run and session records.
package signin
