package kagent_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"

	"github.com/szymonrychu/any-agents/internal/kagent"
	"github.com/szymonrychu/any-agents/internal/kagent/fakekagent"
)

type collected struct {
	events []a2a.Event
	err    error
}

// collect reads a subscription to its end in the background.
func collect(c *kagent.Client, ctx context.Context, session, task string) <-chan collected {
	out := make(chan collected, 1)
	go func() {
		var res collected
		for ev, err := range c.Subscribe(ctx, session, task) {
			if err != nil {
				res.err = err
				break
			}
			res.events = append(res.events, ev)
		}
		out <- res
	}()
	return out
}

func TestSubscribeStreamsEventsUntilTheTurnEnds(t *testing.T) {
	srv, c, _ := fake(t)
	gate := make(chan struct{})
	srv.OnTurn(func(tn fakekagent.Turn) {
		<-gate
		tn.Say("a")
		tn.Say("b")
	})
	st, err := c.StartTurn(t.Context(), agent, "m-1", "hi", "")
	if err != nil {
		t.Fatal(err)
	}
	got := collect(c, t.Context(), st.SessionID, st.TaskID)
	waitFor(t, "the stream to open", func() bool { return srv.Streams() == 1 })
	close(gate)
	res := <-got
	if res.err != nil {
		t.Fatal(res.err)
	}
	var chunks, text string
	for _, ev := range res.events {
		if u, ok := ev.(*a2a.TaskArtifactUpdateEvent); ok {
			chunks += "c"
			text += u.Artifact.Parts[0].Text()
		}
	}
	first, okFirst := res.events[0].(*a2a.Task)
	last, okLast := res.events[len(res.events)-1].(*a2a.Task)
	if !okFirst || !okLast || first.Status.State != a2a.TaskStateWorking || last.Status.State != a2a.TaskStateCompleted {
		t.Fatalf("first/last events are not the task snapshots: %#v", res.events)
	}
	if chunks != "cc" || text != "ab" {
		t.Fatalf("chunks %q text %q", chunks, text)
	}
}

func TestSubscribeToAnEndedTurnGivesItsTaskAndEnds(t *testing.T) {
	srv, c, _ := fake(t)
	session := started(t, srv, c)
	task := srv.Turns(session)[0].ID
	res := <-collect(c, t.Context(), session, task)
	if res.err != nil || len(res.events) != 1 {
		t.Fatalf("res = %+v", res)
	}
	if tk, ok := res.events[0].(*a2a.Task); !ok || tk.Status.State != a2a.TaskStateCompleted {
		t.Fatalf("event = %#v", res.events[0])
	}
}

func TestSubscribeToAnUnknownTaskIsSessionGone(t *testing.T) {
	srv, c, _ := fake(t)
	session := started(t, srv, c)
	res := <-collect(c, t.Context(), session, "no-such-task")
	if !errors.Is(res.err, kagent.ErrSessionGone) {
		t.Fatalf("err = %v, want ErrSessionGone", res.err)
	}
}

func TestSubscribeLostConnectionIsUnavailableAndTheCallerReconnects(t *testing.T) {
	srv, c, _ := fake(t)
	srv.OnTurn(func(tn fakekagent.Turn) { tn.Hang() })
	st, _ := c.StartTurn(t.Context(), agent, "m-1", "hi", "")
	srv.DropNextResponse("SubscribeToTask")
	if res := <-collect(c, t.Context(), st.SessionID, st.TaskID); !errors.Is(res.err, kagent.ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", res.err)
	}
	if err := c.CancelTurn(t.Context(), st.SessionID, st.TaskID); err != nil {
		t.Fatal(err)
	}
	res := <-collect(c, t.Context(), st.SessionID, st.TaskID) // reconnect
	if res.err != nil || len(res.events) == 0 {
		t.Fatalf("reconnect: %+v", res)
	}
}

func TestSubscribeToASilentTurnEndsWithTheCallersContext(t *testing.T) {
	srv, c, _ := fake(t)
	srv.OnTurn(func(tn fakekagent.Turn) { tn.Hang() })
	st, _ := c.StartTurn(t.Context(), agent, "m-1", "hi", "")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	got := collect(c, ctx, st.SessionID, st.TaskID)
	waitFor(t, "the stream to open", func() bool { return srv.Streams() == 1 })
	cancel()
	res := <-got
	if !errors.Is(res.err, context.Canceled) && !errors.Is(res.err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the context error", res.err)
	}
	waitFor(t, "the stream to close", func() bool { return srv.Streams() == 0 })
}

func TestSubscribeStopsWhenTheCallerBreaksOutOfTheLoop(t *testing.T) {
	srv, c, _ := fake(t)
	srv.OnTurn(func(tn fakekagent.Turn) { tn.Hang() })
	st, _ := c.StartTurn(t.Context(), agent, "m-1", "hi", "")
	for _, err := range c.Subscribe(t.Context(), st.SessionID, st.TaskID) {
		if err != nil {
			t.Fatal(err)
		}
		break
	}
	waitFor(t, "the stream to close", func() bool { return srv.Streams() == 0 })
	if srv.DroppedStreams() != 1 {
		t.Fatalf("dropped = %d", srv.DroppedStreams())
	}
}

