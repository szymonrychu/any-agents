package signintest

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/szymonrychu/any-agents/internal/signin"
)

// Agents is a fake kagent-agent-info check: it knows the tokens it was given.
type Agents struct {
	mu    sync.Mutex
	known map[string]signin.AgentIdentity
	// Err, when set, is what Resolve answers (signin.ErrUnreachable, for one).
	Err   error
	calls []string
}

// NewAgents returns a resolver that knows no token.
func NewAgents() *Agents { return &Agents{known: map[string]signin.AgentIdentity{}} }

// Add makes the token resolve to the identity.
func (a *Agents) Add(token string, id signin.AgentIdentity) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.known[token] = id
}

// Calls returns how many tokens were looked up.
func (a *Agents) Calls() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.calls)
}

// Resolve implements signin.AgentResolver.
func (a *Agents) Resolve(_ context.Context, token string) (signin.AgentIdentity, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls = append(a.calls, token)
	if a.Err != nil {
		return signin.AgentIdentity{}, a.Err
	}
	id, ok := a.known[token]
	if !ok {
		return signin.AgentIdentity{}, signin.ErrUnknownAgent
	}
	return id, nil
}

// ActorJWT returns a token as kagent signs the actorJwt of a session: its
// subject is actor/<atespace>/<name>. The claims given are added, so a test can
// make the token claim any group or role; the service must not read them.
func ActorJWT(sub string, claims map[string]any) string {
	c := jwt.MapClaims{"sub": sub, "iss": "https://kagent.example.com", "aud": []string{"kagent-agent-info"}, "exp": time.Now().Add(time.Hour).Unix()}
	for k, v := range claims {
		c[k] = v
	}
	s, err := jwt.NewWithClaims(jwt.SigningMethodRS256, c).SignedString(actorKey())
	if err != nil {
		panic(err)
	}
	return s
}

// actorKey is kagent's signing key in the tests: made once, since generating one is slow.
var actorKey = sync.OnceValue(func() *rsa.PrivateKey {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return key
})
