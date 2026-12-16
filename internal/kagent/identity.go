package kagent

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/sync/singleflight"
	"golang.org/x/time/rate"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"

	"github.com/szymonrychu/any-agents/internal/signin"
)

const (
	// identityCacheTTL is the longest an answer is kept.
	identityCacheTTL = 30 * time.Second
	// maxIdentities bounds the cache; a full one is emptied.
	maxIdentities = 1024
	// refusalTTL is how long a refused token is not asked about again.
	refusalTTL = 30 * time.Second
	// maxAsks is how many questions to kagent may be out at once, askRate how many may start in a second.
	maxAsks = 8
	askRate = 20
)

var errAsksFull = fmt.Errorf("%w: too many identity checks at once, try again shortly", ErrUnavailable)

// IdentityResolver resolves the actorJwt of a kagent session to its agent and
// session with kagent's AgentIdentityService, and implements signin.AgentResolver.
//
// kagent checks signature, expiry and its own audience (kagent-agent-info). The
// same token may be sent to other MCP servers, which could replay it here, so the
// resolver also requires its own audience in the token's aud. The audience is a
// parameter: the sign-in uses signin.DefaultAgentAudience (the product name) and the git gate that name with -git.
// The call carries the actor token as its only credential, never the owner login.
// An answer is cached for at most 30 s and never past the token's exp, by a hash
// of the token.
type IdentityResolver struct {
	c        *Client
	audience string
	client   apiv1.AgentIdentityServiceClient

	mu      sync.Mutex
	cache   map[[sha256.Size]byte]cachedIdentity
	refused map[[sha256.Size]byte]time.Time

	// asks holds a token while kagent is asked about it; slots and rate bound the questions of all tokens.
	asks  singleflight.Group
	slots chan struct{}
	rate  *rate.Limiter
}

type cachedIdentity struct {
	id    signin.AgentIdentity
	until time.Time
}

var _ signin.AgentResolver = (*IdentityResolver)(nil)

// AgentResolver returns the resolver of actor tokens meant for audience.
func (c *Client) AgentResolver(audience string) *IdentityResolver {
	return newResolver(c, audience, apiv1.NewAgentIdentityServiceClient(c.conn))
}

func newResolver(c *Client, audience string, client apiv1.AgentIdentityServiceClient) *IdentityResolver {
	return &IdentityResolver{c: c, audience: audience, client: client, cache: map[[sha256.Size]byte]cachedIdentity{}, refused: map[[sha256.Size]byte]time.Time{},
		slots: make(chan struct{}, maxAsks), rate: rate.NewLimiter(askRate, askRate)}
}

// Cached is how many answers are kept.
func (r *IdentityResolver) Cached() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.cache)
}

// Resolve implements signin.AgentResolver. It returns signin.ErrUnknownAgent for
// a token kagent does not accept (unauthenticated, no session, agent gone) and
// for one that is not meant for this resolver's audience; any other error wraps
// ErrUnavailable and means nobody may be let in.
func (r *IdentityResolver) Resolve(ctx context.Context, token string) (signin.AgentIdentity, error) {
	var claims jwt.MapClaims
	if _, _, err := jwt.NewParser().ParseUnverified(token, &claims); err != nil {
		return signin.AgentIdentity{}, signin.ErrUnknownAgent
	}
	aud, _ := claims.GetAudience()
	exp, _ := claims.GetExpirationTime()
	if !slices.Contains(aud, r.audience) || exp == nil {
		return signin.AgentIdentity{}, signin.ErrUnknownAgent
	}
	now := r.c.clock.Now()
	key := sha256.Sum256([]byte(token))
	r.mu.Lock()
	hit, ok := r.cache[key]
	until, wasRefused := r.refused[key]
	r.mu.Unlock()
	if ok && now.Before(hit.until) {
		return hit.id, nil
	}
	if wasRefused && now.Before(until) {
		return signin.AgentIdentity{}, signin.ErrUnknownAgent
	}

	// The question outlives the caller that began it: the others of the same token wait for it.
	answer := r.asks.DoChan(string(key[:]), func() (any, error) { return r.ask(context.WithoutCancel(ctx), token, key, exp.Time) })
	select {
	case res := <-answer:
		id, _ := res.Val.(signin.AgentIdentity)
		return id, res.Err
	case <-ctx.Done():
		return signin.AgentIdentity{}, ctx.Err()
	}
}

func (r *IdentityResolver) ask(ctx context.Context, token string, key [sha256.Size]byte, exp time.Time) (any, error) {
	now := r.c.clock.Now()
	select {
	case r.slots <- struct{}{}:
		defer func() { <-r.slots }()
	default:
		return nil, errAsksFull
	}
	if !r.rate.AllowN(now, 1) {
		return nil, errAsksFull
	}
	cctx, done := r.c.withTimeout(metadata.NewOutgoingContext(ctx, metadata.Pairs("authorization", "Bearer "+token)), r.c.cfg.CallTimeout)
	defer done()
	res, err := r.client.ResolveAgentIdentity(cctx, &apiv1.ResolveAgentIdentityRequest{})
	if err != nil {
		switch status.Code(err) {
		case codes.Unauthenticated, codes.PermissionDenied, codes.NotFound:
			r.mu.Lock()
			if len(r.refused) >= maxIdentities {
				clear(r.refused)
			}
			r.refused[key] = now.Add(refusalTTL)
			r.mu.Unlock()
			return signin.AgentIdentity{}, signin.ErrUnknownAgent
		}
		// Not the error text: it can quote the call.
		return signin.AgentIdentity{}, fmt.Errorf("%w: the agent identity lookup failed (%s)", ErrUnavailable, status.Code(err))
	}
	a := res.GetAgent()
	if a.GetName() == "" || a.GetNamespace() == "" || res.GetSessionId() == "" {
		return signin.AgentIdentity{}, errors.Join(ErrUnavailable, errors.New("kagent answered an identity without agent or session"))
	}
	id := signin.AgentIdentity{Namespace: a.GetNamespace(), Name: a.GetName(), Session: res.GetSessionId(), ExpiresAt: exp}
	until := minTime(now.Add(identityCacheTTL), exp)
	r.mu.Lock()
	if len(r.cache) >= maxIdentities {
		clear(r.cache)
	}
	r.cache[key] = cachedIdentity{id: id, until: until}
	r.mu.Unlock()
	return id, nil
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
