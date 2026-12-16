package kagent_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/kagent/fakekagent"
	"github.com/szymonrychu/any-agents/internal/signin"
	"github.com/szymonrychu/any-agents/internal/signin/signintest"
)

const ourAudience = "any-agents"

// actorToken is an actorJwt for kagent's agent-info lookup, also meant for the given audiences.
func actorToken(clk *fakekagent.Clock, session string, aud []string, ttl time.Duration) string {
	return signintest.ActorJWT("actor/agents/session-"+session, map[string]any{"aud": aud, "exp": clk.Now().Add(ttl).Unix()})
}

func TestTheAgentIsResolvedByKagentWithOnlyTheActorToken(t *testing.T) {
	srv, c, clk := fake(t)
	tok := actorToken(clk, "s1", []string{"kagent-agent-info", ourAudience}, time.Hour)
	srv.AddActorToken(tok, "agents", "implementor", "uid-1", "s1")
	id, err := c.AgentResolver(ourAudience).Resolve(context.Background(), tok)
	if err != nil {
		t.Fatal(err)
	}
	if id.Namespace != "agents" || id.Name != "implementor" || id.Session != "s1" || !id.ExpiresAt.Equal(clk.Now().Add(time.Hour).Truncate(time.Second)) {
		t.Fatalf("identity = %+v", id)
	}
	calls := srv.Calls()
	if len(calls) != 1 || calls[0].Method != "ResolveAgentIdentity" || calls[0].Authorization != "Bearer "+tok {
		t.Fatalf("calls = %+v: the actor token must be the only credential", calls)
	}
}

func TestATokenForAnotherServerIsRefusedWithoutAskingKagent(t *testing.T) {
	srv, c, clk := fake(t)
	for name, aud := range map[string][]string{
		"another server": {"kagent-agent-info", "other-mcp"},
		"only kagent":    {"kagent-agent-info"},
		"git audience":   {"kagent-agent-info", "any-agents-git"},
		"no audience":    nil,
	} {
		tok := actorToken(clk, name, aud, time.Hour)
		srv.AddActorToken(tok, "agents", "implementor", "uid-1", "s1")
		if _, err := c.AgentResolver(ourAudience).Resolve(context.Background(), tok); !errors.Is(err, signin.ErrUnknownAgent) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n := len(srv.Calls()); n != 0 {
		t.Fatalf("kagent was asked %d times about tokens that are not for us", n)
	}
	// The audience is a parameter: the git gate asks with its own.
	tok := actorToken(clk, "g", []string{"kagent-agent-info", "any-agents-git"}, time.Hour)
	srv.AddActorToken(tok, "agents", "implementor", "uid-1", "g")
	if _, err := c.AgentResolver("any-agents-git").Resolve(context.Background(), tok); err != nil {
		t.Fatalf("git audience: %v", err)
	}
	// aud may be a single string.
	one := signintest.ActorJWT("actor/agents/session-o", map[string]any{"aud": ourAudience, "exp": clk.Now().Add(time.Hour).Unix()})
	srv.AddActorToken(one, "agents", "implementor", "uid-1", "o")
	if _, err := c.AgentResolver(ourAudience).Resolve(context.Background(), one); err == nil || !errors.Is(err, signin.ErrUnknownAgent) {
		// kagent itself would refuse it (no kagent-agent-info), so the fake does too.
		t.Fatalf("single string audience without kagent's: %v", err)
	}
}

func TestKagentsRefusalsAreAnUnknownAgent(t *testing.T) {
	srv, c, clk := fake(t)
	r := c.AgentResolver(ourAudience)
	mk := func(s string) string {
		return actorToken(clk, s, []string{"kagent-agent-info", ourAudience}, time.Hour)
	}
	unknown, noSession, gone, expired := mk("a"), mk("b"), mk("c"), actorToken(clk, "d", []string{"kagent-agent-info", ourAudience}, -time.Hour)
	srv.AddActorTokenWithoutSession(noSession)
	srv.AddActorTokenOfDeletedAgent(gone)
	srv.AddActorToken(expired, "agents", "x", "u", "d")
	for name, tok := range map[string]string{"unauthenticated": unknown, "permission denied": noSession, "not found": gone, "expired": expired} {
		if _, err := r.Resolve(context.Background(), tok); !errors.Is(err, signin.ErrUnknownAgent) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestKagentThatIsDownNeverLetsAnyoneIn(t *testing.T) {
	srv, c, clk := fake(t)
	tok := actorToken(clk, "s1", []string{"kagent-agent-info", ourAudience}, time.Hour)
	srv.AddActorToken(tok, "agents", "implementor", "uid-1", "s1")
	srv.FailNextGRPC("ResolveAgentIdentity", 14) // Unavailable
	_, err := c.AgentResolver(ourAudience).Resolve(context.Background(), tok)
	if err == nil || errors.Is(err, signin.ErrUnknownAgent) || !errors.Is(err, kagent.ErrUnavailable) {
		t.Fatalf("got %v", err)
	}
	// Through the authenticator that is a 503, and a failed answer is never cached as a success.
	if _, err := c.AgentResolver(ourAudience).Resolve(context.Background(), tok); err != nil {
		t.Fatal(err)
	}
}

func TestAnAnswerIsCachedForAtMost30sAndNeverPastExp(t *testing.T) {
	srv, c, clk := fake(t)
	r := c.AgentResolver(ourAudience)
	long := actorToken(clk, "l", []string{"kagent-agent-info", ourAudience}, time.Hour)
	srv.AddActorToken(long, "agents", "implementor", "uid-1", "l")
	ask := func(tok string) error { _, err := r.Resolve(context.Background(), tok); return err }
	count := func() int { return srv.CallCount("ResolveAgentIdentity") }

	_ = ask(long)
	_ = ask(long)
	clk.Advance(29 * time.Second)
	_ = ask(long)
	if count() != 1 {
		t.Fatalf("within 30 s: %d calls", count())
	}
	clk.Advance(2 * time.Second)
	_ = ask(long)
	if count() != 2 {
		t.Fatalf("after 30 s: %d calls", count())
	}
	short := actorToken(clk, "s", []string{"kagent-agent-info", ourAudience}, 10*time.Second)
	srv.AddActorToken(short, "agents", "implementor", "uid-1", "s")
	_ = ask(short)
	clk.Advance(9 * time.Second)
	_ = ask(short)
	before := count()
	clk.Advance(2 * time.Second) // past exp, within 30 s of the answer
	if err := ask(short); !errors.Is(err, signin.ErrUnknownAgent) {
		t.Fatalf("an expired token must not come from the cache: %v", err)
	}
	if count() != before+1 {
		t.Fatal("past exp the cache must not answer")
	}
}

func TestTheCacheIsBounded(t *testing.T) {
	srv, c, clk := fake(t)
	r := c.AgentResolver(ourAudience)
	for i := range 1100 {
		tok := actorToken(clk, fmt.Sprint(i), []string{"kagent-agent-info", ourAudience}, time.Hour)
		srv.AddActorToken(tok, "agents", "implementor", "uid-1", fmt.Sprint(i))
		if _, err := r.Resolve(context.Background(), tok); err != nil {
			t.Fatal(err)
		}
		clk.Advance(60 * time.Millisecond) // the questions to kagent are limited to 20 a second
	}
	if n := r.Cached(); n < 1 || n > 1024 {
		t.Fatalf("%d cached answers", n)
	}
}
