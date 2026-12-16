package kagent

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"

	"github.com/szymonrychu/any-agents/internal/signin"
	"github.com/szymonrychu/any-agents/internal/signin/signintest"
)

type stepClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *stepClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *stepClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func (c *stepClock) NewTimer(time.Duration) Timer { return idleTimer{} }

type idleTimer struct{}

func (idleTimer) C() <-chan time.Time { return nil }
func (idleTimer) Stop() bool          { return true }

// slowKagent answers an identity question when its gate opens, and counts how many it holds at once.
type slowKagent struct {
	apiv1.AgentIdentityServiceClient
	once      sync.Once
	gate      chan struct{}
	deny      bool
	calls, in atomic.Int32
	peak      atomic.Int32
}

func (s *slowKagent) open() { s.once.Do(func() { close(s.gate) }) }

func (s *slowKagent) ResolveAgentIdentity(ctx context.Context, _ *apiv1.ResolveAgentIdentityRequest, _ ...grpc.CallOption) (*apiv1.ResolveAgentIdentityResponse, error) {
	s.calls.Add(1)
	n := s.in.Add(1)
	defer s.in.Add(-1)
	for {
		p := s.peak.Load()
		if n <= p || s.peak.CompareAndSwap(p, n) {
			break
		}
	}
	select {
	case <-s.gate:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if s.deny {
		return nil, status.Error(codes.Unauthenticated, "no")
	}
	return &apiv1.ResolveAgentIdentityResponse{Agent: &apiv1.AgentIdentity{Namespace: "agents", Name: "chat"}, SessionId: "s"}, nil
}

func boundRig(deny bool) (*IdentityResolver, *slowKagent, *stepClock, func(string) string) {
	clk := &stepClock{t: time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)}
	stub := &slowKagent{gate: make(chan struct{}), deny: deny}
	r := newResolver(&Client{clock: clk, cfg: Config{CallTimeout: time.Minute}}, "any-agents", stub)
	token := func(name string) string {
		return signintest.ActorJWT("actor/agents/"+name, map[string]any{"aud": []string{"kagent-agent-info", "any-agents"}, "exp": clk.Now().Add(time.Hour).Unix()})
	}
	return r, stub, clk, token
}

func TestUnprovenTokensAreAskedAboutFewAtOnceAndOncePerToken(t *testing.T) {
	r, stub, _, token := boundRig(false)
	results := make(chan error, 12)
	for i := range 12 {
		go func() { _, err := r.Resolve(t.Context(), token(fmt.Sprint(i))); results <- err }()
	}
	for stub.in.Load() < 8 {
		time.Sleep(time.Millisecond)
	}
	busy := 0
	t.Cleanup(stub.open)
	for range 4 {
		select {
		case err := <-results:
			if !errors.Is(err, ErrUnavailable) {
				t.Fatalf("over the bound: %v", err)
			}
			busy++
		case <-time.After(2 * time.Second):
			t.Fatal("the questions over the bound were not refused")
		}
	}
	same := token("same")
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() { _, _ = r.Resolve(t.Context(), same) })
	}
	time.Sleep(50 * time.Millisecond)
	stub.open()
	wg.Wait()
	for range 8 {
		if err := <-results; err != nil {
			t.Fatalf("within the bound: %v", err)
		}
	}
	if stub.peak.Load() > 8 || busy != 4 {
		t.Fatalf("peak %d, busy %d", stub.peak.Load(), busy)
	}
}

func TestUnprovenTokensAreAskedAboutTwentyASecondAndKnownOnesAreNot(t *testing.T) {
	r, stub, clk, token := boundRig(false)
	stub.open()
	known := token("known")
	if _, err := r.Resolve(t.Context(), known); err != nil {
		t.Fatal(err)
	}
	refused := 0
	for i := range 40 {
		if _, err := r.Resolve(t.Context(), token(fmt.Sprint(i))); errors.Is(err, ErrUnavailable) {
			refused++
		}
	}
	if refused != 21 {
		t.Fatalf("%d refused out of 40 after one known: the bucket holds 20", refused)
	}
	if _, err := r.Resolve(t.Context(), known); err != nil {
		t.Fatalf("a known token over the bound: %v", err)
	}
	clk.advance(100 * time.Millisecond)
	if _, err := r.Resolve(t.Context(), token("later")); err != nil {
		t.Fatalf("after the bucket refilled: %v", err)
	}
}

func TestARefusalIsKeptFor30Seconds(t *testing.T) {
	r, stub, clk, token := boundRig(true)
	stub.open()
	tok := token("nobody")
	for range 3 {
		if _, err := r.Resolve(t.Context(), tok); !errors.Is(err, signin.ErrUnknownAgent) {
			t.Fatal(err)
		}
	}
	if stub.calls.Load() != 1 {
		t.Fatalf("%d questions for one refused token", stub.calls.Load())
	}
	clk.advance(31 * time.Second)
	_, _ = r.Resolve(t.Context(), tok)
	if stub.calls.Load() != 2 {
		t.Fatalf("%d questions after 31 s", stub.calls.Load())
	}
}
