package kagent_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"

	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/kagent/fakekagent"
)

func TestStartTurnReturnsSessionAndTask(t *testing.T) {
	srv, c, _ := fake(t)
	srv.OnTurn(func(tn fakekagent.Turn) { tn.Say("hello"); tn.Finish() })
	st, err := c.StartTurn(t.Context(), agent, "m-1", "hi there", "")
	if err != nil {
		t.Fatal(err)
	}
	if st.SessionID == "" || st.TaskID == "" {
		t.Fatalf("started = %+v", st)
	}
	sessions := srv.Sessions()
	if len(sessions) != 1 || sessions[0].ID != st.SessionID || sessions[0].Agent != agent {
		t.Fatalf("sessions = %+v", sessions)
	}
	if got := srv.Turns(st.SessionID); len(got) != 1 || got[0].Text != "hi there" || got[0].MessageID != "m-1" || got[0].ID != st.TaskID {
		t.Fatalf("turns = %+v", got)
	}
}

func TestStartTurnSendsOwnerLoginAndVersion(t *testing.T) {
	srv, c, _ := fake(t)
	if _, err := c.StartTurn(t.Context(), agent, "m-1", "x", ""); err != nil {
		t.Fatal(err)
	}
	var call fakekagent.Call
	for _, cl := range srv.Calls() {
		if cl.Method == "SendMessage" {
			call = cl
		}
	}
	token, ok := strings.CutPrefix(call.Authorization, "Bearer ")
	if !ok || call.Agent != "agents/chat" || call.Header.Get("A2A-Version") != "1.0" {
		t.Fatalf("call = %+v", call)
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.Split(token, ".")[1])
	if err != nil {
		t.Fatal(err)
	}
	var claims struct{ Iss, Sub string }
	_ = json.Unmarshal(payload, &claims)
	if claims.Iss != "https://sso.example.com/realms/test" || claims.Sub != "owner-1" {
		t.Fatalf("claims = %+v", claims)
	}
}

func TestStartTurnIsIdempotentByMessageID(t *testing.T) {
	srv, c, _ := fake(t)
	first, err := c.StartTurn(t.Context(), agent, "m-1", "hi", "")
	if err != nil {
		t.Fatal(err)
	}
	again, err := c.StartTurn(t.Context(), agent, "m-1", "hi", "")
	if err != nil {
		t.Fatal(err)
	}
	if again.SessionID != first.SessionID || again.TaskID != first.TaskID || len(srv.Sessions()) != 1 {
		t.Fatalf("first %+v again %+v sessions %d", first, again, len(srv.Sessions()))
	}
}

func TestStartTurnNamesTheSession(t *testing.T) {
	srv, c, _ := fake(t)
	st, err := c.StartTurn(t.Context(), agent, "m-1", "hi", "my chat")
	if err != nil {
		t.Fatal(err)
	}
	if st.RenameErr != nil || srv.Sessions()[0].Name != "my chat" || srv.Sessions()[0].ID != st.SessionID {
		t.Fatalf("started %+v sessions %+v", st, srv.Sessions())
	}
}

func TestStartTurnReportsARenameThatFailed(t *testing.T) {
	srv, c, _ := fake(t)
	srv.FailNextGRPC("UpdateSessionName", 14)
	st, err := c.StartTurn(t.Context(), agent, "m-1", "hi", "my chat")
	if err != nil || st.SessionID == "" {
		t.Fatalf("start: %v %+v", err, st)
	}
	if !errors.Is(st.RenameErr, kagent.ErrUnavailable) {
		t.Fatalf("RenameErr = %v", st.RenameErr)
	}
}

func TestStartTurnRefusesWhatCannotWork(t *testing.T) {
	_, c, _ := fake(t)
	for _, tc := range []struct{ name, id, text string }{
		{"reserved prefix", "scheduled-run/abc", "hi"},
		{"empty id", "", "hi"},
		{"empty text", "m-1", ""},
	} {
		if _, err := c.StartTurn(t.Context(), agent, tc.id, tc.text, ""); !errors.Is(err, kagent.ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", tc.name, err)
		}
	}
	if _, err := c.StartTurn(t.Context(), kagent.AgentRef{Namespace: "Bad Ns", Name: "x"}, "m-1", "hi", ""); !errors.Is(err, kagent.ErrInvalid) {
		t.Errorf("bad agent: err = %v, want ErrInvalid", err)
	}
}

