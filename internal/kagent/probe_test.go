package kagent_test

import (
	"errors"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/kagent/fakekagent"
)

func TestProbe_IsAnsweredUnlessKagentAnswersAboutNoSession(t *testing.T) {
	dead := kagent.AgentRef{Namespace: "kagent", Name: "not-there"}
	for name, tc := range map[string]struct {
		set    func(*fakekagent.Server)
		agents []kagent.AgentRef
		ok     bool
	}{
		"answers":                       {func(*fakekagent.Server) {}, []kagent.AgentRef{agent}, true},
		"no agents are known":           {func(*fakekagent.Server) {}, nil, true},
		"down":                          {func(f *fakekagent.Server) { f.SetDown(true) }, []kagent.AgentRef{agent}, false},
		"down and back":                 {func(f *fakekagent.Server) { f.SetDown(true); f.SetDown(false) }, []kagent.AgentRef{agent}, true},
		"its database is gone":          {func(f *fakekagent.Server) { f.FailNextGRPC("GetSession", codes.Internal) }, []kagent.AgentRef{agent}, false},
		"the login is refused":          {func(f *fakekagent.Server) { f.FailNextGRPC("GetSession", codes.Unauthenticated) }, []kagent.AgentRef{agent}, false},
		"the turns of all agents fail":  {func(f *fakekagent.Server) { f.DropNextResponse("GetTask"); f.DropNextResponse("GetTask") }, []kagent.AgentRef{agent, dead}, false},
		"the turns of one agent answer": {func(f *fakekagent.Server) { f.DropNextResponse("GetTask") }, []kagent.AgentRef{agent, dead}, true},
	} {
		t.Run(name, func(t *testing.T) {
			s, c, _ := fake(t)
			tc.set(s)
			if err := c.Probe(t.Context(), tc.agents); (err == nil) != tc.ok {
				t.Fatalf("probe = %v, want answered %v", err, tc.ok)
			}
		})
	}
}

func TestCancelOpenTurns_IsNotDoneWhileATurnWorksOn(t *testing.T) {
	s, c, _ := fake(t)
	s.OnTurn(func(tn fakekagent.Turn) { tn.Hang() })
	st, err := c.StartTurn(t.Context(), agent, "m1", "work", "")
	if err != nil {
		t.Fatal(err)
	}
	s.IgnoreCancels(true)
	if _, err := c.CancelOpenTurns(t.Context(), st.SessionID); !errors.Is(err, kagent.ErrBusy) {
		t.Fatalf("cancel of a turn that works on = %v, want ErrBusy", err)
	}
	s.IgnoreCancels(false)
	if n, err := c.CancelOpenTurns(t.Context(), st.SessionID); err != nil || n != 1 {
		t.Fatalf("cancelled %d, %v", n, err)
	}
}
