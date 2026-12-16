package kagent_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/kagent/fakekagent"
)

func TestGetSessionReadsTheSession(t *testing.T) {
	srv, c, clk := fake(t)
	st, err := c.StartTurn(t.Context(), agent, "m-1", "hi", "my chat")
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.GetSession(t.Context(), st.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if s.ID != st.SessionID || s.Agent != agent || s.Name != "my chat" || s.Creator != "owner" || s.State != kagent.RuntimeReady ||
		!s.CreatedAt.Equal(clk.Now()) || s.Operation != "" {
		t.Fatalf("session = %+v", s)
	}
	_ = srv
}

func TestGetSessionErrors(t *testing.T) {
	_, c, _ := fake(t)
	if _, err := c.GetSession(t.Context(), "5f2a4c3e-0000-4000-8000-000000000000"); !errors.Is(err, kagent.ErrSessionGone) {
		t.Fatalf("unknown: %v", err)
	}
	if _, err := c.GetSession(t.Context(), "nope"); !errors.Is(err, kagent.ErrInvalid) {
		t.Fatalf("not a uuid: %v", err)
	}
}

func TestListSessionsPagesAndIncludesEveryCreator(t *testing.T) {
	srv, c, _ := fake(t)
	srv.PageSize = 2
	other := kagent.AgentRef{Namespace: "agents", Name: "other"}
	for i, a := range []kagent.AgentRef{agent, agent, other, agent, other} {
		if i == 3 {
			srv.Creator = "alice"
		}
		if _, err := c.StartTurn(t.Context(), a, "m-"+string(rune('a'+i)), "hi", ""); err != nil {
			t.Fatal(err)
		}
	}
	var got []kagent.Session
	token, pages := "", 0
	for {
		page, err := c.ListSessions(t.Context(), kagent.ListSessionsOptions{PageToken: token})
		if err != nil {
			t.Fatal(err)
		}
		pages++
		got = append(got, page.Sessions...)
		if token = page.NextToken; token == "" {
			break
		}
	}
	creators := map[string]int{}
	for _, s := range got {
		creators[s.Creator]++
	}
	if len(got) != 5 || pages != 3 || creators["owner"] != 3 || creators["alice"] != 2 {
		t.Fatalf("got %d sessions in %d pages, creators %v", len(got), pages, creators)
	}
	page, err := c.ListSessions(t.Context(), kagent.ListSessionsOptions{Agent: &other})
	if err != nil || len(page.Sessions) != 2 || page.Sessions[0].Agent != other {
		t.Fatalf("filtered: %+v %v", page, err)
	}
	if _, err := c.ListSessions(t.Context(), kagent.ListSessionsOptions{Limit: 101}); !errors.Is(err, kagent.ErrInvalid) {
		t.Fatalf("limit: %v", err)
	}
}

func TestRenameSession(t *testing.T) {
	srv, c, _ := fake(t)
	session := started(t, srv, c)
	s, err := c.RenameSession(t.Context(), session, "new name")
	if err != nil || s.Name != "new name" || srv.Sessions()[0].Name != "new name" {
		t.Fatalf("rename: %+v %v", s, err)
	}
	if s, err = c.RenameSession(t.Context(), session, ""); err != nil || s.Name != "" {
		t.Fatalf("clear: %+v %v", s, err)
	}
	if _, err = c.RenameSession(t.Context(), session, strings.Repeat("x", 201)); !errors.Is(err, kagent.ErrInvalid) {
		t.Fatalf("too long: %v", err)
	}
	if _, err = c.RenameSession(t.Context(), "5f2a4c3e-0000-4000-8000-000000000000", "x"); !errors.Is(err, kagent.ErrSessionGone) {
		t.Fatalf("unknown: %v", err)
	}
}

func TestDeleteSessionNeedsForceWhileATurnRuns(t *testing.T) {
	srv, c, _ := fake(t)
	srv.OnTurn(func(tn fakekagent.Turn) { tn.Hang() })
	st, _ := c.StartTurn(t.Context(), agent, "m-1", "hi", "")
	if err := c.DeleteSession(t.Context(), st.SessionID, false); !errors.Is(err, kagent.ErrInvalid) {
		t.Fatalf("without force: %v", err)
	}
	if err := c.DeleteSession(t.Context(), st.SessionID, true); err != nil {
		t.Fatalf("with force: %v", err)
	}
	if _, err := c.GetSession(t.Context(), st.SessionID); !errors.Is(err, kagent.ErrSessionGone) {
		t.Fatalf("after delete: %v", err)
	}
	if err := c.DeleteSession(t.Context(), st.SessionID, true); !errors.Is(err, kagent.ErrSessionGone) {
		t.Fatalf("second delete: %v", err)
	}
	if _, err := c.ContinueTurn(t.Context(), st.SessionID, "m-2", "x"); !errors.Is(err, kagent.ErrSessionGone) {
		t.Fatalf("continue after delete: %v", err)
	}
}

func TestDeleteSessionOfAnIdleSessionNeedsNoForce(t *testing.T) {
	srv, c, _ := fake(t)
	session := started(t, srv, c)
	if err := c.DeleteSession(t.Context(), session, false); err != nil {
		t.Fatal(err)
	}
}

func TestListAgentsPagesAndReadsReadiness(t *testing.T) {
	srv, c, _ := fake(t)
	srv.PageSize = 2
	for i, n := range []string{"a", "b", "c", "d", "e"} {
		srv.AddAgent(kagent.AgentRef{Namespace: "agents", Name: n}, "agent "+n, i%2 == 0)
	}
	got, err := c.ListAgents(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 || got[0].Ref.Name != "a" || got[0].Description != "agent a" || !got[0].Ready || got[1].Ready || srv.CallCount("ListAgents") != 3 {
		t.Fatalf("agents = %+v (calls %d)", got, srv.CallCount("ListAgents"))
	}
}

func TestVersion(t *testing.T) {
	srv, c, _ := fake(t)
	srv.SetVersion("1.2.3", "abc123", "2026-12-01")
	v, err := c.Version(t.Context())
	if err != nil || v.Version != "1.2.3" || v.Commit != "abc123" || v.BuildDate != "2026-12-01" {
		t.Fatalf("version %+v err %v", v, err)
	}
}

// revertSetup returns a session whose actor crashed while a turn ran.
func revertSetup(t *testing.T, opts ...kagent.Option) (*fakekagent.Server, *kagent.Client, *fakekagent.Clock, string) {
	t.Helper()
	srv, c, clk := fake(t, append([]kagent.Option{kagent.WithJitter(func(max time.Duration) time.Duration { return max })}, opts...)...)
	srv.OnTurn(func(tn fakekagent.Turn) { tn.Hang() })
	st, err := c.StartTurn(t.Context(), agent, "m-1", "hi", "")
	if err != nil {
		t.Fatal(err)
	}
	srv.CrashActor(st.SessionID, "oom killed")
	clk.Advance(time.Minute) // time passes before somebody reverts; kagent stamps the revert
	return srv, c, clk, st.SessionID
}

func TestRevertSessionOfACrashedActorSaysItWasReverted(t *testing.T) {
	srv, c, _, session := revertSetup(t)
	res, err := c.RevertSession(t.Context(), session)
	if err != nil || !res.Reverted || res.Session.State != kagent.RuntimeReady || res.Attempts != 1 {
		t.Fatalf("res %+v err %v", res, err)
	}
	if got := srv.Turns(session)[0].State(); got != "TASK_STATE_FAILED" {
		t.Fatalf("the interrupted turn is %v", got)
	}
	if srv.Actor(session).GetStatus().GetCrash() != nil {
		t.Fatal("the crash is still recorded")
	}
}

func TestRevertSessionOfAHealthyRuntimeSaysNothingChanged(t *testing.T) {
	srv, c, _ := fake(t)
	session := started(t, srv, c)
	res, err := c.RevertSession(t.Context(), session)
	if err != nil || res.Reverted {
		t.Fatalf("res %+v err %v", res, err)
	}
}

func TestRevertSessionWithALostAnswerStillSaysItWasReverted(t *testing.T) {
	srv, c, clk, session := revertSetup(t)
	srv.DropNextResponse("RevertSession") // done on the server, answer lost; the retry sees a recovered session
	done := make(chan kagent.RevertResult, 1)
	go func() {
		res, err := c.RevertSession(t.Context(), session)
		if err != nil {
			t.Error(err)
		}
		done <- res
	}()
	clk.BlockUntilTimer(250 * time.Millisecond)
	clk.Advance(250 * time.Millisecond)
	res := <-done
	if !res.Reverted || res.Attempts != 2 {
		t.Fatalf("res = %+v", res)
	}
}

func TestRevertSessionRetriesTheRetryableCodesWithCappedBackoff(t *testing.T) {
	srv, c, clk, session := revertSetup(t)
	codesToFail := []codes.Code{codes.Unavailable, codes.DeadlineExceeded, codes.Aborted, codes.Unavailable, codes.Unavailable, codes.Unavailable, codes.Aborted}
	srv.FailNextGRPC("RevertSession", codesToFail...)
	done := make(chan kagent.RevertResult, 1)
	go func() {
		res, err := c.RevertSession(t.Context(), session)
		if err != nil {
			t.Error(err)
		}
		done <- res
	}()
	// The jitter in this test is the whole delay: 250 ms, doubled, capped at 5 s.
	for _, d := range []time.Duration{250 * time.Millisecond, 500 * time.Millisecond, time.Second, 2 * time.Second, 4 * time.Second, 5 * time.Second, 5 * time.Second} {
		clk.BlockUntilTimer(d)
		clk.Advance(d)
	}
	res := <-done
	if res.Attempts != 8 || !res.Reverted {
		t.Fatalf("res = %+v", res)
	}
	if srv.CallCount("RevertSession") != 8 {
		t.Fatalf("calls = %d", srv.CallCount("RevertSession"))
	}
}

func TestRevertSessionDoesNotRetryTheOtherCodes(t *testing.T) {
	for _, tc := range []struct {
		code codes.Code
		want error
	}{
		{codes.FailedPrecondition, kagent.ErrInvalid},
		{codes.NotFound, kagent.ErrSessionGone},
		{codes.PermissionDenied, kagent.ErrInvalid},
		{codes.Internal, kagent.ErrUnavailable},
	} {
		srv, c, _, session := revertSetup(t)
		srv.FailNextGRPC("RevertSession", tc.code)
		if _, err := c.RevertSession(t.Context(), session); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", tc.code, err, tc.want)
		}
		if n := srv.CallCount("RevertSession"); n != 1 {
			t.Errorf("%s: %d calls, want 1", tc.code, n)
		}
	}
}

func TestRevertSessionStopsRetryingWhenTheCallersContextEnds(t *testing.T) {
	srv, c, clk, session := revertSetup(t)
	srv.FailNextGRPC("RevertSession", codes.Unavailable, codes.Unavailable, codes.Unavailable)
	ctx, cancel := context.WithCancel(t.Context())
	errc := make(chan error, 1)
	go func() {
		_, err := c.RevertSession(ctx, session)
		errc <- err
	}()
	clk.BlockUntilTimer(250 * time.Millisecond)
	cancel() // during the first wait
	err := <-errc
	if !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "UNAVAILABLE") && !strings.Contains(err.Error(), "Unavailable") {
		t.Fatalf("err = %v, want the context error with the last failure", err)
	}
	if n := srv.CallCount("RevertSession"); n != 1 {
		t.Fatalf("calls = %d, want 1", n)
	}
}

func TestRevertSessionGivesUpAtTheCallersDeadlineWithTheLastError(t *testing.T) {
	srv, c, _, session := revertSetup(t)
	srv.FailNextGRPC("RevertSession", codes.Aborted, codes.Aborted, codes.Aborted, codes.Aborted, codes.Aborted, codes.Aborted, codes.Aborted, codes.Aborted)
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer cancel()
	_, err := c.RevertSession(ctx, session) // the fake clock never moves: the wait ends with the deadline
	if !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, kagent.ErrBusy) {
		t.Fatalf("err = %v, want the deadline and ErrBusy", err)
	}
}
