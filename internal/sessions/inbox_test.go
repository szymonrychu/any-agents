package sessions

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/events"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/store"
)

func inboxFixture(t *testing.T) *Service {
	t.Helper()
	s := searchFixture(t)
	q, err := queue.New(s.o.Pool, new(store.Clock), queue.Policy{}, queue.NoMask)
	if err != nil {
		t.Fatal(err)
	}
	s.o.Queue = q
	s.o.Hub = events.NewHub(s.o.Pool, 50*time.Millisecond, Channel)
	go s.o.Hub.Run(t.Context())
	s.o.InboxTimeout = 300 * time.Millisecond
	return s
}

func harness(ctx context.Context, session string) context.Context {
	return ops.WithActor(ctx, ops.Actor{Kind: ops.ActorAgent, Subject: "session:" + session, Name: "agents/a"})
}

func running(t *testing.T, s *Service, id string) {
	t.Helper()
	if _, err := s.o.Pool.Exec(t.Context(), "UPDATE sessions SET state = 'working' WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
}

func pollNow(t *testing.T, s *Service, id, wait string) []contract.InboxMessage {
	t.Helper()
	out, err := s.SessionInboxPoll(harness(t.Context(), id), contract.SessionInboxPollIn{ID: id, Wait: wait})
	if err != nil {
		t.Fatal(err)
	}
	return out.Messages
}

func inboxState(t *testing.T, s *Service, session string) string {
	t.Helper()
	var st string
	if err := s.o.Pool.QueryRow(t.Context(), "SELECT state FROM session_inbox WHERE session_id = $1 ORDER BY created_at DESC LIMIT 1", session).Scan(&st); err != nil {
		t.Fatal(err)
	}
	return st
}

// answer plays the harness: it waits for one message and acks it.
func answer(t *testing.T, s *Service, id, result, reason string) <-chan error {
	done := make(chan error, 1)
	go func() {
		ctx := harness(t.Context(), id)
		out, err := s.SessionInboxPoll(ctx, contract.SessionInboxPollIn{ID: id, Wait: "5s"})
		if err != nil || len(out.Messages) == 0 {
			done <- errors.Join(err, errors.New("no message"))
			return
		}
		_, err = s.SessionInboxAck(ctx, contract.SessionInboxAckIn{ID: id, Msg: out.Messages[0].ID, Result: result, Reason: reason})
		done <- err
	}()
	return done
}

func TestSendToAnIdleSessionIsQueued(t *testing.T) {
	s := inboxFixture(t)
	pollNow(t, s, "a1", "")
	out, err := s.SessionSend(t.Context(), contract.SessionSendIn{ID: "a1", Text: "hi"})
	if err != nil || out.Disposition != contract.QueuedSend {
		t.Fatalf("%+v %v", out, err)
	}
}

func TestSendToARunningSessionWithoutAPollingHarnessIsQueued(t *testing.T) {
	s := inboxFixture(t)
	running(t, s, "a1")
	start := time.Now()
	out, err := s.SessionSend(t.Context(), contract.SessionSendIn{ID: "a1", Text: "hi"})
	if err != nil || out.Disposition != contract.QueuedSend || time.Since(start) > s.o.InboxTimeout {
		t.Fatalf("%+v %v after %v", out, err, time.Since(start))
	}
}

func TestSendIsDeliveredWhenTheHarnessAcks(t *testing.T) {
	s := inboxFixture(t)
	running(t, s, "a1")
	pollNow(t, s, "a1", "")
	done := answer(t, s, "a1", "delivered", "")
	out, err := s.SessionSend(t.Context(), contract.SessionSendIn{ID: "a1", Text: "hi", Lane: "interrupt"})
	if err != nil || out.Disposition != contract.Delivered {
		t.Fatalf("%+v %v", out, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var runs int
	_ = s.o.Pool.QueryRow(t.Context(), "SELECT count(*) FROM runs").Scan(&runs)
	if runs != 0 {
		t.Fatalf("%d runs queued", runs)
	}
}

func TestSendIsQueuedAfterTheTimeoutAndALateAckDoesNotDeliver(t *testing.T) {
	s := inboxFixture(t)
	running(t, s, "a1")
	pollNow(t, s, "a1", "")
	out, err := s.SessionSend(t.Context(), contract.SessionSendIn{ID: "a1", Text: "hi"})
	if err != nil || out.Disposition != contract.QueuedSend {
		t.Fatalf("%+v %v", out, err)
	}
	if st := inboxState(t, s, "a1"); st != "expired" {
		t.Fatalf("state %s", st)
	}
	var id string
	_ = s.o.Pool.QueryRow(t.Context(), "SELECT id FROM session_inbox").Scan(&id)
	late, err := s.SessionInboxAck(harness(t.Context(), "a1"), contract.SessionInboxAckIn{ID: "a1", Msg: id, Result: "delivered"})
	if err != nil || late.State != "expired" {
		t.Fatalf("%+v %v", late, err)
	}
	if got := pollNow(t, s, "a1", ""); len(got) != 0 {
		t.Fatalf("expired message polled: %+v", got)
	}
}

func TestAnApprovalPendingRefusalIsANoticeAndNotQueued(t *testing.T) {
	s := inboxFixture(t)
	running(t, s, "a1")
	pollNow(t, s, "a1", "")
	done := answer(t, s, "a1", "refused", ReasonApprovalPending)
	_, err := s.SessionSend(t.Context(), contract.SessionSendIn{ID: "a1", Text: "hi"})
	var e *ops.Error
	if !errors.As(err, &e) || e.Code != ops.CodeConflict || e.HTTPStatus() != 409 {
		t.Fatalf("%v", err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var runs int
	_ = s.o.Pool.QueryRow(t.Context(), "SELECT count(*) FROM runs").Scan(&runs)
	if runs != 0 {
		t.Fatalf("%d runs queued", runs)
	}
}

func TestAnotherRefusalFallsBackToTheQueue(t *testing.T) {
	s := inboxFixture(t)
	running(t, s, "a1")
	pollNow(t, s, "a1", "")
	done := answer(t, s, "a1", "refused", "busy")
	out, err := s.SessionSend(t.Context(), contract.SessionSendIn{ID: "a1", Text: "hi"})
	if err != nil || out.Disposition != contract.QueuedSend {
		t.Fatalf("%+v %v", out, err)
	}
	<-done
}

func TestAKeyedRetryDoesNotDeliverTwice(t *testing.T) {
	s := inboxFixture(t)
	running(t, s, "a1")
	pollNow(t, s, "a1", "")
	done := answer(t, s, "a1", "delivered", "")
	in := contract.SessionSendIn{ID: "a1", Text: "hi", IdempotencyKey: "k"}
	if out, err := s.SessionSend(t.Context(), in); err != nil || out.Disposition != contract.Delivered {
		t.Fatalf("%+v %v", out, err)
	}
	<-done
	if out, err := s.SessionSend(t.Context(), in); err != nil || out.Disposition != contract.Delivered {
		t.Fatalf("retry: %+v %v", out, err)
	}
	var n int
	_ = s.o.Pool.QueryRow(t.Context(), "SELECT count(*) FROM session_inbox").Scan(&n)
	if n != 1 {
		t.Fatalf("%d rows", n)
	}
}

func TestInboxIsForTheSessionItselfOnly(t *testing.T) {
	s := inboxFixture(t)
	var e *ops.Error
	if _, err := s.SessionInboxPoll(harness(t.Context(), "b1"), contract.SessionInboxPollIn{ID: "a1"}); !errors.As(err, &e) || e.Code != ops.CodeNotFound {
		t.Fatalf("other session: %v", err)
	}
	person := ops.WithActor(t.Context(), ops.Actor{Kind: ops.ActorPerson, Subject: "p"})
	if _, err := s.SessionInboxPoll(person, contract.SessionInboxPollIn{ID: "a1"}); !errors.As(err, &e) || e.Code != ops.CodeForbidden {
		t.Fatalf("person: %v", err)
	}
	if _, err := s.SessionInboxAck(person, contract.SessionInboxAckIn{ID: "a1", Msg: "x", Result: "delivered"}); !errors.As(err, &e) || e.Code != ops.CodeForbidden {
		t.Fatalf("person ack: %v", err)
	}
}

func TestPollWakesOnInsertAndAckIsIdempotent(t *testing.T) {
	s := inboxFixture(t)
	running(t, s, "a1")
	got := make(chan []contract.InboxMessage, 1)
	go func() { got <- pollNow(t, s, "a1", "10s") }()
	time.Sleep(100 * time.Millisecond)
	s.o.InboxTimeout = 5 * time.Second
	go func() { _, _ = s.SessionSend(t.Context(), contract.SessionSendIn{ID: "a1", Text: "hi"}) }()
	var msgs []contract.InboxMessage
	select {
	case msgs = <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("poll did not wake")
	}
	if len(msgs) != 1 || msgs[0].Text != "hi" || msgs[0].Lane != "regular" {
		t.Fatalf("%+v", msgs)
	}
	ctx := harness(t.Context(), "a1")
	in := contract.SessionInboxAckIn{ID: "a1", Msg: msgs[0].ID, Result: "delivered"}
	for range 2 {
		if out, err := s.SessionInboxAck(ctx, in); err != nil || out.State != "delivered" {
			t.Fatalf("%+v %v", out, err)
		}
	}
	in.Result = "refused"
	if out, err := s.SessionInboxAck(ctx, in); err != nil || out.State != "delivered" {
		t.Fatalf("second result flipped it: %+v %v", out, err)
	}
}
