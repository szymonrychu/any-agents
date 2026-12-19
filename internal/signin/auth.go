package signin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/szymonrychu/any-agents/internal/actorcred"
	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/httpapi"
	"github.com/szymonrychu/any-agents/internal/oidcsession"
	"github.com/szymonrychu/any-agents/internal/ops"
)

// Options are everything New needs besides the settings.
type Options struct {
	Settings Settings
	// HTTPClient talks to the issuer (a client with a timeout of 5 s when nil).
	HTTPClient *http.Client
	Logger     *slog.Logger
	// Store keeps the web logins; nil leaves the service without a web login (bearer tokens only).
	Store oidcsession.Store
	// SessionKey seals the logins and the cookies of the web login. It is a secret and never logged.
	SessionKey string
	// Agents resolves the actorJwt of a kagent session; nil refuses every agent.
	Agents AgentResolver
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

// Auth authenticates requests, as an httpapi.Authenticator and an
// httpapi.IdentitySource, and serves the login and the protected resource
// metadata (Mount).
type Auth struct {
	set Settings
	v   *verifier
	log *slog.Logger
	now func() time.Time

	agents AgentResolver
	mgr    atomic.Pointer[oidcsession.Manager] // set once the issuer answered; nil until then
	web    bool                                // there is a Store, so a web login is configured
	cop    *http.CrossOriginProtection
}

var (
	_ httpapi.Authenticator  = (*Auth)(nil)
	_ httpapi.IdentitySource = (*Auth)(nil)
)

// New checks the settings and returns the authenticator; it fails on wrong settings only. The issuer is
// never needed to start: with a Store its discovery document is read in the background (see doc.go).
func New(ctx context.Context, o Options) (*Auth, error) {
	if err := o.Settings.Validate(); err != nil {
		return nil, err
	}
	a := &Auth{set: o.Settings, log: o.Logger, now: o.Now, agents: o.Agents}
	a.set.Issuer = strings.TrimSuffix(a.set.Issuer, "/")
	a.set.PublicURL = strings.TrimSuffix(a.set.PublicURL, "/")
	if a.log == nil {
		a.log = slog.New(slog.DiscardHandler)
	}
	if a.now == nil {
		a.now = time.Now
	}
	var err error
	a.cop = http.NewCrossOriginProtection()
	for _, origin := range append([]string{a.set.PublicURL}, a.set.TrustedOrigins...) {
		if err = a.cop.AddTrustedOrigin(origin); err != nil {
			return nil, fmt.Errorf("signin: trusted origin %q: %w", origin, err)
		}
	}
	client := o.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: requestTimeout}
	}
	a.v = newVerifier(a.set.Issuer, client, a.now)
	if o.Store != nil {
		if o.SessionKey == "" {
			return nil, errors.New("signin: session key is empty")
		}
		a.web = true
		go a.discover(ctx, oidcsession.Config{
			Issuer: a.set.Issuer, ClientID: a.set.ClientID, RedirectURL: a.set.PublicURL + callbackPath, Key: o.SessionKey,
			Name: brand.Name, Scopes: []string{"openid", "offline_access", "profile"}, Store: o.Store, Log: a.log, Now: a.now, Map: a.mapIdentity,
		})
	}
	return a, nil
}

// discover builds the session manager as soon as the issuer answers, retrying with a growing pause until ctx ends.
// Until then the web login answers 503, and the rest of the service runs.
func (a *Auth) discover(ctx context.Context, c oidcsession.Config) {
	for pause := time.Second; ; pause = min(2*pause, time.Minute) {
		m, err := oidcsession.New(ctx, c)
		if err == nil {
			a.mgr.Store(m)
			return
		}
		a.log.WarnContext(ctx, "the web login waits for the identity provider", "error", err, "retry_in", pause.String())
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
	}
}

// manager returns the session manager, or the 503 to answer while the issuer has not been read yet.
func (a *Auth) manager() (*oidcsession.Manager, error) {
	if m := a.mgr.Load(); m != nil {
		return m, nil
	}
	return nil, unavailable("the sign-in is starting; the identity provider cannot be reached, try again shortly")
}