func TestStartTurnWithNoRoomIsSlotsFullAndStartsNothing(t *testing.T) {
	srv, c, _ := fake(t)
	srv.NoRoomNextSend(1)
	_, err := c.StartTurn(t.Context(), agent, "m-1", "hi", "")
	if !errors.Is(err, kagent.ErrSlotsFull) {
		t.Fatalf("err = %v, want ErrSlotsFull", err)
	}
	if len(srv.Sessions()) != 0 {
		t.Fatalf("a session was made: %+v", srv.Sessions())
	}
	if _, err := c.StartTurn(t.Context(), agent, "m-1", "hi", ""); err != nil {
		t.Fatalf("retry: %v", err)
	}
}

func TestStartTurnNotAcceptedCanBeRetriedWithTheSameID(t *testing.T) {
	srv, c, _ := fake(t)
	srv.NotAcceptNextSend(1)
	if _, err := c.StartTurn(t.Context(), agent, "m-1", "hi", ""); !errors.Is(err, kagent.ErrNotAccepted) {
		t.Fatalf("err = %v, want ErrNotAccepted", err)
	}
	if _, err := c.StartTurn(t.Context(), agent, "m-1", "hi", ""); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if len(srv.Sessions()) != 1 {
		t.Fatalf("sessions = %d", len(srv.Sessions()))
	}
}