// waiting starts a turn that asks, and returns the turn that waits.
func waiting(t *testing.T, srv *fakekagent.Server, c *kagent.Client) (string, kagent.Turn) {
	t.Helper()
	st, err := c.StartTurn(t.Context(), agent, "m-1", "hi", "")
	if err != nil {
		t.Fatal(err)
	}
	var tr kagent.Turn
	waitFor(t, "the turn to wait", func() bool {
		tr, err = c.GetTurn(t.Context(), st.SessionID, st.TaskID)
		return err == nil && tr.State == kagent.StateInputRequired
	})
	return st.SessionID, tr
}

func TestAnswerQuestionGivesTheAnswersToTheTurn(t *testing.T) {
	srv, c, _ := fake(t)
	got := make(chan [][]string, 1)
	srv.OnTurn(func(tn fakekagent.Turn) {
		a, err := tn.Ask(fakekagent.Question{Text: "Which env?", Choices: []string{"dev", "prod"}}, fakekagent.Question{Text: "Which tags?", Multiple: true})
		if err == nil {
			got <- a
		}
	})
	session, tr := waiting(t, srv, c)
	if tr.Ask == nil || tr.Ask.Kind != kagent.AskQuestion || len(tr.Ask.Questions) != 2 || tr.Ask.Questions[0].Text != "Which env?" ||
		tr.Ask.Questions[0].Choices[1] != "prod" || !tr.Ask.Questions[1].Multiple {
		t.Fatalf("ask = %+v", tr.Ask)
	}
	res, err := c.AnswerQuestion(t.Context(), session, tr, "a-1", [][]string{{"prod"}, {"x", "y"}})
	if err != nil || res.Outcome != kagent.OutcomeAccepted {
		t.Fatalf("res %+v err %v", res, err)
	}
	if a := <-got; len(a) != 2 || a[0][0] != "prod" || len(a[1]) != 2 {
		t.Fatalf("answers = %v", a)
	}
}

func TestAnswerQuestionChecksTheAnswersBeforeSending(t *testing.T) {
	srv, c, _ := fake(t)
	srv.OnTurn(func(tn fakekagent.Turn) {
		_, _ = tn.Ask(fakekagent.Question{Text: "one?"}, fakekagent.Question{Text: "two?"})
	})
	session, tr := waiting(t, srv, c)
	before := srv.CallCount("SendMessage")
	for _, bad := range [][][]string{{{"only one"}}, {{"a"}, {}}} {
		if _, err := c.AnswerQuestion(t.Context(), session, tr, "a-1", bad); !errors.Is(err, kagent.ErrInvalid) {
			t.Errorf("answers %v: err = %v, want ErrInvalid", bad, err)
		}
	}
	if _, err := c.AnswerToolApproval(t.Context(), session, tr, "a-1", nil); !errors.Is(err, kagent.ErrInvalid) {
		t.Errorf("approval for a question: err = %v, want ErrInvalid", err)
	}
	if srv.CallCount("SendMessage") != before {
		t.Fatal("an invalid answer was sent")
	}
}

func TestAnswerToolApprovalCarriesEveryDecision(t *testing.T) {
	srv, c, _ := fake(t)
	got := make(chan []fakekagent.Decision, 1)
	srv.OnTurn(func(tn fakekagent.Turn) {
		d, err := tn.AskApproval("delete_file", "restart_pod")
		if err == nil {
			got <- d
		}
	})
	session, tr := waiting(t, srv, c)
	if tr.Ask == nil || tr.Ask.Kind != kagent.AskApproval || len(tr.Ask.Approvals) != 2 || tr.Ask.Approvals[0].Name != "delete_file" || tr.Ask.ID != "approval:approval-1,approval-2" {
		t.Fatalf("ask = %+v", tr.Ask)
	}
	res, err := c.AnswerToolApproval(t.Context(), session, tr, "a-1", []kagent.ApprovalDecision{
		{ID: "approval-1", Approved: true}, {ID: "approval-2", Approved: false, Reason: "not production"},
	})
	if err != nil || res.Outcome != kagent.OutcomeAccepted {
		t.Fatalf("res %+v err %v", res, err)
	}
	d := <-got
	if len(d) != 2 || !d[0].Approved || d[1].Approved || d[1].Reason != "not production" {
		t.Fatalf("decisions = %+v", d)
	}
}

func TestAnswerToolApprovalMustDecideEveryToolOnce(t *testing.T) {
	srv, c, _ := fake(t)
	srv.OnTurn(func(tn fakekagent.Turn) { _, _ = tn.AskApproval("a", "b") })
	session, tr := waiting(t, srv, c)
	for _, bad := range [][]kagent.ApprovalDecision{
		{{ID: "approval-1", Approved: true}},
		{{ID: "approval-1", Approved: true}, {ID: "approval-1", Approved: true}},
		{{ID: "approval-1", Approved: true}, {ID: "other", Approved: true}},
		{{ID: "approval-1", Approved: true, Reason: "why"}, {ID: "approval-2", Approved: true}},
	} {
		if _, err := c.AnswerToolApproval(t.Context(), session, tr, "a-1", bad); !errors.Is(err, kagent.ErrInvalid) {
			t.Errorf("%+v: err = %v, want ErrInvalid", bad, err)
		}
	}
}