// Middleware makes a request's login resolve once, however often the handlers ask. Wrap the mux in it.
func (a *Auth) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if m := a.mgr.Load(); m != nil {
			m.Middleware(next).ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// identity is who a request is and until when.
type identity struct {
	actor   ops.Actor
	expires time.Time
}

// challengeError is an *ops.Error that adds response headers.
type challengeError struct {
	err    *ops.Error
	header http.Header
}

func (e challengeError) Error() string        { return e.err.Error() }
func (e challengeError) Unwrap() error        { return e.err }
func (e challengeError) Headers() http.Header { return e.header }

func (a *Auth) metadataURL(path string) string {
	if !isMCP(path) {
		path = mcpPath
	}
	return a.set.PublicURL + "/.well-known/oauth-protected-resource" + path
}

const mcpPath = "/mcp"

func isMCP(p string) bool { return p == mcpPath || strings.HasPrefix(p, mcpPath+"/") }

// challenge adds the WWW-Authenticate header of RFC 6750 and RFC 9728 to a 401
// of the bearer routes: the MCP endpoint, and any call that sent a token.
func (a *Auth) challenge(r *http.Request, e *ops.Error, sentToken bool) error {
	if e.Code != ops.CodeUnauthenticated || (!isMCP(r.URL.Path) && !sentToken) {
		return e
	}
	h := `Bearer resource_metadata="` + a.metadataURL(r.URL.Path) + `", scope="openid offline_access"`
	if sentToken {
		h += `, error="invalid_token"`
	}
	return challengeError{err: e, header: http.Header{"Www-Authenticate": {h}}}
}

func unavailable(msg string) error {
	return challengeError{err: ops.Unavailable("%s", msg), header: http.Header{"Retry-After": {"5"}}}
}

// bearerToken returns the token of an Authorization header; present is true
// when the header exists at all.
func bearerToken(r *http.Request) (token string, present bool) {
	h := r.Header.Get("Authorization")
	if h == "" {
		return "", false
	}
	scheme, tok, ok := strings.Cut(h, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", true
	}
	return strings.TrimSpace(tok), true
}

// identify finds the actor of a request. renew says whether a person's request
// may renew a login (Authenticate) or not (Peek).
func (a *Auth) identify(r *http.Request, renew bool) (identity, error) {
	if r.Header.Get("X-Agent-Key") != "" {
		return identity{}, a.challenge(r, ops.Unauthenticated("an agent must come with its own identity, not a shared key"), false)
	}
	tok, present := bearerToken(r)
	if present {
		if tok == "" {
			return identity{}, a.challenge(r, ops.Unauthenticated("the Authorization header holds no bearer token"), true)
		}
		if isActorToken(tok) {
			return a.identifyAgent(r, tok)
		}
		return a.identifyBearer(r, tok)
	}
	if a.web && !isMCP(r.URL.Path) {
		id, err := a.identifyCookie(r, renew)
		if !errors.Is(err, oidcsession.ErrNoSession) {
			return id, err
		}
	}
	return identity{}, a.challenge(r, ops.Unauthenticated("authentication required"), false)
}

func (a *Auth) identifyBearer(r *http.Request, tok string) (identity, error) {
	c, err := a.v.access(r.Context(), tok, a.set.Audiences, a.set.Clients)
	switch {
	case errors.Is(err, ErrUnreachable):
		a.log.WarnContext(r.Context(), "the issuer cannot be reached", "path", r.URL.Path)
		return identity{}, unavailable("the identity provider cannot be reached")
	case err != nil:
		return identity{}, a.challenge(r, ops.Unauthenticated("the token is not valid"), true)
	}
	client := c.str("azp")
	isService := c.serviceAccount()
	if isService && !slices.Contains(a.set.ServiceAccounts, client) {
		a.log.InfoContext(r.Context(), "service account refused", "client", client)
		return identity{}, ops.Forbidden("service account tokens are not accepted")
	}
	p, err := a.MapClaims(c)
	if err != nil {
		return identity{}, ops.Forbidden("the token's person is in none of the groups that give a role")
	}
	via, kind := ops.ViaAPI, ops.ActorPerson
	if isMCP(r.URL.Path) {
		via = ops.ViaMCP
	}
	// A login over MCP is a helper of the person; so is a listed service client.
	if via == ops.ViaMCP || isService {
		kind = ops.ActorHelper
	}
	var exp time.Time
	if f, ok := c["exp"].(float64); ok {
		exp = time.Unix(int64(f), 0)
	}
	return identity{expires: exp, actor: ops.Actor{Subject: p.Subject, Name: p.Name, Kind: kind, Via: via, Client: p.Client,
		Roles: p.Roles, Credential: actorcred.New(tok), Access: actorcred.New(tok)}}, nil
}

// Authenticate implements httpapi.Authenticator.
func (a *Auth) Authenticate(r *http.Request) (ops.Actor, error) {
	id, err := a.identify(r, true)
	return id.actor, err
}

// Peek implements httpapi.IdentitySource: it reads the identity of a request
// without renewing a login, as an open stream must.
func (a *Auth) Peek(ctx context.Context, r *http.Request) (httpapi.Identity, error) {
	id, err := a.identify(r.WithContext(ctx), false)
	if err != nil {
		var oe *ops.Error
		switch {
		case errors.As(err, &oe) && oe.Code == ops.CodeUnauthenticated:
			return httpapi.Identity{}, httpapi.ErrEnded
		case errors.As(err, &oe) && oe.Code == ops.CodeForbidden:
			return httpapi.Identity{Actor: ops.Actor{Kind: ops.ActorPerson}, ExpiresAt: id.expires}, nil
		}
		return httpapi.Identity{}, err
	}
	return httpapi.Identity{Actor: id.actor, ExpiresAt: id.expires}, nil
}
