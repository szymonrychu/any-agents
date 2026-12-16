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
)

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

	mu    sync.Mutex
	cache map[[sha256.Size]byte]cachedIdentity
}

type cachedIdentity struct {
	id    signin.AgentIdentity
	until time.Time
}

var _ signin.AgentResolver = (*IdentityResolver)(nil)

// AgentResolver returns the resolver of actor tokens meant for audience.
func (c *Client) AgentResolver(audience string) *IdentityResolver {
	return &IdentityResolver{c: c, audience: audience, client: apiv1.NewAgentIdentityServiceClient(c.conn),
		cache: map[[sha256.Size]byte]cachedIdentity{}}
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
	r.mu.Unlock()
	if ok && now.Before(hit.until) {
		return hit.id, nil
	}

	cctx, done := r.c.withTimeout(metadata.NewOutgoingContext(ctx, metadata.Pairs("authorization", "Bearer "+token)), r.c.cfg.CallTimeout)
	defer done()
	res, err := r.client.ResolveAgentIdentity(cctx, &apiv1.ResolveAgentIdentityRequest{})
	if err != nil {
		if ctx.Err() != nil {
			return signin.AgentIdentity{}, ctx.Err()
		}
		switch status.Code(err) {
		case codes.Unauthenticated, codes.PermissionDenied, codes.NotFound:
			return signin.AgentIdentity{}, signin.ErrUnknownAgent
		}
		// Not the error text: it can quote the call.
		return signin.AgentIdentity{}, fmt.Errorf("%w: the agent identity lookup failed (%s)", ErrUnavailable, status.Code(err))
	}
	a := res.GetAgent()
	if a.GetName() == "" || a.GetNamespace() == "" || res.GetSessionId() == "" {
		return signin.AgentIdentity{}, errors.Join(ErrUnavailable, errors.New("kagent answered an identity without agent or session"))
	}
	id := signin.AgentIdentity{Namespace: a.GetNamespace(), Name: a.GetName(), Session: res.GetSessionId(), ExpiresAt: exp.Time}
	until := minTime(now.Add(identityCacheTTL), exp.Time)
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