func TestStartTurnWithALostAnswerIsUnavailableAndTheRetryFindsTheSameTurn(t *testing.T) {
	srv, c, _ := fake(t)
	srv.DropNextResponse("SendMessage")
	if _, err := c.StartTurn(t.Context(), agent, "m-1", "hi", ""); !errors.Is(err, kagent.ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
	st, err := c.StartTurn(t.Context(), agent, "m-1", "hi", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(srv.Sessions()) != 1 || srv.Sessions()[0].ID != st.SessionID {
		t.Fatalf("sessions = %+v, started %+v", srv.Sessions(), st)
	}
}

func TestStartTurnOnAServerThatIsDownIsUnavailable(t *testing.T) {
	srv, c, _ := fake(t)
	srv.Close()
	if _, err := c.StartTurn(t.Context(), agent, "m-1", "hi", ""); !errors.Is(err, kagent.ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
}

func TestStartTurnGivesUpAtTheSendTimeoutOnTheClock(t *testing.T) {
	srv, c, clk := fake(t)
	srv.HoldNextSend(5 * time.Minute)
	errc := make(chan error, 1)
	go func() {
		_, err := c.StartTurn(t.Context(), agent, "m-1", "hi", "")
		errc <- err
	}()
	clk.BlockUntilTimer(90 * time.Second)
	clk.Advance(90 * time.Second)
	if err := <-errc; !errors.Is(err, kagent.ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
	if len(srv.Sessions()) != 0 {
		t.Fatalf("the abandoned send started a session: %+v", srv.Sessions())
	}
}

func TestStartTurnKeepsTheCallersContextError(t *testing.T) {
	srv, c, _ := fake(t)
	srv.HoldNextSend(time.Hour)
	ctx, cancel := context.WithCancel(t.Context())
	errc := make(chan error, 1)
	go func() {
		_, err := c.StartTurn(ctx, agent, "m-1", "hi", "")
		errc <- err
	}()
	waitFor(t, "the send to arrive", func() bool { return srv.CallCount("SendMessage") == 1 })
	cancel()
	if err := <-errc; !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

// started makes a finished first turn and returns its session.
func started(t *testing.T, srv *fakekagent.Server, c *kagent.Client) string {
	t.Helper()
	st, err := c.StartTurn(t.Context(), agent, "first", "hello", "")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the first turn to end", func() bool { return srv.Turns(st.SessionID)[0].State() == a2a.TaskStateCompleted })
	return st.SessionID
}

func TestContinueTurnIsAccepted(t *testing.T) {
	srv, c, _ := fake(t)
	session := started(t, srv, c)
	res, err := c.ContinueTurn(t.Context(), session, "m-2", "and now?")
	if err != nil || res.Outcome != kagent.OutcomeAccepted {
		t.Fatalf("res %+v err %v", res, err)
	}
	turns := srv.Turns(session)
	if len(turns) != 2 || turns[1].Text != "and now?" || res.Turn.ID != turns[1].ID || res.Turn.SessionID != session {
		t.Fatalf("turns %+v res %+v", turns, res)
	}
}

func TestContinueTurnOnABusySessionIsBusy(t *testing.T) {
	srv, c, _ := fake(t)
	srv.OnTurn(func(tn fakekagent.Turn) { tn.Hang() })
	st, err := c.StartTurn(t.Context(), agent, "first", "hello", "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.ContinueTurn(t.Context(), st.SessionID, "m-2", "again")
	if !errors.Is(err, kagent.ErrBusy) || res.Outcome != kagent.OutcomeBusy {
		t.Fatalf("res %+v err %v", res, err)
	}
	if len(srv.Turns(st.SessionID)) != 1 {
		t.Fatalf("a second turn started")
	}
}

func TestContinueTurnNotAcceptedIsSafeToRetryWithTheSameID(t *testing.T) {
	srv, c, _ := fake(t)
	session := started(t, srv, c)
	srv.NotAcceptNextSend(1)
	res, err := c.ContinueTurn(t.Context(), session, "m-2", "again")
	if !errors.Is(err, kagent.ErrNotAccepted) || res.Outcome != kagent.OutcomeNotAccepted {
		t.Fatalf("res %+v err %v", res, err)
	}
	res, err = c.ContinueTurn(t.Context(), session, "m-2", "again")
	if err != nil || res.Outcome != kagent.OutcomeAccepted || len(srv.Turns(session)) != 2 {
		t.Fatalf("retry: res %+v err %v turns %d", res, err, len(srv.Turns(session)))
	}
}

func TestContinueTurnWithNoRoomIsNotAcceptedAndSlotsFull(t *testing.T) {
	srv, c, _ := fake(t)
	session := started(t, srv, c)
	srv.NoRoomNextSend(1)
	res, err := c.ContinueTurn(t.Context(), session, "m-2", "again")
	if !errors.Is(err, kagent.ErrSlotsFull) || res.Outcome != kagent.OutcomeNotAccepted {
		t.Fatalf("res %+v err %v", res, err)
	}
}

func TestContinueTurnAfterALostAnswerResendsTheSameIDAndStartsOneTurn(t *testing.T) {
	srv, c, _ := fake(t)
	session := started(t, srv, c)
	srv.DropNextResponse("SendMessage")
	res, err := c.ContinueTurn(t.Context(), session, "m-2", "again")
	if err != nil || res.Outcome != kagent.OutcomeAccepted {
		t.Fatalf("res %+v err %v", res, err)
	}
	if srv.CallCount("SendMessage") != 3 { // the first turn, the continue whose answer was lost, its resend
		t.Fatalf("SendMessage calls = %d, want 3", srv.CallCount("SendMessage"))
	}
	turns := srv.Turns(session)
	if len(turns) != 2 || res.Turn.ID != turns[1].ID {
		t.Fatalf("turns %+v res %+v", turns, res)
	}
}

func TestContinueTurnWithTwoLostAnswersIsUnknownAndTheNextCallStillStartsOneTurn(t *testing.T) {
	srv, c, _ := fake(t)
	session := started(t, srv, c)
	srv.DropNextResponse("SendMessage")
	srv.DropNextResponse("SendMessage")
	res, err := c.ContinueTurn(t.Context(), session, "m-2", "again")
	if !errors.Is(err, kagent.ErrUnavailable) || res.Outcome != kagent.OutcomeUnknown {
		t.Fatalf("res %+v err %v", res, err)
	}
	// a new client, as after a restart, knows nothing of the first one
	again := newClient(t, srv.URL)
	res, err = again.ContinueTurn(t.Context(), session, "m-2", "again")
	if err != nil || res.Outcome != kagent.OutcomeAccepted {
		t.Fatalf("second call: res %+v err %v", res, err)
	}
	if len(srv.Turns(session)) != 2 {
		t.Fatalf("turns = %d: the message started two turns", len(srv.Turns(session)))
	}
}

func TestContinueTurnWithTheSameIDTwiceGivesOneTask(t *testing.T) {
	srv, c, _ := fake(t)
	session := started(t, srv, c)
	a, err := c.ContinueTurn(t.Context(), session, "m-2", "again")
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.ContinueTurn(t.Context(), session, "m-2", "again") // while the first may still run
	if err != nil || b.Outcome != kagent.OutcomeAccepted || b.Turn.ID != a.Turn.ID || len(srv.Turns(session)) != 2 {
		t.Fatalf("a %+v b %+v err %v turns %d", a, b, err, len(srv.Turns(session)))
	}
}

func TestContinueTurnWithTheSameIDAndOtherTextIsInvalid(t *testing.T) {
	srv, c, _ := fake(t)
	session := started(t, srv, c)
	if _, err := c.ContinueTurn(t.Context(), session, "m-2", "again"); err != nil {
		t.Fatal(err)
	}
	res, err := c.ContinueTurn(t.Context(), session, "m-2", "something else")
	if !errors.Is(err, kagent.ErrInvalid) || res.Outcome != "" {
		t.Fatalf("res %+v err %v", res, err)
	}
	if _, err := c.StartTurn(t.Context(), agent, "first", "other text", ""); !errors.Is(err, kagent.ErrInvalid) {
		t.Fatalf("first send with other text: %v", err)
	}
}

func TestContinueTurnThatTimedOutTwiceAndLeftNothingIsUnknown(t *testing.T) {
	srv, c, clk := fake(t)
	session := started(t, srv, c)
	srv.HoldNextSend(5 * time.Minute)
	srv.HoldNextSend(5 * time.Minute)
	type out struct {
		res kagent.ContinueResult
		err error
	}
	done := make(chan out, 1)
	go func() {
		res, err := c.ContinueTurn(t.Context(), session, "m-2", "again")
		done <- out{res, err}
	}()
	for i := 0; i < 2; i++ { // the send and its resend
		clk.BlockUntilTimer(90 * time.Second)
		clk.Advance(90 * time.Second)
	}
	o := <-done
	if !errors.Is(o.err, kagent.ErrUnavailable) || o.res.Outcome != kagent.OutcomeUnknown {
		t.Fatalf("res %+v err %v", o.res, o.err)
	}
	if len(srv.Turns(session)) != 1 {
		t.Fatalf("the abandoned sends started a turn")
	}
}

func TestContinueTurnOnAGoneSessionIsSessionGone(t *testing.T) {
	srv, c, _ := fake(t)
	session := started(t, srv, c)
	if _, err := c.ContinueTurn(t.Context(), session, "m-2", "again"); err != nil {
		t.Fatal(err)
	}
	srv.ExpireSession(session) // the client has the agent of the session cached now
	if _, err := c.ContinueTurn(t.Context(), session, "m-3", "again"); !errors.Is(err, kagent.ErrSessionGone) {
		t.Fatalf("cached agent: err = %v, want ErrSessionGone", err)
	}
	if _, err := c.ContinueTurn(t.Context(), "5f2a4c3e-0000-4000-8000-000000000000", "m-4", "x"); !errors.Is(err, kagent.ErrSessionGone) {
		t.Fatalf("unknown session: err = %v, want ErrSessionGone", err)
	}
}

func TestContinueTurnRefusesWhatCannotWork(t *testing.T) {
	srv, c, _ := fake(t)
	session := started(t, srv, c)
	for _, tc := range []struct{ session, id, text string }{
		{session, "", "x"}, {session, "scheduled-run/1", "x"}, {session, "m", ""}, {"not-a-uuid", "m", "x"},
	} {
		if _, err := c.ContinueTurn(t.Context(), tc.session, tc.id, tc.text); !errors.Is(err, kagent.ErrInvalid) {
			t.Errorf("%+v: err = %v, want ErrInvalid", tc, err)
		}
	}
}

func TestContextEndsAreTheCallersErrorOnBothTransports(t *testing.T) {
	srv, c, _ := fake(t)
	session := started(t, srv, c)
	task := srv.Turns(session)[0].ID
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	late, cancel2 := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel2()
	for name, ctx := range map[string]context.Context{"canceled": canceled, "deadline": late} {
		want := context.Canceled
		if name == "deadline" {
			want = context.DeadlineExceeded
		}
		_, grpcErr := c.GetSession(ctx, session)
		_, a2aErr := c.GetTurn(ctx, session, task)
		_, rpcErr := c.ListAgents(ctx)
		for kind, err := range map[string]error{"gRPC": grpcErr, "JSON-RPC": a2aErr, "paged gRPC": rpcErr} {
			if !errors.Is(err, want) || errors.Is(err, kagent.ErrUnavailable) {
				t.Errorf("%s %s: err = %v, want %v", name, kind, err, want)
			}
		}
	}
}

func TestGetTurnReadsStateHistoryAndReply(t *testing.T) {
	srv, c, _ := fake(t)
	srv.OnTurn(func(tn fakekagent.Turn) {
		tn.ToolCall("c1", "bash", map[string]any{"command": "ls"})
		tn.Say("done: ")
		tn.Say("ok")
	})
	st, err := c.StartTurn(t.Context(), agent, "m-1", "hi", "")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the turn to end", func() bool { return srv.Turns(st.SessionID)[0].State() == a2a.TaskStateCompleted })
	tr, err := c.GetTurn(t.Context(), st.SessionID, st.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if tr.State != kagent.StateCompleted || tr.ID != st.TaskID || tr.SessionID != st.SessionID || tr.At.IsZero() {
		t.Fatalf("turn = %+v", tr)
	}
	if len(tr.Task.History) != 2 || len(tr.Task.Artifacts) != 1 || tr.Task.Artifacts[0].Parts[0].Text() != "done: ok" {
		t.Fatalf("task = %+v", tr.Task)
	}
}

func TestGetTurnOfAnUnknownTaskIsSessionGone(t *testing.T) {
	srv, c, _ := fake(t)
	session := started(t, srv, c)
	if _, err := c.GetTurn(t.Context(), session, "no-such-task"); !errors.Is(err, kagent.ErrSessionGone) {
		t.Fatalf("err = %v, want ErrSessionGone", err)
	}
}

func TestGetTurnReadsAFailureMessage(t *testing.T) {
	srv, c, _ := fake(t)
	srv.OnTurn(func(tn fakekagent.Turn) { tn.Fail("model quota exceeded") })
	st, _ := c.StartTurn(t.Context(), agent, "m-1", "hi", "")
	waitFor(t, "the turn to fail", func() bool { return srv.Turns(st.SessionID)[0].State() == a2a.TaskStateFailed })
	tr, err := c.GetTurn(t.Context(), st.SessionID, st.TaskID)
	if err != nil || tr.State != kagent.StateFailed || tr.Message != "model quota exceeded" {
		t.Fatalf("turn %+v err %v", tr, err)
	}
}

func TestListTurnsPagesOldestFirst(t *testing.T) {
	srv, c, _ := fake(t)
	srv.PageSize = 2
	session := started(t, srv, c)
	for i := 2; i <= 5; i++ {
		if _, err := c.ContinueTurn(t.Context(), session, "m-"+string(rune('0'+i)), "again"); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "the turn to end", func() bool { return srv.Turns(session)[i-1].State() == a2a.TaskStateCompleted })
	}
	var ids []string
	token, pages := "", 0
	for {
		page, err := c.ListTurns(t.Context(), session, kagent.ListTurnsOptions{PageToken: token, Limit: 2})
		if err != nil {
			t.Fatal(err)
		}
		pages++
		for _, tr := range page.Turns {
			ids = append(ids, tr.ID)
			if len(tr.Task.History) == 0 {
				t.Fatalf("a listed turn has no history: %+v", tr)
			}
		}
		if token = page.NextToken; token == "" {
			break
		}
	}
	var want []string
	for _, tn := range srv.Turns(session) {
		want = append(want, tn.ID)
	}
	if pages != 3 || strings.Join(ids, ",") != strings.Join(want, ",") {
		t.Fatalf("pages %d ids %v want %v", pages, ids, want)
	}
}

func TestListTurnsWithoutHistory(t *testing.T) {
	srv, c, _ := fake(t)
	session := started(t, srv, c)
	page, err := c.ListTurns(t.Context(), session, kagent.ListTurnsOptions{NoHistory: true})
	if err != nil || len(page.Turns) != 1 || len(page.Turns[0].Task.History) != 0 {
		t.Fatalf("page %+v err %v", page, err)
	}
}

func TestCancelTurnStopsAWorkingTurnAndASecondCancelIsHarmless(t *testing.T) {
	srv, c, _ := fake(t)
	srv.OnTurn(func(tn fakekagent.Turn) { tn.Hang() })
	st, _ := c.StartTurn(t.Context(), agent, "m-1", "hi", "")
	if err := c.CancelTurn(t.Context(), st.SessionID, st.TaskID); err != nil {
		t.Fatal(err)
	}
	if err := c.CancelTurn(t.Context(), st.SessionID, st.TaskID); err != nil {
		t.Fatalf("second cancel: %v", err)
	}
	if got := srv.Turns(st.SessionID)[0].State(); got != a2a.TaskStateCanceled {
		t.Fatalf("state = %v", got)
	}
	if err := c.CancelTurn(t.Context(), st.SessionID, "no-such-task"); !errors.Is(err, kagent.ErrSessionGone) {
		t.Fatalf("unknown task: %v", err)
	}
}