func TestAnswerTwiceIsBusy(t *testing.T) {
	srv, c, _ := fake(t)
	srv.OnTurn(func(tn fakekagent.Turn) { _, _ = tn.Ask(fakekagent.Question{Text: "q?"}); tn.Hang() })
	session, tr := waiting(t, srv, c)
	if _, err := c.AnswerQuestion(t.Context(), session, tr, "a-1", [][]string{{"x"}}); err != nil {
		t.Fatal(err)
	}
	res, err := c.AnswerQuestion(t.Context(), session, tr, "a-2", [][]string{{"y"}})
	if !errors.Is(err, kagent.ErrBusy) || res.Outcome != kagent.OutcomeBusy {
		t.Fatalf("res %+v err %v", res, err)
	}
}

func TestAnswerNotAcceptedCanBeRetried(t *testing.T) {
	srv, c, _ := fake(t)
	srv.OnTurn(func(tn fakekagent.Turn) { _, _ = tn.Ask(fakekagent.Question{Text: "q?"}) })
	session, tr := waiting(t, srv, c)
	srv.NotAcceptNextSend(1)
	res, err := c.AnswerQuestion(t.Context(), session, tr, "a-1", [][]string{{"x"}})
	if !errors.Is(err, kagent.ErrNotAccepted) || res.Outcome != kagent.OutcomeNotAccepted {
		t.Fatalf("res %+v err %v", res, err)
	}
	if res, err = c.AnswerQuestion(t.Context(), session, tr, "a-1", [][]string{{"x"}}); err != nil || res.Outcome != kagent.OutcomeAccepted {
		t.Fatalf("retry: res %+v err %v", res, err)
	}
}

func TestAnswerWithALostAnswerChecksTheTaskBeforeAnything(t *testing.T) {
	srv, c, _ := fake(t)
	srv.OnTurn(func(tn fakekagent.Turn) { _, _ = tn.Ask(fakekagent.Question{Text: "q?"}) })
	session, tr := waiting(t, srv, c)
	srv.DropNextResponse("SendMessage")
	res, err := c.AnswerQuestion(t.Context(), session, tr, "a-1", [][]string{{"x"}})
	if err != nil || res.Outcome != kagent.OutcomeAccepted || res.Turn.State == kagent.StateInputRequired {
		t.Fatalf("res %+v err %v", res, err)
	}
	if srv.CallCount("SendMessage") != 2 { // the start and the one answer
		t.Fatalf("SendMessage calls = %d", srv.CallCount("SendMessage"))
	}
}

func TestAnswerThatLeftTheTurnWaitingIsUnknown(t *testing.T) {
	srv, c, clk := fake(t)
	srv.OnTurn(func(tn fakekagent.Turn) { _, _ = tn.Ask(fakekagent.Question{Text: "q?"}) })
	session, tr := waiting(t, srv, c)
	srv.HoldNextSend(5 * time.Minute)
	type out struct {
		res kagent.ContinueResult
		err error
	}
	done := make(chan out, 1)
	go func() {
		res, err := c.AnswerQuestion(t.Context(), session, tr, "a-1", [][]string{{"x"}})
		done <- out{res, err}
	}()
	clk.BlockUntilTimer(90 * time.Second)
	clk.Advance(90 * time.Second)
	o := <-done
	if !errors.Is(o.err, kagent.ErrUnavailable) || o.res.Outcome != kagent.OutcomeUnknown {
		t.Fatalf("res %+v err %v", o.res, o.err)
	}
}

func TestAnAnswerToAWaitingTaskIsNotDedupedByMessageID(t *testing.T) {
	srv, c, _ := fake(t)
	got := make(chan [][]string, 2)
	srv.OnTurn(func(tn fakekagent.Turn) {
		for i := 0; i < 2; i++ {
			a, err := tn.Ask(fakekagent.Question{Text: "q?"})
			if err != nil {
				return
			}
			got <- a
		}
	})
	session, tr := waiting(t, srv, c)
	if _, err := c.AnswerQuestion(t.Context(), session, tr, "same-id", [][]string{{"one"}}); err != nil {
		t.Fatal(err)
	}
	var second kagent.Turn
	waitFor(t, "the second question", func() bool {
		var err error
		second, err = c.GetTurn(t.Context(), session, tr.ID)
		return err == nil && second.State == kagent.StateInputRequired && second.Ask != nil && second.Ask.ID != tr.Ask.ID
	})
	// the same message id answers the next question: kagent takes it as a new answer
	res, err := c.AnswerQuestion(t.Context(), session, second, "same-id", [][]string{{"two"}})
	if err != nil || res.Outcome != kagent.OutcomeAccepted {
		t.Fatalf("res %+v err %v", res, err)
	}
	if a, b := <-got, <-got; a[0][0] != "one" || b[0][0] != "two" {
		t.Fatalf("answers %v %v", a, b)
	}
}
