package fakekagent

import (
	"context"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
)

// agentInfoAudience is the one audience kagent checks for the identity lookup.
const agentInfoAudience = "kagent-agent-info"

type actorToken struct {
	namespace, name, uid, session string
	noSession, gone               bool
}

// AddActorToken makes ResolveAgentIdentity answer the agent and session for the actorJwt.
func (s *Server) AddActorToken(token, namespace, name, uid, session string) {
	s.addActor(token, actorToken{namespace: namespace, name: name, uid: uid, session: session})
}

// AddActorTokenWithoutSession makes the lookup answer PermissionDenied: an actor that belongs to no session.
func (s *Server) AddActorTokenWithoutSession(token string) {
	s.addActor(token, actorToken{noSession: true})
}

// AddActorTokenOfDeletedAgent makes the lookup answer NotFound: the agent is gone.
func (s *Server) AddActorTokenOfDeletedAgent(token string) { s.addActor(token, actorToken{gone: true}) }

func (s *Server) addActor(token string, a actorToken) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.actors == nil {
		s.actors = map[string]actorToken{}
	}
	s.actors[token] = a
}

type identitySvc struct {
	apiv1.UnimplementedAgentIdentityServiceServer
	s *Server
}

// ResolveAgentIdentity behaves as kagent's: the Bearer token must be one it knows, unexpired on
// the fake's clock and meant for kagent-agent-info (else Unauthenticated); an actor without a
// session is PermissionDenied, a deleted agent NotFound.
func (g *identitySvc) ResolveAgentIdentity(ctx context.Context, _ *apiv1.ResolveAgentIdentityRequest) (*apiv1.ResolveAgentIdentityResponse, error) {
	g.s.record("ResolveAgentIdentity", "", nil, bearerOf(ctx))
	token := strings.TrimPrefix(bearerOf(ctx), "Bearer ")
	var c jwt.MapClaims
	_, _, err := jwt.NewParser().ParseUnverified(token, &c)
	g.s.mu.Lock()
	a, known := g.s.actors[token]
	now := g.s.clk.Now()
	g.s.mu.Unlock()
	exp, _ := c.GetExpirationTime()
	aud, _ := c.GetAudience()
	audOK := false
	for _, x := range aud {
		audOK = audOK || x == agentInfoAudience
	}
	if err != nil || !known || !audOK || exp == nil || !exp.After(now.Add(-time.Second)) {
		return nil, status.Error(codes.Unauthenticated, "Invalid Agent identity credential")
	}
	switch {
	case a.noSession:
		return nil, status.Error(codes.PermissionDenied, "Actor does not belong to an Agent Session")
	case a.gone:
		return nil, status.Error(codes.NotFound, "Agent identity is no longer available")
	}
	return &apiv1.ResolveAgentIdentityResponse{
		Agent:     &apiv1.AgentIdentity{Namespace: a.namespace, Name: a.name, Uid: a.uid},
		SessionId: a.session, RuntimeRevision: "rev-1",
	}, nil
}
