package signin

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/szymonrychu/any-agents/internal/actorcred"
	"github.com/szymonrychu/any-agents/internal/ops"
)

// ErrUnknownAgent is what an AgentResolver answers for a token that kagent does
// not know as a session's. Any other error means kagent could not be asked.
var ErrUnknownAgent = errors.New("signin: not the token of a known session")

// AgentIdentity is the agent and the session behind an actorJwt.
type AgentIdentity struct {
	Namespace string
	Name      string
	Session   string
	// ExpiresAt is when the token ends; zero when unknown.
	ExpiresAt time.Time
}

// AgentResolver finds the agent and the session of the actorJwt of a kagent
// session by the same check kagent uses for its agent tools: the lookup with the
// audience kagent-agent-info, which returns agent and session. The token is
// opaque to the console, so it never decides anything from the token's claims.
type AgentResolver interface {
	Resolve(ctx context.Context, actorJWT string) (AgentIdentity, error)
}

// actorSubjectPrefix starts the subject of every actorJwt (actor/<atespace>/<name>).
const actorSubjectPrefix = "actor/"

// isActorToken reports whether a bearer token claims to be a session's actorJwt.
// The claim only routes the token to the resolver; nothing else is read from it.
func isActorToken(tok string) bool {
	var c jwt.MapClaims
	if _, _, err := jwt.NewParser().ParseUnverified(tok, &c); err != nil {
		return false
	}
	sub, _ := c["sub"].(string)
	return strings.HasPrefix(sub, actorSubjectPrefix)
}

type publicKey struct{}

// Public marks the requests of the public listener: an agent identity is refused there, before kagent is asked.
func Public(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), publicKey{}, true)))
	})
}

// SessionOf returns the kagent session an agent actor stands for.
func SessionOf(a ops.Actor) (string, bool) {
	if a.Kind != ops.ActorAgent {
		return "", false
	}
	id, ok := strings.CutPrefix(a.Subject, sessionSubjectPrefix)
	return id, ok && id != ""
}

const sessionSubjectPrefix = "session:"

// AgentOf returns the agent ("namespace/name") an agent actor is.
func AgentOf(a ops.Actor) string {
	if a.Kind != ops.ActorAgent {
		return ""
	}
	return a.Name
}

func (a *Auth) identifyAgent(r *http.Request, tok string) (identity, error) {
	if a.agents == nil || r.Context().Value(publicKey{}) != nil {
		return identity{}, a.challenge(r, ops.Unauthenticated("agent identities are not accepted here"), true)
	}
	id, err := a.agents.Resolve(r.Context(), tok)
	switch {
	case errors.Is(err, ErrUnknownAgent):
		return identity{}, a.challenge(r, ops.Unauthenticated("the token is not valid"), true)
	case err != nil || id.Session == "":
		a.log.WarnContext(r.Context(), "the agent check failed", "path", r.URL.Path)
		return identity{}, unavailable("the identity of the agent cannot be checked")
	}
	via := ops.ViaAPI
	if r.URL.Path == mcpPath {
		via = ops.ViaMCP
	}
	// No roles, whatever the token claims: an agent passes only AllowAgent operations.
	return identity{expires: id.ExpiresAt, actor: ops.Actor{Subject: sessionSubjectPrefix + id.Session,
		Name: id.Namespace + "/" + id.Name, Kind: ops.ActorAgent, Via: via, Credential: actorcred.New(tok)}}, nil
}
